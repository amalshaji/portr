package auth

import (
	"context"
	"errors"
	"strconv"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	"github.com/charmbracelet/log"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
)

type githubLoginResult struct {
	User             models.User
	RedirectTeamSlug string
	// Connect is set instead of User when an emailed code has to show first
	// whose account this is.
	Connect *models.ProviderAccount
}

type githubLoginDeniedReason string

const (
	githubLoginDeniedPrivateEmail        githubLoginDeniedReason = "private-email"
	githubLoginDeniedOtherAccount        githubLoginDeniedReason = "other-account-connected"
	githubLoginDeniedAutoSignupDisabled  githubLoginDeniedReason = "auto-signup-disabled"
	githubLoginDeniedAutoSignupDomain    githubLoginDeniedReason = "auto-signup-domain-denied"
	githubLoginDeniedAutoSignupTeam      githubLoginDeniedReason = "auto-signup-team-missing"
	githubLoginDeniedAutoSignupUnhandled githubLoginDeniedReason = "auto-signup-unavailable"
)

type githubLoginDeniedError struct {
	reason githubLoginDeniedReason
}

type githubEmailVerifier interface {
	GetVerifiedEmail(ctx context.Context, token *oauth2.Token, publicEmail string) (string, error)
}

type githubEmailVerificationError struct {
	err error
}

func (e githubEmailVerificationError) Error() string {
	return e.err.Error()
}

func (e githubEmailVerificationError) Unwrap() error {
	return e.err
}

func (e githubLoginDeniedError) Error() string {
	return string(e.reason)
}

func (e githubLoginDeniedError) Code() string {
	return string(e.reason)
}

type githubLoginResolver struct {
	db                *gorm.DB
	autoSignupService *services.AutoSignupService
	hosted            bool
}

func newGitHubLoginResolver(db *gorm.DB, hosted bool) *githubLoginResolver {
	return &githubLoginResolver{
		db:                db,
		autoSignupService: services.NewAutoSignupService(db),
		hosted:            hosted,
	}
}

func (r *githubLoginResolver) resolve(ctx context.Context, verifier githubEmailVerifier, githubUser *services.GitHubUser, token *oauth2.Token) (*githubLoginResult, error) {
	db := r.db.WithContext(ctx)
	account := models.ProviderAccount{
		Provider:  models.ProviderGitHub,
		ID:        strconv.FormatInt(githubUser.ID, 10),
		Name:      githubUser.Login,
		AvatarURL: githubUser.AvatarURL,
	}

	user, err := services.FindUserByAccount(db, account)
	if err == nil {
		return &githubLoginResult{User: *user}, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	verifiedEmail, err := verifier.GetVerifiedEmail(ctx, token, githubUser.Email)
	if err != nil {
		return nil, githubEmailVerificationError{err: err}
	}
	account.Email = models.NormalizeEmail(verifiedEmail)
	if r.hosted {
		return r.resolveHosted(db, account)
	}

	if account.Email == "" {
		log.Warn("GitHub user attempted login with an unverified email", "email", githubUser.Email)
		return nil, githubLoginDeniedError{reason: githubLoginDeniedPrivateEmail}
	}
	var existing models.User
	err = db.Where("LOWER(email) = ?", account.Email).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return r.autoSignupUser(account)
	}
	if err != nil {
		return nil, err
	}
	// Without email there is no way to ask for a code, so the verified address
	// is enough here. It also replaces a GitHub account that was connected.
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ? AND provider = ?", existing.ID, account.Provider).Delete(&models.UserIdentity{}).Error; err != nil {
			return err
		}
		return tx.Create(models.NewUserIdentity(existing.ID, account)).Error
	}); err != nil {
		return nil, err
	}
	return &githubLoginResult{User: existing}, nil
}

// resolveHosted signs up anyone with a new verified address. A verified address
// can be out of date, so it never opens an existing account by itself: that
// takes a code sent to the address.
func (r *githubLoginResolver) resolveHosted(db *gorm.DB, account models.ProviderAccount) (*githubLoginResult, error) {
	if !models.IsValidEmail(account.Email) {
		account.Email = ""
		return &githubLoginResult{Connect: &account}, nil
	}

	var user models.User
	err := db.Where("LOWER(email) = ?", account.Email).First(&user).Error
	if err == nil {
		other, err := services.HasOtherAccount(db, user.ID, account)
		if err != nil {
			return nil, err
		}
		if other {
			return nil, githubLoginDeniedError{reason: githubLoginDeniedOtherAccount}
		}
		return &githubLoginResult{Connect: &account}, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// New people start without a team and create their own. The server-wide
	// email domain rules do not apply, since no single team can speak for the
	// whole server.
	user = models.User{Email: account.Email}
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&user).Error; err != nil {
			return err
		}
		return tx.Create(models.NewUserIdentity(user.ID, account)).Error
	}); err != nil {
		return nil, err
	}
	return &githubLoginResult{User: user}, nil
}

func (r *githubLoginResolver) autoSignupUser(account models.ProviderAccount) (*githubLoginResult, error) {
	provisioned, err := r.autoSignupService.ProvisionGitHubUser(account)
	if err != nil {
		var deniedErr services.AutoSignupDeniedError
		if errors.As(err, &deniedErr) {
			reason := githubLoginDeniedAutoSignupReason(deniedErr.Reason)
			switch reason {
			case githubLoginDeniedAutoSignupDisabled:
				log.Warn("GitHub user attempted login but no account exists", "email", account.Email)
			case githubLoginDeniedAutoSignupDomain:
				log.Warn("GitHub auto signup rejected email domain", "email", account.Email)
			case githubLoginDeniedAutoSignupTeam:
				log.Error("GitHub auto signup domain is configured without a target team", "email", account.Email)
			}
			return nil, githubLoginDeniedError{reason: reason}
		}

		return nil, err
	}

	return &githubLoginResult{
		User:             provisioned.User,
		RedirectTeamSlug: provisioned.Team.Slug,
	}, nil
}

func githubLoginDeniedAutoSignupReason(reason services.AutoSignupDenialReason) githubLoginDeniedReason {
	switch reason {
	case services.AutoSignupDeniedDisabled:
		return githubLoginDeniedAutoSignupDisabled
	case services.AutoSignupDeniedDomain:
		return githubLoginDeniedAutoSignupDomain
	case services.AutoSignupDeniedTeamMissing:
		return githubLoginDeniedAutoSignupTeam
	default:
		return githubLoginDeniedAutoSignupUnhandled
	}
}
