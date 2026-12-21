package resourcepolicystore_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	resourcepolicystore "github.com/lablup/backend.ai/internal/store/api/resourcepolicy"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func ptr[T any](v T) *T { return &v }

// slotTypes makes the resource slot types the policies of a test name.
func (e *env) slotTypes(t *testing.T, names ...string) {
	t.Helper()
	for _, n := range names {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') ON CONFLICT DO NOTHING`, n); err != nil {
			t.Fatal(err)
		}
	}
}

func input(name string) resourcepolicy.CreateInput {
	return resourcepolicy.CreateInput{Name: name, TotalResourceSlots: []resourcepolicy.Limit{}}
}

func (e *env) create(t *testing.T, name string) resourcepolicy.ResourcePolicy {
	t.Helper()
	v, err := e.store.Create(e.admin, input(name))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func limit(slot string, quantity string) resourcepolicy.Limit {
	return resourcepolicy.Limit{SlotName: slot, Quantity: &quantity}
}

// domainOf makes a domain that names the policy and returns its id.
func (e *env) domainOf(t *testing.T, p resourcepolicy.ResourcePolicy) entity.DomainID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO domains (name, state, resource_policy_id) VALUES ('d-'||gen_random_uuid()::text, 'ready', $1) RETURNING id`, p.ID.UUID()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.DomainKind](id)
}

// userOf makes a user that names the policy and returns its id.
func (e *env) userOf(t *testing.T, p resourcepolicy.ResourcePolicy) entity.UserID {
	t.Helper()
	ctx := t.Context()
	var domainID uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||gen_random_uuid()::text, 'ready') RETURNING id`).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	name := "u-" + uuid.Must(uuid.NewV7()).String()
	if _, err := e.pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := e.pool.QueryRow(ctx, `WITH sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, $3, sp.id FROM sp RETURNING id`,
		name, domainID, p.ID.UUID()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

// Two slot limits written at the create are the two limits the get returns.
func TestCreateWithTwoSlotLimitsThenGet(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t, "cpu", "mem")
	in := input("base")
	in.TotalResourceSlots = []resourcepolicy.Limit{limit("cpu", "8"), {SlotName: "mem"}}
	in.Counts.MaxConcurrentSessions = ptr(3)
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DefaultForUnspecified != resourcepolicy.Limited || got.MaxPendingSessionResourceSlots != nil || len(got.TotalResourceSlots) != 2 ||
		got.MaxConcurrentSessions == nil || *got.MaxConcurrentSessions != 3 || got.MaxTier != nil {
		t.Fatalf("got = %+v", got)
	}
	by := map[string]*string{}
	for _, l := range got.TotalResourceSlots {
		by[l.SlotName] = l.Quantity
	}
	if q := by["cpu"]; q == nil || *q != "8" {
		t.Fatalf("cpu limit = %v, want 8", q)
	}
	if q, ok := by["mem"]; !ok || q != nil {
		t.Fatalf("mem limit = %v, want no limit", q)
	}
}

func TestCreateRefusals(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t, "cpu")
	e.create(t, "dup")
	if _, err := e.store.Create(e.admin, input("dup")); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a repeated name = %v, want Conflict", err)
	}
	bad := input("x")
	bad.TotalResourceSlots = []resourcepolicy.Limit{limit("nothing", "1")}
	if _, err := e.store.Create(e.admin, bad); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a slot that is not a slot type = %v, want InvalidInput", err)
	}
	if _, err := e.store.Get(e.admin, entity.NewID[entity.ResourcePolicyKind](uuid.Must(uuid.NewV7()))); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("a missing policy = %v, want NotFound", err)
	}
	if _, err := e.store.Create(e.user, input("y")); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
}

