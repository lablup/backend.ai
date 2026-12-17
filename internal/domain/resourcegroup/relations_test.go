package resourcegroup_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

func domainRelation() resourcegroup.DomainRelation {
	return resourcegroup.DomainRelation{
		ScopeID:         entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())),
		ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())),
	}
}

func TestValidateRelations(t *testing.T) {
	dup := domainRelation()
	many := make([]resourcegroup.DomainRelation, resourcegroup.MaxBulkItems+1)
	for i := range many {
		many[i] = domainRelation()
	}
	cases := []struct {
		name  string
		items []resourcegroup.DomainRelation
		ok    bool
	}{
		{"none", nil, false},
		{"one", []resourcegroup.DomainRelation{dup}, true},
		{"a pair twice", []resourcegroup.DomainRelation{dup, dup}, false},
		{"the limit", many[:resourcegroup.MaxBulkItems], true},
		{"over the limit", many, false},
	}
	for _, c := range cases {
		err := resourcegroup.ValidateRelations(errcode.Create, c.items)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok = %v", c.name, err, c.ok)
		}
		if err != nil && !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: err = %v, want InvalidInput", c.name, err)
		}
	}
}

func TestRelationEnds(t *testing.T) {
	r := domainRelation()
	ends := r.Ends()
	if ends[0] != r.ScopeID.Runtime() || ends[1] != r.ResourceGroupID.Runtime() {
		t.Errorf("ends = %v", ends)
	}
}

func TestRelationOperations(t *testing.T) {
	cases := []struct {
		op   rbac.Operation
		perm rbac.Permission
		name string
		code errcode.Operation
	}{
		{resourcegroup.LinkOperation[entity.DomainKind]().Operation, rbac.PermissionCreate, "link_domain_resource_group", errcode.Create},
		{resourcegroup.UnlinkOperation[entity.ProjectKind]().Operation, rbac.PermissionSoftDelete, "unlink_project_resource_group", errcode.Purge},
		{resourcegroup.PartialBulkLinkOperation[entity.UserKind]().Operation, rbac.PermissionCreate, "partial_bulk_link_user_resource_groups", errcode.Create},
		{resourcegroup.PartialBulkUnlinkOperation[entity.DomainKind]().Operation, rbac.PermissionSoftDelete, "partial_bulk_unlink_domain_resource_groups", errcode.Purge},
		{resourcegroup.SearchRelationsOperation[entity.UserKind]().Operation, rbac.PermissionRead, "search_user_resource_groups", errcode.Search},
		{resourcegroup.LinkStorageVolumeOperation().Operation, rbac.PermissionCreate, "link_resource_group_storage_volume", errcode.Create},
		{resourcegroup.UpdateStorageVolumeOperation().Operation, rbac.PermissionUpdate, "update_resource_group_storage_volume", errcode.Update},
		{resourcegroup.EnableStorageVolumeOperation().Operation, rbac.PermissionSoftDelete, "enable_resource_group_storage_volume", errcode.Update},
		{resourcegroup.ScopedSearchOperation().Operation, rbac.PermissionRead, "search_resource_groups", errcode.Search},
		{resourcegroup.FilterRelatedOperation().Operation, rbac.PermissionRead, "filter_resource_groups", errcode.Search},
	}
	for _, c := range cases {
		if c.op.Permission != c.perm || c.op.ActionName != c.name || c.op.CodeOperation != c.code || c.op.EntityType != resourcegroup.Type() {
			t.Errorf("%s: got %+v", c.name, c.op)
		}
	}
}

func TestReplaceAssignmentsInputValidate(t *testing.T) {
	policy := entity.NewID[entity.ResourcePolicyKind](uuid.Must(uuid.NewV7()))
	item := func() resourcegroup.AssignmentItem {
		return resourcegroup.AssignmentItem{ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())), ResourcePolicyID: &policy}
	}
	dup := item()
	many := make([]resourcegroup.AssignmentItem, resourcegroup.MaxAssignments+1)
	for i := range many {
		many[i] = item()
	}
	cases := []struct {
		name  string
		items []resourcegroup.AssignmentItem
		ok    bool
	}{
		{"none removes all", nil, true},
		{"one", []resourcegroup.AssignmentItem{item()}, true},
		{"neither policy nor profile", []resourcegroup.AssignmentItem{{ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))}}, false},
		{"a resource group twice", []resourcegroup.AssignmentItem{dup, dup}, false},
		{"the limit", many[:resourcegroup.MaxAssignments], true},
		{"over the limit", many, false},
	}
	for _, c := range cases {
		err := resourcegroup.ReplaceAssignmentsInput[entity.DomainKind]{Items: c.items}.Validate()
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok = %v", c.name, err, c.ok)
		}
		if err != nil && !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: err = %v, want InvalidInput", c.name, err)
		}
	}
}

func TestReplaceAssignmentsOperationIsGlobalOnThePolicyType(t *testing.T) {
	op := resourcegroup.ReplaceAssignmentsOperation[entity.UserKind]().Operation
	if op.EntityType != (entity.ResourcePolicyKind{}).Type() || op.Permission != rbac.PermissionUpdate || op.ActionName != "replace_user_resource_group_assignments" {
		t.Errorf("op = %+v", op)
	}
}

func TestScopesKeepTheirType(t *testing.T) {
	d, p, u := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	if resourcegroup.DomainScope(entity.NewID[entity.DomainKind](d)).Runtime().UUID != d ||
		resourcegroup.ProjectScope(entity.NewID[entity.ProjectKind](p)).Runtime().UUID != p ||
		resourcegroup.UserScope(entity.NewID[entity.UserKind](u)).Runtime().UUID != u {
		t.Error("a scope changed its id")
	}
}
