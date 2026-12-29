package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/amalshaji/portr/internal/constants"
	"github.com/amalshaji/portr/internal/server/access"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
)

type Service struct {
	db *db.Db
	// Hosted is set on hosted servers. Their teams share reserved subdomains,
	// which otherwise belong to one member, and must be allowed to run tunnels.
	Hosted bool
	// Visitors loads who may open a team's tunnels before one opens.
	Visitors interface {
		Load(ctx context.Context, teamID uint) error
	}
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
	if s.Hosted {
		team, err := teamrules.LoadOne(ctx, s.db.Conn, uint(connection.CreatedBy.TeamID))
		if err != nil {
			return nil, err
		}
		if err := team.RefuseTunnels(); err != nil {
			return nil, err
		}
		connection.Team = team
	}
	if connection.Type == string(constants.Tcp) {
		if err := teamrules.CheckTCP(ctx, s.db.Conn, connection.CreatedBy.ID); err != nil {
			return nil, err
		}
	}
	if err := s.checkUsable(ctx, &connection); err != nil {
		return nil, err
	}

	if s.Visitors != nil && connection.Type == string(constants.Http) {
		if err := s.Visitors.Load(ctx, uint(connection.CreatedBy.TeamID)); err != nil {
			return nil, err
		}
	}

	return &connection, nil
}

var errConnectionFinished = errors.New("connection was already used")

// checkUsable decides whether a client may open a tunnel with the connection.
// Each tcp connection is good for a single use, until its client asks to
// continue on it. The clients of an http pool share a connection and
// come back with it after a network drop, so it stays usable for a while,
// unless someone else has reserved the subdomain since.
func (s *Service) checkUsable(ctx context.Context, connection *db.Connection) error {
	if connection.Type == string(constants.Tcp) {
		if connection.Status != "reserved" && !connection.Reconnecting {
			return errConnectionFinished
		}
		return nil
	}
	if connection.Status != "closed" {
		return nil
	}
	if connection.ClosedAt == nil || time.Since(*connection.ClosedAt) > models.ReopenWindow {
		return errConnectionFinished
	}
	if connection.Subdomain == nil {
		return nil
	}
	reservations := s.db.Conn.WithContext(ctx).Table("subdomain_reservation").
		Where("LOWER(subdomain) = LOWER(?)", *connection.Subdomain)
	if s.Hosted {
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

// Members returns the listed members as they are now. Those who have left their
// team are missing from the result.
func (s *Service) Members(ctx context.Context, teamUserIDs []uint) (map[uint]access.Member, error) {
	members, err := teamrules.LoadMembers(ctx, s.db.Conn, teamUserIDs)
	if err != nil {
		return nil, err
	}
	var rules map[uint]teamrules.Rules
	if s.Hosted {
		teamIDs := make([]uint, 0, len(members))
		for _, member := range members {
			teamIDs = append(teamIDs, member.TeamID)
		}
		slices.Sort(teamIDs)
		if rules, err = teamrules.Load(ctx, s.db.Conn, slices.Compact(teamIDs)); err != nil {
			return nil, err
		}
	}
	current := make(map[uint]access.Member, len(members))
	for id, member := range members {
		entry := access.Member{SecretKey: member.SecretKey, TeamID: member.TeamID, TCPRefused: member.RefuseTCP()}
		if s.Hosted {
			entry.Team = rules[member.TeamID]
			entry.Refused = teamrules.Refused(rules, member.TeamID)
		}
		current[id] = entry
	}
	return current, nil
}

// activated is what changes when a tunnel opens. One that comes back keeps the
// time it first opened.
func activated() map[string]any {
	return map[string]any{
		"status":       "active",
		"started_at":   gorm.Expr("COALESCE(started_at, ?)", time.Now().UTC()),
		"closed_at":    nil,
		"reconnecting": false,
	}
}

func (s *Service) MarkConnectionAsActive(ctx context.Context, connectionId string) error {
	return s.db.Conn.WithContext(ctx).Model(&db.Connection{}).
		Where("id = ?", connectionId).
		Updates(activated()).Error
}

// MarkTCPConnectionAsActive claims the connection for one public port. The
// status condition makes sure that only the first of several sessions gets it.
func (s *Service) MarkTCPConnectionAsActive(ctx context.Context, connectionId string, port uint32) error {
	changes := activated()
	changes["port"] = port
	result := s.db.Conn.WithContext(ctx).Model(&db.Connection{}).
		Where("id = ? AND (status = ? OR reconnecting = ?)", connectionId, "reserved", true).
		Updates(changes)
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
