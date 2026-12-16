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

// References is the READ of the credential the registry names.
func (w createWrite) References() []rbac.Requirement { return credentialReferences(w.in.CredentialID) }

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
	return pipeline.Write(ctx, s.std.Pipeline, updateWrite{s: s, id: id, in: in})
}

// updateWrite is the write of Update. It is the standard update with the READ of the new
// credential in References.
type updateWrite struct {
	s  *Store
	id entity.ArtifactRegistryID
	in artifactregistry.UpdateInput
}

func (w updateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: artifactregistry.UpdateOperation(), ID: w.id.Runtime()}
}

func (w updateWrite) References() []rbac.Requirement {
	cred, ok := w.in.CredentialID.Get()
	if !ok {
		return nil
	}
	return credentialReferences(&cred)
}

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (artifactregistry.Registry, error) {
	in := w.in
	if err := in.Validate(); err != nil {
		return artifactregistry.Registry{}, err
	}
	if in.IsEmpty() {
		return w.s.rows.Read(ctx, tx, w.id, errcode.Update)
	}
	u, err := row.Update(ctx, tx, w.s.rows.UpdateRow(w.id, in))
	if err != nil {
		return artifactregistry.Registry{}, err
	}
	if u.Change == row.Missing {
		return artifactregistry.Registry{}, errcode.NewEntity(artifactregistry.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

// credentialReferences is the READ of a credential a write names, none for no credential.
func credentialReferences(id *entity.CredentialID) []rbac.Requirement {
	if id == nil {
		return nil
	}
	return []rbac.Requirement{rbac.SingleRequirement{Op: artifactregistry.ReadCredentialOperation(), ID: id.Runtime()}}
}

// PartialBulkUpdate updates each registry of items. An item that fails is in Failed and does
// not undo the others. A bulk write has no References, so an item that sets a credential runs
// as an Update of its own, and the other items run as one bulk write. An error of an item that
// is not an entity error is returned as the error of the call; the items done before it stay
// committed.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []artifactregistry.UpdateItem) (query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry], error) {
	var plain, withCredential []artifactregistry.UpdateItem
	for _, it := range items {
		if it.Input.CredentialID.IsOmitted() {
			plain = append(plain, it)
		} else {
			withCredential = append(withCredential, it)
		}
	}
	if len(withCredential) == 0 {
		return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
	}
	ids := make([]entity.ArtifactRegistryID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	if err := artifactregistry.ValidateBulkIDs(errcode.Update, ids); err != nil {
		return query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry]{}, err
	}
	done := make(map[entity.ArtifactRegistryID]artifactregistry.Registry, len(items))
	failed := make(map[entity.ArtifactRegistryID]query.Failure[entity.ArtifactRegistryID], len(items))
	if len(plain) > 0 {
		res, err := standard.PartialBulkUpdate(ctx, s.std, s.rows, plain)
		if err != nil {
			return query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry]{}, err
		}
		for _, v := range res.Successes {
			done[v.ID] = v
		}
		for _, f := range res.Failed {
			failed[f.ID] = f
		}
	}
	for _, it := range withCredential {
		v, err := s.Update(ctx, it.ID, it.Input)
		if err != nil {
			if _, ok := err.(*errcode.Error); !ok {
				return query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry]{}, err
			}
			failed[it.ID] = query.Failure[entity.ArtifactRegistryID]{ID: it.ID, Err: err}
			continue
		}
		done[it.ID] = v
	}
	var out query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry]
	for _, it := range items {
		if v, ok := done[it.ID]; ok {
			out.Successes = append(out.Successes, v)
		} else if f, ok := failed[it.ID]; ok {
			out.Failed = append(out.Failed, f)
		}
	}
	return out, nil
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
