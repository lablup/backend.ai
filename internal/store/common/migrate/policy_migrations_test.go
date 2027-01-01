package migrate_test

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// The files of the policy migrations are named by what they do, so the tests find them by the
// name and not by the number.
const (
	resourcePoliciesStep = "resource_policies"
	storagePoliciesStep  = "storage_policies"
	groupProfilesStep    = "resource_group_profiles"
	groupRelationsStep   = "resource_group_relations"
	presetsStep          = "resource_presets"
	fairSharesStep       = "fair_shares"
	usageBucketsStep     = "usage_buckets"
	policyGraphStep      = "policy_graph"
)

// dbBefore returns a database of main: the migrations before the first one of the session area,
// so a seed has the shape of main and the migrations of the other areas apply on it before the
// policy ones.
func dbBefore(t *testing.T) *sql.DB {
	t.Helper()
	return openFrom(t, migrationsBefore(t, firstSessionMigration))
}

// policyBefore returns a database in the shape of main for the tables of the policy area: the
// migrations of the session, storage and registry areas before the first policy migration are
// applied, and they leave these tables as main wrote them. The seeds of the policy tests are
// rows of those tables.
func policyBefore(t *testing.T) *sql.DB {
	t.Helper()
	return openBefore(t, "resource_slot_type_columns")
}

func upThrough(t *testing.T, db *sql.DB, step string) error {
	t.Helper()
	return migrate.UpFS(t.Context(), db, migrationFiles(t, step, true))
}

func mustUpThrough(t *testing.T, db *sql.DB, step string) {
	t.Helper()
	if err := upThrough(t, db, step); err != nil {
		t.Fatal(err)
	}
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
}

func queryText(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	var out sql.NullString
	if err := db.QueryRowContext(t.Context(), query).Scan(&out); err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
	return out.String
}

func wantText(t *testing.T, db *sql.DB, want, query string) {
	t.Helper()
	if got := queryText(t, db, query); got != want {
		t.Errorf("%s\n got %q, want %q", query, got, want)
	}
}

func wantError(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("the migration succeeded, want an error with %q", parts)
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q lacks %q", err, p)
		}
	}
}

const (
	pDomain1  = "0192b000-0000-7000-8000-000000000001"
	pDomain2  = "0192b000-0000-7000-8000-000000000002"
	pUser1    = "0192b000-0000-7000-8000-000000000011"
	pUser2    = "0192b000-0000-7000-8000-000000000012"
	pUser3    = "0192b000-0000-7000-8000-000000000013"
	pUser4    = "0192b000-0000-7000-8000-000000000014"
	pProject1 = "0192b000-0000-7000-8000-000000000021"
	pProject2 = "0192b000-0000-7000-8000-000000000022"
	pProject3 = "0192b000-0000-7000-8000-000000000023"
	pGroup1   = "0192b000-0000-7000-8000-000000000031"
	pGroup2   = "0192b000-0000-7000-8000-000000000032"
	pAbsent   = "0192b000-0000-7000-8000-0000000000ff"
)

// seedPolicies is a database of main with two domains, two slots, the three kinds of resource
// policy, four users and three projects.
const seedPolicies = `
INSERT INTO public.domains (id, name, state, total_resource_slots) VALUES
	('` + pDomain1 + `', 'd1', 'ready', '{"cpu": "100"}'),
	('` + pDomain2 + `', 'd2', 'ready', '{}');
INSERT INTO public.resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count'), ('mem', 'bytes');
INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count, max_concurrent_logins) VALUES
	('default', 10, 0, 3, 5, 2),
	('up2', 0, 100, 0, 0, 0);
INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES
	('default', 4, 0, 0),
	('pp2', 0, 0, -1);
INSERT INTO public.keypair_resource_policies (name, is_default, default_for_unspecified, total_resource_slots, max_concurrent_sessions,
		max_containers_per_session, idle_timeout, allowed_vfolder_hosts, max_pending_session_resource_slots, max_priority,
		max_pending_session_count, max_concurrent_sftp_sessions) VALUES
	('kp-default', true, 'LIMITED', '{"cpu": "8", "mem": "Infinity"}', 0, 3, 0, '{}', '{"cpu": "2"}', 5, 0, 1),
	('kp2', false, 'UNLIMITED', '{}', 4, 0, 0, '{}', NULL, NULL, NULL, 1);
INSERT INTO public.users (id, username, email, status, domain_name, domain_id, role, resource_policy, sudo_session_enabled) VALUES
	('` + pUser1 + `', 'u1', 'u1@example.com', 'active', 'd1', '` + pDomain1 + `', 'user', 'default', false),
	('` + pUser2 + `', 'u2', 'u2@example.com', 'active', 'd1', '` + pDomain1 + `', 'user', 'up2', false),
	('` + pUser3 + `', 'u3', 'u3@example.com', 'active', 'd1', '` + pDomain1 + `', 'user', 'default', false),
	('` + pUser4 + `', 'u4', 'u4@example.com', 'active', 'd1', '` + pDomain1 + `', 'user', 'default', false);
INSERT INTO public.keypairs (access_key, secret_key, is_active, is_default, "user", resource_policy, created_at) VALUES
	('AK1', 's', true, true, '` + pUser1 + `', 'kp-default', now()),
	('AK2', 's', true, true, '` + pUser2 + `', 'kp2', now()),
	('AK3', 's', true, true, '` + pUser3 + `', 'kp2', now()),
	('AK4A', 's', false, true, '` + pUser4 + `', 'kp-default', now()),
	('AK4B', 's', true, false, '` + pUser4 + `', 'kp2', now());
INSERT INTO public.projects (id, name, domain_name, total_resource_slots, allowed_vfolder_hosts, dotfiles, resource_policy, type) VALUES
	('` + pProject1 + `', 'p1', 'd1', '{"cpu": "4"}', '{}', ''::bytea, 'default', 'general'),
	('` + pProject2 + `', 'p2', 'd1', '{}', '{}', ''::bytea, 'default', 'general'),
	('` + pProject3 + `', 'p3', 'd1', '{"cpu": "1"}', '{}', ''::bytea, 'pp2', 'general');
`

func TestMigration0034ResourcePoliciesMergeThePoliciesOfMain(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustUpThrough(t, db, resourcePoliciesStep)

	t.Run("a keypair policy of one combination keeps its name", func(t *testing.T) {
		wantText(t, db, "LIMITED/true/3/true/5", `SELECT default_for_unspecified || '/' || is_user_default || '/' || max_containers_per_session || '/' || has_pending_resource_limit || '/' || max_tier
			FROM public.resource_policies WHERE name = 'kp-default'`)
	})
	t.Run("a limit of 0 or less is no limit", func(t *testing.T) {
		wantText(t, db, "NULL/NULL/1", `SELECT COALESCE(max_concurrent_sessions::text, 'NULL') || '/' || COALESCE(max_pending_session_count::text, 'NULL')
			|| '/' || COALESCE(max_concurrent_sftp_sessions::text, 'NULL') FROM public.resource_policies WHERE name = 'kp-default'`)
		wantText(t, db, "3/5/2", `SELECT max_session_count_per_model_session || '/' || max_customized_image_count || '/' || max_concurrent_logins
			FROM public.resource_policies WHERE name = 'kp-default'`)
	})
	t.Run("max_concurrent_logins of 0 stays 0, and so do the other counts that mean none", func(t *testing.T) {
		wantText(t, db, "0/0/0", `SELECT max_session_count_per_model_session || '/' || max_customized_image_count || '/' || max_concurrent_logins
			FROM public.resource_policies WHERE name = 'kp2-up2'`)
	})
	t.Run("a keypair policy of two combinations is named after the user policy too", func(t *testing.T) {
		wantText(t, db, "kp2-default,kp2-up2", `SELECT string_agg(name, ',' ORDER BY name) FROM public.resource_policies WHERE name LIKE 'kp2-%'`)
	})
	t.Run("the slots, an infinite quantity and the pending slots", func(t *testing.T) {
		wantText(t, db, "cpu/total/8.000000,mem/total/NULL,cpu/pending/2.000000", `SELECT string_agg(t.slot_name || '/' || s.limit_type || '/' || COALESCE(s.quantity::text, 'NULL'), ',' ORDER BY s.limit_type DESC, t.slot_name)
			FROM public.resource_policy_slots s JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id
			JOIN public.resource_policies p ON p.id = s.resource_policy_id WHERE p.name = 'kp-default'`)
	})
	t.Run("a user takes the policy of its first keypair (is_default, then is_active, then created_at) and its user policy", func(t *testing.T) {
		want := map[string]string{"u1": "kp-default", "u2": "kp2-up2", "u3": "kp2-default", "u4": "kp-default"}
		for user, policy := range want {
			wantText(t, db, policy, `SELECT p.name FROM public.users u JOIN public.resource_policies p ON p.id = u.resource_policy_id WHERE u.username = '`+user+`'`)
		}
	})
	t.Run("a project policy is made for each total_resource_slots", func(t *testing.T) {
		wantText(t, db, "project-pp2/UNLIMITED/NULL/1", `SELECT p.name || '/' || p.default_for_unspecified || '/' || COALESCE(p.max_network_count::text, 'NULL')
			|| '/' || (SELECT quantity::int FROM public.resource_policy_slots WHERE resource_policy_id = p.id)
			FROM public.projects g JOIN public.resource_policies p ON p.id = g.resource_policy_id WHERE g.name = 'p3'`)
		wantText(t, db, "2", `SELECT count(DISTINCT resource_policy_id) FROM public.projects WHERE name IN ('p1', 'p2')`)
		wantText(t, db, "p2", `SELECT g.name FROM public.projects g JOIN public.resource_policies p ON p.id = g.resource_policy_id WHERE p.is_project_default`)
	})
	t.Run("a domain policy is made for the slots of a domain and a domain without slots has none", func(t *testing.T) {
		wantText(t, db, "domain-1/100", `SELECT p.name || '/' || s.quantity::int FROM public.domains d JOIN public.resource_policies p ON p.id = d.resource_policy_id
			JOIN public.resource_policy_slots s ON s.resource_policy_id = p.id WHERE d.name = 'd1'`)
		wantText(t, db, "", `SELECT resource_policy_id::text FROM public.domains WHERE name = 'd2'`)
	})
	t.Run("the old policy tables stay", func(t *testing.T) {
		wantText(t, db, "2/2/2", `SELECT (SELECT count(*) FROM public.keypair_resource_policies) || '/' || (SELECT count(*) FROM public.user_resource_policies)
			|| '/' || (SELECT count(*) FROM public.project_resource_policies)`)
	})
}

