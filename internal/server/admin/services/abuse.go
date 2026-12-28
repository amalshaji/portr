package services

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
)

const (
	reportAddressLimit = 500
	reportDetailsLimit = 5000
	// reportLineLimit keeps every line below what mail servers accept.
	reportLineLimit = 200
)

var (
	ErrReportAddress = errors.New("reported address is missing or too long")
	ErrReportDetails = errors.New("report details are missing or too long")
	ErrReportNotSent = errors.New("report could not be sent to staff")
)

// AbuseReport is what someone wrote about a tunnel.
type AbuseReport struct {
	// Address is the tunnel's, as the reporter typed it.
	Address string
	Details string
	// Email is optional.
	Email string
}

// AbuseService passes reports on to the server's superusers. Reports are not
// stored, so a team can never read who reported it.
type AbuseService struct {
	db           *gorm.DB
	mailer       Mailer
	tunnelDomain string
}

func NewAbuseService(db *gorm.DB, cfg *serverConfig.AdminConfig) *AbuseService {
	return &AbuseService{db: db, mailer: NewMailer(cfg), tunnelDomain: withoutPort(cfg.TunnelDomain)}
}

// Check cleans up a report and refuses one that staff cannot use.
func (r *AbuseReport) Check() error {
	r.Address, r.Details, r.Email = strings.TrimSpace(r.Address), strings.TrimSpace(r.Details), strings.TrimSpace(r.Email)
	switch {
	case r.Address == "" || len(r.Address) > reportAddressLimit || strings.ContainsFunc(r.Address, isLineBreakOrControl):
		return ErrReportAddress
	case r.Details == "" || utf8.RuneCountInString(r.Details) > reportDetailsLimit:
		return ErrReportDetails
	case r.Email != "" && (len(r.Email) > 255 || !models.IsValidEmail(r.Email)):
		return ErrInvalidEmail
	}
	return nil
}

// Send emails a report that passed Check. It fails only when nobody got it.
func (s *AbuseService) Send(ctx context.Context, report *AbuseReport) error {
	var staff []string
	if err := s.db.WithContext(ctx).Model(&models.User{}).Where("is_superuser = ?", true).Order("id").Pluck("email", &staff).Error; err != nil {
		return err
	}
	owner, err := s.findOwner(ctx, report.Address)
	if err != nil {
		return err
	}

	subject := "Abuse report"
	about := "No team was found for this address."
	if owner != nil {
		subject = "Abuse report about " + owner.team.Slug
		about = fmt.Sprintf("Team address: %s\nHow it was found: %s", owner.team.Slug, owner.how)
		if owner.team.SuspendedAt != nil {
			about += "\nThe team is already suspended."
		}
		if owner.team.DeletedAt.Valid {
			about += "\nThe team has been deleted."
		}
	}
	reporter := report.Email
	if reporter == "" {
		reporter = "not given"
	}
	// What the reporter wrote comes last and is quoted, so that it cannot pass
	// for something the server says.
	body := fmt.Sprintf("Someone reported a tunnel.\n\n%s\n\nReporter's email, not verified: %s\nDo not share it with the team.\n\nReported address:\n%s\n\nWhat they wrote:\n%s\n",
		about, reporter, quote(report.Address), quote(report.Details))

	sent := 0
	for _, address := range staff {
		if err := s.mailer.Send(ctx, address, subject, body); err != nil {
			log.Error("Failed to email an abuse report", "error", err)
			continue
		}
		sent++
	}
	if sent == 0 {
		log.Error("An abuse report reached nobody", "superusers", len(staff))
		return ErrReportNotSent
	}
	return nil
}

type addressOwner struct {
	team models.Team
	how  string
}

// findOwner returns the team behind an address, or nil. Names move between
// teams, so it also says how sure the answer is.
func (s *AbuseService) findOwner(ctx context.Context, address string) (*addressOwner, error) {
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	parsed, err := url.Parse(address)
	if err != nil {
		return nil, nil
	}
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	db := s.db.WithContext(ctx)

	var used *gorm.DB
	name, isSubdomain := strings.CutSuffix(host, "."+s.tunnelDomain)
	if isSubdomain {
		used = db.Where("LOWER(subdomain) = ?", name)
	} else if port, err := strconv.ParseUint(parsed.Port(), 10, 16); err == nil && host == s.tunnelDomain {
		used = db.Where("type = ? AND port = ?", models.ConnectionTypeTCP, port)
	} else {
		var domain models.CustomDomain
		return s.ownerFrom(ctx, db.Where("domain = ? AND verified_at IS NOT NULL", host).First(&domain).Error,
			&domain.TeamID, "it is the team's own domain")
	}
	used = used.Session(&gorm.Session{})

	var open models.Connection
	owner, err := s.ownerFrom(ctx, used.Where("status = ?", models.ConnectionStatusActive).First(&open).Error,
		&open.TeamID, "its tunnel is open right now")
	if owner != nil || err != nil {
		return owner, err
	}
	if isSubdomain {
		var reservation models.SubdomainReservation
		owner, err := s.ownerFrom(ctx, db.Where("LOWER(subdomain) = ?", name).First(&reservation).Error,
			&reservation.TeamID, "the team has reserved the name, no tunnel is open")
		if owner != nil || err != nil {
			return owner, err
		}
	}
	var last models.Connection
	return s.ownerFrom(ctx, used.Order("created_at DESC").First(&last).Error,
		&last.TeamID, "the team was the last to use it, no tunnel is open")
}

// ownerFrom loads the team that a query found, deleted or not.
func (s *AbuseService) ownerFrom(ctx context.Context, found error, teamID *uint, how string) (*addressOwner, error) {
	owner := addressOwner{how: how}
	if found == nil {
		found = s.db.WithContext(ctx).Unscoped().First(&owner.team, *teamID).Error
	}
	if errors.Is(found, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if found != nil {
		return nil, found
	}
	return &owner, nil
}

func isLineBreakOrControl(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}

// quote marks every line of a text as someone else's words.
func quote(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.FieldsFunc(text, func(r rune) bool { return r != '\t' && isLineBreakOrControl(r) })
	var quoted []string
	for _, line := range lines {
		for runes := []rune(line); len(runes) > 0; {
			end := min(len(runes), reportLineLimit)
			quoted = append(quoted, "> "+string(runes[:end]))
			runes = runes[end:]
		}
	}
	return strings.Join(quoted, "\n")
}
