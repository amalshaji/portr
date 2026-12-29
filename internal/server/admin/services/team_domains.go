package services

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"slices"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	teamDomainLimit     = 10
	dnsTimeout          = 5 * time.Second
	domainCheckInterval = 24 * time.Hour
)

var (
	ErrInvalidDomain     = errors.New("invalid domain")
	ErrPublicEmailDomain = errors.New("anyone can get an address on this domain")
	ErrDomainExists      = errors.New("team already has this domain")
	ErrTooManyDomains    = errors.New("team has too many domains")
	ErrDomainNotFound    = errors.New("domain not found")
	ErrRecordNotFound    = errors.New("DNS record not found")
	ErrDNSUnavailable    = errors.New("DNS did not answer")
	ErrNoVerifiedDomain  = errors.New("team has no verified domain")
	// ErrCannotJoin does not say why, since it can be about a team that the
	// person has nothing to do with.
	ErrCannotJoin     = errors.New("user cannot join this team")
	ErrEmailNotProved = errors.New("user has to show that the address is theirs")
)

// TeamDomainService lets people with an address on a team's own domain join it
// without an invite.
type TeamDomainService struct {
	db        *gorm.DB
	lookupTXT func(ctx context.Context, name string) ([]string, error)
	checks    *ratelimit.Limiter
	full      *fullTeamNotice
}

func NewTeamDomainService(db *gorm.DB, mailer Mailer) *TeamDomainService {
	return &TeamDomainService{
		db:        db,
		lookupTXT: net.DefaultResolver.LookupTXT,
		checks:    ratelimit.New(ratelimit.Rule{Burst: 20, Every: 15 * time.Second}),
		full:      newFullTeamNotice(db, mailer),
	}
}

func (s *TeamDomainService) List(ctx context.Context, teamID uint) ([]models.TeamDomain, error) {
	var domains []models.TeamDomain
	err := s.db.WithContext(ctx).Where("team_id = ?", teamID).Order("domain").Find(&domains).Error
	return domains, err
}

// SetEnabled turns auto signup on or off. The domains stay when it is off.
func (s *TeamDomainService) SetEnabled(ctx context.Context, teamID uint, enabled bool) error {
	db := s.db.WithContext(ctx)
	if enabled {
		var verified int64
		if err := db.Model(&models.TeamDomain{}).
			Where("team_id = ? AND found_at > ?", teamID, models.DomainTrustedSince()).Count(&verified).Error; err != nil {
			return err
		}
		if verified == 0 {
			return ErrNoVerifiedDomain
		}
		rules, err := teamrules.LoadOne(ctx, s.db, teamID)
		if err != nil {
			return err
		}
		// Nobody could ever join a team for one person.
		if rules.Limits.MaxPeople == 1 {
			return rules.RefusePerson(1)
		}
	}
	return db.Model(&models.Team{}).Where("id = ?", teamID).Update("auto_signup", enabled).Error
}

// Add lists a domain, which does nothing until Verify finds its DNS record.
// Several teams can add the same one, since each has to show its own record.
func (s *TeamDomainService) Add(ctx context.Context, teamID uint, name string) (*models.TeamDomain, error) {
	domain, ok := models.NormalizeAutoSignupDomain(name)
	if !ok || !models.IsHostname(domain) {
		return nil, ErrInvalidDomain
	}
	if models.IsPublicEmailDomain(domain) {
		return nil, ErrPublicEmailDomain
	}
	added := models.TeamDomain{TeamID: teamID, Domain: domain, Token: rand.Text()}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The lock keeps parallel requests within the limit.
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&models.Team{}, teamID).Error; err != nil {
			return err
		}
		var names []string
		if err := tx.Model(&models.TeamDomain{}).Where("team_id = ?", teamID).Pluck("domain", &names).Error; err != nil {
			return err
		}
		if slices.Contains(names, domain) {
			return ErrDomainExists
		}
		if len(names) >= teamDomainLimit {
			return ErrTooManyDomains
		}
		return tx.Create(&added).Error
	})
	if err != nil {
		return nil, err
	}
	return &added, nil
}

func (s *TeamDomainService) Remove(ctx context.Context, teamID, id uint) error {
	result := s.db.WithContext(ctx).Where("id = ? AND team_id = ?", id, teamID).Delete(&models.TeamDomain{})
	if result.Error == nil && result.RowsAffected == 0 {
		return ErrDomainNotFound
	}
	return result.Error
}

