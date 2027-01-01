package migrate_test

import (
	"database/sql"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/migrations"
)

const v1AssignmentsStep = "v1_resource_group_assignments"

// v1Assignments is the ids of the rows of openV1Assignments, by name.
type v1Assignments struct{ ids map[string]string }

// openV1Assignments is a database before the step with the rows of insertV1Assignments.
func openV1Assignments(t *testing.T) (*sql.DB, v1Assignments) {
	t.Helper()
	db := openBefore(t, v1AssignmentsStep)
	return db, insertV1Assignments(t, db)
}

// insertV1Assignments adds the resource group relations 0037 leaves of main. The user is a member of
// the projects a1 and a2. A resource group is named by what it was assigned to.
func insertV1Assignments(t *testing.T, db *sql.DB) v1Assignments {
	t.Helper()
	v := v1Assignments{ids: map[string]string{}}
	node := func(typ, id string) string {
		return queryID(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`, typ, id)
	}
	mustExec(t, db, `INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('up', 0, 0, 0, 0)`)
	mustExec(t, db, `INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0)`)
	nodes := map[string]string{}
	for _, name := range []string{"A", "B"} {
		v.ids[name] = queryID(t, db, `INSERT INTO public.domains (name, state) VALUES ($1, 'ready') RETURNING id`, name)
		node("domain", v.ids[name])
	}
	for _, p := range []struct{ name, domain, state, desired string }{
		{"a1", "A", "ready", ""},
		{"a2", "A", "ready", ""},
		{"a-deleted", "A", "deleted", ""},
		{"a-purge-requested", "A", "ready", "purged"},
		{"b1", "B", "ready", ""},
		{"b2", "B", "ready", ""},
	} {
		v.ids[p.name] = queryID(t, db, `INSERT INTO public.projects (domain_id, name, type, state, desired_state, deleted_at, total_resource_slots, allowed_vfolder_hosts, resource_policy)
			VALUES ($1, $2, 'general', $3::text, NULLIF($4, ''), CASE WHEN $3::text = 'deleted' THEN now() END, '{}', '{}', 'pp') RETURNING id`,
			v.ids[p.domain], p.name, p.state, p.desired)
		nodes[p.name] = node("project", v.ids[p.name])
	}
	v.ids["u"] = queryID(t, db, `WITH rp AS (INSERT INTO public.resource_policies (name, default_for_unspecified) VALUES ('rp', 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO public.storage_policies (name) VALUES ('sp') RETURNING id)
		INSERT INTO public.users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT 'u', 'u@example.com', $1, 'user', 'up', false, rp.id, sp.id FROM rp, sp RETURNING id`, v.ids["A"])
	user := node("user", v.ids["u"])
	for _, p := range []string{"a1", "a2"} {
		mustExec(t, db, `INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $2, false)`, nodes[p], user)
	}
	profile := queryID(t, db, `INSERT INTO public.scheduling_profiles (name, scheduler, handler_options) VALUES ('s', 'fifo', '{}') RETURNING id`)
	for _, c := range []struct {
		name      string
		relations []string
	}{
		{"domain-only", []string{"A"}},
		{"project-only", []string{"a1"}},
		{"both", []string{"A", "a1"}},
		{"keypair-only", nil},
		{"deleted-project", []string{"a-deleted", "a-purge-requested"}},
		{"cross-domain", []string{"A", "b1"}},
	} {
		v.ids[c.name] = queryID(t, db, `INSERT INTO public.resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, c.name, profile)
		node("resource_group", v.ids[c.name])
		for _, scope := range c.relations {
			if scope == "A" || scope == "B" {
				mustExec(t, db, `INSERT INTO public.domain_resource_group_relations (domain_id, resource_group_id) VALUES ($1, $2)`, v.ids[scope], v.ids[c.name])
			} else {
				mustExec(t, db, `INSERT INTO public.project_resource_group_relations (project_id, resource_group_id) VALUES ($1, $2)`, v.ids[scope], v.ids[c.name])
			}
		}
	}
	// The relations of the keypairs of the user.
	for _, g := range []string{"keypair-only", "domain-only", "project-only"} {
		mustExec(t, db, `INSERT INTO public.user_resource_group_relations (user_id, resource_group_id) VALUES ($1, $2)`, v.ids["u"], v.ids[g])
	}
	return v
}

