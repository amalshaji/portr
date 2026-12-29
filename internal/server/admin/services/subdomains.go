package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrSubdomainReserved      = errors.New("subdomain is reserved")
	ErrSubdomainInUse         = errors.New("subdomain is in use")
	ErrSubdomainUnavailable   = errors.New("subdomain is unavailable")
	ErrReservationExists      = errors.New("reservation already exists")
	ErrReservationNotFound    = errors.New("reservation not found")
	ErrReservationNotYours    = errors.New("reservation belongs to another member")
	ErrReservationUnavailable = errors.New("reservation service is busy")
)

// ReservationLimitError says how many names the member or team may reserve.
type ReservationLimitError struct{ Limit int }

func (e *ReservationLimitError) Error() string { return "reservation limit reached" }

const transactionAttempts = 3

const reservationSubdomainIndex = "idx_subdomain_reservation_name_unique"

type SubdomainClaimStatus string

const (
	SubdomainClaimIdle     SubdomainClaimStatus = "idle"
	SubdomainClaimStarting SubdomainClaimStatus = "starting"
	SubdomainClaimActive   SubdomainClaimStatus = "active"
)

var sqliteSubdomainTransactions sync.Mutex

type ReservedSubdomain struct {
	Reservation models.SubdomainReservation
	ClaimStatus SubdomainClaimStatus
}

// SubdomainService manages reserved names. On hosted servers the whole team
// shares its reservations. On self-hosted servers each member keeps their own.
type SubdomainService struct {
	db     *gorm.DB
	hosted bool
}

func NewSubdomainService(db *gorm.DB, hosted bool) *SubdomainService {
	return &SubdomainService{db: db, hosted: hosted}
}

// heldBy limits a reservation query to the ones the member may use.
func (s *SubdomainService) heldBy(db *gorm.DB, teamUser *models.TeamUser) *gorm.DB {
	if s.hosted {
		return db.Where("team_id = ?", teamUser.TeamID)
	}
	return db.Where("team_user_id = ?", teamUser.ID)
}

// CanRelease reports whether the member may give up a reservation they can
// see. Members release their own, admins and owners release any. A name with its
// own rule for visitors is up to admins, because releasing it drops the rule.
func CanRelease(teamUser *models.TeamUser, reservation *models.SubdomainReservation) bool {
	return (isReservedBy(reservation, teamUser.ID) && reservation.Access == "") || teamUser.CanManageTeam()
}

func isReservedBy(reservation *models.SubdomainReservation, teamUserID uint) bool {
	return reservation.TeamUserID != nil && *reservation.TeamUserID == teamUserID
}

// canUseReservation reports whether the member may open a tunnel on the name.
func canUseReservation(teamUser *models.TeamUser, reservation *models.SubdomainReservation, hosted bool) bool {
	if hosted {
		return reservation.TeamID == teamUser.TeamID
	}
	return isReservedBy(reservation, teamUser.ID)
}

func (s *SubdomainService) List(ctx context.Context, teamUser *models.TeamUser) ([]ReservedSubdomain, error) {
	var reservations []models.SubdomainReservation
	query := s.heldBy(s.db.WithContext(ctx), teamUser)
	if s.hosted {
		// Shared lists show who reserved each name.
		query = query.Preload("TeamUser.User")
	}
	if err := query.
		Order("created_at DESC").
		Find(&reservations).Error; err != nil {
		return nil, err
	}
	if len(reservations) == 0 {
		return []ReservedSubdomain{}, nil
	}

	subdomains := make([]string, 0, len(reservations))
	for _, reservation := range reservations {
		subdomains = append(subdomains, reservation.Subdomain)
	}

	var connections []models.Connection
	if err := s.db.WithContext(ctx).
		Where("LOWER(subdomain) IN ? AND status IN (?, ?)", subdomains, models.ConnectionStatusReserved, models.ConnectionStatusActive).
		Find(&connections).Error; err != nil {
		return nil, err
	}

	statuses := make(map[string]SubdomainClaimStatus, len(connections))
	for _, connection := range connections {
		if connection.Subdomain == nil {
			continue
		}
		key := strings.ToLower(*connection.Subdomain)
		status := claimStatusForConnection(connection.Status)
		if status == SubdomainClaimActive || statuses[key] == "" {
			statuses[key] = status
		}
	}

	items := make([]ReservedSubdomain, 0, len(reservations))
	for _, reservation := range reservations {
		status := statuses[strings.ToLower(reservation.Subdomain)]
		if status == "" {
			status = SubdomainClaimIdle
		}
		items = append(items, ReservedSubdomain{Reservation: reservation, ClaimStatus: status})
	}

	return items, nil
}

// LimitFor returns the team's own limit if staff set one, and otherwise the
// server's.
func (s *SubdomainService) LimitFor(db *gorm.DB, teamID uint, serverLimit int) (int, error) {
	if !s.hosted {
		return serverLimit, nil
	}
	var team models.Team
	if err := db.Select("id", "reserved_subdomain_limit").First(&team, teamID).Error; err != nil {
		return 0, err
	}
	if team.ReservedSubdomainLimit != nil {
		return *team.ReservedSubdomainLimit, nil
	}
	return serverLimit, nil
}

