package services

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	inviteLifetime     = 7 * 24 * time.Hour
	invitePendingLimit = 50
)

var (
	ErrInviteExists       = errors.New("invite already exists")
	ErrInviteNotFound     = errors.New("invite not found")
	ErrTooManyInvites     = errors.New("team has too many open invites")
	ErrInviteWrongAccount = errors.New("invite is for another address")
	ErrEmailNotSent       = errors.New("email could not be sent")
)

// RateLimitError says how long to wait before trying again.
type RateLimitError struct{ Wait time.Duration }

func (e *RateLimitError) Error() string { return "rate limited" }

// InviteService brings people into a team by email. Nobody joins until they
// open the link and accept while signed in with the invited address.
type InviteService struct {
	db      *gorm.DB
	mailer  Mailer
	baseURL string
	// Teams choose the address and part of the text, so limit how much mail one
	// person can cause and one address can get.
	sentBy *ratelimit.Limiter
	sentTo *ratelimit.Limiter
	full   *fullTeamNotice
}

func NewInviteService(db *gorm.DB, mailer Mailer, baseURL string) *InviteService {
	return &InviteService{
		db:      db,
		mailer:  mailer,
		baseURL: baseURL,
		sentBy:  ratelimit.New(ratelimit.Rule{Burst: 30, Every: 2 * time.Minute}),
		sentTo:  ratelimit.New(ratelimit.Rule{Burst: 5, Every: 10 * time.Minute}),
		full:    newFullTeamNotice(db, mailer),
	}
}

func (s *InviteService) List(ctx context.Context, teamID uint) ([]models.TeamInvite, error) {
	var invites []models.TeamInvite
	err := s.db.WithContext(ctx).Preload("InvitedBy").Where("team_id = ?", teamID).Order("id DESC").Find(&invites).Error
	return invites, err
}

func (s *InviteService) Create(ctx context.Context, actor *models.TeamUser, email, role string) (*models.TeamInvite, error) {
	email = models.NormalizeEmail(email)
	if len(email) > 255 || !models.IsValidEmail(email) {
		return nil, ErrInvalidEmail
	}
	if !models.IsValidTeamRole(role) {
		return nil, ErrInvalidRole
	}
	db := s.db.WithContext(ctx)

	var members int64
	if err := db.Model(&models.TeamUser{}).
		Joins(`JOIN "user" ON "user".id = team_users.user_id`).
		Where(`team_users.team_id = ? AND LOWER("user".email) = ?`, actor.TeamID, email).
		Count(&members).Error; err != nil {
		return nil, err
	}
	if members > 0 {
		return nil, ErrUserAlreadyInTeam
	}
	var open int64
	if err := db.Model(&models.TeamInvite{}).Where("team_id = ? AND email <> ?", actor.TeamID, email).Count(&open).Error; err != nil {
		return nil, err
	}
	if open >= invitePendingLimit {
		return nil, ErrTooManyInvites
	}

	token := rand.Text()
	invite := models.TeamInvite{
		TeamID:      actor.TeamID,
		Email:       email,
		Role:        role,
		InvitedByID: &actor.UserID,
		TokenHash:   hashSecret(token),
		ExpiresAt:   time.Now().UTC().Add(inviteLifetime),
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := checkRoomForInvite(tx, actor.TeamID, email); err != nil {
			return err
		}
		// An expired invite is replaced.
		if err := tx.Where("team_id = ? AND email = ? AND expires_at <= ?", actor.TeamID, email, time.Now().UTC()).
			Delete(&models.TeamInvite{}).Error; err != nil {
			return err
		}
		created := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "team_id"}, {Name: "email"}},
			DoNothing: true,
		}).Create(&invite)
		if created.Error == nil && created.RowsAffected == 0 {
			return ErrInviteExists
		}
		return created.Error
	})
	if err != nil {
		return nil, err
	}

	if err := s.send(ctx, actor, &invite, token); err != nil {
		if err := db.Delete(&models.TeamInvite{}, invite.ID).Error; err != nil {
			log.Error("Failed to discard unsent invite", "error", err)
		}
		return nil, err
	}
	invite.InvitedBy = &actor.User
	return &invite, nil
}

// checkRoomForInvite counts an open invite as a person, so that everyone who
// gets one can join.
func checkRoomForInvite(tx *gorm.DB, teamID uint, email string) error {
	if err := lockTeam(tx, teamID); err != nil {
		return err
	}
	var members, invites int64
	if err := tx.Model(&models.TeamUser{}).Where("team_id = ?", teamID).Count(&members).Error; err != nil {
		return err
	}
	if err := tx.Model(&models.TeamInvite{}).
		Where("team_id = ? AND email <> ? AND expires_at > ?", teamID, email, time.Now().UTC()).Count(&invites).Error; err != nil {
		return err
	}
	rules, err := teamrules.LoadOne(tx.Statement.Context, tx, teamID)
	if err != nil {
		return err
	}
	return rules.RefusePerson(members + invites)
}

