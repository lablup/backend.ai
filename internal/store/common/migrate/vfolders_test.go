package migrate_test

import (
	"slices"
	"strings"
	"testing"
)

const (
	vfUser     = "0192a1b2-0500-7000-8000-000000000001"
	vfGroup    = "0192a1b2-0500-7000-8000-000000000002"
	vfGone     = "0192a1b2-0500-7000-8000-000000000003"
	vfPending  = "0192a1b2-0500-7000-8000-000000000004"
	vfOngoing  = "0192a1b2-0500-7000-8000-000000000005"
	vfError    = "0192a1b2-0500-7000-8000-000000000006"
	vfUnman    = "0192a1b2-0500-7000-8000-000000000007"
	vfAuto     = "0192a1b2-0500-7000-8000-000000000011"
	vfAutoGone = "0192a1b2-0500-7000-8000-000000000012"
	vfMount    = "0192a1b2-0500-7000-8000-000000000013"
	vfShare    = "0192a1b2-0500-7000-8000-000000000016"
	vfRole     = "0192a1b2-0500-7000-8000-000000000017"
)

// vfolderRows are the vfolders of main: a user's, a group's, one per deletion status, and an unmanaged one.
const vfolderRows = volumeRows + `
INSERT INTO public.vfolders (id, host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "user", "group", creator, creator_id, cloneable, status, status_changed, max_size, updated_at) VALUES
	('` + vfUser + `', 'local:vol1', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'mine', 'model', 'WD', 'user', '` + stUser1 + `', '` + stPersonal + `', 'u1@example.com', '` + stUser1 + `', true, 'ready', NULL, 1, '2026-03-01T00:00:00Z'),
	('` + vfGroup + `', 'local:vol1', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'shared', 'general', 'ro', 'group', NULL, '` + stTeam + `', NULL, '` + stUser2 + `', false, 'mounted', NULL, NULL, '2026-03-01T00:00:00Z'),
	('` + vfGone + `', 'local:vol1', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'gone', 'general', 'rw', 'group', NULL, '` + stTeam + `', NULL, NULL, false, 'delete-complete', NULL, NULL, '2026-03-01T00:00:00Z'),
	('` + vfPending + `', 'local:vol1', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'pending', 'data', 'rw', 'group', NULL, '` + stTeam + `', NULL, '0192a1b2-0500-7000-8000-0000000000ff', false, 'delete-pending', '2026-03-02T00:00:00Z', NULL, '2026-03-01T00:00:00Z'),
	('` + vfOngoing + `', 'local:vol1', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'ongoing', 'general', 'rw', 'group', NULL, '` + stTeam + `', NULL, NULL, false, 'delete-ongoing', NULL, NULL, '2026-03-05T00:00:00Z'),
	('0192a1b2-0500-7000-8000-000000000008', 'local:vol1', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'making', 'general', 'rw', 'group', NULL, '` + stTeam + `', NULL, NULL, false, 'creating', NULL, NULL, '2026-03-01T00:00:00Z'),
	('0192a1b2-0500-7000-8000-000000000009', 'local:vol1', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'busy', 'general', 'rw', 'group', NULL, '` + stTeam + `', NULL, NULL, false, 'performing', NULL, NULL, '2026-03-01T00:00:00Z'),
	('0192a1b2-0500-7000-8000-00000000000a', 'local:vol1', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'copying', 'general', 'rw', 'group', NULL, '` + stTeam + `', NULL, NULL, false, 'cloning', NULL, NULL, '2026-03-01T00:00:00Z'),
	('` + vfError + `', 'local:vol1', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'failed-delete', 'general', 'rw', 'group', NULL, '` + stTeam + `', NULL, NULL, false, 'delete-error', '2026-03-06T00:00:00Z', NULL, '2026-03-01T00:00:00Z'),
	('0192a1b2-0500-7000-8000-00000000000b', 'local:vol1', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'failed-delete', 'general', 'rw', 'group', NULL, '` + stTeam + `', NULL, NULL, false, 'ready', NULL, NULL, '2026-03-01T00:00:00Z');
INSERT INTO public.vfolders (id, host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "user", "group", cloneable, status, unmanaged_path) VALUES
	('` + vfUnman + `', '', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'unmanaged', 'general', 'rw', 'user', '` + stUser2 + `', '` + stOther + `', false, 'error', '/mnt/x');
`

