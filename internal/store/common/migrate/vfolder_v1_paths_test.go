package migrate_test

import (
	"database/sql"
	"slices"
	"testing"
)

const (
	vpUserScope    = "user:" + stUser1
	vpProjectScope = "project:" + stTeam

	vpUser     = "7f3a9c1e-4b2d-4f6a-8e0b-1c2d3e4f5a6b"
	vpProject  = "0192a1b2-0500-7000-8000-000000000002"
	vpDeleted  = "a0ff00bc-dead-beef-0123-456789abcdef"
	vpPurging  = "00000000-0000-4000-8000-000000000001"
	vpFailed   = "0192a1b2-0600-7000-8000-000000000001"
	vpCreating = "0192a1b2-0600-7000-8000-000000000002"
	vpUnman    = "0192a1b2-0600-7000-8000-000000000003"
	vpV2Create = "0192a1b2-0600-7000-8000-000000000004"
	vpV2Clone  = "0192a1b2-0600-7000-8000-000000000005"
	vpV2Path   = "0192a1b2-0600-7000-8000-000000000006"
	// The vfolders whose operation ids are the ones v2 first recorded.
	vpV2OldCreate = "0192a1b2-0600-7000-8000-000000000007"
	vpV2OldClone  = "0192a1b2-0600-7000-8000-000000000008"
	// A vfolder v2 is creating, with no runtime object yet.
	vpV2Creating = "0192a1b2-0600-7000-8000-000000000009"
)

type vpFolder struct {
	id, name, scope, status string
	// statusChanged is a SQL literal or NULL.
	statusChanged string
}

// vpRow is a vfolder of main; a folder of a user scope takes the personal project of the user.
func vpRow(f vpFolder) string {
	owner, user, group := "group", "NULL", "'"+stTeam+"'"
	if f.scope == vpUserScope {
		owner, user, group = "user", "'"+stUser1+"'", "'"+stPersonal+"'"
	}
	if f.statusChanged == "" {
		f.statusChanged = "NULL"
	}
	return `INSERT INTO public.vfolders (id, host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "user", "group", cloneable, status, status_changed, updated_at)
		VALUES ('` + f.id + `', 'local:vol1', 'd1', '` + f.scope + `', '` + f.name + `', 'general', 'rw', '` + owner + `', ` + user + `, ` + group + `, false, '` + f.status + `', ` + f.statusChanged + `, '2026-03-01T00:00:00Z');`
}

// vpDB is a database of main moved through the migration before the one that fills the paths, with
// vfolders v2 made after the move.
func vpDB(t *testing.T) *sql.DB {
	t.Helper()
	db := storageDB(t)
	exec(t, db, volumeRows)
	var rows string
	for _, f := range []vpFolder{
		{id: vpUser, name: "user", scope: vpUserScope, status: "ready"},
		{id: vpProject, name: "project", scope: vpProjectScope, status: "ready"},
		{id: vpDeleted, name: "deleted", scope: vpProjectScope, status: "delete-pending", statusChanged: "'2026-03-02T00:00:00Z'"},
		{id: vpPurging, name: "purging", scope: vpUserScope, status: "delete-ongoing"},
		{id: vpFailed, name: "failed", scope: vpProjectScope, status: "error"},
		{id: vpCreating, name: "creating", scope: vpProjectScope, status: "creating"},
	} {
		rows += vpRow(f)
	}
	exec(t, db, rows)
	exec(t, db, `INSERT INTO public.vfolders (id, host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "user", "group", cloneable, status, unmanaged_path)
		VALUES ('`+vpUnman+`', '', 'd1', '`+vpUserScope+`', 'unmanaged', 'general', 'rw', 'user', '`+stUser1+`', '`+stPersonal+`', false, 'ready', '/mnt/x')`)
	upOK(t, db, "kernel_group_environ_key")

	// The folders v2 made: the runtime object of the create or clone tells them.
	for id, name := range map[string]string{
		vpV2Create: "v2-create", vpV2Clone: "v2-clone", vpV2Path: "v2-path",
		vpV2OldCreate: "v2-old-create", vpV2OldClone: "v2-old-clone",
	} {
		exec(t, db, `INSERT INTO public.vfolders (id, project_id, name, quota_scope_id, storage_volume_id, state, usage_mode, default_mount_permission, cloneable)
			SELECT $1, project_id, $2, quota_scope_id, storage_volume_id, 'ready', 'general', 'rw', false FROM public.vfolders WHERE id = $3`, id, name, vpProject)
	}
	for _, op := range []string{
		"create_folder:" + vpV2Create, "clone_folder:" + vpV2Clone, "create_folder:" + vpV2Path,
		"create:" + vpV2OldCreate, "clone:" + vpV2OldClone,
	} {
		exec(t, db, `INSERT INTO public.runtime_objects (external_kind, external_id, target_type, target_id) VALUES ('storage_operation', $1, 'vfolder', $2)`, op, op[len(op)-36:])
	}
	exec(t, db, `INSERT INTO public.vfolders (id, project_id, name, quota_scope_id, storage_volume_id, state, usage_mode, default_mount_permission, cloneable)
		SELECT $1, project_id, 'v2-creating', quota_scope_id, storage_volume_id, 'creating', 'general', 'rw', false FROM public.vfolders WHERE id = $2`, vpV2Creating, vpProject)
	exec(t, db, `UPDATE public.vfolders SET relative_path = 'project/kept' WHERE id = $1`, vpV2Path)
	return db
}

