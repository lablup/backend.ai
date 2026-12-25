package resourcegroup_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// Every operation the gate decides and the audit record names: the entity, the permission, the
// action name and the operation of an error. TestRelationOperations holds the other generic
// operations of a relation.
func TestOperations(t *testing.T) {
	own := resourcegroup.Type()
	environment := entity.ExecutionEnvironmentKind{}.Type()
	policy, profile := entity.ResourcePolicyKind{}.Type(), entity.SessionProfileKind{}.Type()
	cases := []struct {
		op     rbac.Operation
		entity entity.Type
		perm   rbac.Permission
		action string
		code   errcode.Operation
	}{
		{resourcegroup.CreateOperation().Operation, own, rbac.PermissionCreate, "create_resource_group", errcode.Create},
		{resourcegroup.GetOperation().Operation, own, rbac.PermissionRead, "get_resource_group", errcode.Read},
		{resourcegroup.BulkGetOperation().Operation, own, rbac.PermissionRead, "bulk_get_resource_groups", errcode.Read},
		{resourcegroup.SearchOperation().Operation, own, rbac.PermissionRead, "search_resource_groups", errcode.Search},
		{resourcegroup.AggregateOperation().Operation, own, rbac.PermissionRead, "aggregate_resource_groups", errcode.Search},
		{resourcegroup.FilterRelatedOperation().Operation, own, rbac.PermissionRead, "filter_resource_groups", errcode.Search},
		{resourcegroup.UpdateOperation().Operation, own, rbac.PermissionUpdate, "update_resource_group", errcode.Update},
		{resourcegroup.ChangeProfileOperation().Operation, own, rbac.PermissionUpdate, "change_resource_group_profile", errcode.Update},
		{resourcegroup.PurgeOperation().Operation, own, rbac.PermissionHardDelete, "purge_resource_group", errcode.Purge},
		{resourcegroup.PartialBulkUpdateOperation().Operation, own, rbac.PermissionUpdate, "partial_bulk_update_resource_groups", errcode.Update},
		{resourcegroup.PartialBulkPurgeOperation().Operation, own, rbac.PermissionHardDelete, "partial_bulk_purge_resource_groups", errcode.Purge},
		{resourcegroup.ClusterReadOperation(errcode.Create).Operation, environment, rbac.PermissionRead, "read_execution_environment_for_resource_group", errcode.Create},
		{resourcegroup.ClusterReadOperation(errcode.Update).Operation, environment, rbac.PermissionRead, "read_execution_environment_for_resource_group", errcode.Update},
		{resourcegroup.InfoOperation().Operation, own, rbac.PermissionRead, "get_resource_group_info", errcode.Read},
		{resourcegroup.ScopedSearchOperation().Operation, own, rbac.PermissionRead, "search_resource_groups", errcode.Search},
		{resourcegroup.ListSessionsOperation().Operation, own, rbac.PermissionRead, "list_resource_group_sessions", errcode.Search},
		{resourcegroup.LinkStorageVolumeOperation().Operation, own, rbac.PermissionCreate, "link_resource_group_storage_volume", errcode.Create},
		{resourcegroup.UnlinkStorageVolumeOperation().Operation, own, rbac.PermissionSoftDelete, "unlink_resource_group_storage_volume", errcode.Purge},
		{resourcegroup.UpdateStorageVolumeOperation().Operation, own, rbac.PermissionUpdate, "update_resource_group_storage_volume", errcode.Update},
		{resourcegroup.EnableStorageVolumeOperation().Operation, own, rbac.PermissionSoftDelete, "enable_resource_group_storage_volume", errcode.Update},
		{resourcegroup.DisableStorageVolumeOperation().Operation, own, rbac.PermissionSoftDelete, "disable_resource_group_storage_volume", errcode.Update},
		{resourcegroup.BulkGetStorageVolumesOperation().Operation, own, rbac.PermissionRead, "bulk_get_resource_group_storage_volumes", errcode.Read},
		{resourcegroup.SearchStorageVolumesOperation().Operation, own, rbac.PermissionRead, "search_resource_group_storage_volumes", errcode.Search},
		{resourcegroup.ListStorageVolumesOperation().Operation, own, rbac.PermissionRead, "list_resource_group_storage_volumes", errcode.Search},
		{resourcegroup.BulkGetRelationsOperation[entity.ProjectKind]().Operation, own, rbac.PermissionRead, "bulk_get_project_resource_groups", errcode.Read},
		{resourcegroup.ListRelationsOperation[entity.DomainKind]().Operation, own, rbac.PermissionRead, "list_domain_resource_groups", errcode.Search},
		{resourcegroup.ReplaceAssignmentsOperation[entity.UserKind]().Operation, policy, rbac.PermissionUpdate, "replace_user_resource_group_assignments", errcode.Update},
		{resourcegroup.ReplaceSessionProfileOperation[entity.ProjectKind]().Operation, profile, rbac.PermissionUpdate, "replace_project_resource_group_assignments_with_session_profile", errcode.Update},
	}
	for _, c := range cases {
		want := rbac.Operation{EntityType: c.entity, Permission: c.perm, ActionName: c.action, CodeOperation: c.code}
		if c.op != want {
			t.Errorf("%s: got %+v, want %+v", c.action, c.op, want)
		}
	}
}
