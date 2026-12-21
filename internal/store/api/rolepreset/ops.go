package rolepresetstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a role preset with its permission presets and its node in the global scope. The
// gate is CREATE of the type on the global singleton, which a superadmin holds. The roles of
// the scopes that exist are not made.
func (s *Store) Create(ctx context.Context, in rolepreset.CreateInput) (rolepreset.RolePreset, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

type createWrite struct {
	s  *Store
	in rolepreset.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: rolepreset.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (rolepreset.RolePreset, error) {
	if err := w.in.Validate(); err != nil {
		return rolepreset.RolePreset{}, err
	}
	if err := permission.ValidateItems(errcode.Create, toItems(w.in.Permissions), 0); err != nil {
		return rolepreset.RolePreset{}, err
	}
	if err := permission.CheckScope(errcode.Create, entity.Type(w.in.ScopeType), toItems(w.in.Permissions)); err != nil {
		return rolepreset.RolePreset{}, err
	}
	return row.Create(ctx, w.s.std.Graph, tx, createSpec(w))
}

func (createWrite) AuditTargets(p rolepreset.RolePreset) []entity.RuntimeID {
	return []entity.RuntimeID{p.ID.Runtime()}
}

// Get returns a role preset.
func (s *Store) Get(ctx context.Context, id entity.RolePresetID) (rolepreset.RolePreset, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each preset of ids; one the caller may not read or that does not exist is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.RolePresetID) (query.Partial[entity.RolePresetID, rolepreset.RolePreset], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent and passes a change of the name, the template or autoAssign
// to the roles made from the preset in the same transaction.
func (s *Store) Update(ctx context.Context, id entity.RolePresetID, in rolepreset.UpdateInput) (rolepreset.RolePreset, error) {
	if err := in.Validate(); err != nil {
		return rolepreset.RolePreset{}, err
	}
	return standard.Update(ctx, s.std, s.rows, rolepreset.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each preset of items.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []rolepreset.UpdateItem) (query.Partial[entity.RolePresetID, rolepreset.RolePreset], error) {
	for _, it := range items {
		if err := it.Input.Validate(); err != nil {
			return query.Partial[entity.RolePresetID, rolepreset.RolePreset]{}, err
		}
	}
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// SoftDelete changes state to deleted. The roles made from the preset stay.
func (s *Store) SoftDelete(ctx context.Context, id entity.RolePresetID) (rolepreset.RolePreset, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}

// Restore changes state to ready.
func (s *Store) Restore(ctx context.Context, id entity.RolePresetID) (rolepreset.RolePreset, error) {
	return standard.Restore(ctx, s.std, s.rows, id)
}

// PartialBulkSoftDelete soft deletes each preset of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.RolePresetID) (query.Partial[entity.RolePresetID, rolepreset.RolePreset], error) {
	return standard.PartialBulkSoftDelete(ctx, s.std, s.rows, ids)
}

// PartialBulkRestore restores each preset of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.RolePresetID) (query.Partial[entity.RolePresetID, rolepreset.RolePreset], error) {
	return standard.PartialBulkRestore(ctx, s.std, s.rows, ids)
}

// Purge deletes a soft deleted preset at once with its permission presets. The roles made from
// it keep their permissions and lose the link.
func (s *Store) Purge(ctx context.Context, id entity.RolePresetID) (rolepreset.RolePreset, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each preset of ids.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.RolePresetID) (query.Partial[entity.RolePresetID, rolepreset.RolePreset], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}

// GlobalSearch searches the presets of the whole table. A filter that names no state returns
// the ready presets only.
func (s *Store) GlobalSearch(ctx context.Context, in rolepreset.SearchInput) (query.Result[rolepreset.RolePreset], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}