func TestMigration0034ResourcePoliciesRefuseAnUnregisteredSlot(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ seed, owner string }{
		"keypair policy": {`UPDATE public.keypair_resource_policies SET total_resource_slots = '{"ghost": "1"}' WHERE name = 'kp2'`, "keypair resource policy kp2"},
		"pending slots":  {`UPDATE public.keypair_resource_policies SET max_pending_session_resource_slots = '{"ghost": "1"}' WHERE name = 'kp2'`, "keypair resource policy kp2 (pending)"},
		"project":        {`UPDATE public.projects SET total_resource_slots = '{"ghost": "1"}' WHERE name = 'p1'`, "projects that became project-default"},
		"domain":         {`UPDATE public.domains SET total_resource_slots = '{"ghost": "1"}' WHERE name = 'd2'`, "domains that became domain-"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := policyBefore(t)
			mustExec(t, db, seedPolicies)
			mustExec(t, db, c.seed)
			wantError(t, upThrough(t, db, resourcePoliciesStep), c.owner, "ghost")
		})
	}
}

func TestMigration0034ResourcePoliciesKeypairPolicyOfAUserWithoutKeypair(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, `DELETE FROM public.keypairs WHERE "user" = '`+pUser1+`'`)
	mustUpThrough(t, db, resourcePoliciesStep)
	wantText(t, db, "kp-default", `SELECT p.name FROM public.users u JOIN public.resource_policies p ON p.id = u.resource_policy_id WHERE u.username = 'u1'`)
}

func TestMigration0034ResourcePoliciesRefuseAUserWithoutAnyKeypairPolicy(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, `DELETE FROM public.keypairs WHERE "user" = '`+pUser1+`'`)
	mustExec(t, db, `UPDATE public.keypair_resource_policies SET is_default = false`)
	wantError(t, upThrough(t, db, resourcePoliciesStep), "u1", "no keypair resource policy")
}

func TestMigration0034ResourcePoliciesReadNullAndUnitValues(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, `UPDATE public.keypair_resource_policies SET max_pending_session_resource_slots = 'null'::jsonb WHERE name = 'kp-default'`)
	mustExec(t, db, `UPDATE public.keypair_resource_policies SET total_resource_slots = '{"cpu": null, "mem": "16g"}' WHERE name = 'kp2'`)
	mustExec(t, db, `UPDATE public.projects SET total_resource_slots = 'null'::jsonb WHERE name = 'p1'`)
	mustExec(t, db, `UPDATE public.domains SET total_resource_slots = '{"cpu": "9223372036854775807"}' WHERE name = 'd1'`)
	mustUpThrough(t, db, resourcePoliciesStep)

	wantText(t, db, "false/0", `SELECT has_pending_resource_limit || '/' || (SELECT count(*) FROM public.resource_policy_slots WHERE resource_policy_id = p.id AND limit_type = 'pending')
		FROM public.resource_policies p WHERE name = 'kp-default'`)
	wantText(t, db, "mem:17179869184", `SELECT string_agg(t.slot_name || ':' || s.quantity::bigint, ',') FROM public.resource_policy_slots s
		JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id WHERE s.resource_policy_id = (SELECT id FROM public.resource_policies WHERE name = 'kp2-default')`)
	wantText(t, db, "0", `SELECT count(*) FROM public.resource_policy_slots s JOIN public.projects g ON g.resource_policy_id = s.resource_policy_id WHERE g.name = 'p1'`)
	wantText(t, db, "cpu:NULL", `SELECT string_agg(t.slot_name || ':' || COALESCE(s.quantity::text, 'NULL'), ',') FROM public.resource_policy_slots s
		JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id JOIN public.domains d ON d.resource_policy_id = s.resource_policy_id WHERE d.name = 'd1'`)
}

func TestMigration0034ResourcePoliciesLeaveTheUserLimitsNullWhereNoUserPolicyApplies(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, `INSERT INTO public.keypair_resource_policies (name, is_default, default_for_unspecified, total_resource_slots, max_concurrent_sessions,
		max_containers_per_session, idle_timeout, allowed_vfolder_hosts) VALUES ('kp-unused', false, 'LIMITED', '{}', 1, 1, 0, '{}')`)
	mustUpThrough(t, db, resourcePoliciesStep)
	for _, name := range []string{"project-pp2", "domain-1", "kp-unused"} {
		wantText(t, db, "NULL/NULL/NULL", `SELECT COALESCE(max_session_count_per_model_session::text, 'NULL') || '/' || COALESCE(max_customized_image_count::text, 'NULL')
			|| '/' || COALESCE(max_concurrent_logins::text, 'NULL') FROM public.resource_policies WHERE name = '`+name+`'`)
	}
}

func TestMigration0034ResourcePoliciesRefuseValuesThatCannotMove(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		update string
		want   []string
	}{
		"a quantity too large": {`UPDATE public.keypair_resource_policies SET total_resource_slots = '{"cpu": "1000000000000000000"}' WHERE name = 'kp2'`,
			[]string{"keypair resource policy kp2", "cpu", "too large"}},
		"a quantity that is not a number": {`UPDATE public.keypair_resource_policies SET total_resource_slots = '{"cpu": "many"}' WHERE name = 'kp2'`,
			[]string{"keypair resource policy kp2", "cpu", "many"}},
		"a name over 256 characters": {`INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count) VALUES (repeat('x', 253), 0, 0, 0, 0);
			UPDATE public.users SET resource_policy = repeat('x', 253) WHERE username = 'u3'`, []string{"longer than 256"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := policyBefore(t)
			mustExec(t, db, seedPolicies)
			mustExec(t, db, c.update)
			wantError(t, upThrough(t, db, resourcePoliciesStep), c.want...)
		})
	}
}

// seedStorage adds two storage volumes to seedPolicies and the allowed hosts of a domain, a
// project and a keypair resource policy.
const seedStorage = `
INSERT INTO public.storage_backend_types (id, name) VALUES ('0192b000-0000-7000-8000-0000000000a1', 'vfs');
INSERT INTO public.storage_backends (id, name, storage_backend_type_id) VALUES ('0192b000-0000-7000-8000-0000000000a2', 'b1', '0192b000-0000-7000-8000-0000000000a1');
INSERT INTO public.storage_volumes (name, storage_backend_id) VALUES
	('vol1', '0192b000-0000-7000-8000-0000000000a2'),
	('vol2', '0192b000-0000-7000-8000-0000000000a2');
UPDATE public.domains SET allowed_vfolder_hosts = '{"local:vol1": ["create-vfolder", "upload-file"]}' WHERE name = 'd1';
UPDATE public.projects SET allowed_vfolder_hosts = '{"local:vol1": ["upload-file", "create-vfolder"], "local:vol2": []}' WHERE name = 'p1';
UPDATE public.keypair_resource_policies SET allowed_vfolder_hosts = '{"local:vol2": ["mount-in-session"]}' WHERE name = 'kp-default';
`

func TestMigration0035StoragePoliciesMoveTheFolderLimitsAndTheAllowedHosts(t *testing.T) {
	t.Parallel()
	db := dbBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedStorage)
	mustUpThrough(t, db, storagePoliciesStep)

	t.Run("a policy for each user policy and project policy", func(t *testing.T) {
		wantText(t, db, "10/NULL/true/false", `SELECT max_vfolder_count || '/' || COALESCE(max_quota_scope_size::text, 'NULL') || '/' || is_user_default || '/' || is_project_default
			FROM public.storage_policies WHERE name = 'default'`)
		wantText(t, db, "NULL/100", `SELECT COALESCE(max_vfolder_count::text, 'NULL') || '/' || max_quota_scope_size FROM public.storage_policies WHERE name = 'up2'`)
		wantText(t, db, "4/true", `SELECT max_vfolder_count || '/' || is_project_default FROM public.storage_policies WHERE name = 'project-default'`)
		wantText(t, db, "u1:default,u2:up2", `SELECT string_agg(u.username || ':' || p.name, ',' ORDER BY u.username) FROM public.users u
			JOIN public.storage_policies p ON p.id = u.storage_policy_id WHERE u.username IN ('u1', 'u2')`)
		wantText(t, db, "p1:project-default,p3:project-pp2", `SELECT string_agg(g.name || ':' || p.name, ',' ORDER BY g.name) FROM public.projects g
			JOIN public.storage_policies p ON p.id = g.storage_policy_id WHERE g.name IN ('p1', 'p3')`)
	})
	t.Run("a storage group for each storage volume", func(t *testing.T) {
		wantText(t, db, "vol1,vol2", `SELECT string_agg(name, ',' ORDER BY name) FROM public.storage_groups`)
		wantText(t, db, "vol1:vol1,vol2:vol2", `SELECT string_agg(v.name || ':' || g.name, ',' ORDER BY v.name) FROM public.storage_volumes v JOIN public.storage_groups g ON g.id = v.storage_group_id`)
	})
	t.Run("a host is `<proxy>:<volume>`, the operations of a host are sorted, and the same operations share a policy", func(t *testing.T) {
		const ops = `SELECT array_to_string(p.permissions, ',') FROM public.%[1]s a JOIN public.storage_policies p ON p.id = a.storage_policy_id
			JOIN public.storage_groups g ON g.id = a.storage_group_id WHERE g.name = '%[2]s'`
		hosts := func(table, volume string) string { return fmt.Sprintf(ops, table, volume) }
		wantText(t, db, "create-vfolder,upload-file", hosts("domain_storage_group_assignments", "vol1"))
		wantText(t, db, "create-vfolder,upload-file", hosts("project_storage_group_assignments", "vol1")+" AND a.project_id = '"+pProject1+"'")
		wantText(t, db, "", hosts("project_storage_group_assignments", "vol2")+" AND a.project_id = '"+pProject1+"'")
		wantText(t, db, "1", `SELECT count(*) FROM public.storage_policies WHERE name LIKE 'permissions-%' AND permissions = ARRAY['create-vfolder', 'upload-file']::varchar[]`)
	})
	t.Run("the keypair policy hosts go to the users of the policy", func(t *testing.T) {
		wantText(t, db, "u1:vol2:mount-in-session,u4:vol2:mount-in-session", `SELECT string_agg(u.username || ':' || g.name || ':' || array_to_string(p.permissions, ','), ',' ORDER BY u.username)
			FROM public.user_storage_group_assignments a JOIN public.users u ON u.id = a.user_id JOIN public.storage_groups g ON g.id = a.storage_group_id
			JOIN public.storage_policies p ON p.id = a.storage_policy_id`)
	})
	t.Run("no storage profile is made", func(t *testing.T) {
		wantText(t, db, "0", `SELECT count(*) FROM public.storage_profiles`)
	})
}

