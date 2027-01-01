package migrate_test

import (
	"database/sql"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

const dropColumns = "drop_execution_environment_resource_group"

// beforeDrop is a database before the old columns are dropped, with a kubernetes and a fake
// environment whose old columns and cluster of the resource group agree.
func beforeDrop(t *testing.T) *sql.DB {
	t.Helper()
	pool := migrationtest.NewFrom(t, migrationFiles(t, dropColumns, false))
	db := migrate.Open(pool.Config().ConnConfig)
	t.Cleanup(func() { _ = db.Close() })
	exec(t, db, `INSERT INTO public.scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}')`)
	for _, g := range []string{"kube", "local"} {
		exec(t, db, `INSERT INTO public.resource_groups (name, is_default, scheduling_profile_id)
			SELECT $1::varchar, false, id FROM public.scheduling_profiles WHERE name = 'sp'`, g)
	}
	exec(t, db, `INSERT INTO public.credentials (name, type, secret) VALUES ('token', 'token', 'x')`)
	exec(t, db, `INSERT INTO public.execution_environments (name, kind, api_address, credential_id, namespace, resource_group_id, node_pool_label, node_label_key)
		SELECT 'kube', 'kubernetes', 'https://kube.example.com', c.id, 'ns', g.id, 'pool=gpu', 'pool'
		FROM public.resource_groups g, public.credentials c WHERE g.name = 'kube'`)
	exec(t, db, `INSERT INTO public.execution_environments (name, kind, resource_group_id, node_pool_label)
		SELECT 'local', 'fake', id, 'pool=gpu' FROM public.resource_groups WHERE name = 'local'`)
	exec(t, db, `UPDATE public.resource_groups g SET execution_environment_id = e.id
		FROM public.execution_environments e WHERE e.name = g.name`)
	exec(t, db, `INSERT INTO public.resource_group_node_label_values (resource_group_id, execution_environment_id, value, position)
		SELECT id, execution_environment_id, 'gpu', 1 FROM public.resource_groups WHERE name = 'kube'`)
	return db
}

const oldColumns = `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public'
	AND table_name = 'execution_environments' AND column_name IN ('resource_group_id', 'node_pool_label')`

func TestMigration0096TheOldColumnsOfAnExecutionEnvironmentAreDropped(t *testing.T) {
	t.Parallel()
	db := beforeDrop(t)
	upOK(t, db, dropColumns)
	if n := count(t, db, oldColumns); n != 0 {
		t.Errorf("old columns = %d", n)
	}
}

func TestMigration0096OldColumnsThatDisagreeStopTheMigration(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]string{
		"group": `UPDATE public.resource_groups SET execution_environment_id = NULL WHERE name = 'local'`,
		"key":   `UPDATE public.execution_environments SET node_pool_label = 'other=gpu' WHERE name = 'kube'`,
		"value": `UPDATE public.execution_environments SET node_pool_label = 'pool=other' WHERE name = 'kube'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := beforeDrop(t)
			exec(t, db, change)
			want := "kube"
			if name == "group" {
				want = "local"
			}
			upFails(t, db, dropColumns, want)
			if n := count(t, db, oldColumns); n != 2 {
				t.Errorf("old columns after the stopped migration = %d, want 2", n)
			}
		})
	}
}
