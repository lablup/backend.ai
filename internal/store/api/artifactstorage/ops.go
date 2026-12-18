package artifactstoragestore

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a storage with its permission graph node in the global scope. The gate is the
// global CREATE. The type must be an enabled entity extension, the settings must fit it and
// the credential must be of a type it takes.
func (s *Store) Create(ctx context.Context, in artifactstorage.CreateInput) (artifactstorage.Storage, error) {
	return pipeline.Write(ctx, s.std.Pipeline, &createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the storage it made and the
// storage that lost the default mark.
type createWrite struct {
	s       *Store
	in      artifactstorage.CreateInput
	cleared []entity.RuntimeID
}

func (*createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: artifactstorage.CreateOperation()}
}

func (w *createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (artifactstorage.Storage, error) {
	s, in := w.s, w.in
	if err := in.Validate(); err != nil {
		return artifactstorage.Storage{}, err
	}
	name, err := entityext.ParseName(in.Type)
	if err != nil {
		return artifactstorage.Storage{}, err
	}
	if err := s.registry.CheckChange(nil, name, false); err != nil {
		return artifactstorage.Storage{}, err
	}
	settings, err := s.registry.Validate(errcode.Create, name, json.RawMessage(in.Settings), nil)
	if err != nil {
		return artifactstorage.Storage{}, err
	}
	if in.CredentialID != nil {
		if err := s.checkCredential(ctx, tx, errcode.Create, credentialRef{typ: name, id: *in.CredentialID}); err != nil {
			return artifactstorage.Storage{}, err
		}
	}
	return row.Create(ctx, s.graph, tx, createSpec{s: s, in: in, settings: settings, cleared: &w.cleared})
}

func (w *createWrite) AuditTargets(v artifactstorage.Storage) []entity.RuntimeID {
	return append([]entity.RuntimeID{v.ID.Runtime()}, w.cleared...)
}

// Get returns a storage, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ArtifactStorageID) (artifactstorage.Storage, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each storage of ids. One the acting user cannot read or that does not exist
// is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ArtifactStorageID) (query.Partial[entity.ArtifactStorageID, artifactstorage.Storage], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays and a credential sent as null
// is detached. The settings replace the old ones whole.
//
// Setting is_default needs the global permission of a create beside the update of the storage,
// and the audit entry names the storage that lost the mark.
func (s *Store) Update(ctx context.Context, id entity.ArtifactStorageID, in artifactstorage.UpdateInput) (artifactstorage.Storage, error) {
	return pipeline.Write(ctx, s.std.Pipeline, &updateWrite{s: s, id: id, in: in})
}

// updateWrite is the write of Update.
type updateWrite struct {
	s       *Store
	id      entity.ArtifactStorageID
	in      artifactstorage.UpdateInput
	cleared []entity.RuntimeID
}

func (w *updateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: artifactstorage.UpdateOperation(), ID: w.id.Runtime()}
}

// References adds the global permission of a create when the input sets is_default: the mark
// is one for the whole table. The gate decides it before the body, so a refusal is recorded as
// one.
func (w *updateWrite) References() []rbac.Requirement {
	if w.in.IsDefault.IsOmitted() {
		return nil
	}
	return []rbac.Requirement{rbac.GlobalRequirement{Op: artifactstorage.CreateOperation()}}
}

func (w *updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (artifactstorage.Storage, error) {
	if v, ok := w.in.IsDefault.Get(); ok && v {
		if err := w.s.lockDefault(ctx, tx, errcode.Update); err != nil {
			return artifactstorage.Storage{}, err
		}
	}
	return w.s.update(ctx, tx, updateSpec{s: w.s, id: w.id, in: w.in, cleared: &w.cleared})
}

func (w *updateWrite) AuditTargets(artifactstorage.Storage) []entity.RuntimeID { return w.cleared }

// update changes the fields of the input on the storage. An input that changes nothing reads
// the storage.
func (s *Store) update(ctx context.Context, tx pgx.Tx, spec updateSpec) (artifactstorage.Storage, error) {
	if err := spec.in.Validate(); err != nil {
		return artifactstorage.Storage{}, err
	}
	if spec.in.IsEmpty() {
		return s.rows.Read(ctx, tx, spec.id, errcode.Update)
	}
	u, err := row.Update(ctx, tx, spec)
	if err != nil {
		return artifactstorage.Storage{}, err
	}
	if u.Change == row.Missing {
		return artifactstorage.Storage{}, errcode.NewEntity(artifactstorage.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

// PartialBulkUpdate updates each storage of items. An item that fails is in Failed and does
// not undo the others. At most one item sets is_default to true.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []artifactstorage.UpdateItem) (query.Partial[entity.ArtifactStorageID, artifactstorage.Storage], error) {
	ids := make([]entity.ArtifactStorageID, len(items))
	inputs := make(map[entity.ArtifactStorageID]artifactstorage.UpdateInput, len(items))
	for i, it := range items {
		ids[i] = it.ID
		inputs[it.ID] = it.Input
	}
	if err := artifactstorage.ValidateBulkIDs(errcode.Update, ids); err != nil {
		return query.Partial[entity.ArtifactStorageID, artifactstorage.Storage]{}, err
	}
	if err := artifactstorage.ValidateUpdateItems(items); err != nil {
		return query.Partial[entity.ArtifactStorageID, artifactstorage.Storage]{}, err
	}
	w := &bulkUpdate{s: s, ids: ids, inputs: inputs, cleared: map[entity.ArtifactStorageID][]entity.RuntimeID{}}
	for _, it := range items {
		if v, ok := it.Input.IsDefault.Get(); ok && v {
			w.setsDefault = true
		}
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, w)
}

// bulkUpdate is the write of PartialBulkUpdate.
type bulkUpdate struct {
	s       *Store
	ids     []entity.ArtifactStorageID
	inputs  map[entity.ArtifactStorageID]artifactstorage.UpdateInput
	cleared map[entity.ArtifactStorageID][]entity.RuntimeID
	// setsDefault is true when an item sets is_default to true.
	setsDefault bool
}

func (*bulkUpdate) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: artifactstorage.PartialBulkUpdateOperation(), Kind: rbac.BulkEntities}
}

func (w *bulkUpdate) Items() []entity.ArtifactStorageID { return w.ids }

func (*bulkUpdate) Targets(id entity.ArtifactStorageID) []entity.RuntimeID {
	return []entity.RuntimeID{id.Runtime()}
}

func (w *bulkUpdate) Write(ctx context.Context, tx pgx.Tx, id entity.ArtifactStorageID) (artifactstorage.Storage, error) {
	// The permission of an item that sets is_default is decided before the lock, so a refusal
	// does not wait for it. The lock is taken before the first row lock of the run, in every
	// item: a rolled back item releases it.
	if _, ok := w.inputs[id].IsDefault.Get(); ok {
		if err := w.s.std.Pipeline.Gate.Global(ctx, tx, artifactstorage.CreateOperation()); err != nil {
			return artifactstorage.Storage{}, err
		}
	}
	if w.setsDefault {
		if err := w.s.lockDefault(ctx, tx, errcode.Update); err != nil {
			return artifactstorage.Storage{}, err
		}
	}
	var cleared []entity.RuntimeID
	v, err := w.s.update(ctx, tx, updateSpec{s: w.s, id: id, in: w.inputs[id], cleared: &cleared})
	if err == nil {
		w.cleared[id] = cleared
	}
	return v, err
}

func (w *bulkUpdate) AuditTargets(id entity.ArtifactStorageID, _ artifactstorage.Storage) []entity.RuntimeID {
	return w.cleared[id]
}

// Purge deletes the row and its graph node in the request, and returns the row as it was. A
// storage with namespaces is a conflict.
func (s *Store) Purge(ctx context.Context, id entity.ArtifactStorageID) (artifactstorage.Storage, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each storage of ids. An item that fails is in Failed and does not
// undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ArtifactStorageID) (query.Partial[entity.ArtifactStorageID, artifactstorage.Storage], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}

// Types lists the entity extensions of the storage types. A disabled one is listed for a
// caller that may read every entity extension (a superadmin or a monitor) only.
func (s *Store) Types(ctx context.Context) ([]artifactstorage.TypeInfo, error) {
	return pipeline.Read(ctx, s.std.Pipeline, typesRead{s: s})
}

type typesRead struct{ s *Store }

func (typesRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: artifactstorage.ListTypesOperation()}
}

func (typesRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r typesRead) Read(ctx context.Context, _ pgx.Tx, _ pipeline.Granted) ([]artifactstorage.TypeInfo, error) {
	all, err := r.s.std.Pipeline.Gate.Unrestricted(ctx, entityext.ListAllOperation().Operation)
	if err != nil {
		return nil, err
	}
	list := r.s.registry.List(all)
	out := make([]artifactstorage.TypeInfo, len(list))
	for i, d := range list {
		out[i] = artifactstorage.TypeInfo{Description: d, CredentialTypes: []string{}}
		if e, ok := r.s.registry.Get(d.Name); ok && e.Spec.CredentialTypes != nil {
			out[i].CredentialTypes = slices.Clone(e.Spec.CredentialTypes)
		}
	}
	return out, nil
}