func TestMigration0028VFoldersBelongToProjectsAndVolumes(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, vfolderRows)
	upOK(t, db, "vfolders")

	// A folder of a user is a folder of the personal project of the user (Expected Behavior).
	if got := text(t, db, `SELECT project_id::text FROM public.vfolders WHERE id = $1`, vfUser); got != stPersonal {
		t.Errorf("project of the folder of a user = %s, want the personal project %s", got, stPersonal)
	}
	if got := text(t, db, `SELECT project_id::text FROM public.vfolders WHERE id = $1`, vfUnman); got != stOther {
		t.Errorf("project of the unmanaged folder = %s, want %s", got, stOther)
	}
	if got := text(t, db, `SELECT project_id::text FROM public.vfolders WHERE id = $1`, vfGroup); got != stTeam {
		t.Errorf("project of the folder of a group = %s, want %s", got, stTeam)
	}
	// The volume is the part of the host after the colon.
	if got := text(t, db, `SELECT storage_volume_id::text FROM public.vfolders WHERE id = $1`, vfUser); got != idVol1 {
		t.Errorf("volume = %s, want %s", got, idVol1)
	}
	if got := text(t, db, `SELECT coalesce(storage_volume_id::text, 'none') || ' ' || unmanaged_path FROM public.vfolders WHERE id = $1`, vfUnman); got != "none /mnt/x" {
		t.Errorf("unmanaged folder = %s", got)
	}
	// The creator that is not a user any more is empty; the mount permission `WD` is `rw`.
	if got := text(t, db, `SELECT coalesce(creator_id::text, 'none') FROM public.vfolders WHERE id = $1`, vfPending); got != "none" {
		t.Errorf("creator of a gone user = %s, want none", got)
	}
	if got := text(t, db, `SELECT default_mount_permission FROM public.vfolders WHERE id = $1`, vfUser); got != "rw" {
		t.Errorf("mount permission WD = %s, want rw", got)
	}
	if got := text(t, db, `SELECT usage_mode FROM public.vfolders WHERE id = $1`, vfUser); got != "model" {
		t.Errorf("usage_mode = %s", got)
	}
	// The columns of main that moved or went.
	for _, col := range []string{"host", "domain_name", "ownership_type", "user", "group", "status", "status_history", "status_changed", "max_size", "creator"} {
		if n := count(t, db, `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'vfolders' AND column_name = '`+col+`'`); n != 0 {
			t.Errorf("vfolders still has the column %s", col)
		}
	}
}

func TestMigration0028VFolderStatusBecomesStateAndDeletedAt(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, vfolderRows)
	upOK(t, db, "vfolders")

	got := column(t, db, `SELECT name || ' ' || state || ' ' || coalesce(desired_state, 'none') || ' ' || coalesce(deleted_at::text, 'none') FROM public.vfolders ORDER BY name, state`)
	want := []string{
		"busy ready none none",
		"copying ready none none",
		"failed-delete purging purged 2026-03-06 00:00:00+00",
		"failed-delete ready none none",
		"making failed none none",
		"mine ready none none",
		"ongoing purging purged 2026-03-05 00:00:00+00",
		"pending deleted none 2026-03-02 00:00:00+00",
		"shared ready none none",
		"unmanaged failed none none",
	}
	if !slices.Equal(got, want) {
		t.Errorf("vfolders =\n%q\nwant\n%q", got, want)
	}
}