func TestMigration0035StoragePoliciesTakeTheKeypairHostsOfActiveOrDefaultKeypairsOnly(t *testing.T) {
	t.Parallel()
	db := dbBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedStorage)
	mustExec(t, db, `INSERT INTO public.keypairs (access_key, secret_key, is_active, is_default, "user", resource_policy, created_at)
		VALUES ('AK2OLD', 's', false, false, '`+pUser2+`', 'kp-default', now())`)
	mustUpThrough(t, db, storagePoliciesStep)
	wantText(t, db, "0", `SELECT count(*) FROM public.user_storage_group_assignments WHERE user_id = '`+pUser2+`'`)
}

func TestMigration0035StoragePoliciesRefuseNamesThatCollide(t *testing.T) {
	t.Parallel()
	db := dbBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, `INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count) VALUES ('project-default', 0, 0, 0, 0)`)
	wantError(t, upThrough(t, db, storagePoliciesStep), "project-default", "more than one policy")
}

func TestMigration0035StoragePoliciesGiveAHostNobodyDeclaredTheGroupOfItsVolume(t *testing.T) {
	t.Parallel()
	db := dbBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedStorage)
	mustExec(t, db, `UPDATE public.domains SET allowed_vfolder_hosts = '{"local:ghost-vol": ["create-vfolder"]}' WHERE name = 'd1'`)
	mustUpThrough(t, db, storagePoliciesStep)
	wantText(t, db, "ghost-vol:create-vfolder", `SELECT g.name || ':' || array_to_string(p.permissions, ',') FROM public.domain_storage_group_assignments a
		JOIN public.storage_groups g ON g.id = a.storage_group_id JOIN public.storage_policies p ON p.id = a.storage_policy_id`)
}

const seedGroups = `
INSERT INTO public.resource_groups (id, name, driver, driver_opts, scheduler, use_host_network, scheduler_opts, default_session_options, default_deployment_options, fair_share_spec, is_active, is_public) VALUES
	('` + pGroup1 + `', 'g1', 'static', '{}', 'fifo', true,
	 '{"allowed_session_types": ["interactive", "batch"], "pending_timeout": 30.5, "agent_selection_strategy": "concentrated",
	   "allow_fractional_resource_fragmentation": false, "route_cleanup_target_statuses": ["unhealthy", "degraded"],
	   "preemption": {"enabled": true, "order": "newest", "mode": "reschedule", "preemption_min_runtime": 60, "victim_scope": "project"}}',
	 '{"priority": 20, "job_priority": 3, "is_preemptible": false, "cluster_mode": "multi-node", "agent_selection_policy": "preferred",
	   "handler_options": {"default": {"timeout": 100}, "by_handler": {"schedule-sessions": {"timeout": 5}, "unknown": {"timeout": 1}}},
	   "default_kernel_execution_spec": {"resource_input": {"resources": [{"resource_type": "cpu", "quantity": "2"}], "resource_opts": {"shmem": "1073741824"}},
	     "environ": {"A": "1"}, "startup_command": "run", "batch_timeout_sec": 60}}',
	 '{"handler_options": {"default": {"timeout": 900}}, "agent_selection_policy": "preferred"}',
	 '{"half_life_days": 3, "lookback_days": 10, "default_weight": 2.5, "resource_weights": {"cpu": "2.0"}}', NULL, true),
	('` + pGroup2 + `', 'default', 'static', '{}', 'lifo', false, '{}', '{}', '{}', NULL, true, true);
`

func TestMigration0036ResourceGroupsGetASchedulingProfileEach(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustUpThrough(t, db, groupProfilesStep)

	t.Run("each group has its own profile named after it", func(t *testing.T) {
		wantText(t, db, "default:true:lifo,g1:false:fifo", `SELECT string_agg(p.name || ':' || p.is_default || ':' || p.scheduler, ',' ORDER BY p.name)
			FROM public.resource_groups g JOIN public.scheduling_profiles p ON p.id = g.scheduling_profile_id`)
		wantText(t, db, "2", `SELECT count(DISTINCT scheduling_profile_id) FROM public.resource_groups`)
	})
	t.Run("the settings of a group are kept in its profile", func(t *testing.T) {
		wantText(t, db, "concentrated/30.5/false/true/newest/reschedule/60/project/{degraded,unhealthy}", `SELECT agent_selector || '/' || pending_timeout_seconds || '/' || allow_fractional_resource_fragmentation
			|| '/' || preemption_enabled || '/' || preemption_order || '/' || preemption_mode || '/' || preemption_min_runtime_seconds || '/' || preemption_victim_scope
			|| '/' || deployment_route_cleanup_target_statuses::text FROM public.scheduling_profiles WHERE name = 'g1'`)
		wantText(t, db, "20/3/false/preferred/900", `SELECT default_tier || '/' || default_priority || '/' || default_is_preemptible || '/' || default_agent_selection_policy
			|| '/' || deployment_default_deploying_timeout_seconds FROM public.scheduling_profiles WHERE name = 'g1'`)
		wantText(t, db, "3/10/2.5000", `SELECT fair_share_half_life_days || '/' || fair_share_lookback_days || '/' || fair_share_default_weight FROM public.scheduling_profiles WHERE name = 'g1'`)
		wantText(t, db, "true", `SELECT handler_options = '{"default": {"timeout": 100}, "by_handler": {"schedule": {"timeout": 5}}}'::jsonb FROM public.scheduling_profiles WHERE name = 'g1'`)
		wantText(t, db, "cpu:2", `SELECT string_agg(t.slot_name || ':' || w.weight::int, ',') FROM public.scheduling_profile_fair_share_weights w
			JOIN public.resource_slot_types t ON t.id = w.resource_slot_type_id JOIN public.scheduling_profiles p ON p.id = w.scheduling_profile_id WHERE p.name = 'g1'`)
	})
	t.Run("a group with no setting takes the defaults of the code", func(t *testing.T) {
		wantText(t, db, "dispersed/0/10/0/true/7200/{unhealthy}/7/28/1.0000", `SELECT agent_selector || '/' || pending_timeout_seconds || '/' || default_tier || '/' || default_priority
			|| '/' || default_is_preemptible || '/' || deployment_default_deploying_timeout_seconds || '/' || deployment_route_cleanup_target_statuses::text
			|| '/' || fair_share_half_life_days || '/' || fair_share_lookback_days || '/' || fair_share_default_weight FROM public.scheduling_profiles WHERE name = 'default'`)
		wantText(t, db, "{}", `SELECT handler_options::text FROM public.scheduling_profiles WHERE name = 'default'`)
	})
	t.Run("the allowed session types move to the group", func(t *testing.T) {
		wantText(t, db, "default:{interactive,batch,inference},g1:{interactive,batch}", `SELECT string_agg(name || ':' || allowed_session_types::text, ',' ORDER BY name) FROM public.resource_groups`)
	})
	t.Run("the default kernel of a group is a session profile", func(t *testing.T) {
		wantText(t, db, "g1/multi-node/1073741824/run/60", `SELECT p.name || '/' || p.cluster_mode || '/' || p.kernel_shared_memory || '/' || p.kernel_startup_command || '/' || p.kernel_batch_timeout_seconds
			FROM public.resource_groups g JOIN public.session_profiles p ON p.id = g.session_profile_id`)
		wantText(t, db, "cpu:2", `SELECT string_agg(t.slot_name || ':' || k.quantity::int, ',') FROM public.session_profile_kernel_slots k
			JOIN public.resource_slot_types t ON t.id = k.resource_slot_type_id`)
		wantText(t, db, "", `SELECT session_profile_id::text FROM public.resource_groups WHERE name = 'default'`)
	})
	t.Run("the columns of the old settings are gone", func(t *testing.T) {
		wantText(t, db, "0", `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'resource_groups'
			AND column_name IN ('scheduler', 'scheduler_opts', 'driver', 'driver_opts', 'wsproxy_addr', 'wsproxy_api_token', 'fair_share_spec', 'default_session_options', 'default_deployment_options')`)
	})
}

