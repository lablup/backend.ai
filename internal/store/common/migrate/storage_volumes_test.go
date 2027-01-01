package migrate_test

import (
	"slices"
	"testing"
)

const volumeRows = `
INSERT INTO public.storage_backend_types (id, name, capabilities) VALUES
	('0192a1b2-0200-7000-8000-000000000001', 'vfs', '{"supported": ["vfolder"]}'),
	('0192a1b2-0200-7000-8000-000000000002', 'zeta', '{"supported": ["b", "a", "c"]}'),
	('0192a1b2-0200-7000-8000-000000000003', 'bare', '{}');
INSERT INTO public.storage_backends (id, name, storage_backend_type_id) VALUES
	('0192a1b2-0200-7000-8000-000000000011', 'b1', '0192a1b2-0200-7000-8000-000000000001');
INSERT INTO public.storage_volumes (id, name, storage_backend_id, usage_exposure) VALUES
	('0192a1b2-0200-7000-8000-000000000021', 'vol1', '0192a1b2-0200-7000-8000-000000000011', '{"exposed": ["used_bytes", "percentage"]}');
`

const (
	idVol1    = "0192a1b2-0200-7000-8000-000000000021"
	idBackend = "0192a1b2-0200-7000-8000-000000000011"
)

// insertManagedFolder is a vfolder of main on a host; the host is `proxy:volume`.
const insertManagedFolder = `INSERT INTO public.vfolders (host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission,
		ownership_type, "user", "group", cloneable, status)
	VALUES ($1, 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', $2, 'general', 'rw', 'group', NULL, '` + stTeam + `', false, $3)`

func TestMigration0024StorageBackendTypeCapabilitiesBecomeASortedArray(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, volumeRows)
	upOK(t, db, "storage_volumes")

	got := map[string]string{}
	for _, name := range []string{"vfs", "zeta", "bare"} {
		got[name] = text(t, db, `SELECT capabilities::text FROM public.storage_backend_types WHERE name = $1`, name)
	}
	want := map[string]string{"vfs": "{vfolder}", "zeta": "{a,b,c}", "bare": "{}"}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("capabilities of %s = %s, want %s", name, got[name], w)
		}
	}
	if typ := text(t, db, `SELECT format_type(atttypid, atttypmod) FROM pg_attribute WHERE attrelid = 'public.storage_backend_types'::regclass AND attname = 'capabilities'`); typ != "character varying(64)[]" {
		t.Errorf("capabilities type = %s", typ)
	}
}

func TestMigration0024StorageBackendTypeCapabilitiesOfAnotherShapeStopTheMigration(t *testing.T) {
	t.Parallel()
	for name, caps := range map[string]string{
		"not an array":  `{"supported": "vfolder"}`,
		"another key":   `{"supported": ["a"], "extra": 1}`,
		"not a string":  `{"supported": [1]}`,
		"not an object": `["a"]`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := storageDB(t)
			exec(t, db, `INSERT INTO public.storage_backend_types (name, capabilities) VALUES ('odd', $1::jsonb)`, caps)
			upFails(t, db, "storage_volumes", "capabilities of a storage backend type", "odd")
		})
	}
}

