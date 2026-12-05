package application

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// Cutover is the read path of the directory (ADR-0021). It answers from Source until the first sync has
// succeeded, then from Tables, and never goes back. A local (PLM-managed) source answers from Tables too. Local is
// asked at the same recheck as Succeeded and may change back: after a switch back to ldap, a never-synced install
// reads from Source again, while one whose sync succeeded before keeps the tables. Succeeded is asked at most once
// per Recheck while it is false. Every caller keeps the organization.Directory port, so none changes.
type Cutover struct {
	Source    organization.Directory
	Tables    organization.Directory
	Succeeded func(ctx context.Context) (bool, error)
	Local     func(ctx context.Context) (bool, error)
	Clock     kernel.Clock
	Recheck   time.Duration

	on    atomic.Bool
	local atomic.Bool
	mu    sync.Mutex
	asked time.Time
}

var _ organization.Directory = (*Cutover)(nil)

// reader returns the directory that answers now.
func (c *Cutover) reader(ctx context.Context) organization.Directory {
	if c.on.Load() {
		return c.Tables
	}
	now := c.Clock.Now()
	c.mu.Lock()
	due := c.asked.IsZero() || now.Sub(c.asked) >= c.Recheck
	if due {
		c.asked = now
	}
	c.mu.Unlock()
	if due {
		if ok, err := c.Succeeded(ctx); err == nil && ok {
			c.on.Store(true)
			return c.Tables
		}
		if local, err := c.Local(ctx); err == nil {
			c.local.Store(local)
		}
	}
	if c.local.Load() {
		return c.Tables
	}
	return c.Source
}

func (c *Cutover) User(ctx context.Context, id kernel.ExternalRef) (organization.User, error) {
	return c.reader(ctx).User(ctx, id)
}

func (c *Cutover) UserByUsername(ctx context.Context, username string) (organization.User, error) {
	return c.reader(ctx).UserByUsername(ctx, username)
}

func (c *Cutover) Organization(ctx context.Context, id kernel.ExternalRef) (organization.Organization, error) {
	return c.reader(ctx).Organization(ctx, id)
}

func (c *Cutover) Department(ctx context.Context, id kernel.ExternalRef) (organization.Department, error) {
	return c.reader(ctx).Department(ctx, id)
}

func (c *Cutover) Organizations(ctx context.Context) ([]organization.Organization, error) {
	return c.reader(ctx).Organizations(ctx)
}

func (c *Cutover) Departments(ctx context.Context, orgID kernel.ExternalRef) ([]organization.Department, error) {
	return c.reader(ctx).Departments(ctx, orgID)
}

func (c *Cutover) AllUsers(ctx context.Context) ([]organization.User, error) {
	return c.reader(ctx).AllUsers(ctx)
}

func (c *Cutover) SearchUsers(ctx context.Context, query string, orgID kernel.ExternalRef, limit int) ([]organization.User, error) {
	return c.reader(ctx).SearchUsers(ctx, query, orgID, limit)
}

func (c *Cutover) Changes(ctx context.Context, after uint64, limit int) ([]organization.Change, uint64, error) {
	return c.reader(ctx).Changes(ctx, after, limit)
}