func TestMigration0036ResourceGroupsKeepEmptyListsAndLowercaseTheStatuses(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustExec(t, db, `UPDATE public.resource_groups SET scheduler_opts = '{"allowed_session_types": [], "route_cleanup_target_statuses": []}' WHERE name = 'g1'`)
	mustExec(t, db, `UPDATE public.resource_groups SET scheduler_opts = '{"allowed_session_types": ["BATCH"], "route_cleanup_target_statuses": ["UNHEALTHY", "Degraded"]}' WHERE name = 'default'`)
	mustUpThrough(t, db, groupProfilesStep)

	wantText(t, db, "{}/{}", `SELECT g.allowed_session_types::text || '/' || p.deployment_route_cleanup_target_statuses::text
		FROM public.resource_groups g JOIN public.scheduling_profiles p ON p.id = g.scheduling_profile_id WHERE g.name = 'g1'`)
	wantText(t, db, "{batch}/{degraded,unhealthy}", `SELECT g.allowed_session_types::text || '/' || p.deployment_route_cleanup_target_statuses::text
		FROM public.resource_groups g JOIN public.scheduling_profiles p ON p.id = g.scheduling_profile_id WHERE g.name = 'default'`)
}

func TestMigration0036ResourceGroupsReadJSONNullWeights(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustExec(t, db, `UPDATE public.resource_groups SET fair_share_spec = '{"resource_weights": null}' WHERE name = 'g1'`)
	mustExec(t, db, `UPDATE public.resource_groups SET fair_share_spec = '{"resource_weights": {"cpu": null, "mem": "3"}}' WHERE name = 'default'`)
	mustUpThrough(t, db, groupProfilesStep)
	wantText(t, db, "g1:0,default:mem", `SELECT (SELECT 'g1:' || count(*) FROM public.scheduling_profile_fair_share_weights w JOIN public.scheduling_profiles p ON p.id = w.scheduling_profile_id WHERE p.name = 'g1')
		|| ',' || (SELECT 'default:' || string_agg(t.slot_name, ',') FROM public.scheduling_profile_fair_share_weights w JOIN public.scheduling_profiles p ON p.id = w.scheduling_profile_id
		JOIN public.resource_slot_types t ON t.id = w.resource_slot_type_id WHERE p.name = 'default')`)
}

func TestMigration0036ResourceGroupsRefuseAnUnknownValue(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		update string
		want   []string
	}{
		"scheduler":      {`UPDATE public.resource_groups SET scheduler = 'bogus' WHERE name = 'g1'`, []string{"g1", "bogus"}},
		"agent selector": {`UPDATE public.resource_groups SET scheduler_opts = '{"agent_selection_strategy": "bogus"}' WHERE name = 'g1'`, []string{"g1", "bogus"}},
		"preemption":     {`UPDATE public.resource_groups SET scheduler_opts = '{"preemption": {"order": "bogus"}}' WHERE name = 'g1'`, []string{"g1", "bogus"}},
		"fair share slot": {`UPDATE public.resource_groups SET fair_share_spec = '{"resource_weights": {"ghost": "1"}}' WHERE name = 'g1'`,
			[]string{"g1", "ghost"}},
		"kernel slot": {`UPDATE public.resource_groups SET default_session_options = '{"default_kernel_execution_spec": {"resource_input": {"resources": [{"resource_type": "ghost", "quantity": "1"}]}}}' WHERE name = 'g1'`,
			[]string{"g1", "ghost"}},
		"kernel image": {`UPDATE public.resource_groups SET default_session_options = '{"default_kernel_execution_spec": {"resource_input": {"image_id": "` + pAbsent + `"}}}' WHERE name = 'g1'`,
			[]string{"g1", pAbsent}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := policyBefore(t)
			mustExec(t, db, seedPolicies)
			mustExec(t, db, seedGroups)
			mustExec(t, db, c.update)
			wantError(t, upThrough(t, db, groupProfilesStep), c.want...)
		})
	}
}

func TestMigration0036SessionProfilesOfUsersWithSudoOrGroups(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustExec(t, db, `UPDATE public.users SET sudo_session_enabled = true, container_gids = '{1000,1001}' WHERE username IN ('u1', 'u2')`)
	mustExec(t, db, `UPDATE public.users SET container_gids = '{2000}' WHERE username = 'u3'`)
	mustUpThrough(t, db, groupProfilesStep)

	wantText(t, db, "u1:true:{1000,1001},u2:true:{1000,1001},u3:false:{2000}", `SELECT string_agg(u.username || ':' || p.use_sudo || ':' || p.supplementary_gids::text, ',' ORDER BY u.username)
		FROM public.users u JOIN public.session_profiles p ON p.id = u.session_profile_id`)
	wantText(t, db, "", `SELECT session_profile_id::text FROM public.users WHERE username = 'u4'`)
	wantText(t, db, "2", `SELECT count(DISTINCT session_profile_id) FROM public.users`)
}

func TestMigration0036SessionProfileMountsReadTheFolderIDOfMain(t *testing.T) {
	t.Parallel()
	const folder = "0192b000-0000-7000-8000-0000000000b9"
	db := dbBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedStorage)
	mustExec(t, db, seedGroups)
	mustExec(t, db, `INSERT INTO public.vfolders (id, host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "group", cloneable, status)
		VALUES ('`+folder+`', 'local:vol1', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'data', 'general', 'rw', 'group', '`+pProject1+`', false, 'ready')`)
	mustExec(t, db, `UPDATE public.resource_groups SET default_session_options = jsonb_set(default_session_options, '{default_kernel_execution_spec,mounts}',
		'[{"vfid": "user:x/`+strings.ReplaceAll(folder, "-", "")+`", "kernel_path": "/home/work/data", "mount_perm": "ro"}]') WHERE name = 'g1'`)
	mustUpThrough(t, db, groupProfilesStep)
	wantText(t, db, folder+":/home/work/data:ro", `SELECT vfolder_id || ':' || mount_destination || ':' || mount_permission FROM public.session_profile_mounts`)
}

func TestMigration0037ResourceGroupRelationsKeepTheirRows(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedStorage)
	mustExec(t, db, seedGroups)
	mustExec(t, db, `
INSERT INTO public.sgroups_for_domains (resource_group_id, domain_id) VALUES ('`+pGroup1+`', '`+pDomain1+`');
INSERT INTO public.sgroups_for_groups (resource_group_id, "group") VALUES ('`+pGroup1+`', '`+pProject1+`');
INSERT INTO public.sgroups_for_keypairs (resource_group_id, access_key) VALUES ('`+pGroup1+`', 'AK4A'), ('`+pGroup1+`', 'AK4B'), ('`+pGroup2+`', 'AK1');
INSERT INTO public.resource_group_volume_offers (resource_group_id, storage_volume_id, is_default)
	SELECT '`+pGroup1+`', id, true FROM public.storage_volumes WHERE name = 'vol1';`)
	mustUpThrough(t, db, groupRelationsStep)

	wantText(t, db, "d1:g1", `SELECT d.name || ':' || g.name FROM public.domain_resource_group_relations r JOIN public.domains d ON d.id = r.domain_id JOIN public.resource_groups g ON g.id = r.resource_group_id`)
	wantText(t, db, "p1:g1", `SELECT p.name || ':' || g.name FROM public.project_resource_group_relations r JOIN public.projects p ON p.id = r.project_id JOIN public.resource_groups g ON g.id = r.resource_group_id`)
	wantText(t, db, "u1:default,u4:g1", `SELECT string_agg(u.username || ':' || g.name, ',' ORDER BY u.username) FROM public.user_resource_group_relations r
		JOIN public.users u ON u.id = r.user_id JOIN public.resource_groups g ON g.id = r.resource_group_id`)
	wantText(t, db, "g1:vol1:true", `SELECT g.name || ':' || v.name || ':' || r.is_default FROM public.resource_group_storage_volume_relations r
		JOIN public.resource_groups g ON g.id = r.resource_group_id JOIN public.storage_volumes v ON v.id = r.storage_volume_id`)
	wantText(t, db, "0", `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name IN ('sgroups_for_domains', 'sgroups_for_groups', 'sgroups_for_keypairs', 'resource_group_volume_offers')`)
}

func TestMigration0038ResourcePresetsTakeTheGroupIDAndSlotRows(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustExec(t, db, `INSERT INTO public.resource_presets (name, resource_slots, shared_memory, scaling_group_name) VALUES
		('small', '{"cpu": "1", "mem": "1024"}', 64, 'g1'),
		('everywhere', '{"cpu": "2"}', NULL, NULL),
		('orphan', '{"cpu": "2"}', NULL, 'gone')`)
	mustUpThrough(t, db, presetsStep)

	wantText(t, db, "everywhere:NULL,small:g1", `SELECT string_agg(p.name || ':' || COALESCE(g.name, 'NULL'), ',' ORDER BY p.name) FROM public.resource_presets p LEFT JOIN public.resource_groups g ON g.id = p.resource_group_id`)
	wantText(t, db, "everywhere:cpu:2,small:cpu:1,small:mem:1024", `SELECT string_agg(p.name || ':' || t.slot_name || ':' || s.quantity::int, ',' ORDER BY p.name, t.slot_name)
		FROM public.resource_preset_slots s JOIN public.resource_presets p ON p.id = s.resource_preset_id JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id`)
	wantText(t, db, "64", `SELECT shared_memory FROM public.resource_presets WHERE name = 'small'`)

	t.Run("a preset of the same name in two groups is allowed and in no group once", func(t *testing.T) {
		mustExec(t, db, `INSERT INTO public.resource_presets (name, resource_group_id) VALUES ('small', '`+pGroup2+`')`)
		if _, err := db.ExecContext(t.Context(), `INSERT INTO public.resource_presets (name, resource_group_id) VALUES ('everywhere', NULL)`); err == nil {
			t.Error("a second preset of the same name without a group was accepted")
		}
	})
}