// assignedTo lists the domains and the projects a resource group is assigned to.
func assignedTo(t *testing.T, db *sql.DB, group string) string {
	t.Helper()
	return queryText(t, db, `SELECT string_agg(s.name, ' ' ORDER BY s.name COLLATE "C") FROM (
			SELECT d.name, r.resource_group_id FROM public.domain_resource_group_relations r JOIN public.domains d ON d.id = r.domain_id
			UNION ALL
			SELECT p.name, r.resource_group_id FROM public.project_resource_group_relations r JOIN public.projects p ON p.id = r.project_id
		) s JOIN public.resource_groups g ON g.id = s.resource_group_id WHERE g.name = '`+group+`'`)
}

// publicSearchPath begins a read in the search path of the product: the migrations leave the one of
// their session empty.
func publicSearchPath(t *testing.T, db *sql.DB) *sql.Tx {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	if _, err := tx.ExecContext(t.Context(), `SET LOCAL search_path = public`); err != nil {
		t.Fatal(err)
	}
	return tx
}

// usable answers the query a session create of v2 asks about the user u.
func (v v1Assignments) usable(t *testing.T, db *sql.DB, project, group string) bool {
	t.Helper()
	file, err := os.ReadFile("../../api/session/queries.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(file), "-- name: IsResourceGroupUsable :one\n")
	if !found {
		t.Fatal("no IsResourceGroupUsable")
	}
	query, _, _ := strings.Cut(rest, ";")
	var ok bool
	if err := publicSearchPath(t, db).QueryRowContext(t.Context(), query, pgx.NamedArgs{
		"project_id": v.ids[project], "domain_id": v.ids["A"], "resource_group_id": v.ids[group], "user_id": v.ids["u"],
	}).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

// The resource groups of a domain go to its projects and those of a project to its domain, by the
// domain relations of before the run only.
func TestMigration0154V1ResourceGroupAssignmentsMoveToProjectsAndDomains(t *testing.T) {
	t.Parallel()
	db, v := openV1Assignments(t)

	mustUpThrough(t, db, v1AssignmentsStep)
	mustUpThrough(t, db, v1AssignmentsStep)

	for name, c := range map[string]struct {
		group, assigned string
		a1, a2          bool
	}{
		"domain only":             {"domain-only", "A a1 a2", true, true},
		"project only":            {"project-only", "A a1", true, false},
		"domain and project":      {"both", "A a1 a2", true, true},
		"keypair only":            {"keypair-only", "", false, false},
		"deleted project":         {"deleted-project", "a-deleted a-purge-requested", false, false},
		"domain A and project B1": {"cross-domain", "A B a1 a2 b1", true, true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := assignedTo(t, db, c.group); got != c.assigned {
				t.Errorf("assigned to %q, want %q", got, c.assigned)
			}
			if a1, a2 := v.usable(t, db, "a1", c.group), v.usable(t, db, "a2", c.group); a1 != c.a1 || a2 != c.a2 {
				t.Errorf("usable in a1 %v and a2 %v, want %v and %v", a1, a2, c.a1, c.a2)
			}
		})
	}
}

// Each added relation gets the graph rows of a link: the scope governs the group under READ and
// holds READ of it. A relation that existed gets none.
func TestMigration0154AddedRelationsGetTheGraphRowsOfALink(t *testing.T) {
	t.Parallel()
	db, _ := openV1Assignments(t)

	mustUpThrough(t, db, v1AssignmentsStep)

	// The rows of a relation, one line for each scope and resource group that has all three.
	got := sortedColumn(t, db, `SELECT g.name || ' ' || coalesce(d.name, p.name)
		FROM public.scope_bindings b
		JOIN public.virtual_entities gn ON gn.id = b.virtual_entity_id AND gn.entity_type = 'resource_group'
		JOIN public.virtual_entities sn ON sn.id = b.scope_entity_id
		JOIN public.entity_memberships m ON m.virtual_entity_id = gn.id AND m.member_entity_id = sn.id AND m.capped
		JOIN public.entity_membership_caps c ON c.membership_id = m.id AND c.permission = 1 AND c.all_fields
		JOIN public.resource_groups g ON g.id = gn.entity_id
		LEFT JOIN public.domains d ON sn.entity_type = 'domain' AND d.id = sn.entity_id
		LEFT JOIN public.projects p ON sn.entity_type = 'project' AND p.id = sn.entity_id
		WHERE b.permission_cap = 1`)
	want := []string{"both a2", "cross-domain B", "cross-domain a1", "cross-domain a2", "domain-only a1", "domain-only a2", "project-only A"}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("graph rows of %q, want %q", got, want)
	}
}