func TestUpdate(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t, "cpu", "mem")
	in := input("p")
	in.TotalResourceSlots = []resourcepolicy.Limit{limit("cpu", "8")}
	in.Counts.MaxTier = ptr(5)
	in.Counts.MaxConcurrentSessions = ptr(3)
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	mode := resourcepolicy.Unlimited
	updated, err := e.store.Update(e.admin, created.ID, resourcepolicy.UpdateInput{
		DefaultForUnspecified:          &mode,
		TotalResourceSlots:             &[]resourcepolicy.Limit{limit("mem", "16.5")},
		MaxPendingSessionResourceSlots: patch.Set([]resourcepolicy.Limit{limit("cpu", "2")}),
		MaxTier:                        patch.Null[int](),
		AllowSudo:                      patch.Set(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.DefaultForUnspecified != resourcepolicy.Unlimited || updated.MaxTier != nil || updated.AllowSudo == nil || !*updated.AllowSudo ||
		updated.MaxConcurrentSessions == nil || *updated.MaxConcurrentSessions != 3 ||
		len(updated.TotalResourceSlots) != 1 || updated.TotalResourceSlots[0].SlotName != "mem" || *updated.TotalResourceSlots[0].Quantity != "16.5" ||
		len(updated.MaxPendingSessionResourceSlots) != 1 || updated.Name != "p" || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("updated = %+v", updated)
	}
	cleared, err := e.store.Update(e.admin, created.ID, resourcepolicy.UpdateInput{MaxPendingSessionResourceSlots: patch.Null[[]resourcepolicy.Limit]()})
	if err != nil || cleared.MaxPendingSessionResourceSlots != nil || len(cleared.TotalResourceSlots) != 1 {
		t.Fatalf("cleared = %+v, %v", cleared, err)
	}
	if _, err := e.store.Update(e.admin, created.ID, resourcepolicy.UpdateInput{
		TotalResourceSlots: &[]resourcepolicy.Limit{limit("nothing", "1")},
	}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an unknown slot = %v, want InvalidInput", err)
	}
	if _, err := e.store.Update(e.user, created.ID, resourcepolicy.UpdateInput{MaxTier: patch.Set(1)}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("update by a user = %v, want Forbidden", err)
	}
}

// A policy that a domain points at cannot be purged; one that nothing points at is purged with its slot rows.
func TestPurge(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t, "cpu")
	in := input("used")
	in.TotalResourceSlots = []resourcepolicy.Limit{limit("cpu", "1")}
	used, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	e.domainOf(t, used)
	if _, err := e.store.Purge(e.admin, used.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a purge while a domain points at the policy = %v, want Conflict", err)
	}
	if _, err := e.store.Get(e.admin, used.ID); err != nil {
		t.Fatalf("the policy is gone after the refused purge: %v", err)
	}
	free, err := e.store.Create(e.admin, in2("free"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, free.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.admin, free.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
}

// A policy that a users row points at cannot be purged: the conflict names the use.
func TestPurgeRefusedWhileAUserPointsAtThePolicy(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t, "cpu")
	used := e.create(t, "used-by-user")
	e.userOf(t, used)
	_, err := e.store.Purge(e.admin, used.ID)
	if !errors.Is(err, errcode.Conflict) || !strings.Contains(err.Error(), "uses the resource policy") {
		t.Fatalf("a purge while a user points at the policy = %v, want Conflict with the use named", err)
	}
	if _, err := e.store.Get(e.admin, used.ID); err != nil {
		t.Fatalf("the policy is gone after the refused purge: %v", err)
	}
}

func in2(name string) resourcepolicy.CreateInput {
	in := input(name)
	in.TotalResourceSlots = []resourcepolicy.Limit{limit("cpu", "1")}
	return in
}

func TestSearchAndAggregate(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t, "cpu")
	for i, name := range []string{"b", "a", "c"} {
		in := in2(name)
		in.Counts.MaxConcurrentSessions = ptr(i + 1)
		if _, err := e.store.Create(e.admin, in); err != nil {
			t.Fatal(err)
		}
	}
	e.create(t, "none")
	// The policy the migration made has no count limit and is in every count of a search.
	res, err := e.store.GlobalSearch(e.admin, resourcepolicy.SearchInput{Filter: resourcepolicy.Filter{Name: stringEq("a")}})
	if err != nil || len(res.Items) != 1 || len(res.Items[0].TotalResourceSlots) != 1 {
		t.Fatalf("GlobalSearch by name = %+v, %v", res, err)
	}
	notTwo := int64(2)
	not, err := e.store.GlobalSearch(e.admin, resourcepolicy.SearchInput{Filter: resourcepolicy.Filter{
		MaxConcurrentSessions: &query.IntFilter{NotEquals: &notTwo},
	}})
	if err != nil || not.Total != 4 {
		t.Fatalf("a not filter on a nullable column = %+v, %v (want the two others and the two with no limit)", not, err)
	}
	ordered, err := e.store.GlobalSearch(e.admin, resourcepolicy.SearchInput{
		Order: []query.Order[resourcepolicy.OrderField]{{Field: resourcepolicy.OrderName, Direction: query.Asc}},
	})
	if err != nil || len(ordered.Items) != 5 || ordered.Items[0].Name != "a" {
		t.Fatalf("GlobalSearch by name = %+v, %v", ordered, err)
	}
	if _, err := e.store.GlobalSearch(e.user, resourcepolicy.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("global search by a user = %v, want Forbidden", err)
	}
	agg, err := e.store.GlobalAggregate(e.admin, resourcepolicy.AggregateInput{Filter: resourcepolicy.Filter{Name: stringEq("a")}})
	if err != nil || agg.Total.Count != 1 {
		t.Fatalf("GlobalAggregate = %+v, %v", agg, err)
	}
	if _, err := e.store.GlobalAggregate(e.user, resourcepolicy.AggregateInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("aggregate by a user = %v, want Forbidden", err)
	}
}

