// Package mock is a contract-faithful in-memory Directory for local
// development and tests. It must never be enabled in a deployed environment
// (the server refuses PLM_TALAAN_MODE=mock unless PLM_ALLOW_MOCKS=true).
package mock

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

type Directory struct {
	mu    sync.RWMutex
	Users map[kernel.ExternalRef]organization.User
	Orgs  map[kernel.ExternalRef]organization.Organization
	Depts map[kernel.ExternalRef]organization.Department
	Log   []organization.Change
}

func New() *Directory {
	return &Directory{Users: map[kernel.ExternalRef]organization.User{},
		Orgs: map[kernel.ExternalRef]organization.Organization{}, Depts: map[kernel.ExternalRef]organization.Department{}}
}

// Load reads fixtures: {"organizations":[...],"departments":[...],"users":[...]}.
func Load(path string) (*Directory, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f struct {
		Organizations []organization.Organization `json:"organizations"`
		Departments   []organization.Department   `json:"departments"`
		Users         []organization.User         `json:"users"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	d := New()
	for _, o := range f.Organizations {
		d.Orgs[o.ID] = o
	}
	for _, x := range f.Departments {
		d.Depts[x.ID] = x
	}
	for _, u := range f.Users {
		if u.OrgID == "" {
			u.OrgID = d.Depts[u.DepartmentID].OrgID
		}
		d.Users[u.ID] = u
	}
	return d, nil
}

func notFound(what string) error {
	return kernel.Errf(kernel.CodeNotFound, "%s not found in the directory", what)
}

func (d *Directory) User(_ context.Context, id kernel.ExternalRef) (organization.User, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if u, ok := d.Users[id]; ok {
		return u, nil
	}
	return organization.User{}, notFound("user")
}

func (d *Directory) UserByUsername(_ context.Context, name string) (organization.User, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, u := range d.Users {
		if u.Username == name {
			return u, nil
		}
	}
	return organization.User{}, notFound("user")
}

func (d *Directory) SearchUsers(_ context.Context, q string, orgID kernel.ExternalRef, limit int) ([]organization.User, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := []organization.User{}
	for _, u := range d.Users {
		if orgID != "" && u.OrgID != orgID {
			continue
		}
		if len(out) < limit && (strings.Contains(u.Username, q) || strings.Contains(strings.ToLower(u.DisplayName), strings.ToLower(q))) {
			out = append(out, u)
		}
	}
	return out, nil
}

func (d *Directory) AllUsers(context.Context) ([]organization.User, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := []organization.User{}
	for _, u := range d.Users {
		out = append(out, u)
	}
	return out, nil
}

func (d *Directory) Organization(_ context.Context, id kernel.ExternalRef) (organization.Organization, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if o, ok := d.Orgs[id]; ok {
		return o, nil
	}
	return organization.Organization{}, notFound("organization")
}

func (d *Directory) Department(_ context.Context, id kernel.ExternalRef) (organization.Department, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if x, ok := d.Depts[id]; ok {
		return x, nil
	}
	return organization.Department{}, notFound("department")
}

func (d *Directory) Organizations(context.Context) ([]organization.Organization, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := []organization.Organization{}
	for _, o := range d.Orgs {
		out = append(out, o)
	}
	return out, nil
}

func (d *Directory) Departments(_ context.Context, org kernel.ExternalRef) ([]organization.Department, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := []organization.Department{}
	for _, x := range d.Depts {
		if x.OrgID == org {
			out = append(out, x)
		}
	}
	return out, nil
}

func (d *Directory) Changes(_ context.Context, after uint64, limit int) ([]organization.Change, uint64, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	var out []organization.Change
	next := after
	for _, c := range d.Log {
		if c.Seq > after && len(out) < limit {
			out, next = append(out, c), c.Seq
		}
	}
	return out, next, nil
}

// PutDepartment adds or replaces a department (tests simulate directory changes, e.g. a move).
func (d *Directory) PutDepartment(x organization.Department) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.Depts[x.ID] = x
}

// DissolveDepartment simulates a department removal (acceptance 13).
func (d *Directory) DissolveDepartment(id kernel.ExternalRef) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.Depts, id)
	d.Log = append(d.Log, organization.Change{Seq: uint64(len(d.Log) + 1), Kind: "department", ID: id, Op: "delete"})
}

var _ organization.Directory = (*Directory)(nil)
