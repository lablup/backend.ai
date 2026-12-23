package idlechecker_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Every operation the gate decides and the audit record names: the entity, the permission, the
// action name and the operation of an error.
func TestOperations(t *testing.T) {
	own, session := idlechecker.Type(), entity.SessionKind{}.Type()
	type opCase struct {
		op     rbac.Operation
		entity entity.Type
		perm   rbac.Permission
		action string
		code   errcode.Operation
	}
	cases := []opCase{
		{idlechecker.CreateOperation().Operation, own, rbac.PermissionCreate, "create_idle_checker", errcode.Create},
		{idlechecker.GetOperation().Operation, own, rbac.PermissionRead, "get_idle_checker", errcode.Read},
		{idlechecker.BulkGetOperation().Operation, own, rbac.PermissionRead, "bulk_get_idle_checkers", errcode.Read},
		{idlechecker.SearchOperation().Operation, own, rbac.PermissionRead, "search_idle_checkers", errcode.Search},
		{idlechecker.UpdateOperation().Operation, own, rbac.PermissionUpdate, "update_idle_checker", errcode.Update},
		{idlechecker.PurgeOperation().Operation, own, rbac.PermissionHardDelete, "purge_idle_checker", errcode.Purge},
		{idlechecker.PartialBulkUpdateOperation().Operation, own, rbac.PermissionUpdate, "partial_bulk_update_idle_checkers", errcode.Update},
		{idlechecker.PartialBulkPurgeOperation().Operation, own, rbac.PermissionHardDelete, "partial_bulk_purge_idle_checkers", errcode.Purge},
		{idlechecker.ScopeListOperation().Operation, own, rbac.PermissionRead, "list_scope_idle_checkers", errcode.Search},
		{idlechecker.ListSessionChecksOperation().Operation, session, rbac.PermissionRead, "list_session_idle_checks", errcode.Search},
		{idlechecker.ExcludeSessionChecksOperation().Operation, session, rbac.PermissionUpdate, "partial_bulk_exclude_session_idle_checks", errcode.Update},
		{idlechecker.IncludeSessionChecksOperation().Operation, session, rbac.PermissionUpdate, "partial_bulk_include_session_idle_checks", errcode.Update},
	}
	// The operations on a binding ask the scope, the link the idle checker.
	for _, st := range idlechecker.ScopeTypes() {
		scope, s := st.EntityType(), string(st)
		cases = append(cases, []opCase{
			{idlechecker.LinkOperation(st).Operation, own, rbac.PermissionCreate, "link_" + s + "_idle_checker", errcode.Create},
			{idlechecker.UnlinkOperation(st).Operation, scope, rbac.PermissionSoftDelete, "unlink_" + s + "_idle_checker", errcode.Purge},
			{idlechecker.EnableOperation(st).Operation, scope, rbac.PermissionSoftDelete, "enable_" + s + "_idle_checker", errcode.Update},
			{idlechecker.DisableOperation(st).Operation, scope, rbac.PermissionSoftDelete, "disable_" + s + "_idle_checker", errcode.Update},
			{idlechecker.PartialBulkUnlinkOperation(st).Operation, scope, rbac.PermissionSoftDelete, "partial_bulk_unlink_" + s + "_idle_checkers", errcode.Purge},
			{idlechecker.PartialBulkEnableOperation(st).Operation, scope, rbac.PermissionSoftDelete, "partial_bulk_enable_" + s + "_idle_checkers", errcode.Update},
			{idlechecker.PartialBulkDisableOperation(st).Operation, scope, rbac.PermissionSoftDelete, "partial_bulk_disable_" + s + "_idle_checkers", errcode.Update},
		}...)
	}
	for _, c := range cases {
		want := rbac.Operation{EntityType: c.entity, Permission: c.perm, ActionName: c.action, CodeOperation: c.code}
		if c.op != want {
			t.Errorf("%s: got %+v, want %+v", c.action, c.op, want)
		}
	}
}