// The users and domains filters read the rows that name a policy: exists false finds the policies
// nothing uses, some finds those a matching row uses.
func TestRelationFilters(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t, "cpu")
	byUser := e.create(t, "by-user")
	byDomain := e.create(t, "by-domain")
	free := e.create(t, "free")
	userID := e.userOf(t, byUser)
	domainID := e.domainOf(t, byDomain)
	ids := func(f resourcepolicy.Filter) map[entity.ResourcePolicyID]bool {
		res, err := e.store.GlobalSearch(e.admin, resourcepolicy.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		out := map[entity.ResourcePolicyID]bool{}
		for _, p := range res.Items {
			out[p.ID] = true
		}
		return out
	}
	idEq := func(id uuid.UUID) *query.UUIDFilter { return &query.UUIDFilter{Equals: &id} }
	noUsers := ids(resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{Exists: new(false)}})
	if !noUsers[free.ID] || !noUsers[byDomain.ID] || noUsers[byUser.ID] {
		t.Errorf("users exists false = %v, want the policies no user uses", noUsers)
	}
	someUser := ids(resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{Some: &resourcepolicy.UserFilter{EntityID: idEq(userID.UUID())}}})
	if len(someUser) != 1 || !someUser[byUser.ID] {
		t.Errorf("users some = %v, want the policy of the user", someUser)
	}
	noDomains := ids(resourcepolicy.Filter{Domains: &query.Relation[resourcepolicy.DomainFilter]{Exists: new(false)}})
	if !noDomains[free.ID] || !noDomains[byUser.ID] || noDomains[byDomain.ID] {
		t.Errorf("domains exists false = %v, want the policies no domain uses", noDomains)
	}
	someDomain := ids(resourcepolicy.Filter{Domains: &query.Relation[resourcepolicy.DomainFilter]{Some: &resourcepolicy.DomainFilter{EntityID: idEq(domainID.UUID())}}})
	if len(someDomain) != 1 || !someDomain[byDomain.ID] {
		t.Errorf("domains some = %v, want the policy of the domain", someDomain)
	}
	unused := ids(resourcepolicy.Filter{
		Users:   &query.Relation[resourcepolicy.UserFilter]{Exists: new(false)},
		Domains: &query.Relation[resourcepolicy.DomainFilter]{Exists: new(false)},
	})
	if !unused[free.ID] || unused[byUser.ID] || unused[byDomain.ID] {
		t.Errorf("unused = %v, want the policy nothing uses", unused)
	}
	if _, err := e.store.GlobalSearch(e.admin, resourcepolicy.SearchInput{Filter: resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{Some: &resourcepolicy.UserFilter{}}}}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an empty some = %v, want InvalidInput", err)
	}
}

