package rolepresetstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/rolepreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func rbacBit(v int16) rbac.Permission { return rbac.Permission(v) }

// presetRows is the role_presets table as the standard operations see it: standard.Lifetime,
// standard.Edit, standard.Searchable and standard.Immediate. A purge deletes the row at once
// (standard.PurgeNow), so RequestPurgeRow is not called.
type presetRows struct {
	s *Store
}

func (presetRows) Type() entity.Type { return rolepreset.Type() }

func (presetRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   rolepreset.GetOperation(),
		Update:                rolepreset.UpdateOperation(),
		SoftDelete:            rolepreset.SoftDeleteOperation(),
		Restore:               rolepreset.RestoreOperation(),
		Purge:                 rolepreset.PurgeOperation(),
		BulkGet:               rolepreset.BulkGetOperation(),
		PartialBulkUpdate:     rolepreset.PartialBulkUpdateOperation(),
		PartialBulkSoftDelete: rolepreset.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    rolepreset.PartialBulkRestoreOperation(),
		PartialBulkPurge:      rolepreset.PartialBulkPurgeOperation(),
	}
}

func (presetRows) ValidateIDs(op errcode.Operation, ids []entity.RolePresetID) error {
	return rolepreset.ValidateBulkIDs(op, ids)
}

func (r presetRows) Read(ctx context.Context, tx pgx.Tx, id entity.RolePresetID, op errcode.Operation) (rolepreset.RolePreset, error) {
	got, err := r.s.q.GetRolePreset(ctx, tx, id)
	if err != nil {
		return rolepreset.RolePreset{}, db.TranslateError(err, rolepreset.Type(), op)
	}
	return toPreset(got), nil
}

// Lock reads the row of id and holds its lock. A purge needs a soft deleted preset.
func (r presetRows) Lock(ctx context.Context, tx pgx.Tx, id entity.RolePresetID, op errcode.Operation) (rolepreset.RolePreset, error) {
	got, err := r.s.q.LockRolePreset(ctx, tx, id)
	if err != nil {
		return rolepreset.RolePreset{}, db.TranslateError(err, rolepreset.Type(), op)
	}
	out := toPreset(sqlgen.GetRolePresetRow(got))
	if out.State != lifecycle.StateDeleted {
		return rolepreset.RolePreset{}, rolepreset.PurgeNeedsDeleted()
	}
	return out, nil
}

func (r presetRows) PurgeRow(id entity.RolePresetID) row.Purger { return purgeSpec{q: r.s.q, id: id} }

// Updatable has no check: a preset of any state may be updated.
func (presetRows) Updatable(rolepreset.RolePreset) error { return nil }

func (r presetRows) UpdateRow(id entity.RolePresetID, in rolepreset.UpdateInput) row.Updater[rolepreset.RolePreset] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (r presetRows) SoftDeleteRow(id entity.RolePresetID) row.Updater[rolepreset.RolePreset] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.SoftDelete, move: moveSoftDelete}
}

func (r presetRows) RestoreRow(id entity.RolePresetID) row.Updater[rolepreset.RolePreset] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.Restore, move: moveRestore}
}

// RequestPurgeRow is not used: a preset is purged in the request.
func (r presetRows) RequestPurgeRow(id entity.RolePresetID) row.PurgeRequester[rolepreset.RolePreset] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.Purge, move: movePurge}
}

func (presetRows) SearchOp() rbac.GlobalOp { return rolepreset.SearchOperation() }

func (r presetRows) Searcher() *search.Searcher[rolepreset.RolePreset] { return r.s.searcher }

func (r presetRows) SearchQuery(in rolepreset.SearchInput) (search.Query, error) {
	for _, o := range in.Order {
		if o.Field == rolepreset.OrderName {
			return search.Query{}, errcode.NewEntity(rolepreset.Type(), errcode.Search, errcode.InvalidInput).WithMsg("order by name is not served: no index serves it")
		}
	}
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}
