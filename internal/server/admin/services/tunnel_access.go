package services

import (
	"context"
	"errors"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

var (
	ErrInvalidTCPAccess    = errors.New("tcp access must be everyone or admins")
	ErrInvalidTunnelAccess = errors.New("tunnel access must be public or team")
)

// SetTCPAccess chooses who can open TCP tunnels in a team. The tunnel server
// closes the ones that are no longer allowed within a few seconds.
func SetTCPAccess(ctx context.Context, db *gorm.DB, teamID uint, access string) error {
	if access != models.TCPAccessEveryone && access != models.TCPAccessAdmins {
		return ErrInvalidTCPAccess
	}
	return db.WithContext(ctx).Model(&models.Team{}).Where("id = ?", teamID).Update("tcp_access", access).Error
}

// SetTunnelAccess chooses who can open the team's HTTP tunnels. Within a few
// seconds, the tunnel server ends open visits that are no longer allowed.
func SetTunnelAccess(ctx context.Context, db *gorm.DB, teamID uint, access string) error {
	if !isTunnelAccess(access) {
		return ErrInvalidTunnelAccess
	}
	return db.WithContext(ctx).Model(&models.Team{}).Where("id = ?", teamID).Update("tunnel_access", access).Error
}

func isTunnelAccess(access string) bool {
	return access == models.TunnelAccessPublic || access == models.TunnelAccessTeam
}
