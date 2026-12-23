package resourcepolicy_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
)

// The operations of the relation filters ask READ of the related entity, not of the policy.
func TestFilterOperations(t *testing.T) {
	cases := []struct {
		op     rbac.Operation
		entity entity.Type
		name   string
	}{
		{resourcepolicy.FilterByUsersOperation().Operation, entity.UserKind{}.Type(), "filter_resource_policies_by_users"},
		{resourcepolicy.FilterByProjectsOperation().Operation, entity.ProjectKind{}.Type(), "filter_resource_policies_by_projects"},
		{resourcepolicy.FilterByDomainsOperation().Operation, entity.DomainKind{}.Type(), "filter_resource_policies_by_domains"},
	}
	for _, c := range cases {
		if c.op.EntityType != c.entity || c.op.Permission != rbac.PermissionRead || c.op.ActionName != c.name || c.op.CodeOperation != errcode.Search {
			t.Errorf("%s: got %+v", c.name, c.op)
		}
	}
}

// Every operation the gate decides and the audit record names: the entity, the permission, the
// action name and the operation of an error.
func TestOperations(t *testing.T) {
	own := resourcepolicy.Type()
	cases := []struct {
		op     rbac.Operation
		entity entity.Type
		perm   rbac.Permission
		action string
		code   errcode.Operation
	}{
		{resourcepolicy.CreateOperation().Operation, own, rbac.PermissionCreate, "create_resource_policy", errcode.Create},
		{resourcepolicy.GetOperation().Operation, own, rbac.PermissionRead, "get_resource_policy", errcode.Read},
		{resourcepolicy.BulkGetOperation().Operation, own, rbac.PermissionRead, "bulk_get_resource_policies", errcode.Read},
		{resourcepolicy.SearchOperation().Operation, own, rbac.PermissionRead, "search_resource_policies", errcode.Search},
		{resourcepolicy.UpdateOperation().Operation, own, rbac.PermissionUpdate, "update_resource_policy", errcode.Update},
		{resourcepolicy.PurgeOperation().Operation, own, rbac.PermissionHardDelete, "purge_resource_policy", errcode.Purge},
		{resourcepolicy.PartialBulkUpdateOperation().Operation, own, rbac.PermissionUpdate, "partial_bulk_update_resource_policies", errcode.Update},
		{resourcepolicy.PartialBulkPurgeOperation().Operation, own, rbac.PermissionHardDelete, "partial_bulk_purge_resource_policies", errcode.Purge},
		{resourcepolicy.AggregateOperation().Operation, own, rbac.PermissionRead, "aggregate_resource_policies", errcode.Search},
		{resourcepolicy.ScopedSearchOperation().Operation, own, rbac.PermissionRead, "scoped_search_resource_policies", errcode.Search},
		{resourcepolicy.SetDefaultOperation().Operation, own, rbac.PermissionUpdate, "set_resource_policy_default", errcode.Update},
	}
	for _, c := range cases {
		want := rbac.Operation{EntityType: c.entity, Permission: c.perm, ActionName: c.action, CodeOperation: c.code}
		if c.op != want {
			t.Errorf("%s: got %+v, want %+v", c.action, c.op, want)
		}
	}
}
