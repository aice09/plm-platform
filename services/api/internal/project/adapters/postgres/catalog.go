package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	"github.com/aice09/plm-platform/services/api/internal/project/application"
)

// Catalog implements the classification and project type catalogs.
type Catalog struct{ DB *database.DB }

var _ application.CatalogStore = (*Catalog)(nil)

// table maps a catalog kind to its table. Only these constants reach SQL text.
func table(kind application.CatalogKind) string {
	if kind == application.ProjectTypeCatalog {
		return "project_types"
	}
	return "classifications"
}

func (c *Catalog) Entries(ctx context.Context, kind application.CatalogKind) ([]application.CatalogEntry, error) {
	rows, err := c.DB.Q(ctx).Query(ctx, `SELECT key, name, active, system FROM `+table(kind)+` ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []application.CatalogEntry{}
	for rows.Next() {
		var e application.CatalogEntry
		if err := rows.Scan(&e.Key, &e.Name, &e.Active, &e.System); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (c *Catalog) Entry(ctx context.Context, kind application.CatalogKind, key string) (application.CatalogEntry, bool, error) {
	var e application.CatalogEntry
	err := c.DB.Q(ctx).QueryRow(ctx, `SELECT key, name, active, system FROM `+table(kind)+` WHERE key=$1`, key).
		Scan(&e.Key, &e.Name, &e.Active, &e.System)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, false, nil
	}
	return e, err == nil, err
}

func (c *Catalog) Insert(ctx context.Context, kind application.CatalogKind, e application.CatalogEntry) error {
	_, err := c.DB.Q(ctx).Exec(ctx, `INSERT INTO `+table(kind)+` (key, name, active, system) VALUES ($1,$2,$3,false)`,
		e.Key, e.Name, e.Active)
	return database.MapError(err, string(kind))
}

func (c *Catalog) Update(ctx context.Context, kind application.CatalogKind, e application.CatalogEntry) error {
	tag, err := c.DB.Q(ctx).Exec(ctx, `UPDATE `+table(kind)+` SET name=$2, active=$3 WHERE key=$1`, e.Key, e.Name, e.Active)
	if err != nil {
		return database.MapError(err, string(kind))
	}
	if tag.RowsAffected() == 0 {
		return kernel.Errf(kernel.CodeNotFound, "%s %q not found", kind, e.Key)
	}
	return nil
}