func (s *SubdomainService) Reserve(ctx context.Context, member *models.TeamUser, subdomain string, limit int) (*ReservedSubdomain, error) {
	if s.hosted && mayNotUse(member, subdomain) {
		return nil, ErrSubdomainBlocked
	}

	reservation := &ReservedSubdomain{ClaimStatus: SubdomainClaimIdle}
	err := claimSubdomain(ctx, s.db, subdomain, func(tx *gorm.DB) error {
		reservation.ClaimStatus = SubdomainClaimIdle
		membershipQuery := tx.WithContext(ctx)
		if tx.Dialector.Name() == "postgres" {
			membershipQuery = membershipQuery.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		var teamUser models.TeamUser
		if err := membershipQuery.First(&teamUser, member.ID).Error; err != nil {
			return err
		}

		var existing models.SubdomainReservation
		err := tx.WithContext(ctx).Where("LOWER(subdomain) = ?", subdomain).First(&existing).Error
		switch {
		case err == nil && canUseReservation(&teamUser, &existing, s.hosted):
			return ErrReservationExists
		case err == nil:
			return ErrSubdomainUnavailable
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}

		var openConnection models.Connection
		err = tx.WithContext(ctx).
			Where("LOWER(subdomain) = ? AND status IN (?, ?)", subdomain, models.ConnectionStatusReserved, models.ConnectionStatusActive).
			First(&openConnection).Error
		switch {
		case err == nil && openConnection.CreatedByID != teamUser.ID && !(s.hosted && openConnection.TeamID == teamUser.TeamID):
			return ErrSubdomainUnavailable
		case err == nil:
			reservation.ClaimStatus = claimStatusForConnection(openConnection.Status)
		case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}

		// The whole team shares one limit, so its members take turns.
		if s.hosted {
			if err := lockUntilCommit(tx.WithContext(ctx), fmt.Sprintf("reservations of team %d", teamUser.TeamID)); err != nil {
				return err
			}
		}
		var count int64
		if err := s.heldBy(tx.WithContext(ctx).Model(&models.SubdomainReservation{}), &teamUser).
			Count(&count).Error; err != nil {
			return err
		}
		limit, err := s.LimitFor(tx.WithContext(ctx), teamUser.TeamID, limit)
		if err != nil {
			return err
		}
		if limit == 0 || count >= int64(limit) {
			return &ReservationLimitError{Limit: limit}
		}

		created := models.SubdomainReservation{Subdomain: subdomain, TeamID: teamUser.TeamID, TeamUserID: &teamUser.ID}
		if err := tx.WithContext(ctx).Create(&created).Error; err != nil {
			return err
		}
		reservation.Reservation = created
		return nil
	})
	if err != nil {
		if isConstraintError(err, reservationSubdomainIndex) {
			return nil, ErrSubdomainUnavailable
		}
		return nil, err
	}
	return reservation, nil
}

func (s *SubdomainService) Release(ctx context.Context, teamUser *models.TeamUser, subdomain string) error {
	var reservation models.SubdomainReservation
	err := s.heldBy(s.db.WithContext(ctx), teamUser).Where("LOWER(subdomain) = ?", subdomain).First(&reservation).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrReservationNotFound
	}
	if err != nil {
		return err
	}
	if !CanRelease(teamUser, &reservation) {
		return ErrReservationNotYours
	}
	return s.db.WithContext(ctx).Delete(&reservation).Error
}

// SetAccess gives one of the team's reserved names its own rule for visitors.
// Empty makes it follow the team's rule again.
func (s *SubdomainService) SetAccess(ctx context.Context, teamID uint, subdomain, access string) error {
	if access != "" && !isTunnelAccess(access) {
		return ErrInvalidTunnelAccess
	}
	changed := s.db.WithContext(ctx).Model(&models.SubdomainReservation{}).
		Where("team_id = ? AND LOWER(subdomain) = ?", teamID, subdomain).Update("access", access)
	if changed.Error == nil && changed.RowsAffected == 0 {
		return ErrReservationNotFound
	}
	return changed.Error
}

// claimSubdomain runs an operation that gives someone a subdomain, as a tunnel
// or a reservation. Operations on the same subdomain run one after another,
// because each checks both tables before it writes to one of them.
func claimSubdomain(ctx context.Context, db *gorm.DB, subdomain string, operation func(*gorm.DB) error) error {
	if db.Dialector.Name() == "sqlite" {
		sqliteSubdomainTransactions.Lock()
		defer sqliteSubdomainTransactions.Unlock()
	}
	for attempt := 0; attempt < transactionAttempts; attempt++ {
		err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := lockUntilCommit(tx, "subdomain "+strings.ToLower(subdomain)); err != nil {
				return err
			}
			return operation(tx)
		})
		if err == nil || !isRetryableTransactionError(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 10 * time.Millisecond):
		}
	}
	return ErrReservationUnavailable
}

// lockUntilCommit waits for other transactions that hold the lock with this
// name. SQLite needs no lock, since it runs one write transaction at a time.
//
// Serializable transactions are no replacement. On small tables PostgreSQL sees
// conflicts between different subdomains and refuses most of them when a client
// opens many tunnels at once.
func lockUntilCommit(tx *gorm.DB, name string) error {
	if tx.Dialector.Name() != "postgres" {
		return nil
	}
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "portr "+name).Error
}

func isConstraintError(err error, constraint string) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), strings.ToLower(constraint))
}

func claimStatusForConnection(status string) SubdomainClaimStatus {
	if status == models.ConnectionStatusActive {
		return SubdomainClaimActive
	}
	return SubdomainClaimStarting
}

func isRetryableTransactionError(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "database is locked") ||
		strings.Contains(message, "database table is locked") ||
		strings.Contains(message, "database is busy")
}
