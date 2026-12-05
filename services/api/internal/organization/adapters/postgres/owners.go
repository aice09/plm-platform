package postgres

import (
	"context"
	"encoding/json"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization/application"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

// Owners implements application.Store over organization_owners.
type Owners struct {
	DB *database.DB
}

var _ application.Store = (*Owners)(nil)

// Get reads the owner without a row lock, so it is safe to call from inside another transaction.
func (o *Owners) Get(ctx context.Context, orgID kernel.ExternalRef) (application.Owner, error) {
	return o.read(ctx, orgID, "")
}

// read returns the owner row; lock is "" or "FOR UPDATE".
func (o *Owners) read(ctx context.Context, orgID kernel.ExternalRef, lock string) (application.Owner, error) {
	var out application.Owner
	var userID, orgRef string
	var setBy []byte
	err := o.DB.Q(ctx).QueryRow(ctx, `SELECT org_id, owner_user_id, set_by, set_at, reason
		FROM organization_owners WHERE org_id=$1 `+lock, string(orgID)).Scan(&orgRef, &userID, &setBy, &out.SetAt, &out.Reason)
	if err != nil {
		return application.Owner{}, database.MapError(err, "organization owner")
	}
	if err := json.Unmarshal(setBy, &out.SetBy); err != nil {
		return application.Owner{}, err
	}
	out.OrgID, out.UserID = kernel.ExternalRef(orgRef), kernel.ExternalRef(userID)
	return out, nil
}

// Put records o as the owner of its organization and returns the owner it replaced. The insert comes
// first: a concurrent first set waits on the primary key, so `before` is never read as none in error.
func (o *Owners) Put(ctx context.Context, next application.Owner) (*application.Owner, error) {
	q := o.DB.Q(ctx)
	setBy, err := json.Marshal(next.SetBy)
	if err != nil {
		return nil, err
	}
	// Two tries: a clear that commits between the insert's conflict and the locked read removes the row,
	// so the insert runs again instead of answering 404.
	var before application.Owner
	for try := 0; ; try++ {
		tag, err := q.Exec(ctx, `INSERT INTO organization_owners (org_id, owner_user_id, set_by, set_at, reason)
			VALUES ($1,$2,$3,$4,$5) ON CONFLICT (org_id) DO NOTHING`,
			string(next.OrgID), string(next.UserID), setBy, next.SetAt, next.Reason)
		if err != nil {
			return nil, database.MapError(err, "organization owner")
		}
		if tag.RowsAffected() == 1 {
			return nil, nil
		}
		before, err = o.read(ctx, next.OrgID, "FOR UPDATE")
		if kernel.CodeOf(err) == kernel.CodeNotFound && try == 0 {
			continue
		}
		if err != nil {
			return nil, err
		}
		break
	}
	if _, err := q.Exec(ctx, `UPDATE organization_owners SET owner_user_id=$2, set_by=$3, set_at=$4, reason=$5
		WHERE org_id=$1`, string(next.OrgID), string(next.UserID), setBy, next.SetAt, next.Reason); err != nil {
		return nil, database.MapError(err, "organization owner")
	}
	return &before, nil
}

// Delete removes the owner of an organization and returns it. A missing owner is not found.
func (o *Owners) Delete(ctx context.Context, orgID kernel.ExternalRef) (application.Owner, error) {
	before, err := o.read(ctx, orgID, "FOR UPDATE")
	if err != nil {
		return application.Owner{}, err
	}
	if _, err := o.DB.Q(ctx).Exec(ctx, `DELETE FROM organization_owners WHERE org_id=$1`, string(orgID)); err != nil {
		return application.Owner{}, database.MapError(err, "organization owner")
	}
	return before, nil
}
