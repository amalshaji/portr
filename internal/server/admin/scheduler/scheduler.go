package scheduler

import (
	"context"
	"errors"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
)

type Scheduler struct {
	db     *gorm.DB
	cancel context.CancelFunc
	jobs   []Job
}

type Job struct {
	Name     string
	Interval time.Duration
	Function func(*Scheduler) error
}

// Hosted servers delete records of closed tunnels after connectionHistory.
// Self-hosted servers keep them.
const (
	connectionHistory    = 90 * 24 * time.Hour
	connectionsPerDelete = 1000
)

func New(db *gorm.DB, hosted bool) *Scheduler {
	s := &Scheduler{
		db: db,
		jobs: []Job{
			{
				Name:     "Clear expired sessions",
				Interval: 1 * time.Hour,
				Function: (*Scheduler).clearExpiredSessions,
			},
			{
				Name:     "Clear expired login codes",
				Interval: 1 * time.Hour,
				Function: (*Scheduler).clearExpiredLoginCodes,
			},
			{
				Name:     "Clear unclaimed connections",
				Interval: 10 * time.Second,
				Function: (*Scheduler).clearUnclaimedConnections,
			},
		},
	}
	if hosted {
		s.jobs = append(s.jobs, Job{
			Name:     "Clear old connections",
			Interval: 6 * time.Hour,
			Function: (*Scheduler).clearOldConnections,
		}, Job{
			Name:     "Check auto signup domains",
			Interval: 1 * time.Hour,
			Function: func(s *Scheduler) error {
				return services.NewTeamDomainService(s.db, nil).Recheck(context.Background())
			},
		}, Job{
			Name:     "Remove deleted teams",
			Interval: 1 * time.Hour,
			Function: func(s *Scheduler) error {
				return services.NewTeamService(s.db, true).RemoveDeleted(context.Background())
			},
		})
	}
	return s
}

// Add adds a job. Call it before Start.
func (s *Scheduler) Add(name string, interval time.Duration, run func(context.Context) error) {
	s.jobs = append(s.jobs, Job{Name: name, Interval: interval, Function: func(*Scheduler) error {
		return run(context.Background())
	}})
}

func (s *Scheduler) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel

	log.Info("Starting background jobs", "job_count", len(s.jobs))

	for _, job := range s.jobs {
		go s.runJob(ctx, job)
	}
}

func (s *Scheduler) Stop() {
	if s.cancel != nil {
		log.Info("Stopping background jobs")
		s.cancel()
	}
}

func (s *Scheduler) runJob(ctx context.Context, job Job) {
	ticker := time.NewTicker(job.Interval)
	defer ticker.Stop()

	if err := job.Function(s); err != nil {
		log.Error("Job execution failed", "job", job.Name, "error", err)
	}

	for {
		select {
		case <-ticker.C:
			if err := job.Function(s); err != nil {
				log.Error("Job execution failed", "job", job.Name, "error", err)
			}
		case <-ctx.Done():
			log.Info("Stopping job", "job", job.Name)
			return
		}
	}
}

func (s *Scheduler) clearExpiredSessions() error {
	result := s.db.Where("expires_at < ?", time.Now()).Delete(&models.Session{})
	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected > 0 {
		log.Info("Cleared expired sessions", "count", result.RowsAffected)
	}

	return nil
}

func (s *Scheduler) clearExpiredLoginCodes() error {
	now := time.Now().UTC()
	return errors.Join(
		s.db.Where("expires_at < ?", now).Delete(&models.LoginCode{}).Error,
		s.db.Where("expires_at < ?", now).Delete(&models.CLILoginCode{}).Error,
		s.db.Where("expires_at < ?", now).Delete(&models.TunnelLoginCode{}).Error,
	)
}

func (s *Scheduler) clearUnclaimedConnections() error {
	// Delete connections that have been reserved for more than 5 minutes without being activated
	cutoff := time.Now().Add(-5 * time.Minute)

	result := s.db.Where("status = ? AND created_at < ?",
		models.ConnectionStatusReserved, cutoff).Delete(&models.Connection{})

	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected > 0 {
		log.Info("Cleared unclaimed connections", "count", result.RowsAffected)
	}

	return nil
}

// clearOldConnections works in small steps, so that a large backlog does not
// run into the statement timeout.
func (s *Scheduler) clearOldConnections() error {
	cutoff := time.Now().Add(-connectionHistory)
	var deleted int64
	for {
		old := s.db.Model(&models.Connection{}).Select("id").
			Where("status = ? AND closed_at < ?", models.ConnectionStatusClosed, cutoff).
			Limit(connectionsPerDelete)
		result := s.db.Where("id IN (?)", old).Delete(&models.Connection{})
		if result.Error != nil {
			return result.Error
		}
		deleted += result.RowsAffected
		if result.RowsAffected < connectionsPerDelete {
			break
		}
	}
	if deleted > 0 {
		log.Info("Cleared old connections", "count", deleted)
	}
	return nil
}
