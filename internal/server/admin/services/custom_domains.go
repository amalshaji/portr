package services

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/charmbracelet/log"
	"golang.org/x/net/publicsuffix"
	"gorm.io/gorm"
)

const (
	customDomainCheckInterval = time.Hour
	// customDomainGrace is how long a domain keeps working without its record.
	customDomainGrace = 24 * time.Hour
	// customDomainTargets is the name under the tunnel domain that holds every
	// target. It needs one wildcard DNS record.
	customDomainTargets = "domains"
)

var (
	ErrBareDomain   = errors.New("domain has no name in front")
	ErrPortrDomain  = errors.New("domain belongs to this server")
	ErrNotReserved  = errors.New("team has not reserved this subdomain")
	ErrCNAMEMissing = errors.New("CNAME record not found")
)

// CustomDomainService lets teams open their tunnels on their own addresses.
type CustomDomainService struct {
	db           *gorm.DB
	config       *serverConfig.AdminConfig
	mailer       Mailer
	tunnelDomain string
	// lookupCNAME returns where a CNAME record points, or nothing.
	lookupCNAME func(ctx context.Context, name string) (string, error)
	checks      *ratelimit.Limiter
}

func NewCustomDomainService(db *gorm.DB, cfg *serverConfig.AdminConfig) *CustomDomainService {
	return &CustomDomainService{
		db:           db,
		config:       cfg,
		mailer:       NewMailer(cfg),
		tunnelDomain: withoutPort(cfg.TunnelDomain),
		lookupCNAME:  cnameLookup{servers: systemNameServers}.lookup,
		checks:       ratelimit.New(ratelimit.Rule{Burst: 20, Every: 15 * time.Second}),
	}
}

func withoutPort(address string) string {
	host, _, _ := strings.Cut(strings.ToLower(address), ":")
	return host
}

// CustomTunnelURLs returns the team's own addresses that open a subdomain.
func CustomTunnelURLs(ctx context.Context, db *gorm.DB, teamID uint, subdomain string) ([]string, error) {
	var urls []string
	err := db.WithContext(ctx).Model(&models.CustomDomain{}).
		Joins("JOIN subdomain_reservation ON subdomain_reservation.id = custom_domain.reservation_id AND subdomain_reservation.team_id = custom_domain.team_id").
		Where("custom_domain.team_id = ? AND custom_domain.verified_at IS NOT NULL AND LOWER(subdomain_reservation.subdomain) = LOWER(?)", teamID, subdomain).
		Order("custom_domain.domain").Pluck("custom_domain.domain", &urls).Error
	for i, domain := range urls {
		urls[i] = "https://" + domain
	}
	return urls, err
}

// Target is where the team points its CNAME record. Nobody else gets the same
// one, so the record shows that this team controls the domain.
func (s *CustomDomainService) Target(domain *models.CustomDomain) string {
	return domain.Token + "." + customDomainTargets + "." + s.tunnelDomain
}

func (s *CustomDomainService) List(ctx context.Context, teamID uint) ([]models.CustomDomain, error) {
	var domains []models.CustomDomain
	err := s.db.WithContext(ctx).Preload("Reservation", "team_id = ?", teamID).
		Where("team_id = ?", teamID).Order("domain").Find(&domains).Error
	return domains, err
}

// Add lists an address, which does nothing until Verify finds its CNAME record.
// Another team may have asked for the same one.
func (s *CustomDomainService) Add(ctx context.Context, teamID uint, name, subdomain string) (*models.CustomDomain, error) {
	domain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	if err := s.checkName(domain); err != nil {
		return nil, err
	}
	reservation, err := s.reservation(ctx, teamID, subdomain)
	if err != nil {
		return nil, err
	}
	added := models.CustomDomain{TeamID: teamID, Domain: domain, ReservationID: &reservation.ID, Token: strings.ToLower(rand.Text())}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.checkRoom(tx, teamID, domain); err != nil {
			return err
		}
		return tx.Create(&added).Error
	})
	if err != nil {
		if isConstraintError(err, "idx_custom_domain_team_domain") || isConstraintError(err, "custom_domain.team_id, custom_domain.domain") {
			return nil, ErrDomainExists
		}
		return nil, err
	}
	added.Reservation = reservation
	return &added, nil
}

