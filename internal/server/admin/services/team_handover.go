package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const handoverLifetime = 7 * 24 * time.Hour

// Currency is what every plan is priced in.
const Currency = "INR"

var (
	ErrHandoverExists   = errors.New("team has an open handover request")
	ErrHandoverNotFound = errors.New("handover request not found")
	ErrHandoverPaid     = errors.New("new owner's payment is being confirmed")
	ErrAlreadyOwner     = errors.New("member already owns the team")
)

// HandoverService gives a team to another member. If the owner pays for the
// team, the new owner first approves their own payments, because an approval
// belongs to the person who gave it. Until that is done nothing changes.
type HandoverService struct {
	db      *gorm.DB
	mailer  Mailer
	baseURL string
	// billing is nil on servers that take no payments.
	billing *SubscriptionService
	teams   *TeamService
	sentBy  *ratelimit.Limiter
}

func NewHandoverService(db *gorm.DB, mailer Mailer, baseURL string, billing *SubscriptionService) *HandoverService {
	return &HandoverService{
		db: db, mailer: mailer, baseURL: baseURL, billing: billing, teams: NewTeamService(db, true),
		sentBy: ratelimit.New(ratelimit.Rule{Burst: 5, Every: 10 * time.Minute}),
	}
}

// Request asks a member to become the owner.
func (s *HandoverService) Request(ctx context.Context, owner *models.TeamUser, memberID uint) (*models.TeamHandover, error) {
	if !owner.IsOwner() {
		return nil, ErrOwnerRequired
	}
	if wait, ok := s.sentBy.Take(fmt.Sprint(owner.UserID)); !ok {
		return nil, &RateLimitError{Wait: wait}
	}
	handover := models.TeamHandover{TeamID: owner.TeamID, TeamUserID: memberID, ExpiresAt: time.Now().UTC().Add(handoverLifetime)}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockTeam(tx, owner.TeamID); err != nil {
			return err
		}
		if err := checkNotSuspended(tx, owner.TeamID); err != nil {
			return err
		}
		var members []models.TeamUser
		if err := tx.Preload("User").Where("team_id = ? AND id IN ?", owner.TeamID, []uint{owner.ID, memberID}).Find(&members).Error; err != nil {
			return err
		}
		isOwner, found := false, false
		for _, member := range members {
			isOwner = isOwner || member.ID == owner.ID && member.IsOwner()
			if member.ID == memberID {
				found, handover.TeamUser = true, member
			}
		}
		switch {
		case !isOwner:
			return ErrOwnerRequired
		case !found:
			return ErrMemberNotFound
		case handover.TeamUser.IsOwner():
			return ErrAlreadyOwner
		}
		open, err := findHandover(tx, owner.TeamID)
		if err != nil {
			return err
		}
		if open != nil && open.ExpiresAt.After(time.Now()) {
			return ErrHandoverExists
		}
		// An old request, or one for somebody who has left, is replaced.
		if err := tx.Where("team_id = ?", owner.TeamID).Delete(&models.TeamHandover{}).Error; err != nil {
			return err
		}
		return tx.Omit(clause.Associations).Create(&handover).Error
	})
	if err != nil {
		return nil, err
	}

	body := fmt.Sprintf(`%s wants you to become the owner of the team "%s" on Portr.

The owner handles payments and can delete the team. If the team pays for a plan,
you approve your own payments first. Nothing changes until you accept.

Open the team's users page to accept or refuse:

%s/%s/users

The request works for 7 days.
`, owner.User.Email, strings.Join(strings.Fields(owner.Team.Name), " "), s.baseURL, owner.Team.Slug)
	if err := s.mailer.Send(ctx, handover.TeamUser.User.Email, "You are asked to take over a team on Portr", body); err != nil {
		log.Error("Failed to send a handover request", "team_id", owner.TeamID, "error", err)
		if err := s.db.WithContext(ctx).Delete(&models.TeamHandover{}, handover.ID).Error; err != nil {
			log.Error("Failed to discard an unsent handover request", "error", err)
		}
		return nil, ErrEmailNotSent
	}
	return &handover, nil
}

// Find returns the team's open request, or nil.
func (s *HandoverService) Find(ctx context.Context, teamID uint) (*models.TeamHandover, error) {
	handover, err := findHandover(s.db.WithContext(ctx), teamID)
	if err != nil || handover == nil || !handover.ExpiresAt.After(time.Now()) {
		return nil, err
	}
	return handover, nil
}