// every holds for a policy no user uses, a deleted user is not related unless a filter names the
// state, and a mode that names a state does not lift the ready limit of another mode.
func TestRelationFiltersReadyAndEmptySets(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t, "cpu")
	used := e.create(t, "used")
	gone := e.create(t, "gone")
	free := e.create(t, "free")
	e.userOf(t, used)
	goneUser := e.userOf(t, gone)
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET state = 'deleted', deleted_at = now() WHERE id = $1`, goneUser.UUID()); err != nil {
		t.Fatal(err)
	}
	ids := func(f resourcepolicy.Filter) map[entity.ResourcePolicyID]bool {
		res, err := e.store.GlobalSearch(e.admin, resourcepolicy.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		out := map[entity.ResourcePolicyID]bool{}
		for _, p := range res.Items {
			out[p.ID] = true
		}
		return out
	}
	nobody := &resourcepolicy.UserFilter{Username: stringEq("nobody")}
	every := ids(resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{Every: nobody}})
	if !every[free.ID] || !every[gone.ID] || every[used.ID] {
		t.Errorf("every = %v, want the policies with no ready user (every holds for an empty set)", every)
	}
	noUsers := ids(resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{Exists: new(false)}})
	if !noUsers[gone.ID] || !noUsers[free.ID] || noUsers[used.ID] {
		t.Errorf("exists false = %v, a deleted user must not count", noUsers)
	}
	idEq := &query.UUIDFilter{Equals: new(goneUser.UUID())}
	some := ids(resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{Some: &resourcepolicy.UserFilter{EntityID: idEq}}})
	if some[gone.ID] {
		t.Errorf("some = %v, a deleted user must not match when no state is named", some)
	}
	deleted := lifecycle.State("deleted")
	withState := ids(resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{Some: &resourcepolicy.UserFilter{
		EntityID: idEq, State: &query.EnumFilter[lifecycle.State]{Equals: &deleted},
	}}})
	if len(withState) != 1 || !withState[gone.ID] {
		t.Errorf("some with state = %v, want the policy of the deleted user", withState)
	}
	mixed := ids(resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{
		Some: &resourcepolicy.UserFilter{EntityID: idEq, State: &query.EnumFilter[lifecycle.State]{Equals: &deleted}},
		None: &resourcepolicy.UserFilter{EntityID: idEq},
	}})
	if len(mixed) != 1 || !mixed[gone.ID] {
		t.Errorf("mixed = %v, want none to keep its ready limit while some names the state", mixed)
	}
}

// projectOf makes a project that names the policy and returns its id.
func (e *env) projectOf(t *testing.T, p resourcepolicy.ResourcePolicy) entity.ProjectID {
	t.Helper()
	ctx := t.Context()
	policy := "pp-" + uuid.Must(uuid.NewV7()).String()
	if _, err := e.pool.Exec(ctx, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy, resource_policy_id)
		SELECT d.id, 'p-'||gen_random_uuid()::text, 'general', 'ready', '{}', '{}', $1, $2 FROM (SELECT id FROM domains LIMIT 1) d RETURNING id`, policy, p.ID.UUID()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ProjectKind](id)
}

// provision gives each entity its node in the permission graph, owned and governed by the global
// scope, so that a role of the global scope reaches it (rbac SelectGrantedBits).
func (e *env) provision(t *testing.T, ids ...entity.RuntimeID) {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	for _, id := range ids {
		if err := graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{singletons.Global}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// reader makes a user that holds READ on the entity types through a role of the global scope and
// returns its context. The role reaches the entities provisioned in the global scope (provision),
// and it governs the scopes provisioned there too.
func (e *env) reader(t *testing.T, types ...entity.Type) context.Context {
	t.Helper()
	ctx := t.Context()
	var userID uuid.UUID
	name := "reader-" + uuid.Must(uuid.NewV7()).String()
	if _, err := e.pool.Exec(ctx, `INSERT INTO domains (name, state) VALUES ($1, 'ready')`, name); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `WITH sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', (SELECT id FROM domains WHERE name = $1), 'user', $1::text, false, rp.id, sp.id
		FROM sp, (SELECT id FROM resource_policies LIMIT 1) rp RETURNING id`, name).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	singletons, err := rbacstore.LoadSingletons(ctx, e.pool)
	if err != nil {
		t.Fatal(err)
	}
	e.provision(t, entity.NewID[entity.UserKind](userID).Runtime())
	var roleID uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+name, string(singletons.Global.Type), singletons.Global.UUID).Scan(&roleID); err != nil {
		t.Fatal(err)
	}
	for _, typ := range types {
		if _, err := e.pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, roleID, string(typ), int16(rbac.PermissionRead)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, userID, roleID); err != nil {
		t.Fatal(err)
	}
	c := requestctx.WithRequestID(context.Background(), "request-3")
	c = requestctx.WithClientIP(c, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](userID), Role: rbac.User}
	return requestctx.WithActor(c, requestctx.UserActor(u, u))
}

