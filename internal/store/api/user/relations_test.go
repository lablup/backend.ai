package userstore_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/search"
	userstore "github.com/lablup/backend.ai/internal/store/api/user"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func userSpec(t *testing.T) *search.Spec {
	t.Helper()
	spec, err := search.NewSpec(search.SpecOptions{Table: schema.Users, Entity: user.Type(), ID: schema.UsersID, CreatedAt: schema.UsersCreatedAt})
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

// The relation filters and the value filters of a user read the columns and the tables they name.
func TestRelationFiltersBuildTheirStatements(t *testing.T) {
	name := "main"
	yes := true
	one := int64(1000)
	for label, c := range map[string]struct {
		filter user.Filter
		want   []string
	}{
		"projects none": {
			user.Filter{Projects: &query.Relation[user.ProjectFilter]{None: &user.ProjectFilter{Name: &query.StringFilter{Equals: &name}}}},
			[]string{"NOT (EXISTS", `"virtual_entities"`, `"entity_memberships"`, `"projects"`, `"state" = `},
		},
		"roles exists": {
			user.Filter{Roles: &query.Relation[user.RoleFilter]{Exists: &yes}},
			[]string{`"role_user_relations"`},
		},
		"domain some": {
			user.Filter{Domain: &query.Relation[user.DomainFilter]{Some: &user.DomainFilter{Name: &query.StringFilter{Equals: &name}}}},
			[]string{`"domains"`},
		},
		"labels exists": {
			user.Filter{Labels: &query.EntityLabelRelationFilter{Exists: &yes}},
			[]string{`"entity_labels"`},
		},
		"need password change": {
			user.Filter{NeedPasswordChange: &yes, TOTPActivated: &yes},
			[]string{`"users"."need_password_change" = `, `"users"."totp_activated" = `},
		},
		"container account": {
			user.Filter{ContainerUID: &query.IntFilter{Equals: &one}, ContainerMainGid: &query.IntFilter{NotEquals: &one}},
			[]string{`"users"."container_uid" = `, `"users"."container_main_gid"`, `IS NULL`},
		},
	} {
		t.Run(label, func(t *testing.T) {
			st, err := userSpec(t).Statement(search.Query{Where: userstore.FilterCond(c.filter), Columns: []schema.AnyCol{schema.UsersID}})
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range c.want {
				if !strings.Contains(st.SQL, w) {
					t.Errorf("statement lacks %q:\n%s", w, st.SQL)
				}
			}
		})
	}
}

// A relation filter with no condition is invalid input.
func TestEmptyRelationFilterIsInvalid(t *testing.T) {
	f := user.Filter{Roles: &query.Relation[user.RoleFilter]{Some: &user.RoleFilter{}}}
	if _, err := userSpec(t).Statement(search.Query{Where: userstore.FilterCond(f), Columns: []schema.AnyCol{schema.UsersID}}); err == nil {
		t.Error("an empty some was accepted")
	}
}

// user inserts a ready user of the domain and returns its id.
func (e env) user(t *testing.T, d entity.DomainID) uuid.UUID {
	t.Helper()
	name := "u" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready'
		FROM (SELECT id FROM resource_policies LIMIT 1) rp, (SELECT id FROM storage_policies LIMIT 1) sp RETURNING id`, name, d.UUID()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// projectOf inserts a ready project of the domain and makes the user a member of it through
// their nodes in the permission graph, both provisioned in the domain. It returns the name and
// the id of the project.
func (e env) projectOf(t *testing.T, d entity.DomainID, member uuid.UUID) (string, uuid.UUID) {
	t.Helper()
	policy := "pp" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	name := "p-" + suffix()
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, $2, 'general', 'ready', '{}', '{}', $3) RETURNING id`, d.UUID(), name, policy).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		w := graph.New()
		if err := w.ProvisionIn(t.Context(), tx, entity.NewID[entity.ProjectKind](id).Runtime(), []entity.RuntimeID{d.Runtime()}); err != nil {
			return err
		}
		return w.ProvisionIn(t.Context(), tx, entity.NewID[entity.UserKind](member).Runtime(), []entity.RuntimeID{d.Runtime()})
	})
	if err != nil {
		t.Fatal(err)
	}
	node := func(typ string, id uuid.UUID) uuid.UUID {
		var n uuid.UUID
		if err := e.pool.QueryRow(t.Context(), `SELECT id FROM virtual_entities WHERE entity_type = $1 AND entity_id = $2`, typ, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	p, u := node("project", id), node("user", member)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $2, false) ON CONFLICT DO NOTHING`, p, u); err != nil {
		t.Fatal(err)
	}
	return name, id
}

// search returns the ids of the users of the domain that match the filter.
func (e env) search(t *testing.T, d entity.DomainID, f user.Filter) []uuid.UUID {
	t.Helper()
	f.DomainID = &query.UUIDFilter{Equals: &[]uuid.UUID{d.UUID()}[0]}
	res, err := e.store.GlobalSearch(e.admin, user.SearchInput{Filter: f})
	if err != nil {
		t.Fatal(err)
	}
	out := make([]uuid.UUID, len(res.Items))
	for i, u := range res.Items {
		out[i] = u.ID.UUID()
	}
	return out
}

func sameIDs(got []uuid.UUID, want ...uuid.UUID) bool {
	if len(got) != len(want) {
		return false
	}
	for _, w := range want {
		found := false
		for _, g := range got {
			found = found || g == w
		}
		if !found {
			return false
		}
	}
	return true
}

// adminUsers(filter: {projects: {none: {name: ...}}}) returns the users outside that project.
func TestSearchByTheProjectsOfAUser(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	member, other := e.user(t, d), e.user(t, d)
	name, _ := e.projectOf(t, d, member)
	byName := &user.ProjectFilter{Name: &query.StringFilter{Equals: &name}}
	for label, c := range map[string]struct {
		rel  query.Relation[user.ProjectFilter]
		want []uuid.UUID
	}{
		"some": {query.Relation[user.ProjectFilter]{Some: byName}, []uuid.UUID{member}},
		"none": {query.Relation[user.ProjectFilter]{None: byName}, []uuid.UUID{other}},
	} {
		rel := c.rel
		if got := e.search(t, d, user.Filter{Projects: &rel}); !sameIDs(got, c.want...) {
			t.Errorf("%s: users %v, want %v", label, got, c.want)
		}
	}
}

// adminUsers(filter: {roles: {exists: true}}) returns the users with a role.
func TestSearchByTheRolesOfAUser(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	holder, other := e.user(t, d), e.user(t, d)
	var role uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', 'domain', $2) RETURNING id`,
		"holder-"+suffix(), d.UUID()).Scan(&role)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (role_id, user_id) VALUES ($1, $2)`, role, holder); err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	if got := e.search(t, d, user.Filter{Roles: &query.Relation[user.RoleFilter]{Exists: &yes}}); !sameIDs(got, holder) {
		t.Errorf("exists true: users %v, want %v", got, holder)
	}
	if got := e.search(t, d, user.Filter{Roles: &query.Relation[user.RoleFilter]{Exists: &no}}); !sameIDs(got, other) {
		t.Errorf("exists false: users %v, want %v", got, other)
	}
}

// adminUsers(filter: {needPasswordChange: true}) returns the users that have to change the password.
func TestSearchByNeedPasswordChange(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	must, other := e.user(t, d), e.user(t, d)
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET need_password_change = true WHERE id = $1`, must); err != nil {
		t.Fatal(err)
	}
	yes := true
	if got := e.search(t, d, user.Filter{NeedPasswordChange: &yes}); !sameIDs(got, must) {
		t.Errorf("needPasswordChange true: users %v, want %v", got, must)
	}
	no := false
	if got := e.search(t, d, user.Filter{NeedPasswordChange: &no}); !sameIDs(got, other) {
		t.Errorf("needPasswordChange false: users %v, want %v", got, other)
	}
}

