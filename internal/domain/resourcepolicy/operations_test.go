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
