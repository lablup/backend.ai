package migrate_test

import (
	"database/sql"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/ruletest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// beforeClusters is a database before the resource group clusters, with one group for each name.
func beforeClusters(t *testing.T, groups ...string) *sql.DB {
	t.Helper()
	pool := migrationtest.NewFrom(t, migrationFiles(t, "resource_group_clusters", false))
	db := migrate.Open(pool.Config().ConnConfig)
	t.Cleanup(func() { _ = db.Close() })
	exec(t, db, `INSERT INTO public.scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}')`)
	for _, g := range groups {
		exec(t, db, `INSERT INTO public.resource_groups (name, is_default, scheduling_profile_id)
			SELECT $1::varchar, false, id FROM public.scheduling_profiles WHERE name = 'sp'`, g)
	}
	return db
}

// fakeCluster inserts an execution environment of the fake kind in the group.
func fakeCluster(t *testing.T, db *sql.DB, name, group string) {
	t.Helper()
	exec(t, db, `INSERT INTO public.execution_environments (name, kind, resource_group_id, node_pool_label)
		SELECT $1::varchar, 'fake', id, 'pool=gpu' FROM public.resource_groups WHERE name = $2`, name, group)
}

// kubernetesCluster is fakeCluster for the kind that has node labels.
func kubernetesCluster(t *testing.T, db *sql.DB, name string, label *string) {
	t.Helper()
	exec(t, db, `INSERT INTO public.credentials (name, type, secret) VALUES ($1, 'token', 'x')`, name)
	exec(t, db, `INSERT INTO public.execution_environments (name, kind, api_address, credential_id, namespace, resource_group_id, node_pool_label)
		SELECT $1::varchar, 'kubernetes', 'https://kube.example.com', c.id, 'ns', g.id, $2::text
		FROM public.resource_groups g, public.credentials c WHERE g.name = $1 AND c.name = $1`, name, label)
}

func TestMigration0094TheNodePoolLabelsBecomeKeysAndValuesOfTheResourceGroups(t *testing.T) {
	t.Parallel()
	key, value := ruletest.DefaultNodeLabelKey, ruletest.DefaultNodeLabelValue
	cases := []struct {
		name  string
		label *string
		want  string
	}{
		{"null", nil, key + " " + value},
		{"empty", ptr(""), key + " " + value},
		{"pair", ptr("pool=gpu"), "pool gpu"},
		{"keyonly", ptr("pool"), "pool " + value},
		{"novalue", ptr("pool="), "pool " + value},
		{"nokey", ptr("=gpu"), key + " gpu"},
		{"twice", ptr("a=b=c"), "a b=c"},
	}
	var names []string
	for _, c := range cases {
		names = append(names, c.name)
	}
	db := beforeClusters(t, append(names, "fake", "none")...)
	var want []string
	for _, c := range cases {
		kubernetesCluster(t, db, c.name, c.label)
		want = append(want, c.name+" "+c.name+" "+c.want)
	}
	fakeCluster(t, db, "fake", "fake")
	want = append(want, "fake fake - -", "none - - -")
	slices.Sort(want)

	upOK(t, db, "resource_group_clusters")

	got := sortedColumn(t, db, `SELECT g.name || ' ' || COALESCE(e.name, '-') || ' ' || COALESCE(e.node_label_key, '-') || ' ' || COALESCE(v.value, '-')
		FROM public.resource_groups g
		LEFT JOIN public.execution_environments e ON e.id = g.execution_environment_id
		LEFT JOIN public.resource_group_node_label_values v ON v.resource_group_id = g.id`)
	if !slices.Equal(got, want) {
		t.Errorf("clusters of the groups =\n%q\nwant\n%q", got, want)
	}
	if n := count(t, db, `SELECT count(*) FROM public.execution_environments e
		JOIN public.resource_groups g ON g.id = e.resource_group_id WHERE g.execution_environment_id IS DISTINCT FROM e.id`); n != 0 {
		t.Errorf("environments that differ from their group = %d", n)
	}
}

func TestMigration0094AResourceGroupWithSeveralClustersStopsTheMigration(t *testing.T) {
	t.Parallel()
	db := beforeClusters(t, "alpha", "beta", "single")
	fakeCluster(t, db, "a1", "alpha")
	fakeCluster(t, db, "a2", "alpha")
	fakeCluster(t, db, "b1", "beta")
	fakeCluster(t, db, "b2", "beta")
	fakeCluster(t, db, "s1", "single")

	upFails(t, db, "resource_group_clusters", "alpha, beta")

	if n := count(t, db, `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public'
		AND column_name IN ('node_label_key', 'execution_environment_id') AND table_name IN ('execution_environments', 'resource_groups')`); n != 0 {
		t.Errorf("columns added by the stopped migration = %d", n)
	}
}