func TestMigration0038ResourcePresetsDeleteTheGraphRowsOfTheOnesTheyDelete(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustExec(t, db, `
INSERT INTO public.resource_presets (id, name, resource_slots, scaling_group_name) VALUES ('0192b000-0000-7000-8000-0000000000a9', 'orphan', '{"cpu": "2"}', 'gone');
INSERT INTO public.virtual_entities (id, entity_type, entity_id) VALUES ('0192b000-0000-7000-8000-0000000000aa', 'resource_preset', '0192b000-0000-7000-8000-0000000000a9');
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES
	('0192b000-0000-7000-8000-0000000000aa', '0192b000-0000-7000-8000-0000000000aa', false);
INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('resource_preset', '0192b000-0000-7000-8000-0000000000a9', 'k', 'v');
INSERT INTO public.roles (id, name, scope_type, scope_id) VALUES ('0192b000-0000-7000-8000-0000000000ab', 'preset-role', 'resource_preset', '0192b000-0000-7000-8000-0000000000a9');`)
	mustUpThrough(t, db, presetsStep)
	wantText(t, db, "0/0/0/0", `SELECT (SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'resource_preset')
		|| '/' || (SELECT count(*) FROM public.entity_memberships WHERE virtual_entity_id = '0192b000-0000-7000-8000-0000000000aa')
		|| '/' || (SELECT count(*) FROM public.entity_labels WHERE entity_type = 'resource_preset')
		|| '/' || (SELECT count(*) FROM public.roles WHERE name = 'preset-role')`)
}

func TestMigration0038ResourcePresetsRefuseANullSlot(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustExec(t, db, `INSERT INTO public.resource_presets (name, resource_slots, scaling_group_name) VALUES ('odd', '{"cpu": null}', 'g1')`)
	wantError(t, upThrough(t, db, presetsStep), "resource preset odd", "cpu", "null")
}

func TestMigration0038ResourcePresetsRefuseAnUnregisteredSlot(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustExec(t, db, `INSERT INTO public.resource_presets (name, resource_slots, scaling_group_name) VALUES ('odd', '{"ghost": "1"}', 'g1')`)
	wantError(t, upThrough(t, db, presetsStep), "resource preset odd", "ghost")
}

// seedFairShares adds the fair share rows of a group, a domain, a project and a user, and the
// rows of a deleted target.
const seedFairShares = `
INSERT INTO public.domain_fair_shares (resource_group, resource_group_id, domain_name, weight, fair_share_factor, total_decayed_usage, resource_weights, normalized_usage, half_life_days, lookback_days, decay_unit_days) VALUES
	('g1', '` + pGroup1 + `', 'd1', 2, 0.5, '{"cpu": "12.5", "ghost": "3"}', '{}', 0.25, 7, 28, 1),
	('g1', '` + pGroup1 + `', 'gone', 1, 1, '{}', '{}', 0, 7, 28, 1),
	('g1', '` + pAbsent + `', 'd1', 1, 1, '{}', '{"cpu": "2"}', 0, 7, 28, 1);
INSERT INTO public.project_fair_shares (resource_group, resource_group_id, project_id, domain_name, fair_share_factor, total_decayed_usage, resource_weights, normalized_usage, half_life_days, lookback_days, decay_unit_days) VALUES
	('g1', '` + pGroup1 + `', '` + pProject1 + `', 'wrong-domain', 1, '{"mem": "7"}', '{}', 0, 7, 28, 1),
	('g1', '` + pGroup1 + `', '` + pAbsent + `', 'd1', 1, '{}', '{}', 0, 7, 28, 1);
INSERT INTO public.user_fair_shares (resource_group, resource_group_id, user_uuid, project_id, domain_name, weight, fair_share_factor, scheduling_rank, total_decayed_usage, resource_weights, normalized_usage, half_life_days, lookback_days, decay_unit_days) VALUES
	('g1', '` + pGroup1 + `', '` + pUser1 + `', '` + pProject1 + `', 'd1', 3, 1, 4, '{"cpu": "1"}', '{}', 0, 7, 28, 1),
	('g1', '` + pGroup1 + `', '` + pAbsent + `', '` + pProject1 + `', 'd1', 1, 1, NULL, '{}', '{}', 0, 7, 28, 1);
`

func TestMigration0039FairSharesTakeIDsAndSlotRows(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustExec(t, db, seedFairShares)
	mustUpThrough(t, db, fairSharesStep)

	wantText(t, db, "1/1/1", `SELECT (SELECT count(*) FROM public.domain_fair_shares) || '/' || (SELECT count(*) FROM public.project_fair_shares) || '/' || (SELECT count(*) FROM public.user_fair_shares)`)
	wantText(t, db, "d1:g1:2.0000:0.500000", `SELECT d.name || ':' || g.name || ':' || f.weight || ':' || f.fair_share_factor FROM public.domain_fair_shares f
		JOIN public.domains d ON d.id = f.domain_id JOIN public.resource_groups g ON g.id = f.resource_group_id`)
	wantText(t, db, "p1:u1:4", `SELECT p.name || ':' || u.username || ':' || f.scheduling_rank FROM public.user_fair_shares f
		JOIN public.projects p ON p.id = f.project_id JOIN public.users u ON u.id = f.user_id`)
	wantText(t, db, "cpu:12.5", `SELECT string_agg(t.slot_name || ':' || s.decayed_usage, ',') FROM public.domain_fair_share_slots s JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id`)
	wantText(t, db, "mem:7", `SELECT string_agg(t.slot_name || ':' || s.decayed_usage, ',') FROM public.project_fair_share_slots s JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id`)
	wantText(t, db, "cpu:1", `SELECT string_agg(t.slot_name || ':' || s.decayed_usage, ',') FROM public.user_fair_share_slots s JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id`)
	wantText(t, db, "true", `SELECT last_calculated_at IS NOT NULL FROM public.domain_fair_shares`)
}

func TestMigration0039FairSharesRefuseAWeightOfZero(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustExec(t, db, seedFairShares)
	mustExec(t, db, `UPDATE public.domain_fair_shares SET weight = 0 WHERE domain_name = 'd1' AND resource_group_id = '`+pGroup1+`'`)
	wantError(t, upThrough(t, db, fairSharesStep), "resource group g1", "domain d1", "above 0")
}

const (
	pBucket1 = "0192b000-0000-7000-8000-0000000000b1"
	pBucket2 = "0192b000-0000-7000-8000-0000000000b2"
	pBucket3 = "0192b000-0000-7000-8000-0000000000b3"
	pBucket4 = "0192b000-0000-7000-8000-0000000000b4"
	pBucket5 = "0192b000-0000-7000-8000-0000000000b5"
	pBucket6 = "0192b000-0000-7000-8000-0000000000b6"
)

// seedUsage has a domain bucket with entries, a project bucket and a user bucket with JSON, and
// buckets of a deleted domain and of a domain that was created again.
const seedUsage = `
INSERT INTO public.domain_usage_buckets (id, domain_name, resource_group, resource_group_id, period_start, period_end, decay_unit_days, resource_usage, capacity_snapshot) VALUES
	('` + pBucket1 + `', 'd1', 'g1', '` + pGroup1 + `', current_date, current_date, 1, '{"cpu": "999"}', '{}'),
	('` + pBucket4 + `', 'gone', 'g1', '` + pGroup1 + `', current_date, current_date, 1, '{"cpu": "5"}', '{"cpu": "8"}'),
	('` + pBucket5 + `', 'd1', 'g1', '` + pGroup1 + `', date '2000-01-01', date '2000-01-01', 1, '{"cpu": "6"}', '{"cpu": "8"}');
INSERT INTO public.usage_bucket_entries (bucket_id, bucket_type, slot_name, resource_usage, capacity) VALUES
	('` + pBucket1 + `', 'domain', 'cpu', 100, 8),
	('` + pBucket1 + `', 'domain', 'mem', 5, 1024),
	('` + pAbsent + `', 'domain', 'cpu', 1, 1);
INSERT INTO public.project_usage_buckets (id, project_id, domain_name, resource_group, resource_group_id, period_start, period_end, decay_unit_days, resource_usage, capacity_snapshot) VALUES
	('` + pBucket2 + `', '` + pProject1 + `', 'd1', 'g1', '` + pGroup1 + `', current_date, current_date, 1, '{"cpu": "7.5", "legacy": "1"}', '{"cpu": "8"}'),
	('` + pBucket6 + `', '` + pAbsent + `', 'gone', 'g1', '` + pGroup1 + `', current_date, current_date, 1, '{"cpu": "2"}', '{"cpu": "8"}');
INSERT INTO public.user_usage_buckets (id, user_uuid, project_id, domain_name, resource_group, resource_group_id, period_start, period_end, decay_unit_days, resource_usage, capacity_snapshot) VALUES
	('` + pBucket3 + `', '` + pUser1 + `', '` + pProject1 + `', 'wrong', 'g1', '` + pGroup1 + `', current_date, current_date, 1, '{"cpu": "3"}', '{"cpu": "8"}');
INSERT INTO public.kernel_usage_records (kernel_id, session_id, user_uuid, project_id, domain_name, resource_group, resource_group_id, period_start, period_end, resource_usage) VALUES
	('` + pAbsent + `', '` + pAbsent + `', '` + pUser1 + `', '` + pProject1 + `', 'd1', 'g1', '` + pGroup1 + `', now(), now(), '{"cpu": "3"}');
`

