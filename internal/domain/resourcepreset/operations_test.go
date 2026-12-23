package resourcepreset_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
)

// Every operation the gate decides and the audit record names: the entity, the permission, the
// action name and the operation of an error.
func TestOperations(t *testing.T) {
	own := resourcepreset.Type()
	cases := []struct {
		op     rbac.Operation
		entity entity.Type
		perm   rbac.Permission
		action string
		code   errcode.Operation
	}{
		{resourcepreset.CreateOperation().Operation, own, rbac.PermissionCreate, "create_resource_preset", errcode.Create},
		{resourcepreset.GetOperation().Operation, own, rbac.PermissionRead, "get_resource_preset", errcode.Read},
		{resourcepreset.BulkGetOperation().Operation, own, rbac.PermissionRead, "bulk_get_resource_presets", errcode.Read},
		{resourcepreset.SearchOperation().Operation, own, rbac.PermissionRead, "search_resource_presets", errcode.Search},
		{resourcepreset.UpdateOperation().Operation, own, rbac.PermissionUpdate, "update_resource_preset", errcode.Update},
		{resourcepreset.PurgeOperation().Operation, own, rbac.PermissionHardDelete, "purge_resource_preset", errcode.Purge},
		{resourcepreset.PartialBulkUpdateOperation().Operation, own, rbac.PermissionUpdate, "partial_bulk_update_resource_presets", errcode.Update},
		{resourcepreset.PartialBulkPurgeOperation().Operation, own, rbac.PermissionHardDelete, "partial_bulk_purge_resource_presets", errcode.Purge},
		{resourcepreset.CreateInGroupOperation().Operation, own, rbac.PermissionCreate, "create_resource_preset_in_group", errcode.Create},
		{resourcepreset.AggregateOperation().Operation, own, rbac.PermissionRead, "aggregate_resource_presets", errcode.Search},
		{resourcepreset.ScopedSearchOperation().Operation, own, rbac.PermissionRead, "scoped_search_resource_presets", errcode.Search},
		{resourcepreset.PublicSearchOperation().Operation, own, rbac.PermissionRead, "public_search_resource_presets", errcode.Search},
		{resourcepreset.GroupListOperation().Operation, own, rbac.PermissionRead, "list_resource_group_presets", errcode.Search},
		{resourcepreset.MoveOperation().Operation, own, rbac.PermissionUpdate, "move_resource_preset", errcode.Update},
	}
	for _, c := range cases {
		want := rbac.Operation{EntityType: c.entity, Permission: c.perm, ActionName: c.action, CodeOperation: c.code}
		if c.op != want {
			t.Errorf("%s: got %+v, want %+v", c.action, c.op, want)
		}
	}
}