// A scoped search relates only the rows the caller may read: a user, a project or a domain it may
// not read is no row, in a nested filter too, and the filter is not rejected.
func TestScopedRelationFiltersSeeOnlyTheRowsTheCallerMayRead(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t, "cpu")
	p := e.create(t, "shared")
	d := e.domainOf(t, p)
	u := e.userOf(t, p)
	pr := e.projectOf(t, p)
	e.provision(t, d.Runtime(), u.Runtime(), pr.Runtime())
	scope := resourcepolicy.DomainScope(d)
	policyType := resourcepolicy.Type()

	cases := []struct {
		name    string
		filter  resourcepolicy.Filter
		related entity.Type
	}{
		{"users", resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{Exists: ptr(true)}}, entity.UserKind{}.Type()},
		{"projects", resourcepolicy.Filter{Projects: &query.Relation[resourcepolicy.ProjectFilter]{Exists: ptr(true)}}, entity.ProjectKind{}.Type()},
		{"domains", resourcepolicy.Filter{Domains: &query.Relation[resourcepolicy.DomainFilter]{Exists: ptr(true)}}, entity.DomainKind{}.Type()},
		{"nested", resourcepolicy.Filter{Or: []resourcepolicy.Filter{{Users: &query.Relation[resourcepolicy.UserFilter]{Exists: ptr(true)}}}}, entity.UserKind{}.Type()},
	}
	all := []entity.Type{policyType, entity.UserKind{}.Type(), entity.ProjectKind{}.Type(), entity.DomainKind{}.Type()}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			search := func(ctx context.Context) []resourcepolicy.ResourcePolicy {
				res, err := e.store.ScopedSearch(ctx, []resourcepolicy.Scope{scope}, resourcepolicy.SearchInput{Filter: tc.filter})
				if err != nil {
					t.Fatal(err)
				}
				return res.Items
			}
			var without []entity.Type
			for _, typ := range all {
				if typ != tc.related {
					without = append(without, typ)
				}
			}
			if got := search(e.reader(t, without...)); len(got) != 0 {
				t.Errorf("without the READ of the related rows = %+v, want none: they are no rows", got)
			}
			if got := search(e.reader(t, all...)); len(got) != 1 || got[0].ID != p.ID {
				t.Errorf("with the READ of the related rows = %+v, want the policy", got)
			}
		})
	}
}

// The projects filter finds the policy named by a project and leaves out the policy no project names.
func TestProjectsRelationFilter(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t, "cpu")
	used, unused := e.create(t, "used"), e.create(t, "unused")
	e.domainOf(t, used)
	e.projectOf(t, used)
	ids := func(f resourcepolicy.Filter) map[entity.ResourcePolicyID]bool {
		res, err := e.store.GlobalSearch(e.admin, resourcepolicy.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		out := map[entity.ResourcePolicyID]bool{}
		for _, v := range res.Items {
			out[v.ID] = true
		}
		return out
	}
	if got := ids(resourcepolicy.Filter{Projects: &query.Relation[resourcepolicy.ProjectFilter]{Exists: ptr(true)}}); !got[used.ID] || got[unused.ID] {
		t.Errorf("exists true = %v, want the used policy only", got)
	}
	if got := ids(resourcepolicy.Filter{Projects: &query.Relation[resourcepolicy.ProjectFilter]{Exists: ptr(false)}}); got[used.ID] || !got[unused.ID] {
		t.Errorf("exists false = %v, want the unused policy only", got)
	}
	general := resourcepolicy.ProjectKind("general")
	some := &query.Relation[resourcepolicy.ProjectFilter]{Some: &resourcepolicy.ProjectFilter{Type: &query.EnumFilter[resourcepolicy.ProjectKind]{Equals: &general}}}
	if got := ids(resourcepolicy.Filter{Projects: some}); !got[used.ID] || got[unused.ID] {
		t.Errorf("some general = %v, want the used policy only", got)
	}
}