func TestMigration0040UsageBucketsKeepTheUsageOfEachPeriod(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustExec(t, db, seedUsage)
	mustUpThrough(t, db, usageBucketsStep)

	t.Run("the entries of a bucket win over its JSON and the sum of a period is unchanged", func(t *testing.T) {
		wantText(t, db, "100", `SELECT s.resource_usage::int FROM public.domain_usage_bucket_slots s JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id
			WHERE s.usage_bucket_id = '`+pBucket1+`' AND t.slot_name = 'cpu'`)
		wantText(t, db, "8.000000", `SELECT s.capacity FROM public.domain_usage_bucket_slots s JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id
			WHERE s.usage_bucket_id = '`+pBucket1+`' AND t.slot_name = 'cpu'`)
		// today: 100 (the entries of the domain bucket, not its JSON 999) + 5 + 7.5 + 2 + 3 of cpu.
		wantText(t, db, "117.5", `SELECT sum(x.q) FROM (
			SELECT s.resource_usage AS q, s.resource_slot_type_id AS slot FROM public.domain_usage_bucket_slots s JOIN public.domain_usage_buckets b ON b.id = s.usage_bucket_id AND b.period_start = current_date
			UNION ALL SELECT s.resource_usage, s.resource_slot_type_id FROM public.project_usage_bucket_slots s JOIN public.project_usage_buckets b ON b.id = s.usage_bucket_id AND b.period_start = current_date
			UNION ALL SELECT s.resource_usage, s.resource_slot_type_id FROM public.user_usage_bucket_slots s JOIN public.user_usage_buckets b ON b.id = s.usage_bucket_id AND b.period_start = current_date) x
			JOIN public.resource_slot_types t ON t.id = x.slot AND t.slot_name = 'cpu'`)
	})
	t.Run("a slot without a slot type becomes a slot type that is not enabled", func(t *testing.T) {
		wantText(t, db, "false/count", `SELECT enabled || '/' || slot_type FROM public.resource_slot_types WHERE slot_name = 'legacy'`)
		wantText(t, db, "1", `SELECT s.resource_usage::int FROM public.project_usage_bucket_slots s JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id
			WHERE s.usage_bucket_id = '`+pBucket2+`' AND t.slot_name = 'legacy'`)
	})
	t.Run("the added slot type has a node, its own and govern edges, and the global and public scopes own and govern it", func(t *testing.T) {
		wantText(t, db, "1/1/1/2/2", `SELECT count(*) || '/' || (SELECT count(*) FROM public.entity_memberships WHERE virtual_entity_id = v.id AND member_entity_id = v.id AND NOT capped)
			|| '/' || (SELECT count(*) FROM public.scope_bindings WHERE virtual_entity_id = v.id AND scope_entity_id = v.id)
			|| '/' || (SELECT count(*) FROM public.entity_memberships m JOIN public.virtual_entities g ON g.id = m.virtual_entity_id AND g.entity_type = 'global' WHERE m.member_entity_id = v.id)
			|| '/' || (SELECT count(*) FROM public.scope_bindings b JOIN public.virtual_entities g ON g.id = b.scope_entity_id AND g.entity_type = 'global' WHERE b.virtual_entity_id = v.id)
			FROM public.virtual_entities v JOIN public.resource_slot_types t ON t.id = v.entity_id WHERE v.entity_type = 'resource_slot_type' AND t.slot_name = 'legacy' GROUP BY v.id`)
	})
	t.Run("a usage that is JSON null holds no slot", func(t *testing.T) {
		wantText(t, db, "0", `SELECT count(*) FROM public.domain_usage_bucket_slots WHERE usage_bucket_id = '`+pBucket5+`' AND resource_usage IS NULL`)
	})
	t.Run("the domain of a bucket is the domain of its project, and of its name otherwise", func(t *testing.T) {
		wantText(t, db, pDomain1, `SELECT domain_id::text FROM public.project_usage_buckets WHERE id = '`+pBucket2+`'`)
		wantText(t, db, pDomain1, `SELECT domain_id::text FROM public.user_usage_buckets WHERE id = '`+pBucket3+`'`)
		wantText(t, db, pDomain1, `SELECT domain_id::text FROM public.domain_usage_buckets WHERE id = '`+pBucket1+`'`)
		wantText(t, db, pDomain1, `SELECT domain_id::text FROM public.kernel_usage_records`)
	})
	t.Run("a deleted domain has one new id in all the tables, and so has a domain created again", func(t *testing.T) {
		wantText(t, db, "true", `SELECT (SELECT domain_id FROM public.domain_usage_buckets WHERE id = '`+pBucket4+`')
			= (SELECT domain_id FROM public.project_usage_buckets WHERE id = '`+pBucket6+`')`)
		wantText(t, db, "0", `SELECT count(*) FROM public.domains WHERE id = (SELECT domain_id FROM public.domain_usage_buckets WHERE id = '`+pBucket4+`')`)
		wantText(t, db, "false", `SELECT domain_id = '`+pDomain1+`' FROM public.domain_usage_buckets WHERE id = '`+pBucket5+`'`)
	})
	t.Run("the user and the kernel records", func(t *testing.T) {
		wantText(t, db, pUser1, `SELECT user_id::text FROM public.user_usage_buckets WHERE id = '`+pBucket3+`'`)
		wantText(t, db, "cpu:3", `SELECT string_agg(t.slot_name || ':' || s.resource_usage::int, ',') FROM public.kernel_usage_record_slots s JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id`)
	})
	t.Run("the entries table is gone", func(t *testing.T) {
		wantText(t, db, "0", `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'usage_bucket_entries'`)
	})
}

func TestMigration0041PolicyGraphMovesTheTypesAndMakesTheNodes(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, `
INSERT INTO public.virtual_entities (id, entity_type, entity_id) VALUES
	('0192b000-0000-7000-8000-0000000000c1', 'domain', '`+pDomain1+`'),
	('0192b000-0000-7000-8000-0000000000c2', 'user', '`+pUser1+`'),
	('0192b000-0000-7000-8000-0000000000c3', 'keypair_resource_policy', '`+pAbsent+`');
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES
	('0192b000-0000-7000-8000-0000000000c3', '0192b000-0000-7000-8000-0000000000c3', false);
INSERT INTO public.roles (id, name, scope_type, scope_id) VALUES ('0192b000-0000-7000-8000-0000000000d1', 'r1', 'domain', '`+pDomain1+`');
INSERT INTO public.permissions (id, role_id, entity_type, permission, all_fields) VALUES
	('0192b000-0000-7000-8000-0000000000e1', '0192b000-0000-7000-8000-0000000000d1', 'keypair_resource_policy', 1, true),
	('0192b000-0000-7000-8000-0000000000e2', '0192b000-0000-7000-8000-0000000000d1', 'user_resource_policy', 1, false),
	('0192b000-0000-7000-8000-0000000000e3', '0192b000-0000-7000-8000-0000000000d1', 'user_resource_policy', 2, false),
	('0192b000-0000-7000-8000-0000000000e4', '0192b000-0000-7000-8000-0000000000d1', 'project_resource_policy', 2, false);
INSERT INTO public.permission_fields (permission_id, path) VALUES
	('0192b000-0000-7000-8000-0000000000e2', 'name'),
	('0192b000-0000-7000-8000-0000000000e3', 'name'),
	('0192b000-0000-7000-8000-0000000000e4', 'uuid');
INSERT INTO public.role_presets (id, name, scope_type) VALUES ('0192b000-0000-7000-8000-0000000000f1', 'preset', 'domain');
INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES
	('0192b000-0000-7000-8000-0000000000f1', 'keypair_resource_policy', 1),
	('0192b000-0000-7000-8000-0000000000f1', 'user_resource_policy', 1);
`)
	mustUpThrough(t, db, policyGraphStep)

	t.Run("the permissions of the three types merge", func(t *testing.T) {
		wantText(t, db, "resource_policy:1:true,storage_policy:1:true,resource_policy:2:false", `SELECT string_agg(entity_type || ':' || permission || ':' || all_fields, ',' ORDER BY permission, entity_type) FROM public.permissions
			WHERE role_id = '0192b000-0000-7000-8000-0000000000d1'`)
		wantText(t, db, "name,uuid", `SELECT string_agg(f.path, ',' ORDER BY f.path) FROM public.permission_fields f JOIN public.permissions p ON p.id = f.permission_id
			WHERE p.entity_type = 'resource_policy'`)
		wantText(t, db, "resource_policy:1,storage_policy:1", `SELECT string_agg(entity_type || ':' || permission, ',' ORDER BY entity_type) FROM public.role_permission_presets`)
	})
	t.Run("the nodes of the old types are gone", func(t *testing.T) {
		wantText(t, db, "0", `SELECT count(*) FROM public.virtual_entities WHERE entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy')`)
	})
	t.Run("each new entity has a node with its own and govern edges", func(t *testing.T) {
		for _, c := range []struct{ typ, table string }{
			{"resource_policy", "resource_policies"}, {"scheduling_profile", "scheduling_profiles"}, {"session_profile", "session_profiles"},
			{"storage_policy", "storage_policies"}, {"storage_profile", "storage_profiles"}, {"storage_group", "storage_groups"},
		} {
			wantText(t, db, "0", `SELECT count(*) FROM public.`+c.table+` e WHERE NOT EXISTS (
				SELECT 1 FROM public.virtual_entities v JOIN public.entity_memberships m ON m.virtual_entity_id = v.id AND m.member_entity_id = v.id AND NOT m.capped
				JOIN public.scope_bindings b ON b.virtual_entity_id = v.id AND b.scope_entity_id = v.id AND b.permission_cap IS NULL
				WHERE v.entity_type = '`+c.typ+`' AND v.entity_id = e.id)`)
		}
		wantText(t, db, "true", `SELECT (SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'resource_policy') = (SELECT count(*) FROM public.resource_policies)`)
	})
	t.Run("the global node owns and governs the new entities", func(t *testing.T) {
		wantText(t, db, "0", `SELECT count(*) FROM public.virtual_entities v
			WHERE v.entity_type IN ('resource_policy', 'scheduling_profile', 'session_profile', 'storage_policy', 'storage_profile', 'storage_group') AND NOT (
				EXISTS (SELECT 1 FROM public.entity_memberships m JOIN public.virtual_entities g ON g.id = m.virtual_entity_id AND g.entity_type = 'global'
					WHERE m.member_entity_id = v.id AND NOT m.capped)
				AND EXISTS (SELECT 1 FROM public.scope_bindings b JOIN public.virtual_entities g ON g.id = b.scope_entity_id AND g.entity_type = 'global'
					WHERE b.virtual_entity_id = v.id AND b.permission_cap IS NULL))`)
		wantText(t, db, "true", `SELECT count(*) > 0 FROM public.virtual_entities WHERE entity_type = 'resource_policy'`)
	})
	t.Run("a user and a domain read the policy they refer to", func(t *testing.T) {
		wantText(t, db, "resource_policy:kp-default:1:true", `SELECT p.entity_type || ':' || r.name || ':' || c.permission || ':' || c.all_fields FROM public.entity_memberships m
			JOIN public.virtual_entities p ON p.id = m.member_entity_id JOIN public.resource_policies r ON r.id = p.entity_id
			JOIN public.entity_membership_caps c ON c.membership_id = m.id
			WHERE m.capped AND m.virtual_entity_id = '0192b000-0000-7000-8000-0000000000c2' AND p.entity_type = 'resource_policy'`)
		wantText(t, db, "domain-1", `SELECT r.name FROM public.entity_memberships m JOIN public.virtual_entities p ON p.id = m.member_entity_id
			JOIN public.resource_policies r ON r.id = p.entity_id WHERE m.capped AND m.virtual_entity_id = '0192b000-0000-7000-8000-0000000000c1' AND p.entity_type = 'resource_policy'`)
	})
}

