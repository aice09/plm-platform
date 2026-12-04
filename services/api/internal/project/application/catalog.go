package application

import (
	"context"
	"regexp"
	"strings"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// CatalogKind names one administrable reference catalog. The value is the table name.
type CatalogKind string

const (
	ClassificationCatalog CatalogKind = "classifications"
	ProjectTypeCatalog    CatalogKind = "project_types"
)

// CatalogEntry is one classification or project type. System entries are seeded
// platform values: they keep their key and cannot be deactivated.
type CatalogEntry struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
	System bool   `json:"system"`
}

// CatalogStore is the persistence port of the reference catalogs.
type CatalogStore interface {
	Entries(ctx context.Context, kind CatalogKind) ([]CatalogEntry, error)
	// Entry returns the entry with key; found is false when there is none.
	Entry(ctx context.Context, kind CatalogKind, key string) (e CatalogEntry, found bool, err error)
	Insert(ctx context.Context, kind CatalogKind, e CatalogEntry) error
	// Update changes name and active of an existing entry.
	Update(ctx context.Context, kind CatalogKind, e CatalogEntry) error
}

var catalogKeyRE = map[CatalogKind]*regexp.Regexp{
	ClassificationCatalog: regexp.MustCompile(`^[A-Z][A-Z_]{1,30}$`),
	ProjectTypeCatalog:    regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,40}$`),
}

// requireActive fails unless key names an active entry of kind.
func (s *Service) requireActive(ctx context.Context, kind CatalogKind, key string) error {
	e, found, err := s.Catalog.Entry(ctx, kind, key)
	if err != nil {
		return err
	}
	if !found || !e.Active {
		return kernel.Errf(kernel.CodeValidation, "%s %q is not an active value", kind, key)
	}
	return nil
}

// typeKey normalizes a project type the way the domain does and checks the catalog.
func (s *Service) typeKey(ctx context.Context, raw string) (string, error) {
	t := strings.ToUpper(strings.TrimSpace(raw))
	if t == "" {
		t = "GENERAL"
	}
	return t, s.requireActive(ctx, ProjectTypeCatalog, t)
}

// ListCatalog returns every entry of a catalog, active or not. Administrators only.
func (s *Service) ListCatalog(ctx context.Context, sub identity.Subject, kind CatalogKind) ([]CatalogEntry, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return nil, err
	}
	return s.Catalog.Entries(ctx, kind)
}

// CreateCatalogEntry adds an entry to a catalog. Administrators only; audited.
func (s *Service) CreateCatalogEntry(ctx context.Context, sub identity.Subject, kind CatalogKind, e CatalogEntry, reason string) (CatalogEntry, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return CatalogEntry{}, err
	}
	if !catalogKeyRE[kind].MatchString(e.Key) {
		return CatalogEntry{}, kernel.Errf(kernel.CodeValidation, "key %q is not valid for %s", e.Key, kind)
	}
	if e.Name == "" || len(e.Name) > 100 {
		return CatalogEntry{}, kernel.Errf(kernel.CodeValidation, "name must be 1 to 100 characters")
	}
	if reason == "" {
		return CatalogEntry{}, kernel.Errf(kernel.CodeValidation, "a catalog change needs a reason")
	}
	e.System = false
	return e, s.catalogChange(ctx, sub, kind, "create", e.Key, reason, nil, e, func(ctx context.Context) error {
		return s.Catalog.Insert(ctx, kind, e)
	})
}

// UpdateCatalogEntry changes the name or activity of an entry. A system entry cannot be
// deactivated: RESTRICTED, for one, drives access control. Administrators only; audited.
func (s *Service) UpdateCatalogEntry(ctx context.Context, sub identity.Subject, kind CatalogKind, key string, in CatalogEntry, reason string) (CatalogEntry, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return CatalogEntry{}, err
	}
	if in.Name == "" || len(in.Name) > 100 {
		return CatalogEntry{}, kernel.Errf(kernel.CodeValidation, "name must be 1 to 100 characters")
	}
	if reason == "" {
		return CatalogEntry{}, kernel.Errf(kernel.CodeValidation, "a catalog change needs a reason")
	}
	before, found, err := s.Catalog.Entry(ctx, kind, key)
	if err != nil {
		return CatalogEntry{}, err
	}
	if !found {
		return CatalogEntry{}, kernel.Errf(kernel.CodeNotFound, "%s %q not found", kind, key)
	}
	if before.System && !in.Active {
		return CatalogEntry{}, kernel.Errf(kernel.CodeValidation, "system value %q cannot be deactivated", key)
	}
	after := CatalogEntry{Key: key, Name: in.Name, Active: in.Active, System: before.System}
	return after, s.catalogChange(ctx, sub, kind, "update", key, reason, before, after, func(ctx context.Context) error {
		return s.Catalog.Update(ctx, kind, after)
	})
}

// catalogChange runs one catalog write and its audit entry in one transaction.
func (s *Service) catalogChange(ctx context.Context, sub identity.Subject, kind CatalogKind, op, key, reason string,
	before, after any, write func(ctx context.Context) error) error {
	m := s.meta(ctx, sub, reason)
	return s.UoW.Do(ctx, func(ctx context.Context) error {
		if err := write(ctx); err != nil {
			return err
		}
		return s.Audit.Audit(ctx, kernel.AuditEntry{OccurredAt: m.Now, Actor: m.Actor, Action: string(kind) + "." + op,
			Target: string(kind) + ":" + key, Reason: reason, Before: before, After: after, CorrelationID: m.CorrelationID})
	})
}