func TestScopedSearch(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t, "cpu")
	mine := e.create(t, "mine")
	e.create(t, "other")
	scope := resourcepolicy.DomainScope(e.domainOf(t, mine))
	res, err := e.store.ScopedSearch(e.admin, []resourcepolicy.Scope{scope}, resourcepolicy.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != mine.ID {
		t.Fatalf("ScopedSearch by a domain = %+v, %v", res, err)
	}
	byUser, err := e.store.ScopedSearch(e.admin, []resourcepolicy.Scope{resourcepolicy.UserScope(e.userOf(t, mine))}, resourcepolicy.SearchInput{})
	if err != nil || len(byUser.Items) != 1 || byUser.Items[0].ID != mine.ID {
		t.Fatalf("ScopedSearch by a user = %+v, %v", byUser, err)
	}
	if _, err := e.store.ScopedSearch(e.user, []resourcepolicy.Scope{scope}, resourcepolicy.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("scoped search by a user without a role = %v, want Forbidden", err)
	}
}

func TestBulk(t *testing.T) {
	e := newEnv(t)
	a, b := e.create(t, "a"), e.create(t, "b")
	res, err := e.store.PartialBulkUpdate(e.admin, []resourcepolicy.UpdateItem{
		{ID: a.ID, Input: resourcepolicy.UpdateInput{MaxTier: patch.Set(7)}},
		{ID: b.ID, Input: resourcepolicy.UpdateInput{TotalResourceSlots: &[]resourcepolicy.Limit{limit("nothing", "1")}}},
	})
	if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 || *res.Successes[0].MaxTier != 7 {
		t.Fatalf("PartialBulkUpdate = %+v, %v", res, err)
	}
	if _, err := e.store.PartialBulkPurge(e.admin, []entity.ResourcePolicyID{a.ID, a.ID}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a repeated id = %v, want InvalidInput", err)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []entity.ResourcePolicyID{a.ID, b.ID})
	if err != nil || len(purged.Successes) != 2 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := resourcepolicystore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// Setting a default mark moves it: the former holder loses it in the same update, and the user
// default and the project default move on their own.
func TestUpdateMovesTheDefaultMarks(t *testing.T) {
	e := newEnv(t)
	a, b := e.create(t, "a"), e.create(t, "b")
	if _, err := e.store.Update(e.admin, a.ID, resourcepolicy.UpdateInput{IsUserDefault: patch.Set(true), IsProjectDefault: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Update(e.admin, b.ID, resourcepolicy.UpdateInput{IsUserDefault: patch.Set(true)})
	if err != nil || !got.IsUserDefault || got.IsProjectDefault {
		t.Fatalf("b = %+v, %v", got, err)
	}
	was, err := e.store.Get(e.admin, a.ID)
	if err != nil || was.IsUserDefault || !was.IsProjectDefault {
		t.Fatalf("a = %+v, %v, want only the project default", was, err)
	}
}

// A default mark is set by a superadmin, not by a bulk update, and not to null or false.
func TestUpdateDefaultMarkIsGuarded(t *testing.T) {
	e := newEnv(t)
	p := e.create(t, "guarded")
	in := resourcepolicy.UpdateInput{IsUserDefault: patch.Set(true)}
	if _, err := e.store.Update(e.user, p.ID, in); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("update by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.Update(e.admin, p.ID, resourcepolicy.UpdateInput{IsUserDefault: patch.Null[bool]()}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("null = %v, want InvalidInput", err)
	}
	for _, off := range []resourcepolicy.UpdateInput{{IsUserDefault: patch.Set(false)}, {IsProjectDefault: patch.Set(false)}} {
		if _, err := e.store.Update(e.admin, p.ID, off); !errors.Is(err, errcode.InvalidInput) {
			t.Fatalf("false = %v, want InvalidInput", err)
		}
	}
	if _, err := e.store.PartialBulkUpdate(e.admin, []resourcepolicy.UpdateItem{{ID: p.ID, Input: in}}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("bulk update = %v, want InvalidInput", err)
	}
	got, err := e.store.Get(e.admin, p.ID)
	if err != nil || got.IsUserDefault {
		t.Fatalf("policy = %+v, %v, want no mark", got, err)
	}
}

// The policy that is the user default or the project default cannot be purged.
func TestPurgeRefusesADefaultPolicy(t *testing.T) {
	e := newEnv(t)
	p := e.create(t, "to-keep")
	if _, err := e.store.Update(e.admin, p.ID, resourcepolicy.UpdateInput{IsProjectDefault: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, p.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("purge of the default = %v, want Conflict", err)
	}
	other := e.create(t, "other")
	if _, err := e.store.Update(e.admin, other.ID, resourcepolicy.UpdateInput{IsProjectDefault: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, p.ID); err != nil {
		t.Fatalf("purge after the default moved = %v", err)
	}
}