const (
	pKeypairPolicyNode = "0192b000-0000-7000-8000-0000000000c3"
	pUserNode          = "0192b000-0000-7000-8000-0000000000c2"
)

// seedOldPolicyRows hangs a node, a label, a field and a share on the keypair resource policy kp2,
// which becomes two resource policies.
const seedOldPolicyRows = `
INSERT INTO public.virtual_entities (id, entity_type, entity_id) VALUES
	('` + pUserNode + `', 'user', '` + pUser1 + `'),
	('` + pKeypairPolicyNode + `', 'keypair_resource_policy', (SELECT uuid FROM public.keypair_resource_policies WHERE name = 'kp2'));
INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES
	('keypair_resource_policy', (SELECT uuid FROM public.keypair_resource_policies WHERE name = 'kp2'), 'team', 'infra');
INSERT INTO public.entity_fields (entity_type, entity_id, field_type, field_id) VALUES
	('keypair_resource_policy', (SELECT uuid::text FROM public.keypair_resource_policies WHERE name = 'kp2'), 'tag', 'x');
INSERT INTO public.entity_shares (recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, permission_cap, status) VALUES
	('user', '` + pUser1 + `', 'keypair_resource_policy', (SELECT uuid FROM public.keypair_resource_policies WHERE name = 'kp2'), 1, 'accepted');
`

func TestMigration0041PolicyGraphCopiesTheLabelsFieldsAndSharesToEachNewPolicy(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedOldPolicyRows)
	mustUpThrough(t, db, policyGraphStep)

	wantText(t, db, "kp2-default:infra,kp2-up2:infra", `SELECT string_agg(p.name || ':' || l.value, ',' ORDER BY p.name) FROM public.entity_labels l
		JOIN public.resource_policies p ON p.id = l.entity_id WHERE l.entity_type = 'resource_policy' AND l.key = 'team'`)
	wantText(t, db, "2", `SELECT count(*) FROM public.entity_fields f JOIN public.resource_policies p ON p.id::text = f.entity_id WHERE f.entity_type = 'resource_policy' AND f.field_type = 'tag'`)
	wantText(t, db, "kp2-default:1,kp2-up2:1", `SELECT string_agg(p.name || ':' || s.permission_cap, ',' ORDER BY p.name) FROM public.entity_shares s
		JOIN public.resource_policies p ON p.id = s.target_entity_id WHERE s.target_entity_type = 'resource_policy' AND s.recipient_entity_id = '`+pUser1+`'`)
	wantText(t, db, "0", `SELECT (SELECT count(*) FROM public.entity_labels WHERE entity_type = 'keypair_resource_policy')
		+ (SELECT count(*) FROM public.entity_fields WHERE entity_type = 'keypair_resource_policy')
		+ (SELECT count(*) FROM public.entity_shares WHERE target_entity_type = 'keypair_resource_policy')`)
	wantText(t, db, "0", `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'resource_policy_migration_map'`)
}

func TestMigration0041PolicyGraphCarriesTheEdgeOfAnAcceptedShare(t *testing.T) {
	t.Parallel()
	pool := migrationtest.NewFrom(t, migrationsBefore(t, firstSessionMigration))
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	const (
		personal = "0192b000-0000-7000-8000-0000000000a5"
		node     = "0192b000-0000-7000-8000-0000000000a6"
	)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, `
INSERT INTO public.projects (id, name, domain_name, total_resource_slots, allowed_vfolder_hosts, dotfiles, resource_policy, type, creator_id)
	VALUES ('`+personal+`', 'u1-personal', 'd1', '{}', '{}', ''::bytea, 'default', 'personal', '`+pUser1+`');
INSERT INTO public.virtual_entities (id, entity_type, entity_id) VALUES ('`+node+`', 'project', '`+personal+`');
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ('`+node+`', '`+node+`', false);
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ('`+node+`', '`+node+`', NULL);
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES
	('user', '`+pUser1+`'), ('user', '`+pUser2+`'),
	('keypair_resource_policy', (SELECT uuid FROM public.keypair_resource_policies WHERE name = 'kp2')),
	('user_resource_policy', (SELECT uuid FROM public.user_resource_policies WHERE name = 'up2'));
INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES
	('user_resource_policy', (SELECT uuid FROM public.user_resource_policies WHERE name = 'up2'), 'team', 'other'),
	('keypair_resource_policy', (SELECT uuid FROM public.keypair_resource_policies WHERE name = 'kp2'), 'team', 'infra');
INSERT INTO public.entity_shares (recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, permission_cap, status) VALUES
	('user', '`+pUser1+`', 'user_resource_policy', (SELECT uuid FROM public.user_resource_policies WHERE name = 'up2'), 3, 'pending'),
	('user', '`+pUser1+`', 'keypair_resource_policy', (SELECT uuid FROM public.keypair_resource_policies WHERE name = 'kp2'), 1, 'accepted'),
	('user', '`+pUser2+`', 'keypair_resource_policy', (SELECT uuid FROM public.keypair_resource_policies WHERE name = 'kp2'), 1, 'pending');`)
	mustUpThrough(t, db, policyGraphStep)

	t.Run("the personal project of the recipient reaches the new policies through the graph", func(t *testing.T) {
		var members []entity.RuntimeID
		for _, name := range []string{"kp2-default", "kp2-up2"} {
			var id uuid.UUID
			if err := db.QueryRowContext(t.Context(), `SELECT id FROM public.resource_policies WHERE name = $1`, name).Scan(&id); err != nil {
				t.Fatal(err)
			}
			members = append(members, entity.RuntimeID{Type: "resource_policy", UUID: id})
		}
		tx, err := pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		if _, err := tx.Exec(t.Context(), `SET LOCAL search_path TO public`); err != nil {
			t.Fatal(err)
		}
		got, err := graph.New().Reached(t.Context(), tx, entity.RuntimeID{Type: "project", UUID: uuid.MustParse(personal)}, members)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 {
			t.Errorf("the personal project reaches %d of the %d policies, want both", len(got), len(members))
		}
	})
	t.Run("the cap of the share is the cap of the edge, and a pending share makes no edge", func(t *testing.T) {
		wantText(t, db, "1", `SELECT string_agg(DISTINCT c.permission::text, ',') FROM public.entity_membership_caps c
			JOIN public.entity_memberships m ON m.id = c.membership_id WHERE m.virtual_entity_id = '`+node+`'`)
		wantText(t, db, "0", `SELECT count(*) FROM public.entity_memberships m JOIN public.virtual_entities v ON v.id = m.virtual_entity_id
			WHERE v.entity_type = 'project' AND v.entity_id <> '`+personal+`' AND m.capped`)
	})
	t.Run("an accepted share is copied before a pending one of the same pair", func(t *testing.T) {
		wantText(t, db, "accepted", `SELECT s.status FROM public.entity_shares s JOIN public.resource_policies p ON p.id = s.target_entity_id
			WHERE p.name = 'kp2-up2' AND s.recipient_entity_id = '`+pUser1+`'`)
	})
	t.Run("the label of the keypair policy stays when the keys fall on one policy", func(t *testing.T) {
		wantText(t, db, "infra", `SELECT l.value FROM public.entity_labels l JOIN public.resource_policies p ON p.id = l.entity_id WHERE p.name = 'kp2-up2' AND l.key = 'team'`)
	})
}

func TestMigration0041PolicyGraphMovesARoleOfAPolicyThatBecameOne(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, `
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('keypair_resource_policy', (SELECT uuid FROM public.keypair_resource_policies WHERE name = 'kp-default'));
INSERT INTO public.roles (id, name, scope_type, scope_id) VALUES ('0192b000-0000-7000-8000-0000000000d2', 'policy-role', 'keypair_resource_policy', (SELECT uuid FROM public.keypair_resource_policies WHERE name = 'kp-default'))`)
	mustUpThrough(t, db, policyGraphStep)
	wantText(t, db, "kp-default", `SELECT p.name FROM public.roles r JOIN public.resource_policies p ON p.id = r.scope_id WHERE r.name = 'policy-role' AND r.scope_type = 'resource_policy'`)
}

func TestMigration0041PolicyGraphRefusesARoleOfAPolicyThatBecameMore(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, `
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('keypair_resource_policy', (SELECT uuid FROM public.keypair_resource_policies WHERE name = 'kp2'));
INSERT INTO public.roles (id, name, scope_type, scope_id) VALUES ('0192b000-0000-7000-8000-0000000000d2', 'policy-role', 'keypair_resource_policy', (SELECT uuid FROM public.keypair_resource_policies WHERE name = 'kp2'))`)
	wantError(t, upThrough(t, db, policyGraphStep), "policy-role", "keypair_resource_policy")
}

func TestMigration0041PolicyGraphRefusesARoleOfAPolicyThatBecameNone(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, `
INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp-unused', 1, 0, 0);
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('project_resource_policy', (SELECT uuid FROM public.project_resource_policies WHERE name = 'pp-unused'));
INSERT INTO public.roles (id, name, scope_type, scope_id) VALUES ('0192b000-0000-7000-8000-0000000000d2', 'unused-role', 'project_resource_policy', (SELECT uuid FROM public.project_resource_policies WHERE name = 'pp-unused'))`)
	wantError(t, upThrough(t, db, policyGraphStep), "unused-role", "project_resource_policy")
}