func nameIs(name string) *user.ProjectFilter {
	return &user.ProjectFilter{Name: &query.StringFilter{Equals: &name}}
}

// The projects of a relation are the ready ones unless the mode names a state; exists counts
// the ready ones only. every holds for a user with no project and for one whose projects all match.
func TestProjectsRelationReadsTheReadyProjectsByDefault(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	member, gone, loner := e.user(t, d), e.user(t, d), e.user(t, d)
	live, _ := e.projectOf(t, d, member)
	removed, removedID := e.projectOf(t, d, gone)
	if _, err := e.pool.Exec(t.Context(), `UPDATE projects SET state = 'deleted', deleted_at = now() WHERE id = $1`, removedID); err != nil {
		t.Fatal(err)
	}
	deleted := lifecycle.StateDeleted
	byState := &user.ProjectFilter{Name: nameIs(removed).Name, State: &query.EnumFilter[lifecycle.State]{Equals: &deleted}}
	for label, c := range map[string]struct {
		rel  query.Relation[user.ProjectFilter]
		want []uuid.UUID
	}{
		"some leaves the deleted project out":      {query.Relation[user.ProjectFilter]{Some: nameIs(removed)}, nil},
		"some with a state reads it":               {query.Relation[user.ProjectFilter]{Some: byState}, []uuid.UUID{gone}},
		"exists true counts the ready only":        {query.Relation[user.ProjectFilter]{Exists: ptr(true)}, []uuid.UUID{member}},
		"exists false":                             {query.Relation[user.ProjectFilter]{Exists: ptr(false)}, []uuid.UUID{gone, loner}},
		"some with a state and exists true":        {query.Relation[user.ProjectFilter]{Some: byState, Exists: ptr(true)}, nil},
		"every on the ready project":               {query.Relation[user.ProjectFilter]{Every: nameIs(live)}, []uuid.UUID{member, gone, loner}},
		"every on the name of the deleted project": {query.Relation[user.ProjectFilter]{Every: nameIs(removed)}, []uuid.UUID{gone, loner}},
	} {
		rel := c.rel
		if got := e.search(t, d, user.Filter{Projects: &rel}); !sameIDs(got, c.want...) {
			t.Errorf("%s: users %v, want %v", label, got, c.want)
		}
	}
}