// The values of main that v2 does not keep are counted in a notice.
func TestMigration0028TheValuesAVFolderLosesAreCountedInANotice(t *testing.T) {
	db, notices := noticeStorageDB(t)
	exec(t, db, vfolderRows)
	exec(t, db, `UPDATE public.vfolders SET max_files = 0, num_files = 1, cur_size = 2, last_used = now(), status_history = '{}',
		status_changed = now() WHERE id = '`+vfUser+`'`)
	exec(t, db, `UPDATE public.vfolders SET creator = 'old@example.com', creator_id = NULL WHERE name = 'busy'`)
	upOK(t, db, "vfolders")

	creating := "1 vfolders that were creating are failed"
	want := "vfolders lose values that v2 does not keep: 1 max_files, 1 max_size, 1 num_files, 1 cur_size, 1 last_used, 1 status_history, 1 status_changed, 1 creator_id of no user, 1 creator emails of vfolders left with no creator (a vfolder may count in both)"
	if got := notices(); !slices.ContainsFunc(got, func(n string) bool { return strings.Contains(n, want) }) {
		t.Errorf("notices = %q, want %q", got, want)
	}
	if got := notices(); !slices.ContainsFunc(got, func(n string) bool { return strings.Contains(n, creating) }) {
		t.Errorf("notices = %q, want %q", got, creating)
	}
	if got := notices(); slices.ContainsFunc(got, func(n string) bool { return strings.Contains(n, "old@example.com") }) {
		t.Errorf("notices = %q, want no creator email", got)
	}
}