// With the domains taking the resource groups of the projects first, the group of one project
// opens to the other projects of the domain.
func TestMigration0154TheOtherOrderOpensAProjectGroupToTheDomain(t *testing.T) {
	t.Parallel()
	db, v := openV1Assignments(t)
	names, err := fs.Glob(migrations.Files, "*_"+v1AssignmentsStep+".sql")
	if err != nil || len(names) != 1 {
		t.Fatalf("files of %s: %v, %v", v1AssignmentsStep, names, err)
	}
	body, err := fs.ReadFile(migrations.Files, names[0])
	if err != nil {
		t.Fatal(err)
	}
	head, rest, found1 := strings.Cut(string(body), "-- 1. ")
	toProjects, rest, found2 := strings.Cut(rest, "-- 2. ")
	toDomains, tail, found3 := strings.Cut(rest, "-- 3. ")
	if !found1 || !found2 || !found3 {
		t.Fatal("the file has no numbered steps")
	}

	mustExec(t, db, head+"-- "+toDomains+"-- "+toProjects+"-- "+tail)

	if !v.usable(t, db, "a2", "project-only") {
		t.Error("the other order does not open the group of a1 to a2")
	}
}

// The query of the upgrade guide lists the projects where a user had a resource group from a
// keypair and cannot use it after the run.
func TestMigration0154TheGuideListsWhatAKeypairAssignmentLoses(t *testing.T) {
	t.Parallel()
	db, _ := openV1Assignments(t)
	mustUpThrough(t, db, v1AssignmentsStep)
	guide, err := os.ReadFile("../../../../migrations/docs/upgrade.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(guide), "## Resource group assignments (`0154`)")
	if !found {
		t.Fatal("the guide has no part for the file")
	}
	_, rest, _ = strings.Cut(rest, "```sql\n")
	query, _, found := strings.Cut(rest, "```")
	if !found {
		t.Fatal("the guide has no query")
	}
	rows, err := publicSearchPath(t, db).QueryContext(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var userID, email, groupID, group, projectID, project string
		if err := rows.Scan(&userID, &email, &groupID, &group, &projectID, &project); err != nil {
			t.Fatal(err)
		}
		got = append(got, group+" "+project)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"keypair-only a1", "keypair-only a2", "project-only a2"}; !slices.Equal(got, want) {
		t.Errorf("guide lists %q, want %q", got, want)
	}
}

// The run reports the relations it adds and the projects of a domain with resource groups that it
// leaves out.
func TestMigration0154NoticesTheAddedRelationsAndTheProjectsLeftOut(t *testing.T) {
	db, notices := noticingBefore(t, v1AssignmentsStep)
	insertV1Assignments(t, db)

	mustUpThrough(t, db, v1AssignmentsStep)

	logged := strings.Join(notices(), "\n")
	for _, want := range []string{
		"5 resource group relations of projects and 2 of domains were added",
		"2 deleted or purge requested projects did not take the resource groups of their domain",
	} {
		if !strings.Contains(logged, want) {
			t.Errorf("no notice %q in %q", want, logged)
		}
	}
}

// A database with no relation, as a new one, gets no row.
func TestMigration0154ADatabaseWithNoRelationGetsNone(t *testing.T) {
	t.Parallel()
	db := openThrough(t, v1AssignmentsStep)
	wantText(t, db, "0 0", `SELECT (SELECT count(*) FROM public.domain_resource_group_relations)::text || ' ' ||
		(SELECT count(*) FROM public.project_resource_group_relations)::text`)
}