// Verify looks for the DNS record now.
func (s *TeamDomainService) Verify(ctx context.Context, teamID, id uint) (*models.TeamDomain, error) {
	var domain models.TeamDomain
	err := s.db.WithContext(ctx).Where("id = ? AND team_id = ?", id, teamID).First(&domain).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrDomainNotFound
	}
	if err != nil {
		return nil, err
	}
	if wait, ok := s.checks.Take(fmt.Sprint(teamID)); !ok {
		return nil, &RateLimitError{Wait: wait}
	}
	if err := s.check(ctx, &domain); err != nil {
		return nil, err
	}
	return &domain, nil
}

// check looks for the record and saves the answer. When DNS gives no answer,
// what was found before stands.
func (s *TeamDomainService) check(ctx context.Context, domain *models.TeamDomain) error {
	lookup, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()
	// The dot keeps the server's own search domains out of it.
	records, err := s.lookupTXT(lookup, domain.Domain+".")
	var dnsErr *net.DNSError
	missing := errors.As(err, &dnsErr) && dnsErr.IsNotFound

	now := time.Now().UTC()
	changes := map[string]any{"checked_at": now}
	var result error
	switch {
	case err != nil && !missing:
		log.Warn("Could not look up a team's domain", "domain", domain.Domain, "error", err)
		result = ErrDNSUnavailable
	case slices.Contains(records, domain.Record()):
		changes["found_at"] = now
		domain.FoundAt = &now
	default:
		changes["found_at"] = nil
		domain.FoundAt = nil
		result = ErrRecordNotFound
	}
	domain.CheckedAt = &now
	if err := s.db.WithContext(ctx).Model(&models.TeamDomain{}).Where("id = ?", domain.ID).Updates(changes).Error; err != nil {
		return err
	}
	return result
}

// Recheck looks again for the records found more than a day ago. A domain whose
// record is gone stops counting until someone verifies it again.
func (s *TeamDomainService) Recheck(ctx context.Context) error {
	var domains []models.TeamDomain
	if err := s.db.WithContext(ctx).
		Where("found_at IS NOT NULL AND checked_at < ?", time.Now().UTC().Add(-domainCheckInterval)).
		Order("checked_at").Limit(500).Find(&domains).Error; err != nil {
		return err
	}
	for i := range domains {
		err := s.check(ctx, &domains[i])
		if errors.Is(err, ErrRecordNotFound) {
			log.Info("Auto signup stopped for a domain without its record", "domain", domains[i].Domain, "team_id", domains[i].TeamID)
		} else if err != nil && !errors.Is(err, ErrDNSUnavailable) {
			return err
		}
	}
	return nil
}

// Open returns the teams that the user could join by their address.
func (s *TeamDomainService) Open(ctx context.Context, user *models.User) ([]models.Team, error) {
	teams := []models.Team{}
	query := openTeams(s.db.WithContext(ctx), user)
	if query == nil {
		return teams, nil
	}
	err := query.Order("team.name, team.id").Find(&teams).Error
	return teams, err
}

// openTeams is nil when the user's address has no domain.
func openTeams(db *gorm.DB, user *models.User) *gorm.DB {
	domain, ok := models.EmailDomain(user.Email)
	if !ok {
		return nil
	}
	return db.Model(&models.Team{}).
		Joins("JOIN team_domain ON team_domain.team_id = team.id").
		Where("team.auto_signup = ? AND team_domain.domain = ? AND team_domain.found_at > ?", true, domain, models.DomainTrustedSince()).
		Where("NOT EXISTS (SELECT 1 FROM team_users WHERE team_users.team_id = team.id AND team_users.user_id = ?)", user.ID).
		Where("NOT EXISTS (?)", removalsOf(db.Session(&gorm.Session{NewDB: true}).Model(&models.TeamRemoval{}).Select("1").Where("team_removal.team_id = team.id"), user.ID))
}

// Join adds the user to a team as a member. An address that was theirs once is
// not enough: this session has to have shown it.
func (s *TeamDomainService) Join(ctx context.Context, user *models.User, session *models.Session, teamID uint) (*models.Team, error) {
	var team models.Team
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		query := openTeams(tx, user)
		if query == nil {
			return ErrCannotJoin
		}
		err := query.Where("team.id = ?", teamID).First(&team).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrCannotJoin
		}
		if err != nil {
			return err
		}
		if !session.Proves(user.Email) {
			return ErrEmailNotProved
		}
		err = addMember(tx, team.ID, user.ID, models.RoleMember)
		if errors.Is(err, ErrTeamNotFound) {
			return ErrCannotJoin
		}
		return err
	})
	if err != nil {
		s.full.send(ctx, teamID, user, err)
		return nil, err
	}
	return &team, nil
}
