package artifactregistrystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a registry with its permission graph node. The gate is the global create. The
// settings are checked with the entity extension of the type, which must be enabled, and the
// credential against the type and the READ of the acting user.
func (s *Store) Create(ctx context.Context, in artifactregistry.CreateInput) (artifactregistry.Registry, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the registry it made.
type createWrite struct {
	s  *Store
	in artifactregistry.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: artifactregistry.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (artifactregistry.Registry, error) {
	in := w.in
	if err := in.Validate(); err != nil {
		return artifactregistry.Registry{}, err
	}
	name := entityext.Name(in.Type)
	if err := w.s.exts.CheckChange(nil, name, false); err != nil {
		return artifactregistry.Registry{}, err
	}
	settings, err := w.s.exts.Validate(errcode.Create, name, in.Settings.JSON(), nil)
	if err != nil {
		return artifactregistry.Registry{}, err
	}
	in.Settings = settings
	if err := w.s.checkCredential(ctx, tx, credentialCheck{op: errcode.Create, typ: in.Type, id: in.CredentialID}); err != nil {
		return artifactregistry.Registry{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{q: w.s.q, in: in, global: w.s.global})
}

func (createWrite) AuditTargets(v artifactregistry.Registry) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a registry, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ArtifactRegistryID) (artifactregistry.Registry, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each registry of ids. A registry the acting user cannot read or that does not
// exist is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ArtifactRegistryID) (query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays. The type does not change.
func (s *Store) Update(ctx context.Context, id entity.ArtifactRegistryID, in artifactregistry.UpdateInput) (artifactregistry.Registry, error) {
	return standard.Update(ctx, s.std, s.rows, artifactregistry.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each registry of items. An item that fails is in Failed and does
// not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []artifactregistry.UpdateItem) (query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes a registry in the request, with its scans. A registry that has artifacts is a
// conflict, and the answer is the registry as it was before the delete.
func (s *Store) Purge(ctx context.Context, id entity.ArtifactRegistryID) (artifactregistry.Registry, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each registry of ids. An item that fails is in Failed and does not
// undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ArtifactRegistryID) (query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}

// Types lists the entity extensions of the registry type with the credential types each
// takes. The disabled ones are listed for a caller that may read them all (a superadmin and a
// monitor).
func (s *Store) Types(ctx context.Context) ([]artifactregistry.TypeInfo, error) {
	all, err := s.gate.Unrestricted(ctx, entityext.ListAllOperation().Operation)
	if err != nil {
		return nil, err
	}
	list := s.exts.List(all)
	out := make([]artifactregistry.TypeInfo, len(list))
	for i, d := range list {
		out[i] = artifactregistry.TypeInfo{Description: d}
		if e, ok := s.exts.Get(d.Name); ok {
			out[i].CredentialTypes = e.Spec.CredentialTypes
		}
	}
	return out, nil
}
