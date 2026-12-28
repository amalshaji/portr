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

type loginResult struct {
	User             models.User
	RedirectTeamSlug string
	// Connect is set instead of User when an emailed code has to show first
	// whose account this is.
	Connect *models.ProviderAccount
	// Connected is the provider that this sign-in added to an existing account.
	Connected string
	// ProvedEmail is set when the provider runs the mailbox of this address.
	ProvedEmail string
}

type loginDeniedReason string

const (
	loginDeniedPrivateEmail        loginDeniedReason = "private-email"
	loginDeniedOtherAccount        loginDeniedReason = "other-account-connected"
	loginDeniedGoogleEmail         loginDeniedReason = "google-email-not-accepted"
	loginDeniedAutoSignupDisabled  loginDeniedReason = "auto-signup-disabled"
	loginDeniedAutoSignupDomain    loginDeniedReason = "auto-signup-domain-denied"
	loginDeniedAutoSignupTeam      loginDeniedReason = "auto-signup-team-missing"
	loginDeniedAutoSignupUnhandled loginDeniedReason = "auto-signup-unavailable"
)

type loginDeniedError struct {
	reason loginDeniedReason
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

func (e loginDeniedError) Error() string {
	return string(e.reason)
}

func (e loginDeniedError) Code() string {
	return string(e.reason)
}

type loginResolver struct {
	db                *gorm.DB
	autoSignupService *services.AutoSignupService
	hosted            bool
}

func newLoginResolver(db *gorm.DB, hosted bool) *loginResolver {
	return &loginResolver{
		db:                db,
		autoSignupService: services.NewAutoSignupService(db),
		hosted:            hosted,
	}
}

func (r *loginResolver) resolveGitHub(ctx context.Context, verifier githubEmailVerifier, githubUser *services.GitHubUser, token *oauth2.Token) (*loginResult, error) {
	return r.resolve(ctx, githubAccount(githubUser), func() (string, error) {
		return verifier.GetVerifiedEmail(ctx, token, githubUser.Email)
	})
}

func githubAccount(user *services.GitHubUser) models.ProviderAccount {
	return models.ProviderAccount{
		Provider:  models.ProviderGitHub,
		ID:        strconv.FormatInt(user.ID, 10),
		Name:      user.Login,
		AvatarURL: user.AvatarURL,
	}
}

func (r *loginResolver) resolveGoogle(ctx context.Context, account models.ProviderAccount) (*loginResult, error) {
	return r.resolve(ctx, account, func() (string, error) { return account.Email, nil })
}

func (r *loginResolver) resolve(ctx context.Context, account models.ProviderAccount, verifiedEmail func() (string, error)) (*loginResult, error) {
	result, err := r.findOrSignUp(ctx, account, verifiedEmail)
	if err == nil && account.RunsMailbox {
		result.ProvedEmail = account.Email
	}
	return result, err
}

// findOrSignUp finds out who signed in. An account that is connected signs in
// without looking at its email.
func (r *loginResolver) findOrSignUp(ctx context.Context, account models.ProviderAccount, verifiedEmail func() (string, error)) (*loginResult, error) {
	db := r.db.WithContext(ctx)
	user, err := services.FindUserByAccount(db, account)
	if err == nil {
		return &loginResult{User: *user}, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	email, err := verifiedEmail()
	if err != nil {
		return nil, githubEmailVerificationError{err: err}
	}
	account.Email = models.NormalizeEmail(email)
	if r.hosted {
		return r.resolveHosted(db, account)
	}

	if account.Email == "" {
		log.Warn("Someone attempted to sign in without a verified email", "provider", account.Provider, "account", account.Name)
		return nil, loginDeniedError{reason: loginDeniedPrivateEmail}
	}
	if account.Provider == models.ProviderGoogle && !account.RunsMailbox {
		return nil, loginDeniedError{reason: loginDeniedGoogleEmail}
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
	// is enough here. It also replaces an account that was connected before.
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ? AND provider = ?", existing.ID, account.Provider).Delete(&models.UserIdentity{}).Error; err != nil {
			return err
		}
		return tx.Create(models.NewUserIdentity(existing.ID, account)).Error
	}); err != nil {
		return nil, err
	}
	return &loginResult{User: existing}, nil
}

// resolveHosted signs up anyone with a new verified address. A verified address
// can be out of date, so opening an existing account takes a code sent to the
// address, unless the provider runs that mailbox.
func (r *loginResolver) resolveHosted(db *gorm.DB, account models.ProviderAccount) (*loginResult, error) {
	if !models.IsValidEmail(account.Email) {
		account.Email = ""
		return &loginResult{Connect: &account}, nil
	}

	var user models.User
	err := db.Where("LOWER(email) = ?", account.Email).First(&user).Error
	if err == nil {
		other, err := services.HasOtherAccount(db, user.ID, account)
		if err != nil {
			return nil, err
		}
		if other {
			return nil, loginDeniedError{reason: loginDeniedOtherAccount}
		}
		if account.RunsMailbox {
			if err := db.Create(models.NewUserIdentity(user.ID, account)).Error; err != nil {
				return nil, err
			}
			return &loginResult{User: user, Connected: account.Provider}, nil
		}
		return &loginResult{Connect: &account}, nil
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
	return &loginResult{User: user}, nil
}

func (r *loginResolver) autoSignupUser(account models.ProviderAccount) (*loginResult, error) {
	provisioned, err := r.autoSignupService.ProvisionUser(account)
	if err != nil {
		var deniedErr services.AutoSignupDeniedError
		if errors.As(err, &deniedErr) {
			reason := deniedAutoSignupReason(deniedErr.Reason)
			switch reason {
			case loginDeniedAutoSignupDisabled:
				log.Warn("Someone without an account attempted to sign in", "email", account.Email)
			case loginDeniedAutoSignupDomain:
				log.Warn("Auto signup rejected email domain", "email", account.Email)
			case loginDeniedAutoSignupTeam:
				log.Error("Auto signup domain is configured without a target team", "email", account.Email)
			}
			return nil, loginDeniedError{reason: reason}
		}

		return nil, err
	}

	return &loginResult{
		User:             provisioned.User,
		RedirectTeamSlug: provisioned.Team.Slug,
	}, nil
}

func deniedAutoSignupReason(reason services.AutoSignupDenialReason) loginDeniedReason {
	switch reason {
	case services.AutoSignupDeniedDisabled:
		return loginDeniedAutoSignupDisabled
	case services.AutoSignupDeniedDomain:
		return loginDeniedAutoSignupDomain
	case services.AutoSignupDeniedTeamMissing:
		return loginDeniedAutoSignupTeam
	default:
		return loginDeniedAutoSignupUnhandled
	}
}
