package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"gorm.io/gorm"
)

const activeConnectionSubdomainIndex = "idx_connection_active_subdomain_unique"

// A client that is stopped and started again can ask for its subdomain before
// the server has closed the old tunnel. It gets this long to do that.
const (
	ownTunnelClosingWait  = 2 * time.Second
	ownTunnelClosingCheck = 100 * time.Millisecond
)

var errOwnTunnelInUse = fmt.Errorf("%w by the same person", ErrSubdomainInUse)

type ConnectionService struct {
	db     *gorm.DB
	hosted bool
	region string // saved with every new connection
}

func NewConnectionService(db *gorm.DB, hosted bool, region string) *ConnectionService {
	return &ConnectionService{db: db, hosted: hosted, region: region}
}

// Create gives the member a connection for a tunnel. A client whose tunnel
// dropped sends the ID it had as previousID, and gets the same connection back
// if it can still be used.
func (s *ConnectionService) Create(ctx context.Context, teamUser *models.TeamUser, connectionType string, subdomain *string, previousID string) (*models.Connection, error) {
	if s.hosted {
		if err := teamrules.CheckTunnels(ctx, s.db, teamUser.TeamID); err != nil {
			return nil, err
		}
	}
	if connectionType == models.ConnectionTypeHTTP {
		deadline := time.Now().Add(ownTunnelClosingWait)
		for {
			connection, err := s.createHTTP(ctx, teamUser, *subdomain, previousID)
			if !errors.Is(err, errOwnTunnelInUse) || time.Now().After(deadline) {
				return connection, err
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(ownTunnelClosingCheck):
			}
		}
	}

	if err := teamrules.CheckTCP(ctx, s.db, teamUser.ID); err != nil {
		return nil, err
	}
	previous, err := findPrevious(s.db.WithContext(ctx), teamUser, connectionType, previousID)
	if err != nil {
		return nil, err
	}
	if previous != nil {
		return previous, s.reconnect(s.db.WithContext(ctx), previous)
	}
	connection := models.NewConnection(connectionType, subdomain, teamUser)
	connection.Region = s.region
	if err := s.db.WithContext(ctx).Create(connection).Error; err != nil {
		return nil, err
	}
	return connection, nil
}

// findPrevious returns the member's own connection with the ID, or nil if
// there is none that a tunnel of this type can continue on.
func findPrevious(db *gorm.DB, teamUser *models.TeamUser, connectionType, id string) (*models.Connection, error) {
	if id == "" {
		return nil, nil
	}
	var previous models.Connection
	err := db.Where("id = ? AND created_by_id = ? AND type = ?", id, teamUser.ID, connectionType).First(&previous).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !previous.MayReopen() {
		return nil, nil
	}
	return &previous, nil
}

// reconnect lets the client continue on the connection. The tunnel server
// opens it again when the client connects, and closes what is left of the old
// tunnel if it has not noticed yet that the client was gone.
func (s *ConnectionService) reconnect(db *gorm.DB, connection *models.Connection) error {
	return db.Model(connection).Updates(map[string]any{"reconnecting": true, "region": s.region}).Error
}

func (s *ConnectionService) createHTTP(ctx context.Context, teamUser *models.TeamUser, subdomain, previousID string) (*models.Connection, error) {
	if s.hosted && mayNotUse(teamUser, subdomain) {
		return nil, ErrSubdomainBlocked
	}

	connection := models.NewConnection(models.ConnectionTypeHTTP, &subdomain, teamUser)
	connection.Region = s.region
	err := claimSubdomain(ctx, s.db, subdomain, func(tx *gorm.DB) error {
		var reservation models.SubdomainReservation
		err := tx.WithContext(ctx).Where("LOWER(subdomain) = ?", subdomain).First(&reservation).Error
		switch {
		case err == nil && !canUseReservation(teamUser, &reservation, s.hosted):
			return ErrSubdomainReserved
		case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}

		previous, err := findPrevious(tx.WithContext(ctx), teamUser, models.ConnectionTypeHTTP, previousID)
		if err != nil {
			return err
		}
		if previous != nil && (previous.Subdomain == nil || !strings.EqualFold(*previous.Subdomain, subdomain)) {
			previous = nil
		}

		var existing models.Connection
		err = tx.WithContext(ctx).
			Where("LOWER(subdomain) = ? AND status IN (?, ?)", subdomain, models.ConnectionStatusReserved, models.ConnectionStatusActive).
			First(&existing).Error
		switch {
		case err == nil && existing.Status == models.ConnectionStatusReserved && existing.CreatedByID == teamUser.ID:
			connection = &existing
			if existing.Region == s.region {
				return nil
			}
			return tx.WithContext(ctx).Model(&existing).Update("region", s.region).Error
		case err == nil && previous != nil && existing.ID == previous.ID:
			connection = previous
			return s.reconnect(tx.WithContext(ctx), previous)
		case err == nil && existing.CreatedByID == teamUser.ID:
			return errOwnTunnelInUse
		case err == nil:
			return ErrSubdomainInUse
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}

		if previous != nil {
			connection = previous
			return s.reconnect(tx.WithContext(ctx), previous)
		}
		return tx.WithContext(ctx).Create(connection).Error
	})
	if err != nil {
		if isConstraintError(err, activeConnectionSubdomainIndex) {
			return nil, ErrSubdomainInUse
		}
		return nil, err
	}
	return connection, nil
}
