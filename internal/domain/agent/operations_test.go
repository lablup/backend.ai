package agent_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Every operation the gate decides and the audit record names: the entity, the permission, the
// action name and the operation of an error.
func TestOperations(t *testing.T) {
	own, session := agent.Type(), entity.SessionKind{}.Type()
	cases := []struct {
		op     rbac.Operation
		entity entity.Type
		perm   rbac.Permission
		action string
		code   errcode.Operation
	}{
		{agent.GetOperation().Operation, own, rbac.PermissionRead, "get_agent", errcode.Read},
		{agent.BulkGetOperation().Operation, own, rbac.PermissionRead, "bulk_get_agents", errcode.Read},
		{agent.SearchOperation().Operation, own, rbac.PermissionRead, "search_agents", errcode.Search},
		{agent.ScopedSearchOperation().Operation, own, rbac.PermissionRead, "scoped_search_agents", errcode.Search},
		{agent.GroupListOperation().Operation, own, rbac.PermissionRead, "list_resource_group_agents", errcode.Search},
		{agent.AggregateOperation().Operation, own, rbac.PermissionRead, "aggregate_agents", errcode.Search},
		{agent.UpdateOperation().Operation, own, rbac.PermissionUpdate, "update_agent", errcode.Update},
		{agent.MoveOperation().Operation, own, rbac.PermissionUpdate, "move_agent", errcode.Update},
		{agent.MoveInGroupOperation().Operation, own, rbac.PermissionCreate, "move_agent_into_group", errcode.Update},
		{agent.PurgeOperation().Operation, own, rbac.PermissionHardDelete, "purge_agent", errcode.Purge},
		{agent.PartialBulkUpdateOperation().Operation, own, rbac.PermissionUpdate, "partial_bulk_update_agents", errcode.Update},
		{agent.PartialBulkPurgeOperation().Operation, own, rbac.PermissionHardDelete, "partial_bulk_purge_agents", errcode.Purge},
		{agent.InstalledImagesOperation().Operation, own, rbac.PermissionRead, "list_agent_installed_images", errcode.Search},
		{agent.PurgeImagesOperation().Operation, own, rbac.PermissionUpdate, "purge_agent_images", errcode.Update},
		{agent.SearchSessionsOperation().Operation, session, rbac.PermissionRead, "search_sessions_of_agent", errcode.Search},
		{agent.RelatedSessionsOperation().Operation, session, rbac.PermissionRead, "filter_agents_by_sessions", errcode.Search},
		{agent.ListDeviceSessionsOperation().Operation, own, rbac.PermissionRead, "list_agent_device_sessions", errcode.Search},
		{agent.ResourceSearchOperation().Operation, own, rbac.PermissionRead, "search_agent_resources", errcode.Search},
		{agent.ResourceScopedSearchOperation().Operation, own, rbac.PermissionRead, "scoped_search_agent_resources", errcode.Search},
		{agent.ResourceScopedGroupOperation().Operation, own, rbac.PermissionRead, "scoped_aggregate_agent_resources", errcode.Search},
		{agent.SearchNodeDevicesOperation().Operation, own, rbac.PermissionRead, "search_agent_devices", errcode.Search},
		{agent.KernelDeviceAgentsOperation().Operation, own, rbac.PermissionRead, "read_kernel_device_agents", errcode.Read},
		{agent.BulkGetNodeDevicesOperation().Operation, own, rbac.PermissionRead, "bulk_get_agent_devices", errcode.Read},
	}
	for _, c := range cases {
		want := rbac.Operation{EntityType: c.entity, Permission: c.perm, ActionName: c.action, CodeOperation: c.code}
		if c.op != want {
			t.Errorf("%s: got %+v, want %+v", c.action, c.op, want)
		}
	}
}
