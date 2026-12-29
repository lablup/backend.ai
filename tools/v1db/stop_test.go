package main

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// TestMigrateStops adds to the data one kind of value the migrations of the accounts and the
// permissions stop on (migrations/docs/upgrade.md), and checks that the run names it.
func TestMigrateStops(t *testing.T) {
	t.Parallel()
	const (
		policy = "UPDATE public.keypair_resource_policies SET "
		long   = "repeat('p', 250)"
	)
	for name, c := range map[string]struct {
		sql  []string
		want []string
	}{
		"slot that is no slot type": {
			[]string{policy + `total_resource_slots = '{"made.up": "1"}' WHERE name = 'zero'`},
			[]string{"zero", "made.up"},
		},
		"quantity that is not a number": {
			[]string{policy + `total_resource_slots = '{"cpu": "many"}' WHERE name = 'zero'`},
			[]string{"zero", "many"},
		},
		"quantity too large": {
			[]string{policy + `total_resource_slots = '{"cpu": "1000000000000000000"}' WHERE name = 'zero'`},
			[]string{"zero", "too large"},
		},
		"user with no keypair and no default policy": {
			[]string{policy + "is_default = false"},
			[]string{"no keypair resource policy for the users", "monitor"},
		},
		"one resource policy name from two policies": {
			[]string{
				keypairPolicyCopy("'default-negative'", "zero"),
				"UPDATE public.keypairs SET resource_policy = 'default-negative' WHERE resource_policy = 'zero'",
				"UPDATE public.keypairs SET resource_policy = 'default' WHERE resource_policy = 'negative'",
			},
			[]string{"resource policy name default-negative"},
		},
		"resource policy name over 256 characters": {
			// Two user policies with one long keypair policy join their names.
			[]string{
				keypairPolicyCopy(long, "negative"),
				"UPDATE public.keypairs SET resource_policy = " + long +
					" WHERE access_key IN ('AKIATEST000000000001', 'AKIATEST000000000003')",
			},
			[]string{"longer than 256 characters"},
		},
		"one storage policy name from two policies": {
			[]string{`INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size,
    max_session_count_per_model_session, max_customized_image_count) VALUES ('project-unused', 1, 1, 1, 1)`},
			[]string{"storage policy name project-unused"},
		},
		"project with dotfiles and no file": {
			[]string{`UPDATE public.groups SET dotfiles = '\x01' WHERE name = 'bounded'`},
			[]string{testID(projectKind, 13), "bounded"},
		},
		"project type": {
			[]string{"UPDATE public.groups SET type = 'made-up' WHERE name = 'bounded'"},
			[]string{testID(projectKind, 13), "made-up"},
		},
		"project status": {
			[]string{"UPDATE public.groups SET status = 'made-up' WHERE name = 'bounded'"},
			[]string{testID(projectKind, 13), "made-up"},
		},
		"role status": {
			[]string{"UPDATE public.roles SET status = 'made-up' WHERE name = 'custom'"},
			[]string{testID(roleKind, 1), "made-up"},
		},
		"role source": {
			[]string{"UPDATE public.roles SET source = 'made-up' WHERE name = 'custom'"},
			[]string{testID(roleKind, 1), "made-up"},
		},
		"role name template": {
			[]string{"UPDATE public.role_presets SET role_name_template = '{{ user.name }}' WHERE name = 'domain_admin'"},
			[]string{testID(presetKind, 1), "user.name"},
		},
		"owner assignment outside a project": {
			[]string{"UPDATE public.role_presets SET auto_assign_to_owner = true WHERE name = 'domain_admin'"},
			[]string{testID(presetKind, 1), "domain_admin"},
		},
		"negative preset permission": {
			[]string{"UPDATE public.role_permission_presets SET permission = -1"},
			[]string{"negative permission"},
		},
		"admin whose domain role was deleted": {
			[]string{"UPDATE public.roles SET status = 'deleted', deleted_at = now() WHERE name = 'default-admin'"},
			[]string{testID(userKind, 4), "domain-admin"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := dbtest.NewEmpty(t)
			ddl, err := readSchema(schemaDir(), freshSchema)
			if err != nil {
				t.Fatal(err)
			}
			loadRows(t, pool, target{schema: freshSchema, ddl: ddl, areas: areas(), now: time.Now()})
			for _, q := range c.sql {
				if _, err := pool.Exec(t.Context(), q); err != nil {
					t.Fatal(err)
				}
			}
			sqlDB := stdlib.OpenDBFromPool(pool)
			t.Cleanup(func() { _ = sqlDB.Close() })
			err = migrate.UpFS(t.Context(), sqlDB, after0001(t))
			if err == nil {
				t.Fatal("the migrations did not stop")
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error does not name %q: %v", want, err)
				}
			}
		})
	}
}

// keypairPolicyCopy adds a keypair policy of name, an SQL expression, with the values of from.
func keypairPolicyCopy(name, from string) string {
	return `INSERT INTO public.keypair_resource_policies (name, default_for_unspecified, total_resource_slots,
    max_concurrent_sessions, max_containers_per_session, idle_timeout, allowed_vfolder_hosts)
SELECT ` + name + `, default_for_unspecified, total_resource_slots, max_concurrent_sessions,
    max_containers_per_session, idle_timeout, allowed_vfolder_hosts
FROM public.keypair_resource_policies WHERE name = '` + from + `'`
}
