package storagenamespacestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagenamespace"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a namespace with its permission graph node in the global scope and in the
// artifact storage. The gate is the global CREATE. The namespace must fit the type of the
// storage. A storage that does not exist is not found, and a second namespace of the same name
// in a storage is a conflict.
func (s *Store) Create(ctx context.Context, in storagenamespace.CreateInput) (storagenamespace.Namespace, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the namespace it made.
type createWrite struct {
	s  *Store
	in storagenamespace.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: storagenamespace.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (storagenamespace.Namespace, error) {
	s, in := w.s, w.in
	if err := in.Validate(); err != nil {
		return storagenamespace.Namespace{}, err
	}
	typ, err := s.q.ShareArtifactStorageType(ctx, tx, in.ArtifactStorageID)
	if err != nil {
		return storagenamespace.Namespace{}, db.TranslateError(err, storagenamespace.Type(), errcode.Create)
	}
	e, ok := s.registry.Get(entityext.Name(typ))
	if !ok {
		return storagenamespace.Namespace{}, errcode.NewEntity(storagenamespace.Type(), errcode.Create, errcode.Internal).WithMsg("the artifact storage has an unknown type")
	}
	if err := e.Spec.NamespaceRule.CheckNamespace(in.Namespace); err != nil {
		return storagenamespace.Namespace{}, storagenamespace.Invalid(errcode.Create, err.Error())
	}
	return row.Create(ctx, s.graph, tx, createSpec{q: s.q, in: in, global: s.global})
}

func (createWrite) AuditTargets(v storagenamespace.Namespace) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a namespace, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.StorageNamespaceID) (storagenamespace.Namespace, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each namespace of ids. One the acting user cannot read or that does not
// exist is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.StorageNamespaceID) (query.Partial[entity.StorageNamespaceID, storagenamespace.Namespace], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Purge deletes the row and its graph node in the request, and returns the row as it was. A
// namespace an artifact revision names is a conflict.
func (s *Store) Purge(ctx context.Context, id entity.StorageNamespaceID) (storagenamespace.Namespace, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each namespace of ids. An item that fails is in Failed and does not
// undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.StorageNamespaceID) (query.Partial[entity.StorageNamespaceID, storagenamespace.Namespace], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