// checkRoom applies the limit of the team's plan on hosted servers. An address
// that the team already has gets its own message instead.
func (s *CustomDomainService) checkRoom(tx *gorm.DB, teamID uint, domain string) error {
	if !s.config.Hosted {
		return nil
	}
	if err := lockTeam(tx, teamID); err != nil {
		return err
	}
	var domains []string
	if err := tx.Model(&models.CustomDomain{}).Where("team_id = ?", teamID).Pluck("domain", &domains).Error; err != nil {
		return err
	}
	if slices.Contains(domains, domain) {
		return ErrDomainExists
	}
	rules, err := teamrules.LoadOne(tx.Statement.Context, tx, teamID)
	if err != nil {
		return err
	}
	return rules.RefuseCustomDomain(int64(len(domains)))
}

func (s *CustomDomainService) checkName(domain string) error {
	if !models.IsHostname(domain) {
		return ErrInvalidDomain
	}
	own := []string{s.tunnelDomain, withoutPort(s.config.Domain)}
	if s.config.Hosted {
		// app.example.com also speaks for everything else at example.com.
		for _, host := range own {
			if registered, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
				own = append(own, registered)
			}
		}
	}
	for _, host := range own {
		if domain == host || strings.HasSuffix(domain, "."+host) {
			return ErrPortrDomain
		}
	}
	// A bare domain cannot have a CNAME record.
	if registered, err := publicsuffix.EffectiveTLDPlusOne(domain); err != nil || registered == domain {
		return ErrBareDomain
	}
	return nil
}

func (s *CustomDomainService) reservation(ctx context.Context, teamID uint, subdomain string) (*models.SubdomainReservation, error) {
	var reservation models.SubdomainReservation
	err := s.db.WithContext(ctx).
		Where("team_id = ? AND LOWER(subdomain) = ?", teamID, strings.ToLower(strings.TrimSpace(subdomain))).First(&reservation).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotReserved
	}
	return &reservation, err
}

func (s *CustomDomainService) find(ctx context.Context, teamID, id uint) (*models.CustomDomain, error) {
	var domain models.CustomDomain
	err := s.db.WithContext(ctx).Preload("Reservation", "team_id = ?", teamID).
		Where("id = ? AND team_id = ?", id, teamID).First(&domain).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrDomainNotFound
	}
	return &domain, err
}

// SetSubdomain makes the address open another of the team's subdomains.
func (s *CustomDomainService) SetSubdomain(ctx context.Context, teamID, id uint, subdomain string) (*models.CustomDomain, error) {
	domain, err := s.find(ctx, teamID, id)
	if err != nil {
		return nil, err
	}
	reservation, err := s.reservation(ctx, teamID, subdomain)
	if err != nil {
		return nil, err
	}
	if err := s.db.WithContext(ctx).Model(&models.CustomDomain{}).Where("id = ?", id).Update("reservation_id", reservation.ID).Error; err != nil {
		return nil, err
	}
	domain.ReservationID, domain.Reservation = &reservation.ID, reservation
	return domain, nil
}

// Remove gives up the address. Adding it again makes a new target, so a record
// left behind proves nothing.
func (s *CustomDomainService) Remove(ctx context.Context, teamID, id uint) error {
	result := s.db.WithContext(ctx).Where("id = ? AND team_id = ?", id, teamID).Delete(&models.CustomDomain{})
	if result.Error == nil && result.RowsAffected == 0 {
		return ErrDomainNotFound
	}
	return result.Error
}

// Verify looks for the CNAME record now.
func (s *CustomDomainService) Verify(ctx context.Context, teamID, id uint) (*models.CustomDomain, error) {
	domain, err := s.find(ctx, teamID, id)
	if err != nil {
		return nil, err
	}
	if wait, ok := s.checks.Take(fmt.Sprint(teamID)); !ok {
		return nil, &RateLimitError{Wait: wait}
	}
	if domain.VerifiedAt != nil {
		if err := s.recheck(ctx, domain); err != nil {
			return nil, err
		}
		return domain, nil
	}

	found, err := s.pointsAtTarget(ctx, domain)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	domain.CheckedAt = &now
	if !found {
		if err := s.db.WithContext(ctx).Model(&models.CustomDomain{}).Where("id = ?", id).Update("checked_at", now).Error; err != nil {
			return nil, err
		}
		return nil, ErrCNAMEMissing
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Whoever controls the DNS moved the address here, so the team that had
		// it before has lost it.
		if err := tx.Model(&models.CustomDomain{}).Where("domain = ? AND verified_at IS NOT NULL", domain.Domain).
			Updates(map[string]any{"verified_at": nil, "failing_since": nil}).Error; err != nil {
			return err
		}
		return tx.Model(&models.CustomDomain{}).Where("id = ?", id).
			Updates(map[string]any{"verified_at": now, "failing_since": nil, "checked_at": now}).Error
	})
	if err != nil {
		return nil, err
	}
	domain.VerifiedAt = &now
	return domain, nil
}