func TestMigration0036SessionProfilesCarryTheContainerUIDAndMainGID(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustExec(t, db, `UPDATE public.users SET container_uid = 2000 WHERE username = 'u1'`)
	mustExec(t, db, `UPDATE public.users SET container_main_gid = 3000, container_gids = '{1}' WHERE username = 'u2'`)
	mustExec(t, db, `UPDATE public.users SET container_uid = 2000, container_main_gid = 3000 WHERE username = 'u3'`)
	mustUpThrough(t, db, groupProfilesStep)

	wantText(t, db, "u1:2000:NULL:false:{},u2:NULL:3000:false:{1},u3:2000:3000:false:{}", `SELECT string_agg(u.username || ':' || COALESCE(p.container_uid::text, 'NULL') || ':' || COALESCE(p.container_main_gid::text, 'NULL')
		|| ':' || p.use_sudo || ':' || p.supplementary_gids::text, ',' ORDER BY u.username)
		FROM public.users u JOIN public.session_profiles p ON p.id = u.session_profile_id`)
	wantText(t, db, "", `SELECT session_profile_id::text FROM public.users WHERE username = 'u4'`)
}

func TestMigration0036SessionProfileNamesSkipTheNamesOfResourceGroups(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustExec(t, db, `UPDATE public.resource_groups SET name = 'migrated-1' WHERE name = 'g1'`)
	mustExec(t, db, `UPDATE public.users SET container_uid = 2000 WHERE username = 'u1'`)
	mustExec(t, db, `UPDATE public.users SET container_uid = 3000 WHERE username = 'u2'`)
	mustUpThrough(t, db, groupProfilesStep)

	wantText(t, db, "u1:migrated-2,u2:migrated-3", `SELECT string_agg(u.username || ':' || p.name, ',' ORDER BY u.username)
		FROM public.users u JOIN public.session_profiles p ON p.id = u.session_profile_id WHERE u.username IN ('u1', 'u2')`)
}

func TestMigration0039FairSharesKeepOneUniqueIndexForEachTarget(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, seedGroups)
	mustUpThrough(t, db, fairSharesStep)
	wantText(t, db, "1,1,1", `SELECT (SELECT count(*) FROM pg_constraint WHERE conrelid = 'public.domain_fair_shares'::regclass AND contype = 'u')
		|| ',' || (SELECT count(*) FROM pg_constraint WHERE conrelid = 'public.project_fair_shares'::regclass AND contype = 'u')
		|| ',' || (SELECT count(*) FROM pg_constraint WHERE conrelid = 'public.user_fair_shares'::regclass AND contype = 'u')`)
}

func TestMigration0036ResourceGroupsRefuseAFairShareWeightOfZeroOrLess(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		spec string
		want []string
	}{
		"slot weight zero":    {`{"resource_weights": {"cpu": "0"}}`, []string{"g1", "cpu"}},
		"slot weight less":    {`{"resource_weights": {"cpu": 1, "mem": -2}}`, []string{"g1", "mem", "-2"}},
		"default weight zero": {`{"default_weight": 0}`, []string{"g1", "default weight"}},
		"default weight less": {`{"default_weight": "-1"}`, []string{"g1", "default weight", "-1"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := policyBefore(t)
			mustExec(t, db, seedPolicies)
			mustExec(t, db, seedGroups)
			mustExec(t, db, `UPDATE public.resource_groups SET fair_share_spec = '`+c.spec+`' WHERE name = 'g1'`)
			wantError(t, upThrough(t, db, groupProfilesStep), c.want...)
		})
	}
}

func TestMigration0041PolicyGraphGivesTheStoragePolicyToTheRolesThatReadAPolicy(t *testing.T) {
	t.Parallel()
	db := policyBefore(t)
	mustExec(t, db, seedPolicies)
	mustExec(t, db, `
INSERT INTO public.virtual_entities (id, entity_type, entity_id) VALUES ('`+pUserNode+`', 'user', '`+pUser1+`');
INSERT INTO public.roles (id, name, scope_type, scope_id) VALUES ('0192b000-0000-7000-8000-0000000000d3', 'reader', 'user', '`+pUser1+`'),
	('0192b000-0000-7000-8000-0000000000d4', 'writer', 'user', '`+pUser1+`');
INSERT INTO public.permissions (role_id, entity_type, permission, all_fields) VALUES
	('0192b000-0000-7000-8000-0000000000d3', 'user_resource_policy', 1, true),
	('0192b000-0000-7000-8000-0000000000d4', 'project_resource_policy', 2, true);
INSERT INTO public.role_presets (id, name, scope_type) VALUES ('0192b000-0000-7000-8000-0000000000f2', 'reader-preset', 'user');
INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES ('0192b000-0000-7000-8000-0000000000f2', 'keypair_resource_policy', 1);`)
	mustUpThrough(t, db, policyGraphStep)
	wantText(t, db, "reader:resource_policy:1,reader:storage_policy:1,writer:resource_policy:2", `SELECT string_agg(r.name || ':' || p.entity_type || ':' || p.permission, ',' ORDER BY r.name, p.entity_type)
		FROM public.permissions p JOIN public.roles r ON r.id = p.role_id WHERE r.name IN ('reader', 'writer')`)
	wantText(t, db, "resource_policy:1,storage_policy:1", `SELECT string_agg(entity_type || ':' || permission, ',' ORDER BY entity_type) FROM public.role_permission_presets WHERE role_preset_id = '0192b000-0000-7000-8000-0000000000f2'`)
}

func TestMigration0041PolicyMigrationsApplyOnAnEmptyDatabase(t *testing.T) {
	t.Parallel()
	db := openThrough(t, "policy_graph")
	wantText(t, db, "1/true/fifo", `SELECT count(*) || '/' || bool_or(is_default) || '/' || min(scheduler) FROM public.scheduling_profiles`)
	wantText(t, db, "0/0", `SELECT (SELECT count(*) FROM public.resource_policies) || '/' || (SELECT count(*) FROM public.storage_policies)`)
	wantText(t, db, "1", `SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'scheduling_profile'`)
}

// seedFreshInstall is what a fresh install of main holds: the default policies of the three
// kinds, the default domain, project and resource group, the slot types, a preset and the admin
// user with a keypair.
const seedFreshInstall = `
INSERT INTO public.resource_slot_types (slot_name, slot_type, required) VALUES ('cpu', 'count', true), ('mem', 'bytes', true), ('cuda.device', 'count', false);
INSERT INTO public.keypair_resource_policies (name, is_default, default_for_unspecified, total_resource_slots, max_concurrent_sessions,
		max_containers_per_session, idle_timeout, allowed_vfolder_hosts) VALUES ('default', true, 'UNLIMITED', '{}', 30, 1, 0, '{}');
INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count) VALUES ('default', 0, -1, 10, 3);
INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('default', 0, -1, 3);
INSERT INTO public.domains (id, name, state, total_resource_slots, allowed_vfolder_hosts) VALUES ('` + pDomain1 + `', 'default', 'ready', '{}', '{}');
INSERT INTO public.resource_groups (id, name, driver, driver_opts, scheduler, use_host_network, scheduler_opts, default_session_options, default_deployment_options, is_active, is_public)
	VALUES ('` + pGroup1 + `', 'default', 'static', '{}', 'fifo', false, '{}', '{}', '{}', true, true);
INSERT INTO public.resource_presets (name, resource_slots, shared_memory, scaling_group_name) VALUES ('cpu.small', '{"cpu": "1", "mem": "1073741824"}', 134217728, 'default');
INSERT INTO public.users (id, username, email, status, domain_name, domain_id, role, resource_policy, sudo_session_enabled)
	VALUES ('` + pUser1 + `', 'admin', 'admin@example.com', 'active', 'default', '` + pDomain1 + `', 'superadmin', 'default', false);
INSERT INTO public.keypairs (access_key, secret_key, is_active, is_default, "user", resource_policy) VALUES ('AKADMIN', 's', true, true, '` + pUser1 + `', 'default');
INSERT INTO public.projects (id, name, domain_name, total_resource_slots, allowed_vfolder_hosts, dotfiles, resource_policy, type)
	VALUES ('` + pProject1 + `', 'default', 'default', '{}', '{}', ''::bytea, 'default', 'general');
INSERT INTO public.sgroups_for_domains (resource_group_id, domain_id) VALUES ('` + pGroup1 + `', '` + pDomain1 + `');
INSERT INTO public.sgroups_for_groups (resource_group_id, "group") VALUES ('` + pGroup1 + `', '` + pProject1 + `');
`

func TestPolicyMigrationsApplyOnAFreshInstallOfMain(t *testing.T) {
	t.Parallel()
	db := dbBefore(t)
	mustExec(t, db, seedFreshInstall)
	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	wantText(t, db, "default/true", `SELECT p.name || '/' || p.is_user_default FROM public.users u JOIN public.resource_policies p ON p.id = u.resource_policy_id WHERE u.username = 'admin'`)
	wantText(t, db, "default:true", `SELECT p.name || ':' || p.is_default FROM public.resource_groups g JOIN public.scheduling_profiles p ON p.id = g.scheduling_profile_id`)
	wantText(t, db, "cpu.small:default:cpu", `SELECT p.name || ':' || g.name || ':' || t.slot_name FROM public.resource_presets p JOIN public.resource_groups g ON g.id = p.resource_group_id
		JOIN public.resource_preset_slots s ON s.resource_preset_id = p.id JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id WHERE t.slot_name = 'cpu'`)
	wantText(t, db, "1/1", `SELECT (SELECT count(*) FROM public.domain_resource_group_relations) || '/' || (SELECT count(*) FROM public.project_resource_group_relations)`)
}
