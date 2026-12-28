package cron

import (
	"context"

	"github.com/charmbracelet/log"
)

// reconcileActiveConnections closes rows left active without a tunnel behind
// them, for example because the database was down when the tunnel ended. Such a
// row would block its subdomain forever.
func (c *Cron) reconcileActiveConnections(ctx context.Context) {
	connections, err := c.service.GetAllActiveConnections(ctx)
	if err != nil {
		log.Error("Error getting active connections", "error", err)
		return
	}
	for _, connection := range connections {
		if ctx.Err() != nil {
			return
		}
		c.reconciler.ReconcileConnection(connection.ID)
	}
}
