// Package mock is the fake Data Sharing adapter for tests and local runs (ADR-0010). It keeps notices in memory,
// keyed by membership id, so a repeated notice is a no-op, as the real contract requires. The server refuses it
// unless PLM_ALLOW_MOCKS=true.
package mock

import (
	"context"
	"sync"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/sharing/application"
)

// Port records the notices it accepts. Fail, when set, makes Revoke refuse every notice, as an unreachable
// Data Sharing system would.
type Port struct {
	mu      sync.Mutex
	fail    error
	notices map[kernel.ID]application.Revocation
	calls   int
}

var _ application.Port = (*Port)(nil)

// New returns an empty fake Data Sharing system.
func New() *Port { return &Port{notices: map[kernel.ID]application.Revocation{}} }

// Revoke accepts the notice unless the port is set to fail.
func (p *Port) Revoke(_ context.Context, r application.Revocation) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if p.fail != nil {
		return p.fail
	}
	p.notices[r.MembershipID] = r
	return nil
}

// SetFail makes every later Revoke return err; nil restores acceptance.
func (p *Port) SetFail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fail = err
}

// Notice returns the accepted notice for a membership, if Data Sharing has one.
func (p *Port) Notice(membershipID kernel.ID) (application.Revocation, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, ok := p.notices[membershipID]
	return r, ok
}

// Accepted is the number of distinct memberships with an accepted notice.
func (p *Port) Accepted() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.notices)
}

// Calls is the number of Revoke calls, accepted or refused.
func (p *Port) Calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}
