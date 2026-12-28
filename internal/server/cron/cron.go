package cron

import (
	"context"
	"sync"
	"time"

	"github.com/amalshaji/portr/internal/server/service"
	"github.com/charmbracelet/log"
)

// Reconciler is the tunnel transport, which knows the connections it serves.
type Reconciler interface {
	// ReconcileConnection marks the connection closed unless it is being served.
	ReconcileConnection(connectionID string)
}

type Cron struct {
	service    *service.Service
	reconciler Reconciler
	mu         sync.Mutex
	stopped    bool
	cancelFunc context.CancelFunc
}

func New(service *service.Service, reconciler Reconciler) *Cron {
	return &Cron{service: service, reconciler: reconciler}
}

func (c *Cron) Start() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.cancelFunc = cancel

	log.Info("Starting cron jobs", "count", len(crons))
	for _, job := range crons {
		ticker := time.NewTicker(job.Interval)
		go func(job Job) {
			for {
				select {
				case <-ticker.C:
					log.Debug("Running cron job", "name", job.Name)
					job.Function(ctx, c)
				case <-ctx.Done():
					ticker.Stop()
					return
				}
			}
		}(job)
	}
}

func (c *Cron) Shutdown() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopped = true
	if c.cancelFunc != nil {
		c.cancelFunc()
	}
}
