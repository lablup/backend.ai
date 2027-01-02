package migrate_test

import (
	"strings"
	"testing"
)

// The paths of a revision mount stay and take more than 1024 characters.
func TestMigration0163KeepsTheMountsAndTakesLongPaths(t *testing.T) {
	t.Parallel()
	db := openBefore(t, "revision_mount_paths")
	db.SetMaxOpenConns(1)
	// The mounts name a revision that is not a row of the database.
	mustExec(t, db, `SET session_replication_role = replica`)
	insert := `INSERT INTO public.deployment_revision_mounts (deployment_revision_id, mount_destination, mount_permission, subpath)
		VALUES (public.uuid_generate_v7(), $1, 'ro', $2)`
	mustExec(t, db, insert, "/data", "sub")
	mustUpThrough(t, db, "revision_mount_paths")
	mustExec(t, db, insert, "/"+strings.Repeat("d", 1500), strings.Repeat("s", 1500))
	var kept, long int
	if err := db.QueryRowContext(t.Context(), `SELECT
		count(*) FILTER (WHERE mount_destination = '/data' AND subpath = 'sub'),
		count(*) FILTER (WHERE length(mount_destination) = 1501 AND length(subpath) = 1500)
		FROM public.deployment_revision_mounts`).Scan(&kept, &long); err != nil {
		t.Fatal(err)
	}
	if kept != 1 || long != 1 {
		t.Errorf("%d mounts kept and %d with long paths, want 1 and 1", kept, long)
	}
}
