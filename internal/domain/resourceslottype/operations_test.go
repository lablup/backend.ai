package resourceslottype_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
)

// Every operation the gate decides and the audit record names: the entity, the permission, the
// action name and the operation of an error.
func TestOperations(t *testing.T) {
	own := resourceslottype.Type()
	cases := []struct {
		op     rbac.Operation
		entity entity.Type
		perm   rbac.Permission
		action string
		code   errcode.Operation
	}{
		{resourceslottype.CreateOperation().Operation, own, rbac.PermissionCreate, "create_resource_slot_type", errcode.Create},
		{resourceslottype.GetOperation().Operation, own, rbac.PermissionRead, "get_resource_slot_type", errcode.Read},
		{resourceslottype.BulkGetOperation().Operation, own, rbac.PermissionRead, "bulk_get_resource_slot_types", errcode.Read},
		{resourceslottype.SearchOperation().Operation, own, rbac.PermissionRead, "search_resource_slot_types", errcode.Search},
		{resourceslottype.UpdateOperation().Operation, own, rbac.PermissionUpdate, "update_resource_slot_type", errcode.Update},
		{resourceslottype.PurgeOperation().Operation, own, rbac.PermissionHardDelete, "purge_resource_slot_type", errcode.Purge},
		{resourceslottype.PartialBulkUpdateOperation().Operation, own, rbac.PermissionUpdate, "partial_bulk_update_resource_slot_types", errcode.Update},
		{resourceslottype.PartialBulkPurgeOperation().Operation, own, rbac.PermissionHardDelete, "partial_bulk_purge_resource_slot_types", errcode.Purge},
		{resourceslottype.AggregateOperation().Operation, own, rbac.PermissionRead, "aggregate_resource_slot_types", errcode.Search},
		{resourceslottype.PublicSearchOperation().Operation, own, rbac.PermissionRead, "public_search_resource_slot_types", errcode.Search},
	}
	for _, c := range cases {
		want := rbac.Operation{EntityType: c.entity, Permission: c.perm, ActionName: c.action, CodeOperation: c.code}
		if c.op != want {
			t.Errorf("%s: got %+v, want %+v", c.action, c.op, want)
		}
	}
}