func TestMigration0024StorageBackendsAndVolumesKeepTheirIDsAndNamesAreNotUnique(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, volumeRows)
	upOK(t, db, "storage_volumes")

	if got := text(t, db, `SELECT id::text FROM public.storage_volumes WHERE name = 'vol1'`); got != idVol1 {
		t.Errorf("volume id = %s, want %s", got, idVol1)
	}
	if got := text(t, db, `SELECT storage_backend_id::text FROM public.storage_volumes WHERE name = 'vol1'`); got != idBackend {
		t.Errorf("backend id = %s, want %s", got, idBackend)
	}
	if got := text(t, db, `SELECT usage_exposure::text FROM public.storage_volumes WHERE name = 'vol1'`); got != "{percentage,used_bytes}" {
		t.Errorf("usage_exposure = %s, want the sorted array", got)
	}
	if got := text(t, db, `SELECT state || ' ' || coalesce(deleted_at::text, 'no deleted_at') FROM public.storage_volumes WHERE name = 'vol1'`); got != "ready no deleted_at" {
		t.Errorf("state = %s, want ready", got)
	}
	// The name is no longer unique and a volume without a service has no backend.
	exec(t, db, `INSERT INTO public.storage_volumes (name) VALUES ('vol1')`)
	exec(t, db, `INSERT INTO public.storage_backends (name, storage_backend_type_id) VALUES ('b1', (SELECT id FROM public.storage_backend_types WHERE name = 'vfs'))`)
	if n := count(t, db, `SELECT count(*) FROM public.storage_volumes WHERE name = 'vol1'`); n != 2 {
		t.Errorf("volumes named vol1 = %d, want 2", n)
	}
}

func TestMigration0024StorageVolumeConstraints(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	upOK(t, db, "storage_volumes")

	refuses(t, db, "ck_storage_volumes_state", `INSERT INTO public.storage_volumes (name, state, deleted_at) VALUES ('v', 'purging', now())`)
	refuses(t, db, "ck_storage_volumes_deleted_at", `INSERT INTO public.storage_volumes (name, state) VALUES ('v', 'deleted')`)
	refuses(t, db, "ck_storage_volumes_deleted_at", `INSERT INTO public.storage_volumes (name, deleted_at) VALUES ('v', now())`)
	refuses(t, db, "ck_storage_volumes_usage_exposure", `INSERT INTO public.storage_volumes (name, usage_exposure) VALUES ('v', '{iops}')`)
	exec(t, db, `INSERT INTO public.storage_volumes (name, state, deleted_at) VALUES ('gone', 'deleted', now())`)
}

// The hosts of the vfolders and of the allowed host maps name volumes; a volume that no service declared
// is a row without a backend, and its node is a global entity.
func TestMigration0024StorageVolumesAreCreatedForTheHostsOfMain(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, volumeRows)
	exec(t, db, insertManagedFolder, "local:vol1", "declared", "ready")
	exec(t, db, insertManagedFolder, "local:from-folder", "undeclared", "ready")
	exec(t, db, `UPDATE public.domains SET allowed_vfolder_hosts = '{"local:from-domain": ["create-vfolder", "upload-file"]}'`)
	exec(t, db, `UPDATE public.projects SET allowed_vfolder_hosts = '{"local:from-project": ["mount-in-session"], "local:vol1": []}' WHERE name = 'team'`)
	exec(t, db, `INSERT INTO public.keypair_resource_policies (name, default_for_unspecified, total_resource_slots, max_concurrent_sessions, max_containers_per_session, idle_timeout, allowed_vfolder_hosts)
		VALUES ('kp', 'LIMITED', '{}', 1, 1, 1, '{"local:from-policy": ["download-file"]}')`)
	// A vfolder that is gone, and an unmanaged one, name no volume.
	exec(t, db, insertManagedFolder, "nowhere:gone", "gone", "delete-complete")
	exec(t, db, `INSERT INTO public.vfolders (host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "group", cloneable, status, unmanaged_path)
		VALUES ('', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'unmanaged', 'general', 'rw', 'group', '`+stTeam+`', false, 'ready', '/mnt/x')`)
	upOK(t, db, "storage_volumes")

	got := column(t, db, `SELECT name FROM public.storage_volumes ORDER BY name`)
	want := []string{"from-domain", "from-folder", "from-policy", "from-project", "vol1"}
	if !slices.Equal(got, want) {
		t.Fatalf("volumes = %v, want %v", got, want)
	}
	if got := column(t, db, `SELECT name FROM public.storage_volumes WHERE storage_backend_id IS NULL ORDER BY name`); len(got) != 4 {
		t.Errorf("volumes without a backend = %v, want the 4 undeclared ones", got)
	}
	// Every volume has its node, and the node owns and governs itself.
	if n := count(t, db, `SELECT count(*) FROM public.virtual_entities n JOIN public.storage_volumes v ON v.id = n.entity_id WHERE n.entity_type = 'storage_volume'`); n != 5 {
		t.Errorf("volume nodes = %d, want 5", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.entity_memberships m JOIN public.virtual_entities n ON n.id = m.virtual_entity_id AND n.id = m.member_entity_id AND n.entity_type = 'storage_volume'`); n != 5 {
		t.Errorf("volume self own edges = %d, want 5", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.scope_bindings b JOIN public.virtual_entities n ON n.id = b.virtual_entity_id AND n.id = b.scope_entity_id AND n.entity_type = 'storage_volume'`); n != 5 {
		t.Errorf("volume self govern edges = %d, want 5", n)
	}
}

