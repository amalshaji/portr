package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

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
	if connection.Status == "closed" {
		if err := s.checkReopen(ctx, &connection); err != nil {
			return nil, err
		}
	}

	return &connection, nil
}

// checkReopen decides whether a closed connection may be used again. Clients
// reconnect with the same ID after a network drop, so it is not refused
// outright, but the subdomain may have been reserved by someone else since.
func (s *Service) checkReopen(ctx context.Context, connection *db.Connection) error {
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
	return s.activateConnection(ctx, connectionId, nil)
}

func (s *Service) MarkTCPConnectionAsActive(ctx context.Context, connectionId string, port uint32) error {
	return s.activateConnection(ctx, connectionId, &port)
}

func (s *Service) activateConnection(ctx context.Context, connectionId string, port *uint32) error {
	updates := map[string]any{"status": "active", "started_at": time.Now().UTC(), "closed_at": nil}
	if port != nil {
		updates["port"] = *port
	}
	return s.db.Conn.WithContext(ctx).Model(&db.Connection{}).
		Where("id = ?", connectionId).
		Updates(updates).Error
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