// pointsAtTarget reports whether the CNAME record is there. When DNS does not
// answer it returns ErrDNSUnavailable.
func (s *CustomDomainService) pointsAtTarget(ctx context.Context, domain *models.CustomDomain) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()
	name, err := s.lookupCNAME(ctx, domain.Domain)
	if err != nil {
		log.Warn("Could not look up a custom domain", "domain", domain.Domain, "error", err)
		return false, ErrDNSUnavailable
	}
	return strings.EqualFold(strings.TrimSuffix(name, "."), s.Target(domain)), nil
}

// Recheck looks again for the records found more than an hour ago. A domain
// stops after a day without its record. The owner hears of it at once.
func (s *CustomDomainService) Recheck(ctx context.Context) error {
	var domains []models.CustomDomain
	if err := s.db.WithContext(ctx).
		Where("verified_at IS NOT NULL AND checked_at < ?", time.Now().UTC().Add(-customDomainCheckInterval)).
		Order("checked_at").Limit(1000).Find(&domains).Error; err != nil {
		return err
	}
	for i := range domains {
		err := s.recheck(ctx, &domains[i])
		if err != nil && !errors.Is(err, ErrDNSUnavailable) {
			return err
		}
	}
	return nil
}

// recheck updates a domain that a team has. When DNS does not answer, the last
// answer stands.
func (s *CustomDomainService) recheck(ctx context.Context, domain *models.CustomDomain) error {
	found, lookupErr := s.pointsAtTarget(ctx, domain)
	now := time.Now().UTC()
	changes := map[string]any{"checked_at": now}
	startedFailing := false
	switch {
	case lookupErr != nil:
	case found:
		domain.FailingSince = nil
		changes["failing_since"] = nil
	case domain.FailingSince == nil:
		startedFailing = true
		domain.FailingSince = &now
		changes["failing_since"] = now
	case now.Sub(*domain.FailingSince) >= customDomainGrace:
		log.Info("Custom domain stopped", "domain", domain.Domain, "team_id", domain.TeamID)
		domain.VerifiedAt, domain.FailingSince = nil, nil
		changes["verified_at"], changes["failing_since"] = nil, nil
	}
	domain.CheckedAt = &now

	// Another team may have taken the address over meanwhile.
	query := s.db.WithContext(ctx).Model(&models.CustomDomain{}).Where("id = ? AND verified_at IS NOT NULL", domain.ID)
	if startedFailing {
		query = query.Where("failing_since IS NULL")
	}
	updated := query.Updates(changes)
	if updated.Error != nil {
		return updated.Error
	}
	if startedFailing && updated.RowsAffected > 0 {
		s.warnOwners(ctx, domain)
	}
	return lookupErr
}

func (s *CustomDomainService) warnOwners(ctx context.Context, domain *models.CustomDomain) {
	if s.mailer == nil {
		return
	}
	// Teams on a self-hosted server have admins instead of an owner.
	role := models.RoleAdmin
	if s.config.Hosted {
		role = models.RoleOwner
	}
	var emails []string
	if err := s.db.WithContext(ctx).Model(&models.TeamUser{}).
		Joins(`JOIN "user" ON "user".id = team_users.user_id`).
		Where("team_users.team_id = ? AND team_users.role = ?", domain.TeamID, role).Pluck(`"user".email`, &emails).Error; err != nil {
		log.Error("Failed to find who to warn about a custom domain", "error", err)
		return
	}
	body := fmt.Sprintf(`Portr can no longer find the DNS record of %s.

The address stops working in 24 hours unless the record is back. It should be a
CNAME record for

%s

that points to

%s

If you do not need the address any more, remove it in Portr.
`, domain.Domain, domain.Domain, s.Target(domain))
	for _, email := range emails {
		if err := s.mailer.Send(ctx, email, domain.Domain+" is about to stop working", body); err != nil {
			log.Error("Failed to warn about a custom domain", "error", err)
		}
	}
}

// RegisteredDomain returns the part of a custom domain that was registered,
// such as customer.co.in for dev.app.customer.co.in.
func RegisteredDomain(domain string) string {
	registered, err := publicsuffix.EffectiveTLDPlusOne(domain)
	if err != nil {
		// Only possible for a domain that Add refuses.
		return domain
	}
	return registered
}
