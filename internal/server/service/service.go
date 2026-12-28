package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/amalshaji/portr/internal/constants"
	"github.com/amalshaji/portr/internal/server/db"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
)

type Service struct {
	db *db.Db
	// TeamReservations is set on hosted servers, where a team shares its
	// reserved subdomains. Otherwise each belongs to one member.
	TeamReservations bool
}

func New(db *db.Db) *Service {
	return &Service{db: db}
}

func (s *Service) GetReservedConnectionById(ctx context.Context, connectionId string) (*db.Connection, error) {
	var connection db.Connection
	err := s.db.Conn.WithContext(ctx).Preload("CreatedBy").Where("id = ?", connectionId).First(&connection).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			log.Error("Connection not found", "connection_id", connectionId)
			return nil, fmt.Errorf("connection not found")
		}
		log.Error("Failed to get reserved connection", "error", err)
		return nil, err
	}

	if connection.CreatedBy.ID == 0 {
		return nil, fmt.Errorf("connection owner no longer exists")
	}
	if err := s.checkUsable(ctx, &connection); err != nil {
		return nil, err
	}

	return &connection, nil
}

// reopenWindow is how long after closing an http connection its client may
// still come back, for example on a laptop that slept over a weekend.
const reopenWindow = 7 * 24 * time.Hour

var errConnectionFinished = errors.New("connection was already used")

// checkUsable decides whether a client may open a tunnel with the connection.
// Clients request a new tcp connection each time they connect, so each one is
// good for a single use. The clients of an http pool share a connection and
// come back with it after a network drop, so it stays usable for a while,
// unless someone else has reserved the subdomain since.
func (s *Service) checkUsable(ctx context.Context, connection *db.Connection) error {
	if connection.Type == string(constants.Tcp) {
		if connection.Status != "reserved" {
			return errConnectionFinished
		}
		return nil
	}
	if connection.Status != "closed" {
		return nil
	}
	if connection.ClosedAt == nil || time.Since(*connection.ClosedAt) > reopenWindow {
		return errConnectionFinished
	}
	if connection.Subdomain == nil {
		return nil
	}
	reservations := s.db.Conn.WithContext(ctx).Table("subdomain_reservation").
		Where("LOWER(subdomain) = LOWER(?)", *connection.Subdomain)
	if s.TeamReservations {
		reservations = reservations.Where("team_id <> ?", connection.CreatedBy.TeamID)
	} else {
		reservations = reservations.Where("team_user_id IS NULL OR team_user_id <> ?", connection.CreatedByID)
	}
	var heldByOthers int64
	if err := reservations.Count(&heldByOthers).Error; err != nil {
		log.Error("Failed to check subdomain reservation", "error", err)
		return err
	}
	if heldByOthers > 0 {
		return fmt.Errorf("subdomain is reserved")
	}
	return nil
}

// SecretKeys returns the current key of each listed member. Members who have
// left their team are missing from the result.
func (s *Service) SecretKeys(ctx context.Context, teamUserIDs []uint) (map[uint]string, error) {
	keys := make(map[uint]string, len(teamUserIDs))
	for ids := range slices.Chunk(teamUserIDs, 500) {
		var members []db.TeamUser
		if err := s.db.Conn.WithContext(ctx).Select("id", "secret_key").Where("id IN ?", ids).Find(&members).Error; err != nil {
			return nil, err
		}
		for _, member := range members {
			keys[member.ID] = member.SecretKey
		}
	}
	return keys, nil
}

func (s *Service) MarkConnectionAsActive(ctx context.Context, connectionId string) error {
	return s.db.Conn.WithContext(ctx).Model(&db.Connection{}).
		Where("id = ?", connectionId).
		Updates(map[string]any{"status": "active", "started_at": time.Now().UTC(), "closed_at": nil}).Error
}

// MarkTCPConnectionAsActive claims the connection for one public port. The
// status condition makes sure that only the first of several sessions gets it.
func (s *Service) MarkTCPConnectionAsActive(ctx context.Context, connectionId string, port uint32) error {
	result := s.db.Conn.WithContext(ctx).Model(&db.Connection{}).
		Where("id = ? AND status = ?", connectionId, "reserved").
		Updates(map[string]any{"status": "active", "started_at": time.Now().UTC(), "port": port})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errConnectionFinished
	}
	return nil
}

func (s *Service) MarkConnectionAsClosed(ctx context.Context, connectionId string) error {
	return s.db.Conn.WithContext(ctx).Model(&db.Connection{}).
		Where("id = ?", connectionId).
		Updates(map[string]any{"status": "closed", "closed_at": time.Now().UTC()}).Error
}

func (s *Service) CloseAllActiveConnections(ctx context.Context) error {
	return s.db.Conn.WithContext(ctx).Model(&db.Connection{}).
		Where("status = ?", "active").
		Updates(map[string]any{"status": "closed", "closed_at": time.Now().UTC()}).Error
}

func (s *Service) GetAllActiveConnections(ctx context.Context) ([]db.Connection, error) {
	var connections []db.Connection
	result := s.db.Conn.WithContext(ctx).Where("status = ?", "active").Find(&connections)
	return connections, result.Error
}
