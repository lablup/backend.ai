package userstore_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/search"
	userstore "github.com/lablup/backend.ai/internal/store/api/user"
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
			[]string{"NOT (EXISTS", `"virtual_entities"`, `"entity_memberships"`, `"projects"`},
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
// their nodes. It returns the name of the project.
func (e env) projectOf(t *testing.T, d entity.DomainID, member uuid.UUID) string {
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
	node := func(typ string, id uuid.UUID) uuid.UUID {
		var n uuid.UUID
		if err := e.pool.QueryRow(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`, typ, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	p, u := node("project", id), node("user", member)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $2, false)`, p, u); err != nil {
		t.Fatal(err)
	}
	return name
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
	name := e.projectOf(t, d, member)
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