func TestMigration0028StorageHostsThatCannotBecomeVolumesStopTheMigration(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		setup string
		args  []any
		want  []string
	}{
		"without a colon": {
			setup: insertManagedFolder, args: []any{"nocolon", "f", "ready"},
			want: []string{"a host without a colon", "vfolders", "nocolon"},
		},
		"a volume name over 64 characters": {
			setup: `UPDATE public.domains SET allowed_vfolder_hosts = jsonb_build_object('local:' || repeat('x', 65), '[]'::jsonb)`,
			want:  []string{"longer than 64 characters", "domains", "d1"},
		},
		"the same volume on two proxies": {
			setup: `UPDATE public.domains SET allowed_vfolder_hosts = '{"p1:shared": [], "p2:shared": []}'`,
			want:  []string{"different proxies", "shared on the proxies p1, p2"},
		},
		"the same volume on two proxies in two places": {
			setup: `UPDATE public.domains SET allowed_vfolder_hosts = '{"p1:shared": []}';
				UPDATE public.projects SET allowed_vfolder_hosts = '{"p2:shared": []}' WHERE name = 'team'`,
			want: []string{"different proxies", "shared"},
		},
		"a permission outside the 8": {
			setup: `UPDATE public.projects SET allowed_vfolder_hosts = '{"local:v": ["create-vfolder", "root"]}' WHERE name = 'team'`,
			want:  []string{"not a list of the 8 permissions", "groups", "team"},
		},
		"a value that is not a list": {
			setup: `UPDATE public.projects SET allowed_vfolder_hosts = '{"local:v": "create-vfolder"}' WHERE name = 'team'`,
			want:  []string{"not a list of the 8 permissions"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := storageDB(t)
			exec(t, db, c.setup, c.args...)
			upFails(t, db, "storage_volumes", c.want...)
		})
	}
}