// actor inserts a user that holds the READ of the users of the domain and the READ of the
// projects in readable, and returns the context of its requests.
func (e env) actor(t *testing.T, d entity.DomainID, readable ...uuid.UUID) context.Context {
	t.Helper()
	id := e.user(t, d)
	grant := func(scopeType string, scopeID uuid.UUID, typ string) {
		var role uuid.UUID
		err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ('r-'||$1::text, 'custom', 'ready', $2, $3) RETURNING id`,
			suffix(), scopeType, scopeID).Scan(&role)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, role, typ, int16(rbac.PermissionRead)); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, id, role); err != nil {
			t.Fatal(err)
		}
	}
	grant("domain", d.UUID(), "user")
	for _, p := range readable {
		grant("project", p, "project")
	}
	return actorCtx(entity.NewID[entity.UserKind](id), rbac.User)
}

// A scoped search reads the projects of a user the acting user may read only: a project the
// actor may not read neither matches a filter nor hides a user from none.
func TestScopedSearchLimitsTheProjectsOfTheRelationToTheReadableOnes(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	inSeen, inSecret := e.user(t, d), e.user(t, d)
	seen, seenID := e.projectOf(t, d, inSeen)
	secret, _ := e.projectOf(t, d, inSecret)
	ctx := e.actor(t, d, seenID)
	for label, c := range map[string]struct {
		rel  query.Relation[user.ProjectFilter]
		want []uuid.UUID
	}{
		"some of a readable project":     {query.Relation[user.ProjectFilter]{Some: nameIs(seen)}, []uuid.UUID{inSeen}},
		"some of a project not readable": {query.Relation[user.ProjectFilter]{Some: nameIs(secret)}, nil},
		"none of a project not readable": {query.Relation[user.ProjectFilter]{None: nameIs(secret)}, []uuid.UUID{inSeen, inSecret}},
		"exists true":                    {query.Relation[user.ProjectFilter]{Exists: ptr(true)}, []uuid.UUID{inSeen}},
		"exists false":                   {query.Relation[user.ProjectFilter]{Exists: ptr(false)}, []uuid.UUID{inSecret}},
		"every of the readable project":  {query.Relation[user.ProjectFilter]{Every: nameIs(seen)}, []uuid.UUID{inSeen, inSecret}},
	} {
		rel := c.rel
		res, err := e.store.ScopedSearch(ctx, []user.Scope{user.DomainScope(d)}, user.SearchInput{Filter: user.Filter{Projects: &rel}})
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		got := make([]uuid.UUID, 0, len(res.Items))
		for _, u := range res.Items {
			if u.ID.UUID() == inSeen || u.ID.UUID() == inSecret {
				got = append(got, u.ID.UUID())
			}
		}
		if !sameIDs(got, c.want...) {
			t.Errorf("%s: users %v, want %v", label, got, c.want)
		}
	}
	if got := e.search(t, d, user.Filter{Projects: &query.Relation[user.ProjectFilter]{Some: nameIs(secret)}}); !sameIDs(got, inSecret) {
		t.Errorf("admin some of the hidden project: users %v, want %v", got, inSecret)
	}
	// An Or branch on a project the actor may not read matches no user.
	or := user.Filter{Or: []user.Filter{{Projects: &query.Relation[user.ProjectFilter]{Some: nameIs(secret)}}}}
	res, err := e.store.ScopedSearch(ctx, []user.Scope{user.DomainScope(d)}, user.SearchInput{Filter: or})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range res.Items {
		if u.ID.UUID() == inSecret {
			t.Errorf("or of the hidden project matched the user %v", inSecret)
		}
	}
	// A superadmin reads every project, so nothing is limited.
	res, err = e.store.ScopedSearch(adminCtx(), []user.Scope{user.DomainScope(d)}, user.SearchInput{Filter: user.Filter{Projects: &query.Relation[user.ProjectFilter]{Some: nameIs(secret)}}})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, u := range res.Items {
		found = found || u.ID.UUID() == inSecret
	}
	if !found {
		t.Errorf("superadmin some of the hidden project did not match the user %v", inSecret)
	}
}

// A not operator on a column that may be NULL returns the NULL rows; equals does not.
func TestContainerAccountFilterReadsTheNullRows(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	unset, set := e.user(t, d), e.user(t, d)
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET container_main_gid = 1000 WHERE id = $1`, set); err != nil {
		t.Fatal(err)
	}
	gid := int64(1000)
	if got := e.search(t, d, user.Filter{ContainerMainGid: &query.IntFilter{NotEquals: &gid}}); !sameIDs(got, unset) {
		t.Errorf("notEquals: users %v, want the NULL user %v", got, unset)
	}
	if got := e.search(t, d, user.Filter{ContainerMainGid: &query.IntFilter{NotIn: []int64{gid}}}); !sameIDs(got, unset) {
		t.Errorf("notIn: users %v, want the NULL user %v", got, unset)
	}
	if got := e.search(t, d, user.Filter{ContainerMainGid: &query.IntFilter{Equals: &gid}}); !sameIDs(got, set) {
		t.Errorf("equals: users %v, want %v", got, set)
	}
}

func TestUserDomainDescriptionFilterKeepsTheNullRows(t *testing.T) {
	text := "about"
	for name, c := range map[string]struct {
		filter query.StringFilter
		null   bool
	}{
		"equals":     {query.StringFilter{Equals: &text}, false},
		"not equals": {query.StringFilter{NotEquals: &text}, true},
	} {
		st, err := userSpec(t).Statement(search.Query{
			Where:   userstore.FilterCond(user.Filter{Domain: &query.Relation[user.DomainFilter]{Some: &user.DomainFilter{Description: &c.filter}}}),
			Columns: []schema.AnyCol{schema.UsersID},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(st.SQL, `"description" IS NULL OR NOT`); got != c.null {
			t.Errorf("%s: matches NULL = %v, want %v: %s", name, got, c.null, st.SQL)
		}
	}
}
