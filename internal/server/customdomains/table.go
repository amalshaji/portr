// Package customdomains knows which addresses of customers lead to which
// tunnel. It answers from memory, so that they do not depend on the database.
package customdomains

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/log"
	"gorm.io/gorm"
)

const (
	loadTimeout = 3 * time.Second
	// reloadPause limits how often names that Portr does not know can cause a
	// read. Anyone can make them up.
	reloadPause = time.Second
)

var errNotLoaded = errors.New("custom domains could not be loaded")

// Table holds every address that a team has shown to be its own.
type Table struct {
	db      *gorm.DB
	domains atomic.Pointer[map[string]domain]

	loading sync.Mutex
	triedAt time.Time
	lastErr error
}

type domain struct {
	Domain string
	TeamID uint
	// Subdomain is empty once the team has released it.
	Subdomain string
}

func New(db *gorm.DB) *Table {
	return &Table{db: db}
}

// Find returns the team of a custom domain and the subdomain that it opens.
func (t *Table) Find(name string) (teamID uint, subdomain string, ok bool) {
	domains := t.domains.Load()
	if domains == nil {
		return 0, "", false
	}
	found, ok := (*domains)[name]
	return found.TeamID, found.Subdomain, ok
}

// MayHaveCertificate reports whether name is a team's own address. It returns
// an error if it cannot tell.
func (t *Table) MayHaveCertificate(ctx context.Context, name string) (bool, error) {
	if _, _, ok := t.Find(name); ok {
		return true, nil
	}
	// The team may have added it just now.
	if t.loading.TryLock() {
		if time.Since(t.triedAt) >= reloadPause {
			// Others use the result too, so it must not end with this request.
			_ = t.load(context.WithoutCancel(ctx))
		}
		err := t.lastErr
		t.loading.Unlock()
		if err != nil {
			return false, err
		}
	}
	if t.domains.Load() == nil {
		return false, errNotLoaded
	}
	_, _, ok := t.Find(name)
	return ok, nil
}

// Load reads all addresses again.
func (t *Table) Load(ctx context.Context) error {
	t.loading.Lock()
	defer t.loading.Unlock()
	return t.load(ctx)
}

func (t *Table) load(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, loadTimeout)
	defer cancel()
	var rows []domain
	err := t.db.WithContext(ctx).Table("custom_domain").
		Select("custom_domain.domain, custom_domain.team_id, COALESCE(LOWER(subdomain_reservation.subdomain), '') AS subdomain").
		Joins("JOIN team ON team.id = custom_domain.team_id AND team.deleted_at IS NULL").
		Joins("LEFT JOIN subdomain_reservation ON subdomain_reservation.id = custom_domain.reservation_id AND subdomain_reservation.team_id = custom_domain.team_id").
		Where("custom_domain.verified_at IS NOT NULL").Scan(&rows).Error
	t.triedAt, t.lastErr = time.Now(), err
	if err != nil {
		return err
	}
	domains := make(map[string]domain, len(rows))
	for _, row := range rows {
		domains[row.Domain] = row
	}
	t.domains.Store(&domains)
	return nil
}

// Watch keeps the addresses current until ctx ends. When the database does not
// answer, the last known ones keep working.
func (t *Table) Watch(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := t.Load(ctx); err != nil && ctx.Err() == nil {
				log.Error("Failed to refresh custom domains", "error", err)
			}
		}
	}
}
