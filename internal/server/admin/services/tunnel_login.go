package services

import (
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"gorm.io/gorm"
)

const tunnelLoginCodeLifetime = time.Minute

var (
	// ErrTunnelNotForYou covers addresses without a tunnel too, so that nobody
	// learns which ones exist.
	ErrTunnelNotForYou    = errors.New("the person may not open this tunnel")
	ErrTunnelLoginInvalid = errors.New("tunnel login request is not valid")
)

var tunnelChallenge = regexp.MustCompile(`^[0-9a-f]{64}$`)

// TunnelLoginService tells a team-only tunnel who its visitor is.
type TunnelLoginService struct {
	db     *gorm.DB
	config *serverConfig.AdminConfig
}

func NewTunnelLoginService(db *gorm.DB, cfg *serverConfig.AdminConfig) *TunnelLoginService {
	return &TunnelLoginService{db: db, config: cfg}
}

// Authorize returns the address that signs the person in on the tunnel. The
// code in it works once, and only in the browser that knows the secret behind
// challenge.
func (s *TunnelLoginService) Authorize(ctx context.Context, userID uint, host, challenge, next string) (string, error) {
	if !tunnelChallenge.MatchString(challenge) {
		return "", ErrTunnelLoginInvalid
	}
	host = strings.ToLower(host)
	address, subdomain, err := s.tunnelAt(ctx, host)
	if err != nil {
		return "", err
	}
	db := s.db.WithContext(ctx)
	var open models.Connection
	err = db.Select("id", "team_id").Where("LOWER(subdomain) = ? AND status = ?", subdomain, models.ConnectionStatusActive).First(&open).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrTunnelNotForYou
	}
	if err != nil {
		return "", err
	}
	var memberships int64
	if err := db.Model(&models.TeamUser{}).Where("team_id = ? AND user_id = ?", open.TeamID, userID).Count(&memberships).Error; err != nil {
		return "", err
	}
	if memberships == 0 {
		return "", ErrTunnelNotForYou
	}
	code := rand.Text()
	if err := db.Create(&models.TunnelLoginCode{
		CodeHash:  hashSecret(code),
		Challenge: challenge,
		Host:      host,
		TeamID:    open.TeamID,
		UserID:    userID,
		ExpiresAt: time.Now().UTC().Add(tunnelLoginCodeLifetime),
	}).Error; err != nil {
		return "", err
	}
	return address + "/_portr/auth/callback?" + url.Values{"code": {code}, "next": {next}}.Encode(), nil
}

// tunnelAt finds the subdomain that a host shows. The address comes from the
// server's own settings, so visitors are never sent anywhere else.
func (s *TunnelLoginService) tunnelAt(ctx context.Context, host string) (address, subdomain string, err error) {
	if name, ok := s.config.TunnelName(host); ok {
		return s.config.HTTPTunnelURL(name), name, nil
	}
	var domain models.CustomDomain
	err = s.db.WithContext(ctx).Preload("Reservation").Where("domain = ? AND verified_at IS NOT NULL", host).First(&domain).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && domain.Reservation == nil) {
		return "", "", ErrTunnelNotForYou
	}
	if err != nil {
		return "", "", err
	}
	return "https://" + domain.Domain, strings.ToLower(domain.Reservation.Subdomain), nil
}
