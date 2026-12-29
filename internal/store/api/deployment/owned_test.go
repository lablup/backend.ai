package deploymentstore_test

import (
	"context"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ownedSetup is a generic deployment and one a model deployment owns, in the project.
type ownedSetup struct {
	generic, owned entity.DeploymentID
}

func (e *env) ownedSetup(t *testing.T) ownedSetup {
	t.Helper()
	s := ownedSetup{generic: e.insert(t, fixture{name: "generic"}), owned: e.insert(t, fixture{name: "owned"})}
	e.exec(t, `UPDATE deployments SET managed_by = 'model_deployment' WHERE id = $1`, s.owned.UUID())
	e.exec(t, `INSERT INTO model_deployments (id) VALUES ($1)`, s.owned.UUID())
	project := entity.NewID[entity.ProjectKind](e.project).Runtime()
	e.provisionIn(t, s.generic.Runtime(), project)
	e.provisionIn(t, s.owned.Runtime(), project)
	return s
}

// projectUser is a user that holds every bit of the types in the project.
func (e *env) projectUser(t *testing.T, types ...entity.Type) context.Context {
	t.Helper()
	grants := []roleGrant{}
	for _, typ := range types {
		for _, p := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionSoftDelete, rbac.PermissionHardDelete} {
			grants = append(grants, roleGrant{ScopeType: entity.ProjectKind{}.Type(), ScopeID: e.project, On: typ, Perm: p})
		}
	}
	return e.userWithRole(t, e.newUser(t), grants...)
}

func names(items []deployment.Deployment) []string {
	out := make([]string, len(items))
	for i, d := range items {
		out[i] = d.Name
	}
	slices.Sort(out)
	return out
}

// searchNames lists the names a scoped search of the project returns, and checks that the
// aggregate counts the same rows.
func (e *env) searchNames(t *testing.T, ctx context.Context) []string {
	t.Helper()
	scope := deployment.Scope{Projects: []entity.ProjectID{entity.NewID[entity.ProjectKind](e.project)}}
	res, err := e.store.ScopedSearch(ctx, scope, deployment.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	agg, err := e.store.ScopedAggregate(ctx, []deployment.Scope{scope}, deployment.AggregateInput{})
	if err != nil || agg[0].Err != nil {
		t.Fatalf("aggregate = %v, %v", agg, err)
	}
	if agg[0].Result.Total.Count != res.Total || res.Total != len(res.Items) {
		t.Fatalf("total = %d, aggregate %d, items %d", res.Total, agg[0].Result.Total.Count, len(res.Items))
	}
	return names(res.Items)
}

// A deployment a model deployment owns is decided by the permission on deployment, as one
// nothing owns: a list shows both, and the owner still refuses the changes of its own.
func TestAnOwnedDeploymentIsDecidedAsADeployment(t *testing.T) {
	e := newEnv(t)
	s := e.ownedSetup(t)
	user := e.projectUser(t, deployment.Type())
	for _, id := range []entity.DeploymentID{s.generic, s.owned} {
		if _, err := e.store.Get(user, id); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.searchNames(t, user); !slices.Equal(got, []string{"generic", "owned"}) {
		t.Fatalf("names = %v", got)
	}
	_, err := e.store.Update(user, s.owned, deployment.UpdateInput{Name: patch.Set("renamed")})
	wantKind(t, err, errcode.Conflict)
	if _, err := e.store.Update(user, s.owned, deployment.UpdateInput{ReplicaCount: patch.Set(int32(2))}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Terminate(user, s.owned, deployment.TerminateInput{}); err != nil {
		t.Fatal(err)
	}

	_, err = e.store.ScopedSearch(e.projectUser(t), deployment.Scope{Projects: []entity.ProjectID{entity.NewID[entity.ProjectKind](e.project)}}, deployment.SearchInput{})
	wantKind(t, err, errcode.Forbidden)
}

func TestSearchByManagedBy(t *testing.T) {
	e := newEnv(t)
	e.ownedSetup(t)
	manager := deployment.ManagerModelDeployment
	cases := []struct {
		name   string
		filter query.EnumFilter[deployment.Manager]
		want   []string
	}{
		{"equals", query.EnumFilter[deployment.Manager]{Equals: &manager}, []string{"owned"}},
		{"in", query.EnumFilter[deployment.Manager]{In: []deployment.Manager{manager}}, []string{"owned"}},
		{"not equals", query.EnumFilter[deployment.Manager]{NotEquals: &manager}, []string{"generic"}},
		{"not in", query.EnumFilter[deployment.Manager]{NotIn: []deployment.Manager{manager}}, []string{"generic"}},
	}
	for _, c := range cases {
		res, err := e.store.GlobalSearch(e.admin, deployment.SearchInput{Filter: deployment.Filter{ManagedBy: &c.filter}})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := names(res.Items); !slices.Equal(got, c.want) {
			t.Errorf("%s: names = %v, want %v", c.name, got, c.want)
		}
	}
}