// A vfolder that is delete-complete is gone with its auto mounts, its policies and its graph rows.
func TestMigration0028DeleteCompleteVFoldersAreRemovedWithWhatBelongsToThem(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, vfolderRows)
	exec(t, db, `INSERT INTO public.virtual_entities (id, entity_type, entity_id) VALUES
		('0192a1b2-0510-7000-8000-000000000001', 'vfolder', '`+vfGone+`'),
		('0192a1b2-0510-7000-8000-000000000002', 'vfolder', '`+vfUser+`'),
		('0192a1b2-0510-7000-8000-000000000003', 'vfolder_auto_mount', '`+vfAutoGone+`'),
		('0192a1b2-0510-7000-8000-000000000004', 'vfolder_auto_mount', '`+vfAuto+`')`)
	exec(t, db, `INSERT INTO public.vfolder_auto_mounts (id, scope_type, scope_id, vfolder_id, mount_destination, mount_permission) VALUES
		('`+vfAutoGone+`', 'project', '`+stTeam+`', '`+vfGone+`', '/gone', 'rw'),
		('`+vfAuto+`', 'user', '`+stUser1+`', '`+vfUser+`', '/mine', 'wd')`)
	exec(t, db, `INSERT INTO public.vfolder_user_mount_policies (id, vfolder_id, user_id, permission) VALUES
		('`+vfMount+`', '`+vfGone+`', '`+stUser1+`', 'ro'), ('0192a1b2-0500-7000-8000-000000000014', '`+vfUser+`', '`+stUser2+`', 'RO')`)
	exec(t, db, `INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('vfolder', '`+vfGone+`', 'k', 'v'), ('vfolder', '`+vfUser+`', 'k', 'v')`)
	// A share of the folder that is gone, a role scoped to it, and the nodes and labels of both.
	exec(t, db, `INSERT INTO public.entity_shares (id, recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, status)
		VALUES ('`+vfShare+`', 'user', '`+stUser2+`', 'vfolder', '`+vfGone+`', 'pending')`)
	exec(t, db, `INSERT INTO public.roles (id, name, scope_type, scope_id) VALUES ('`+vfRole+`', 'folder-role', 'vfolder', '`+vfGone+`')`)
	exec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('entity_share', '`+vfShare+`'), ('role', '`+vfRole+`')`)
	exec(t, db, `INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('entity_share', '`+vfShare+`', 'k', 'v'), ('role', '`+vfRole+`', 'k', 'v')`)
	upOK(t, db, "vfolders")

	if n := count(t, db, `SELECT count(*) FROM public.entity_shares WHERE id = '`+vfShare+`'`) + count(t, db, `SELECT count(*) FROM public.roles WHERE id = '`+vfRole+`'`); n != 0 {
		t.Errorf("the share and the role of the gone folder = %d, want 0", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.virtual_entities WHERE entity_id IN ('`+vfShare+`', '`+vfRole+`')`) + count(t, db, `SELECT count(*) FROM public.entity_labels WHERE entity_id IN ('`+vfShare+`', '`+vfRole+`')`); n != 0 {
		t.Errorf("nodes and labels of the share and the role = %d, want 0", n)
	}

	if n := count(t, db, `SELECT count(*) FROM public.vfolders WHERE name = 'gone'`); n != 0 {
		t.Errorf("the vfolder that is delete-complete stays: %d", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.virtual_entities WHERE entity_id IN ('`+vfGone+`', '`+vfAutoGone+`')`); n != 0 {
		t.Errorf("graph nodes of the gone folder = %d, want 0", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.virtual_entities WHERE entity_id IN ('`+vfUser+`', '`+vfAuto+`')`); n != 2 {
		t.Errorf("graph nodes of the live folder = %d, want 2", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.entity_labels WHERE entity_id = '`+vfGone+`'`); n != 0 {
		t.Errorf("labels of the gone folder = %d", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.vfolder_auto_mounts`); n != 1 {
		t.Errorf("auto mounts = %d, want 1", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.vfolder_user_mount_policies`); n != 1 {
		t.Errorf("mount policies = %d, want 1", n)
	}
}

func TestMigration0028VFolderAutoMountsGetAProjectOrAUser(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, vfolderRows)
	exec(t, db, `INSERT INTO public.virtual_entities (id, entity_type, entity_id) VALUES ('0192a1b2-0510-7000-8000-000000000004', 'vfolder_auto_mount', '`+vfAuto+`')`)
	exec(t, db, `INSERT INTO public.vfolder_auto_mounts (id, scope_type, scope_id, vfolder_id, mount_destination, mount_permission, deleted_at) VALUES
		('`+vfAuto+`', 'user', '`+stUser1+`', '`+vfUser+`', '/mine', 'wd', NULL),
		('0192a1b2-0500-7000-8000-000000000015', 'project', '`+stTeam+`', '`+vfGroup+`', '/team', 'ro', '2026-03-01T00:00:00Z')`)
	upOK(t, db, "vfolders")

	got := column(t, db, `SELECT mount_destination || ' ' || coalesce(project_id::text, 'none') || ' ' || coalesce(user_id::text, 'none') || ' ' || state || ' ' || mount_permission FROM public.vfolder_auto_mounts ORDER BY mount_destination`)
	want := []string{
		"/mine none " + stUser1 + " ready rw",
		"/team " + stTeam + " none deleted ro",
	}
	if !slices.Equal(got, want) {
		t.Errorf("auto mounts =\n%q\nwant\n%q", got, want)
	}
	// A destination of a scope is used once while the mount is live.
	refuses(t, db, "uq_vfolder_auto_mounts_user_id_mount_destination", `INSERT INTO public.vfolder_auto_mounts (user_id, vfolder_id, mount_destination, mount_permission) VALUES ($1, $2, '/mine', 'ro')`, stUser1, vfGroup)
	refuses(t, db, "ck_vfolder_auto_mounts_scope", `INSERT INTO public.vfolder_auto_mounts (vfolder_id, mount_destination, mount_permission) VALUES ($1, '/x', 'ro')`, vfGroup)
}

func TestMigration0028VFolderUserMountPoliciesAreKeyedByTheFolderAndTheUser(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, vfolderRows)
	exec(t, db, `INSERT INTO public.vfolder_user_mount_policies (vfolder_id, user_id, permission) VALUES ('`+vfUser+`', '`+stUser2+`', 'Read_Only')`)
	upOK(t, db, "vfolders")

	if got := text(t, db, `SELECT permission FROM public.vfolder_user_mount_policies`); got != "ro" {
		t.Errorf("permission = %s, want ro", got)
	}
	refuses(t, db, "pk_vfolder_user_mount_policies", `INSERT INTO public.vfolder_user_mount_policies (vfolder_id, user_id, permission) VALUES ($1, $2, 'rw')`, vfUser, stUser2)
	refuses(t, db, "ck_vfolder_user_mount_policies_permission", `INSERT INTO public.vfolder_user_mount_policies (vfolder_id, user_id, permission) VALUES ($1, $2, 'wd')`, vfUser, stUser1)
	if n := count(t, db, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'vfolder_attachment'`); n != 0 {
		t.Errorf("vfolder_attachment tables = %d, want 0", n)
	}
}

func TestMigration0028VFolderConstraints(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	upOK(t, db, "vfolders")

	const insert = `INSERT INTO public.vfolders (project_id, name, quota_scope_id, storage_volume_id, unmanaged_path, state, desired_state, deleted_at, usage_mode, default_mount_permission, cloneable) VALUES ($1, $2, 'project:0192a1b2-0100-7000-8000-000000000023', $3, $4, $5, $6, $7, $8, $9, false)`
	exec(t, db, `INSERT INTO public.storage_volumes (id, name) VALUES ('`+idVol1+`', 'vol1')`)
	exec(t, db, insert, stTeam, "ok", idVol1, nil, "ready", nil, nil, "general", "rw")
	refuses(t, db, "uq_vfolders_project_id_name", insert, stTeam, "ok", idVol1, nil, "ready", nil, nil, "general", "rw")
	refuses(t, db, "ck_vfolders_location", insert, stTeam, "two", idVol1, "/x", "ready", nil, nil, "general", "rw")
	refuses(t, db, "ck_vfolders_location", insert, stTeam, "none", nil, nil, "ready", nil, nil, "general", "rw")
	refuses(t, db, "ck_vfolders_state", insert, stTeam, "s", idVol1, nil, "gone", nil, nil, "general", "rw")
	refuses(t, db, "ck_vfolders_deleted_at", insert, stTeam, "d", idVol1, nil, "deleted", nil, nil, "general", "rw")
	refuses(t, db, "ck_vfolders_purge_request", insert, stTeam, "p", idVol1, nil, "purging", nil, "2026-01-01T00:00:00Z", "general", "rw")
	refuses(t, db, "ck_vfolders_usage_mode", insert, stTeam, "u", idVol1, nil, "ready", nil, nil, "weird", "rw")
	refuses(t, db, "ck_vfolders_default_mount_permission", insert, stTeam, "m", idVol1, nil, "ready", nil, nil, "general", "wd")
	// A name is given up by the purge, not by the soft delete.
	exec(t, db, insert, stTeam, "ok", idVol1, nil, "purging", "purged", "2026-01-01T00:00:00Z", "general", "rw")
}

func TestMigration0028VFolderSourcesThatCannotBeMovedStopTheMigration(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		setup string
		want  []string
	}{
		"a folder of a user that has no personal project": {
			setup: `INSERT INTO public.users (id, username, email, status, domain_name, domain_id, role, resource_policy, sudo_session_enabled)
					VALUES ('0192a1b2-0100-7000-8000-000000000013', 'u3', 'u3@example.com', 'active', 'd1', '` + stDomain + `', 'user', 'up', false);
				INSERT INTO public.vfolders (host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "user", cloneable, status)
					VALUES ('local:v', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'lost', 'general', 'rw', 'user', '0192a1b2-0100-7000-8000-000000000013', false, 'ready')`,
			want: []string{"personal project", "lost"},
		},
		"a folder of a user without a group": {
			setup: `INSERT INTO public.vfolders (host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "user", cloneable, status)
				VALUES ('local:v', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'nogroup', 'general', 'rw', 'user', '` + stUser1 + `', false, 'ready')`,
			want: []string{"personal project", "nogroup"},
		},
		"a folder with an empty host and no path": {
			setup: `INSERT INTO public.vfolders (host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "group", cloneable, status)
				VALUES ('', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'hostless', 'general', 'rw', 'group', '` + stTeam + `', false, 'ready')`,
			want: []string{"a host without a colon", "vfolders"},
		},
		"a mount permission of a folder that is not known": {
			setup: `INSERT INTO public.vfolders (host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "group", cloneable, status)
				VALUES ('local:v', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'oddperm', 'general', 'admin', 'group', '` + stTeam + `', false, 'ready')`,
			want: []string{"mount permission", "oddperm", "admin"},
		},
		"a mount permission of an auto mount that is not known": {
			setup: `INSERT INTO public.vfolders (id, host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "group", cloneable, status)
					VALUES ('` + vfGroup + `', 'local:v', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'f', 'general', 'rw', 'group', '` + stTeam + `', false, 'ready');
				INSERT INTO public.vfolder_auto_mounts (scope_type, scope_id, vfolder_id, mount_destination, mount_permission)
					VALUES ('project', '` + stTeam + `', '` + vfGroup + `', '/x', 'admin')`,
			want: []string{"auto mount", "admin"},
		},
		"a mount permission of a user policy that is not known": {
			setup: `INSERT INTO public.vfolders (id, host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "group", cloneable, status)
					VALUES ('` + vfGroup + `', 'local:v', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'f', 'general', 'rw', 'group', '` + stTeam + `', false, 'ready');
				INSERT INTO public.vfolder_user_mount_policies (vfolder_id, user_id, permission) VALUES ('` + vfGroup + `', '` + stUser1 + `', 'admin')`,
			want: []string{"user mount policy", "admin"},
		},
		"a folder of a user whose group is another project": {
			setup: `INSERT INTO public.vfolders (host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "user", "group", cloneable, status)
				VALUES ('local:v', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'strayed', 'general', 'rw', 'user', '` + stUser1 + `', '` + stTeam + `', false, 'ready')`,
			want: []string{"personal project", "strayed"},
		},
		"a folder of a group without the group": {
			setup: `INSERT INTO public.vfolders (host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, cloneable, status)
				VALUES ('local:v', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'orphan', 'general', 'rw', 'group', false, 'ready')`,
			want: []string{"project", "orphan"},
		},
		"a status without a counterpart": {
			setup: `INSERT INTO public.vfolders (host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "group", cloneable, status)
				VALUES ('local:v', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'weird', 'general', 'rw', 'group', '` + stTeam + `', false, 'frozen')`,
			want: []string{"status", "frozen"},
		},
		"an auto mount of a scope that is neither a project nor a user": {
			setup: `INSERT INTO public.vfolders (id, host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "group", cloneable, status)
					VALUES ('` + vfGroup + `', 'local:v', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'f', 'general', 'rw', 'group', '` + stTeam + `', false, 'ready');
				INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', '` + stDomain + `') ON CONFLICT DO NOTHING;
				INSERT INTO public.vfolder_auto_mounts (scope_type, scope_id, vfolder_id, mount_destination, mount_permission)
					VALUES ('domain', '` + stDomain + `', '` + vfGroup + `', '/x', 'rw')`,
			want: []string{"auto mount", "domain"},
		},
		"a model card of a folder that is delete-complete": {
			setup: `INSERT INTO public.vfolders (id, host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "group", cloneable, status)
				VALUES ('` + vfGone + `', 'local:v', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'f', 'general', 'rw', 'group', '` + stTeam + `', false, 'delete-complete');
				INSERT INTO public.model_cards (name, vfolder, domain, project, creator, access_level)
				VALUES ('card', '` + vfGone + `', 'd1', '` + stTeam + `', '` + stUser1 + `', 'public')`,
			want: []string{"model card", vfGone},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := storageDB(t)
			exec(t, db, c.setup)
			upFails(t, db, "vfolders", c.want...)
		})
	}
}