// A volume that main knows and one that the migration creates are created in the global scope: the
// global node owns and governs them.
func TestMigration0024StorageVolumesAreOwnedByTheGlobalScope(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, volumeRows)
	exec(t, db, insertManagedFolder, "local:from-folder", "undeclared", "ready")
	upOK(t, db, "storage_volumes")

	const globalNode = `(SELECT v.id FROM public.virtual_entities v JOIN public.global_entities ge ON ge.id = v.entity_id WHERE v.entity_type = 'global' AND ge.name = 'global')`
	if n := count(t, db, `SELECT count(*) FROM public.entity_memberships m JOIN public.virtual_entities n ON n.id = m.member_entity_id AND n.entity_type = 'storage_volume' WHERE m.virtual_entity_id = `+globalNode+` AND NOT m.capped`); n != 2 {
		t.Errorf("volumes owned by the global scope = %d, want 2", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.scope_bindings b JOIN public.virtual_entities n ON n.id = b.virtual_entity_id AND n.entity_type = 'storage_volume' WHERE b.scope_entity_id = `+globalNode+` AND b.permission_cap IS NULL`); n != 2 {
		t.Errorf("volumes governed by the global scope = %d, want 2", n)
	}
}

const serviceRows = `
INSERT INTO public.service_catalog (id, service_group, instance_id, display_name, version, status, startup_time)
	VALUES ('0192a1b2-0600-7000-8000-000000000001', 'storage-proxy', 'i1', 'proxy', '1', 'healthy', now());
INSERT INTO public.service_storage_backend_status (service_catalog_id, storage_backend_id, status_checked_at)
	VALUES ('0192a1b2-0600-7000-8000-000000000001', '` + idBackend + `', '2026-03-01T00:00:00Z');
INSERT INTO public.storage_volume_service_holdings (service_catalog_id, storage_volume_id, status, status_checked_at)
	VALUES ('0192a1b2-0600-7000-8000-000000000001', '` + idVol1 + `', 'DETECTED', '2026-03-02T00:00:00Z');
`

func TestMigration0024ServiceLinksOfBackendsAndVolumesAreRenamed(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, volumeRows)
	exec(t, db, serviceRows)
	exec(t, db, `INSERT INTO public.storage_volumes (id, name, storage_backend_id) VALUES ('0192a1b2-0200-7000-8000-000000000022', 'vol2', '`+idBackend+`');
		INSERT INTO public.storage_volume_service_holdings (service_catalog_id, storage_volume_id, status, status_checked_at)
		VALUES ('0192a1b2-0600-7000-8000-000000000001', '0192a1b2-0200-7000-8000-000000000022', 'NEVER CHECKED BY THE SERVICE', NULL)`)
	upOK(t, db, "storage_volumes")

	if got := text(t, db, `SELECT checked_at::text FROM public.service_catalog_storage_backend_relations`); got != "2026-03-01 00:00:00+00" {
		t.Errorf("backend relation checked_at = %s", got)
	}
	got := column(t, db, `SELECT storage_volume_id || ' ' || coalesce(anomaly, 'none') || ' ' || coalesce(checked_at::text, 'never') FROM public.service_catalog_storage_volume_relations ORDER BY storage_volume_id`)
	want := []string{idVol1 + " detected 2026-03-02 00:00:00+00", "0192a1b2-0200-7000-8000-000000000022 none never"}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("volume relations = %q, want %q", got, want)
	}
	if n := count(t, db, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name IN ('service_storage_backend_status', 'storage_volume_service_holdings')`); n != 0 {
		t.Errorf("old link tables = %d, want 0", n)
	}
	refuses(t, db, "ck_service_catalog_storage_volume_relations_anomaly", `UPDATE public.service_catalog_storage_volume_relations SET anomaly = 'odd'`)
	refuses(t, db, "ck_service_catalog_storage_volume_relations_checked", `UPDATE public.service_catalog_storage_volume_relations SET checked_at = NULL WHERE anomaly = 'detected'`)
	// The link follows the service: deleting it deletes the links.
	exec(t, db, `DELETE FROM public.service_catalog`)
	if n := count(t, db, `SELECT count(*) FROM public.service_catalog_storage_volume_relations`) + count(t, db, `SELECT count(*) FROM public.service_catalog_storage_backend_relations`); n != 0 {
		t.Errorf("links left = %d, want 0", n)
	}
	// The second foreign key has an index.
	if n := count(t, db, `SELECT count(*) FROM pg_indexes WHERE schemaname = 'public' AND indexname IN ('ix_service_catalog_storage_backend_relations_storage_backend_id', 'ix_service_catalog_storage_volume_relations_storage_volume_id')`); n != 2 {
		t.Errorf("link indexes = %d, want 2", n)
	}
}

func TestMigration0024ServiceLinkWithAStatusOfNoCounterpartStopsTheMigration(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, volumeRows)
	exec(t, db, serviceRows)
	exec(t, db, `UPDATE public.storage_volume_service_holdings SET status = 'BROKEN'`)
	upFails(t, db, "storage_volumes", "neither none nor detected", "BROKEN")
}