// findHandover also returns an expired request, because a payment that was
// started in time still counts. A request for somebody who left is gone.
func findHandover(db *gorm.DB, teamID uint) (*models.TeamHandover, error) {
	var found []models.TeamHandover
	err := db.Preload("TeamUser.User").
		Joins(`JOIN "team_users" ON "team_users".id = "team_handover".team_user_id AND "team_users".team_id = "team_handover".team_id`).
		Where(`"team_handover".team_id = ?`, teamID).Limit(1).Find(&found).Error
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// NeedsPayment reports whether somebody's payments have to be replaced before
// the team can change hands.
func (s *HandoverService) NeedsPayment(ctx context.Context, teamID uint) (bool, error) {
	if s.billing == nil {
		return false, nil
	}
	rows, err := s.billing.open(ctx, teamID)
	return slices.ContainsFunc(rows, func(row models.Subscription) bool { return row.NewOwnerID == nil && isApproved(row.Status) }), err
}

// Cancel takes a request back. The owner and the asked member can do it.
func (s *HandoverService) Cancel(ctx context.Context, actor *models.TeamUser) error {
	if s.billing != nil {
		defer s.billing.lock(actor.TeamID)()
	}
	handover, err := findHandover(s.db.WithContext(ctx), actor.TeamID)
	if err != nil {
		return err
	}
	if handover == nil || !actor.IsOwner() && handover.TeamUserID != actor.ID {
		return ErrHandoverNotFound
	}
	if s.billing != nil {
		if err := s.billing.closeNewOwnersWindow(ctx, actor.TeamID); err != nil {
			return err
		}
	}
	return s.db.WithContext(ctx).Delete(&models.TeamHandover{}, handover.ID).Error
}

// Accept makes the asked member the owner. If the team pays, it returns a
// subscription for them to approve instead, and the team changes hands when
// Razorpay says that they did.
func (s *HandoverService) Accept(ctx context.Context, member *models.TeamUser) (*StartedSubscription, error) {
	if s.billing != nil {
		defer s.billing.lock(member.TeamID)()
	}
	db := s.db.WithContext(ctx)
	handover, err := s.Find(ctx, member.TeamID)
	if err != nil {
		return nil, err
	}
	if handover == nil || handover.TeamUserID != member.ID {
		return nil, ErrHandoverNotFound
	}
	if err := checkNotSuspended(db, member.TeamID); err != nil {
		return nil, err
	}
	suspended, err := s.teams.ownsSuspendedTeam(ctx, member.UserID)
	if err != nil {
		return nil, err
	}
	if suspended {
		return nil, ErrOwnsSuspendedTeam
	}

	pays, err := s.NeedsPayment(ctx, member.TeamID)
	if err != nil {
		return nil, err
	}
	if pays {
		// Two people only fit in Team.
		var plan models.Plan
		if err := db.First(&plan, "id = ?", models.PlanTeam).Error; err != nil {
			return nil, err
		}
		return s.billing.start(ctx, member.TeamID, PlanPrice{ID: plan.ID, Name: plan.Name, Amount: plan.MonthlyPrice, Currency: Currency}, &member.ID)
	}
	if s.billing != nil {
		// The old owner could still pay in a window that is open.
		rows, err := s.billing.open(ctx, member.TeamID)
		if err != nil {
			return nil, err
		}
		if err := s.billing.cancelEach(ctx, rows); err != nil {
			return nil, err
		}
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		moved, err := handOver(tx, member.TeamID, member.ID)
		if err == nil && !moved {
			return ErrHandoverNotFound
		}
		return err
	})
	return nil, err
}

// handOver makes the member the owner and the owner an admin. It reports false
// when the team no longer has such a request.
func handOver(tx *gorm.DB, teamID, memberID uint) (bool, error) {
	if err := lockTeam(tx, teamID); err != nil {
		return false, err
	}
	handover, err := findHandover(tx, teamID)
	if err != nil || handover == nil || handover.TeamUserID != memberID {
		return false, err
	}
	members := tx.Model(&models.TeamUser{}).Where("team_id = ?", teamID).Session(&gorm.Session{})
	promoted := members.Where("id = ?", memberID).Update("role", models.RoleOwner)
	if promoted.Error != nil || promoted.RowsAffected == 0 {
		return false, promoted.Error
	}
	if err := members.Where("role = ? AND id <> ?", models.RoleOwner, memberID).Update("role", models.RoleAdmin).Error; err != nil {
		return false, err
	}
	if err := tx.Delete(&models.TeamHandover{}, handover.ID).Error; err != nil {
		return false, err
	}
	log.Info("A team has a new owner", "team_id", teamID, "user_id", handover.TeamUser.UserID)
	return true, nil
}

func checkNotSuspended(db *gorm.DB, teamID uint) error {
	var team models.Team
	if err := db.Select("id", "suspended_at").First(&team, teamID).Error; err != nil {
		return err
	}
	if team.SuspendedAt != nil {
		return teamrules.ErrSuspended
	}
	return nil
}

// closeNewOwnersWindow makes sure that the asked member can no longer approve
// payments. It needs the team's lock.
func (s *SubscriptionService) closeNewOwnersWindow(ctx context.Context, teamID uint) error {
	rows, err := s.open(ctx, teamID)
	if err != nil {
		return err
	}
	for i := range rows {
		if rows[i].NewOwnerID == nil {
			continue
		}
		current, err := s.razorpay.GetSubscription(ctx, rows[i].RazorpayID)
		if err != nil && !errors.Is(err, ErrRazorpayNotFound) {
			return err
		}
		if err == nil && isApproved(current.Status) {
			return ErrHandoverPaid
		}
		if err := s.cancel(ctx, &rows[i]); err != nil {
			return err
		}
	}
	return nil
}
