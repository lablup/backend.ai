package deploymentstore_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// models creates a model deployment of each name in the project, whose current revision is the
// first one, and returns their ids in the order of names. Each has a model folder of its own.
func (e *env) models(t *testing.T, names ...string) ([]entity.DeploymentID, []entity.VFolderID) {
	t.Helper()
	base := e.modelInput(t)
	var ids []entity.DeploymentID
	var folders []entity.VFolderID
	for _, name := range names {
		in := base
		in.Name = name
		folder := e.modelFolder(t)
		in.Revision = e.revisionInput(t, e.image(t), folder)
		d, err := e.store.CreateModel(e.admin, in, noFile())
		if err != nil {
			t.Fatal(err)
		}
		e.exec(t, `UPDATE replica_groups g SET current_revision_id = d.id FROM deployment_revisions d
			WHERE g.deployment_id = $1 AND d.deployment_id = $1`, d.ID.UUID())
		ids, folders = append(ids, entity.NewID[entity.DeploymentKind](d.ID.UUID())), append(folders, folder)
	}
	return ids, folders
}

func (e *env) projectScope() deployment.Scope {
	return deployment.Scope{Projects: []entity.ProjectID{entity.NewID[entity.ProjectKind](e.project)}}
}

// modelNames returns the names of the deployments of the model deployments, in their order.
func (e *env) modelNames(t *testing.T, items []deployment.ModelDeployment) []string {
	t.Helper()
	out := make([]string, len(items))
	for i, m := range items {
		if err := e.pool.QueryRow(t.Context(), `SELECT name FROM deployments WHERE id = $1`, m.ID.UUID()).Scan(&out[i]); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// searchModels lists the names a scoped search of the project returns in the order asked, and
// checks that the aggregate of the same filter counts the same rows.
func (e *env) searchModels(t *testing.T, ctx context.Context, in deployment.ModelSearchInput) []string {
	t.Helper()
	res, err := e.store.ScopedSearchModels(ctx, e.projectScope(), in)
	if err != nil {
		t.Fatal(err)
	}
	agg, err := e.store.ScopedAggregateModels(ctx, []deployment.Scope{e.projectScope()}, deployment.ModelAggregateInput{Filter: in.Filter})
	if err != nil || agg[0].Err != nil {
		t.Fatalf("aggregate = %v, %v", agg, err)
	}
	if agg[0].Result.Total.Count != res.Total {
		t.Fatalf("total = %d, aggregate %d", res.Total, agg[0].Result.Total.Count)
	}
	return e.modelNames(t, res.Items)
}

func TestSearchModelsFiltersOrdersAndPages(t *testing.T) {
	e := newEnv(t)
	ids, folders := e.models(t, "a", "b", "c")
	// A generic deployment and one with managed_by and no model_deployments row are no model deployments.
	e.insert(t, fixture{name: "generic"})
	e.exec(t, `UPDATE deployments SET managed_by = 'model_deployment' WHERE id = $1`, e.insert(t, fixture{name: "no-row"}).UUID())

	newest := []string{"c", "b", "a"}
	if got := e.searchModels(t, e.admin, deployment.ModelSearchInput{}); !slices.Equal(got, newest) {
		t.Fatalf("default order = %v", got)
	}
	byName := []query.Order[deployment.OrderField]{{Field: deployment.OrderName, Direction: query.Asc}}
	res, err := e.store.ScopedSearchModels(e.admin, e.projectScope(), deployment.ModelSearchInput{Order: byName, Page: query.Page{Limit: new(2), Offset: new(1)}})
	if err != nil || res.Total != 3 || !slices.Equal(e.modelNames(t, res.Items), []string{"b", "c"}) {
		t.Fatalf("page = %+v, %v", res, err)
	}
	// An item of a page is what a single read answers.
	one, err := e.store.GetModel(e.admin, res.Items[0].ID)
	if err != nil || one.CurrentRevisionID == nil || one.DesiredState == "" || !reflect.DeepEqual(res.Items[0], one) {
		t.Fatalf("page item = %+v, single read = %+v, %v", res.Items[0], one, err)
	}

	name := query.StringFilter{Equals: new("a")}
	folder := query.UUIDFilter{Equals: new(folders[1].UUID())}
	variant := query.UUIDFilter{Equals: new(e.variant)}
	entityID := query.UUIDFilter{Equals: new(ids[2].UUID())}
	revision := func(f deployment.ModelRevisionFilter) *query.Relation[deployment.ModelRevisionFilter] {
		return &query.Relation[deployment.ModelRevisionFilter]{Some: &f}
	}
	for _, c := range []struct {
		name   string
		filter deployment.ModelFilter
		want   []string
	}{
		{"id", deployment.ModelFilter{EntityID: &entityID}, []string{"c"}},
		{"name", deployment.ModelFilter{Deployment: deployment.Filter{Name: &name}}, []string{"a"}},
		{"not name", deployment.ModelFilter{Not: []deployment.ModelFilter{{Deployment: deployment.Filter{Name: &name}}}}, []string{"c", "b"}},
		{"name or id", deployment.ModelFilter{Or: []deployment.ModelFilter{{Deployment: deployment.Filter{Name: &name}}, {EntityID: &entityID}}}, []string{"c", "a"}},
		{"model folder", deployment.ModelFilter{CurrentRevision: revision(deployment.ModelRevisionFilter{ModelVFolderID: &folder})}, []string{"b"}},
		{"runtime variant", deployment.ModelFilter{CurrentRevision: revision(deployment.ModelRevisionFilter{RuntimeVariantID: &variant})}, newest},
		{"no current revision", deployment.ModelFilter{CurrentRevision: &query.Relation[deployment.ModelRevisionFilter]{Exists: new(false)}}, []string{}},
	} {
		if got := e.searchModels(t, e.admin, deployment.ModelSearchInput{Filter: c.filter}); !slices.Equal(got, c.want) {
			t.Errorf("%s: names = %v, want %v", c.name, got, c.want)
		}
	}

	groupBy := []query.Group[deployment.GroupField]{{Field: deployment.GroupByState}, {Field: deployment.GroupByStrategy}}
	agg, err := e.store.GlobalAggregateModels(e.admin, deployment.ModelAggregateInput{GroupBy: groupBy})
	if err != nil || agg.Total.Count != 3 || len(agg.Groups) != 1 || agg.Groups[0].Values.Count != 3 {
		t.Fatalf("aggregate = %+v, %v", agg, err)
	}
}

func TestSearchModelsPermissions(t *testing.T) {
	e := newEnv(t)
	ids, _ := e.models(t, "shared")
	e.insert(t, fixture{name: "generic"})
	scope := e.projectScope()

	reader := e.grantedUser(t, map[entity.Type]rbac.Permission{deployment.Type(): rbac.PermissionRead})
	if got := e.searchModels(t, reader, deployment.ModelSearchInput{}); !slices.Equal(got, []string{"shared"}) {
		t.Fatalf("names = %v", got)
	}

	other := e.grantedUser(t, map[entity.Type]rbac.Permission{entity.SessionKind{}.Type(): rbac.PermissionRead})
	_, err := e.store.ScopedSearchModels(other, scope, deployment.ModelSearchInput{})
	wantKind(t, err, errcode.Forbidden)
	agg, err := e.store.ScopedAggregateModels(other, []deployment.Scope{scope}, deployment.ModelAggregateInput{})
	if err != nil {
		t.Fatal(err)
	}
	wantKind(t, agg[0].Err, errcode.Forbidden)

	// The whole table is for a superadmin and a monitor.
	_, err = e.store.GlobalSearchModels(reader, deployment.ModelSearchInput{})
	wantKind(t, err, errcode.Forbidden)
	_, err = e.store.GlobalAggregateModels(reader, deployment.ModelAggregateInput{})
	wantKind(t, err, errcode.Forbidden)
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](e.newUser(t)), Role: rbac.Monitor}
	monitor := requestctx.WithActor(e.admin, requestctx.UserActor(u, u))
	if res, err := e.store.GlobalSearchModels(monitor, deployment.ModelSearchInput{}); err != nil || res.Total != 1 {
		t.Fatalf("monitor = %+v, %v", res, err)
	}

	// A user with a share of a model deployment reads it.
	userID := e.newUser(t)
	own := entity.NewID[entity.UserKind](userID).Runtime()
	e.provision(t, own)
	user := e.userWithRole(t, userID, roleGrant{ScopeType: own.Type, ScopeID: userID, On: deployment.Type(), Perm: rbac.PermissionRead})
	res, err := e.store.MySearchModels(user, deployment.ModelSearchInput{})
	if err != nil || res.Total != 0 {
		t.Fatalf("before the share = %+v, %v", res, err)
	}
	membership := e.scan(t, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
		SELECT sc.id, m.id, true FROM virtual_entities AS sc, virtual_entities AS m
		WHERE sc.entity_type = 'user' AND sc.entity_id = $1 AND m.entity_type = 'deployment' AND m.entity_id = $2
		RETURNING id`, userID, ids[0].UUID())
	e.exec(t, `INSERT INTO entity_membership_caps (membership_id, permission, all_fields) VALUES ($1, $2, true)`, membership, int16(rbac.PermissionRead))
	if _, err := e.store.GetModel(user, entity.NewID[entity.DeploymentKind](ids[0].UUID())); err != nil {
		t.Fatal(err)
	}
	// As in the deployment search, a user scope is what the user owns: a share does not list
	// it, and gives no READ of the project scope.
	res, err = e.store.MySearchModels(user, deployment.ModelSearchInput{})
	if err != nil || res.Total != 0 {
		t.Fatalf("after the share = %+v, %v", res, err)
	}
	_, err = e.store.ScopedSearchModels(user, scope, deployment.ModelSearchInput{})
	wantKind(t, err, errcode.Forbidden)
}

func TestMySearchModelsHasTheDeploymentsTheUserOwns(t *testing.T) {
	e := newEnv(t)
	ids, _ := e.models(t, "mine", "theirs")
	e.exec(t, `UPDATE deployments SET owner_id = $2 WHERE id = $1`, ids[1].UUID(), e.newUser(t))
	res, err := e.store.MySearchModels(e.admin, deployment.ModelSearchInput{})
	if err != nil || res.Total != 1 || !slices.Equal(e.modelNames(t, res.Items), []string{"mine"}) {
		t.Fatalf("my = %+v, %v", res, err)
	}
}

// An empty condition under OR and NOT is rejected, as in the deployment search, and not read
// as one that holds for every row.
func TestSearchModelsRejectsAnEmptyConditionUnderOrAndNot(t *testing.T) {
	e := newEnv(t)
	name := query.StringFilter{Equals: new("a")}
	empty := deployment.Filter{DomainID: &query.UUIDFilter{}}
	for label, f := range map[string]deployment.ModelFilter{
		"not": {Not: []deployment.ModelFilter{{Deployment: empty}}},
		"or":  {Or: []deployment.ModelFilter{{Deployment: empty}, {Deployment: deployment.Filter{Name: &name}}}},
	} {
		_, err := e.store.ScopedSearchModels(e.admin, e.projectScope(), deployment.ModelSearchInput{Filter: f})
		if err == nil {
			t.Fatalf("%s: the search passed", label)
		}
		wantKind(t, err, errcode.InvalidInput)
		_, err = e.store.GlobalAggregateModels(e.admin, deployment.ModelAggregateInput{Filter: f})
		wantKind(t, err, errcode.InvalidInput)
	}
}

func TestSearchModelsOrdersByColumnsWithTiesAndNulls(t *testing.T) {
	e := newEnv(t)
	ids, _ := e.models(t, "a", "b", "c", "d")
	// c and d terminated, at times in the order d, c; a and b have no time.
	e.exec(t, `UPDATE deployments SET state = 'terminated', terminated_at = now() - interval '1 hour' WHERE id = $1`, ids[2].UUID())
	e.exec(t, `UPDATE deployments SET state = 'terminated', terminated_at = now() - interval '2 hour' WHERE id = $1`, ids[3].UUID())
	read := func(field deployment.OrderField, dir query.Direction, limit, offset int) []string {
		t.Helper()
		res, err := e.store.ScopedSearchModels(e.admin, e.projectScope(), deployment.ModelSearchInput{
			Order: []query.Order[deployment.OrderField]{{Field: field, Direction: dir}}, Page: query.Page{Limit: &limit, Offset: &offset},
		})
		if err != nil || res.Total != 4 {
			t.Fatalf("search = %+v, %v", res, err)
		}
		return e.modelNames(t, res.Items)
	}
	// The NULL rows are last in both directions, and the id in the direction of the order
	// breaks a tie.
	for _, c := range []struct {
		field deployment.OrderField
		dir   query.Direction
		want  []string
	}{
		{deployment.OrderTerminatedAt, query.Asc, []string{"d", "c", "a", "b"}},
		{deployment.OrderTerminatedAt, query.Desc, []string{"c", "d", "b", "a"}},
		{deployment.OrderState, query.Asc, []string{"a", "b", "c", "d"}},
		{deployment.OrderState, query.Desc, []string{"d", "c", "b", "a"}},
	} {
		got := append(read(c.field, c.dir, 3, 0), read(c.field, c.dir, 3, 3)...)
		if !slices.Equal(got, c.want) {
			t.Errorf("order by %v direction %v = %v, want %v", c.field, c.dir, got, c.want)
		}
	}

	day, tz := query.Day, "UTC"
	agg, err := e.store.GlobalAggregateModels(e.admin, deployment.ModelAggregateInput{GroupBy: []query.Group[deployment.GroupField]{
		{Field: deployment.GroupByCreatedAt, Interval: &day, Timezone: &tz}, {Field: deployment.GroupByState},
	}})
	if err != nil || agg.Total.Count != 4 || len(agg.Groups) != 2 || agg.Groups[0].Values.Count != 2 || agg.Groups[1].Values.Count != 2 {
		t.Fatalf("aggregate = %+v, %v", agg, err)
	}
	for _, g := range agg.Groups {
		if g.Keys[0].Time == nil || g.Keys[1].Text == nil {
			t.Fatalf("keys = %+v", g.Keys)
		}
	}
}

func TestSearchModelsByEveryAndNoneOfTheCurrentRevision(t *testing.T) {
	e := newEnv(t)
	ids, folders := e.models(t, "a", "b", "c")
	e.exec(t, `UPDATE replica_groups SET current_revision_id = NULL WHERE deployment_id = $1`, ids[2].UUID())
	of := &deployment.ModelRevisionFilter{ModelVFolderID: &query.UUIDFilter{Equals: new(folders[0].UUID())}}
	for _, c := range []struct {
		name     string
		relation query.Relation[deployment.ModelRevisionFilter]
		want     []string
	}{
		// A model deployment with no current revision satisfies every and none.
		{"every", query.Relation[deployment.ModelRevisionFilter]{Every: of}, []string{"c", "a"}},
		{"none", query.Relation[deployment.ModelRevisionFilter]{None: of}, []string{"c", "b"}},
	} {
		got := e.searchModels(t, e.admin, deployment.ModelSearchInput{Filter: deployment.ModelFilter{CurrentRevision: &c.relation}})
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: names = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestModelSearchOrdersHaveAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := deploymentstore.ModelSpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func TestDeploymentGroupSearchOrdersHaveAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := deploymentstore.DeploymentGroupSpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// statements counts the queries of a pool, without the savepoint a bulk read opens and releases
// for each item.
type statements struct{ n atomic.Int32 }

func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if !strings.HasPrefix(q.SQL, "savepoint ") && !strings.HasPrefix(q.SQL, "release savepoint ") {
		s.n.Add(1)
	}
	return ctx
}

func (*statements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// The list reads its page, the current revisions and the owned deployments in a number of
// statements that does not grow with the items.
func TestSearchModelsReadsInAConstantNumberOfStatements(t *testing.T) {
	e := newEnv(t)
	ids, _ := e.models(t, "a", "b", "c")
	traced := &statements{}
	cfg := e.pool.Config()
	dbtest.Trace(cfg, traced)
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := deploymentstore.New(deploymentstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: noAudit{}, Positions: writepos.New()},
		History:  history.New(),
		Wakeup:   e.wake,
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	count := func(limit int) int32 {
		traced.n.Store(0)
		res, err := store.ScopedSearchModels(e.admin, e.projectScope(), deployment.ModelSearchInput{Page: query.Page{Limit: &limit}})
		if err != nil || len(res.Items) != limit {
			t.Fatalf("search = %+v, %v", res, err)
		}
		list := make([]entity.DeploymentID, len(res.Items))
		for i, m := range res.Items {
			list[i] = entity.NewID[entity.DeploymentKind](m.ID.UUID())
		}
		got, err := store.BulkGet(e.admin, list)
		if err != nil || len(got.Successes) != limit {
			t.Fatalf("bulk get = %+v, %v", got, err)
		}
		return traced.n.Load()
	}
	if one, three := count(1), count(3); one != three {
		t.Fatalf("statements = %d for one item, %d for three", one, three)
	}
	missing, err := store.BulkGet(e.admin, []entity.DeploymentID{ids[0], entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))})
	if err != nil || len(missing.Successes) != 1 || missing.Successes[0].CurrentRevisionID == nil || len(missing.Failed) != 1 {
		t.Fatalf("bulk get = %+v, %v", missing, err)
	}
}
