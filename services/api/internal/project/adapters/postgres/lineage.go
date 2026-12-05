package postgres

import (
	"context"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	"github.com/aice09/plm-platform/services/api/internal/project/application"
	"github.com/aice09/plm-platform/services/api/internal/project/domain"
)

// Lineage persists lineage links in project_lineage (append-only, see migration 0010).
type Lineage struct{ DB *database.DB }

var _ application.LineageStore = (*Lineage)(nil)

// Up returns the links whose descendant is id.
func (l *Lineage) Up(ctx context.Context, id kernel.ID) ([]domain.Link, error) {
	return l.links(ctx, `descendant_id`, id)
}

// Down returns the links whose ancestor is id.
func (l *Lineage) Down(ctx context.Context, id kernel.ID) ([]domain.Link, error) {
	return l.links(ctx, `ancestor_id`, id)
}

func (l *Lineage) links(ctx context.Context, col string, id kernel.ID) ([]domain.Link, error) {
	rows, err := l.DB.Q(ctx).Query(ctx, `SELECT relation, ancestor_id, descendant_id, approval_id, recorded_at
		FROM project_lineage WHERE `+col+`=$1 ORDER BY recorded_at, relation, ancestor_id, descendant_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Link{}
	for rows.Next() {
		var k domain.Link
		if err := rows.Scan(&k.Relation, &k.AncestorID, &k.DescendantID, &k.ApprovalID, &k.RecordedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// Insert appends links in the caller's unit of work.
func (l *Lineage) Insert(ctx context.Context, links []domain.Link) error {
	for _, k := range links {
		if _, err := l.DB.Q(ctx).Exec(ctx, `INSERT INTO project_lineage (id, relation, ancestor_id, descendant_id,
			approval_id, recorded_at) VALUES ($1,$2,$3,$4,$5,$6)`,
			kernel.NewID(), k.Relation, k.AncestorID, k.DescendantID, k.ApprovalID, k.RecordedAt); err != nil {
			return database.MapError(err, "lineage link")
		}
	}
	return nil
}
