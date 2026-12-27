package resourcegroupstore_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/domain/session"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	resourcegroupstore "github.com/lablup/backend.ai/internal/store/api/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// sessionSeed is a session to insert.
type sessionSeed struct {
	name    string
	tier    int
	group   resourcegroup.ResourceGroup
	project entity.ProjectID
}

// sessionIn inserts a session of the project in the resource group and puts it in the
// permission graph under the project, as the create of a session does.
func (e *env) sessionIn(t *testing.T, g sessionSeed) entity.SessionID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			VALUES ($1, $2, 'interactive', $3, 1, $4, $5, 'running', 'strict', '{}', 'running', now(), now())`, id, g.name, g.tier, g.group.ID.UUID(), g.project.UUID()); err != nil {
			return err
		}
		return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.SessionKind](id).Runtime(), []entity.RuntimeID{g.project.Runtime()})
	})
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.SessionKind](id)
}

func idsOf(list resourcegroup.SessionList) []entity.SessionID { return list.Page.Items }

// A user reads the sessions of the projects whose role it holds only: the page and the total
// count the sessions of the resource group that the user may read, not the sessions of the
// other projects that use the group.
func TestListSessionsCountsTheSessionsTheUserMayRead(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "shared-by-projects")
	a, b := e.addProject(t), e.addProject(t)
	for _, p := range []entity.ProjectID{a, b} {
		if _, err := e.store.Projects().Link(e.admin, resourcegroup.ProjectRelation{ScopeID: p, ResourceGroupID: rg.ID}); err != nil {
			t.Fatal(err)
		}
	}
	a1, a2 := e.sessionIn(t, sessionSeed{"a1", 0, rg, a}), e.sessionIn(t, sessionSeed{"a2", 0, rg, a})
	b1 := e.sessionIn(t, sessionSeed{"b1", 0, rg, b})
	user := e.addUserID(t)
	project := entity.ProjectKind{}.Type()
	e.userWithRole(t, user.UUID(), roleGrant{ScopeType: project, ScopeID: a.UUID(), On: resourcegroup.Type(), Perm: rbac.PermissionRead})
	ctx := e.userWithRole(t, user.UUID(), roleGrant{ScopeType: project, ScopeID: a.UUID(), On: entity.SessionKind{}.Type(), Perm: rbac.PermissionRead})
	in := resourcegroupstore.SessionListInput{ResourceGroups: []entity.ResourceGroupID{rg.ID}}

	got, err := e.store.ListSessions(ctx, in)
	if err != nil || len(got.Failed) != 0 || len(got.Successes) != 1 {
		t.Fatalf("ListSessions() = %+v, %v", got, err)
	}
	items := idsOf(got.Successes[0])
	if got.Successes[0].Page.Total != 2 || len(items) != 2 || !slices.Contains(items, a1) || !slices.Contains(items, a2) || slices.Contains(items, b1) {
		t.Errorf("a member of project A = %+v, want the two sessions of A and a total of 2", got.Successes[0])
	}
	all, err := e.store.ListSessions(e.admin, in)
	if err != nil || len(all.Successes) != 1 || all.Successes[0].Page.Total != 3 {
		t.Errorf("a superadmin = %+v, %v, want the three sessions", all, err)
	}
}

// A resource group the user may not read is in Failed, and a session the user may read in a
// group it may not read is not listed.
func TestListSessionsFailsAResourceGroupTheUserMayNotRead(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "unreadable")
	p := e.addProject(t)
	e.sessionIn(t, sessionSeed{"s", 0, rg, p})
	user := e.addUserID(t)
	ctx := e.userWithRole(t, user.UUID(), roleGrant{ScopeType: entity.ProjectKind{}.Type(), ScopeID: p.UUID(), On: entity.SessionKind{}.Type(), Perm: rbac.PermissionRead})
	got, err := e.store.ListSessions(ctx, resourcegroupstore.SessionListInput{ResourceGroups: []entity.ResourceGroupID{rg.ID}})
	if err != nil || len(got.Successes) != 0 || len(got.Failed) != 1 || !errors.Is(got.Failed[0].Err, errcode.Forbidden) {
		t.Errorf("ListSessions() = %+v, %v, want the group forbidden", got, err)
	}
}

// The filter, the order and the page apply to each resource group on its own, and a filter on
// the id of another resource group leaves the page empty.
func TestListSessionsAppliesTheFilterOrderAndPageToEachResourceGroup(t *testing.T) {
	e := newEnv(t)
	one, two := e.create(t, "list-one"), e.create(t, "list-two")
	p := e.addProject(t)
	for _, rg := range []resourcegroup.ResourceGroup{one, two} {
		e.sessionIn(t, sessionSeed{"keep-1", 1, rg, p})
		e.sessionIn(t, sessionSeed{"keep-2", 2, rg, p})
		e.sessionIn(t, sessionSeed{"other", 3, rg, p})
	}
	name := "keep-"
	limit := 1
	got, err := e.store.ListSessions(e.admin, resourcegroupstore.SessionListInput{
		ResourceGroups: []entity.ResourceGroupID{one.ID, two.ID},
		Filter:         session.Filter{Name: &query.StringFilter{StartsWith: &name}},
		Order:          []query.Order[session.OrderField]{{Field: session.OrderName, Direction: query.Desc}},
		Page:           query.Page{Limit: &limit},
	})
	if err != nil || len(got.Successes) != 2 {
		t.Fatalf("ListSessions() = %+v, %v", got, err)
	}
	for _, l := range got.Successes {
		if l.Page.Total != 2 || len(l.Page.Items) != 1 {
			t.Errorf("the page of %s = %+v, want one of two", l.ResourceGroupID, l.Page)
		}
	}
	elsewhere := two.ID.UUID()
	got, err = e.store.ListSessions(e.admin, resourcegroupstore.SessionListInput{
		ResourceGroups: []entity.ResourceGroupID{one.ID},
		Filter:         session.Filter{ResourceGroupID: &query.UUIDFilter{Equals: &elsewhere}},
	})
	if err != nil || len(got.Successes) != 1 || got.Successes[0].Page.Total != 0 || len(got.Successes[0].Page.Items) != 0 {
		t.Errorf("a filter on another resource group = %+v, %v, want an empty page", got, err)
	}
}

// Each resource group of one request lists the sessions of its own that Gate.Bulk allows the
// user, with its own pages and total.
func TestResourceGroupSessionsAreThoseTheBulkDecisionAllows(t *testing.T) {
	e := newEnv(t)
	groups := []resourcegroup.ResourceGroup{e.create(t, "listed-one"), e.create(t, "listed-two")}
	other := e.create(t, "not-listed")
	newSession := func(rg resourcegroup.ResourceGroup, project entity.ProjectID) entity.SessionID {
		return e.sessionIn(t, sessionSeed{"s-" + uuid.Must(uuid.NewV7()).String(), 0, rg, project})
	}
	ids := []entity.ResourceGroupID{groups[0].ID, groups[1].ID}
	sessionstoretest.ListContrast{
		Op:      resourcegroup.ListSessionsOperation(),
		Parents: []entity.RuntimeID{ids[0].Runtime(), ids[1].Runtime()},
		NewSession: func(parent int, project entity.ProjectID) entity.SessionID {
			return newSession(groups[parent], project)
		},
		NewOtherSession: func(project entity.ProjectID) { newSession(other, project) },
		List: func(pool *pgxpool.Pool) sessionstoretest.PageList {
			singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
			if err != nil {
				t.Fatal(err)
			}
			store := buildStore(t, pool, storeParts{singletons: singletons, audit: &recorder{}, wakeup: dropWake{}})
			return func(ctx context.Context, page query.Page) ([]sessionstoretest.ListedPage, error) {
				res, err := store.ListSessions(ctx, resourcegroupstore.SessionListInput{ResourceGroups: ids, Page: page})
				var out []sessionstoretest.ListedPage
				for _, l := range res.Successes {
					out = append(out, sessionstoretest.ListedPage{IDs: l.Page.Items, Total: l.Page.Total})
				}
				return out, err
			}
		},
	}.Run(sessionstoretest.NewFixture(t, e.pool))
}

func TestListSessionsOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	spec, orders := resourcegroupstore.SessionSpecOf(declaringStore(t, pool))
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}
