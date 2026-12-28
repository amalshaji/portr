package services

import (
	"context"
	"errors"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"gorm.io/gorm"
)

const activeConnectionSubdomainIndex = "idx_connection_active_subdomain_unique"

type ConnectionService struct {
	db     *gorm.DB
	hosted bool
	region string // saved with every new connection
}

func NewConnectionService(db *gorm.DB, hosted bool, region string) *ConnectionService {
	return &ConnectionService{db: db, hosted: hosted, region: region}
}

func (s *ConnectionService) Create(ctx context.Context, teamUser *models.TeamUser, connectionType string, subdomain *string) (*models.Connection, error) {
	if s.hosted {
		if err := teamrules.CheckTunnels(ctx, s.db, teamUser.TeamID); err != nil {
			return nil, err
		}
	}
	if connectionType == models.ConnectionTypeHTTP {
		return s.createHTTP(ctx, teamUser, *subdomain)
	}

	if err := teamrules.CheckTCP(ctx, s.db, teamUser.ID); err != nil {
		return nil, err
	}
	connection := models.NewConnection(connectionType, subdomain, teamUser)
	connection.Region = s.region
	if err := s.db.WithContext(ctx).Create(connection).Error; err != nil {
		return nil, err
	}
	return connection, nil
}

func (s *ConnectionService) createHTTP(ctx context.Context, teamUser *models.TeamUser, subdomain string) (*models.Connection, error) {
	if s.hosted && mayNotUse(teamUser, subdomain) {
		return nil, ErrSubdomainBlocked
	}

	connection := models.NewConnection(models.ConnectionTypeHTTP, &subdomain, teamUser)
	connection.Region = s.region
	err := withSubdomainRetry(ctx, s.db, func(tx *gorm.DB) error {
		var reservation models.SubdomainReservation
		err := tx.WithContext(ctx).Where("LOWER(subdomain) = ?", subdomain).First(&reservation).Error
		switch {
		case err == nil && !canUseReservation(teamUser, &reservation, s.hosted):
			return ErrSubdomainReserved
		case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
			return err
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
		case err == nil:
			return ErrSubdomainInUse
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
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