const vpPaths = `SELECT name || ' ' || state || ' ' || coalesce(relative_path, 'none') || ' ' || coalesce(unmanaged_path, 'none') FROM public.vfolders ORDER BY name`

// The expected paths are what `mangle_vfpath` of main 26.10.3 returns for the folder, relative to
// the mount path of the volume.
func TestMigration0110VFolderV1PathsAreFilled(t *testing.T) {
	t.Parallel()
	db := vpDB(t)
	upOK(t, db, "vfolder_v1_paths")

	got := column(t, db, vpPaths)
	want := []string{
		"creating failed 0192a1b2010070008000000000000023/01/92/a1b2060070008000000000000002 none",
		"deleted deleted 0192a1b2010070008000000000000023/a0/ff/00bcdeadbeef0123456789abcdef none",
		"failed failed 0192a1b2010070008000000000000023/01/92/a1b2060070008000000000000001 none",
		"project ready 0192a1b2010070008000000000000023/01/92/a1b2050070008000000000000002 none",
		"purging purging 0192a1b2010070008000000000000011/00/00/0000000040008000000000000001 none",
		"unmanaged ready none /mnt/x",
		"user ready 0192a1b2010070008000000000000011/7f/3a/9c1e4b2d4f6a8e0b1c2d3e4f5a6b none",
		"v2-clone ready none none",
		"v2-create ready none none",
		"v2-creating creating none none",
		"v2-old-clone ready none none",
		"v2-old-create ready none none",
		"v2-path ready project/kept none",
	}
	if !slices.Equal(got, want) {
		t.Errorf("vfolders =\n%q\nwant\n%q", got, want)
	}
}

// A row that is not filled does not stop the run for its quota scope.
func TestMigration0110VFolderV1PathsIgnoreTheQuotaScopeOfRowsNotFilled(t *testing.T) {
	t.Parallel()
	db := vpDB(t)
	exec(t, db, `UPDATE public.vfolders SET quota_scope_id = 'bad' WHERE id IN ('`+vpUnman+`', '`+vpV2Create+`', '`+vpV2Clone+`', '`+vpV2Creating+`')`)
	upOK(t, db, "vfolder_v1_paths")

	if n := count(t, db, `SELECT count(*) FROM public.vfolders WHERE quota_scope_id = 'bad' AND relative_path IS NULL`); n != 4 {
		t.Errorf("rows left with no path = %d, want 4", n)
	}
}

func TestMigration0110VFolderV1PathsStopOnAMalformedQuotaScope(t *testing.T) {
	t.Parallel()
	for name, scope := range map[string]string{
		"empty":           "",
		"no kind":         "0192a1b2010070008000000000000023",
		"unknown kind":    "domain:" + stTeam,
		"uppercase id":    "project:0192A1B2-0100-7000-8000-000000000023",
		"id without dash": "project:0192a1b2010070008000000000000023",
		"no id":           "project:",
		"traversal":       "project:../../../../etc",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := vpDB(t)
			exec(t, db, `UPDATE public.vfolders SET quota_scope_id = $1 WHERE id = $2`, scope, vpUser)
			upFails(t, db, "vfolder_v1_paths", "quota_scope_id", "lowercase, with hyphens", vpUser)

			// No row changes.
			if n := count(t, db, `SELECT count(*) FROM public.vfolders WHERE relative_path IS NOT NULL AND id <> '`+vpV2Path+`'`); n != 0 {
				t.Errorf("rows with a path after the failure = %d, want 0", n)
			}
		})
	}
}
