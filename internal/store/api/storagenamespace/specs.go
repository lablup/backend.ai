package storagenamespacestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storagenamespace"
	"github.com/lablup/backend.ai/internal/store/api/storagenamespace/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of a namespace: the row, the node, and the global scope
// and the artifact storage that own and govern it.
type createSpec struct {
	q      *sqlgen.Queries
	in     storagenamespace.CreateInput
	global entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (storagenamespace.Namespace, error) {
	created, err := c.q.CreateStorageNamespace(ctx, tx, sqlgen.CreateStorageNamespaceParams{
		ArtifactStorageID: c.in.ArtifactStorageID,
		Namespace:         c.in.Namespace,
	})
	if err != nil {
		return storagenamespace.Namespace{}, db.TranslateError(err, storagenamespace.Type(), errcode.Create)
	}
	return toNamespace(created), nil
}

func (createSpec) Target(v storagenamespace.Namespace) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(v storagenamespace.Namespace) []entity.RuntimeID {
	return []entity.RuntimeID{c.global, v.ArtifactStorageID.Runtime()}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// purgeSpec is the row.Purger of a namespace. An artifact revision that names the namespace
// makes the delete fail on the foreign key, which db.TranslateError turns into a conflict.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.StorageNamespaceID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeStorageNamespace(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, storagenamespace.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