// Resend sends a new link, which replaces the old one, and starts the 7 days
// again.
func (s *InviteService) Resend(ctx context.Context, actor *models.TeamUser, inviteID uint) (*models.TeamInvite, error) {
	db := s.db.WithContext(ctx)
	var invite models.TeamInvite
	err := db.Preload("InvitedBy").Where("id = ? AND team_id = ?", inviteID, actor.TeamID).First(&invite).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrInviteNotFound
	}
	if err != nil {
		return nil, err
	}

	// An expired invite no longer holds its place.
	if err := db.Transaction(func(tx *gorm.DB) error {
		return checkRoomForInvite(tx, actor.TeamID, invite.Email)
	}); err != nil {
		return nil, err
	}

	// The email goes first, so that the old link keeps working if it fails.
	token := rand.Text()
	if err := s.send(ctx, actor, &invite, token); err != nil {
		return nil, err
	}
	invite.ExpiresAt = time.Now().UTC().Add(inviteLifetime)
	updated := db.Model(&models.TeamInvite{}).Where("id = ?", invite.ID).
		Updates(map[string]any{"token_hash": hashSecret(token), "expires_at": invite.ExpiresAt})
	if updated.Error != nil {
		return nil, updated.Error
	}
	if updated.RowsAffected == 0 {
		return nil, ErrInviteNotFound
	}
	return &invite, nil
}

func (s *InviteService) Cancel(ctx context.Context, teamID, inviteID uint) error {
	result := s.db.WithContext(ctx).Where("id = ? AND team_id = ?", inviteID, teamID).Delete(&models.TeamInvite{})
	if result.Error == nil && result.RowsAffected == 0 {
		return ErrInviteNotFound
	}
	return result.Error
}

func (s *InviteService) send(ctx context.Context, actor *models.TeamUser, invite *models.TeamInvite, token string) error {
	if wait, ok := s.sentTo.Take(invite.Email); !ok {
		return &RateLimitError{Wait: wait}
	}
	if wait, ok := s.sentBy.Take(fmt.Sprint(actor.UserID)); !ok {
		return &RateLimitError{Wait: wait}
	}
	// The token is in the fragment, which browsers do not send to servers.
	body := fmt.Sprintf(`%s invited you to join the team "%s" on Portr as %s.

Open this link to accept:

%s/invite#token=%s

The link works for 7 days. To accept, sign in with a GitHub or Google account that
uses this email address.

If you do not know this person, ignore this email.
`, actor.User.Email, strings.Join(strings.Fields(actor.Team.Name), " "), withArticle(invite.Role), s.baseURL, token)
	if err := s.mailer.Send(ctx, invite.Email, "You are invited to a team on Portr", body); err != nil {
		log.Error("Failed to send invite", "error", err)
		return ErrEmailNotSent
	}
	return nil
}

func withArticle(role string) string {
	if role == models.RoleAdmin {
		return "an admin"
	}
	return "a member"
}

// Find returns the invite behind an emailed link.
func (s *InviteService) Find(ctx context.Context, token string) (*models.TeamInvite, error) {
	var invite models.TeamInvite
	err := s.db.WithContext(ctx).Preload("Team").Preload("InvitedBy").
		Where("token_hash = ? AND expires_at > ?", hashSecret(token), time.Now().UTC()).
		First(&invite).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrInviteNotFound
	}
	return &invite, err
}

// Accept adds the user to the team. On a hosted server GitHub, Google or an
// emailed code has shown that the user's address is theirs, so it only has to
// match the invited one.
func (s *InviteService) Accept(ctx context.Context, token string, user *models.User) (*models.Team, error) {
	invite, err := s.Find(ctx, token)
	if err != nil {
		return nil, err
	}
	if models.NormalizeEmail(user.Email) != invite.Email {
		return nil, ErrInviteWrongAccount
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Everything that changes a team's invites or people locks the team first.
		if err := lockTeam(tx, invite.TeamID); err != nil {
			if errors.Is(err, ErrTeamNotFound) {
				return ErrInviteNotFound
			}
			return err
		}
		// Only one request deletes the invite. The link must still be the latest
		// one.
		used := tx.Where("id = ? AND token_hash = ?", invite.ID, invite.TokenHash).Delete(&models.TeamInvite{})
		if used.Error != nil {
			return used.Error
		}
		if used.RowsAffected == 0 {
			return ErrInviteNotFound
		}
		// Someone who joined another way meanwhile keeps the role they have.
		return addMember(tx, invite.TeamID, user.ID, invite.Role)
	})
	if err != nil {
		s.full.send(ctx, invite.TeamID, user, err)
		return nil, err
	}
	return &invite.Team, nil
}
