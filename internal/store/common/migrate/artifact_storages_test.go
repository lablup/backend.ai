package migrate_test

import (
	"slices"
	"testing"
)

const (
	idObj1  = "0192a1b2-0300-7000-8000-000000000001"
	idObj2  = "0192a1b2-0300-7000-8000-000000000002"
	idObj3  = "0192a1b2-0300-7000-8000-000000000003"
	idVfs1  = "0192a1b2-0300-7000-8000-000000000011"
	idRole1 = "0192a1b2-0300-7000-8000-000000000021"
	idRole2 = "0192a1b2-0300-7000-8000-000000000022"
	idRole3 = "0192a1b2-0300-7000-8000-000000000023"
	idPrst  = "0192a1b2-0300-7000-8000-000000000031"
)

const storageRows = `
INSERT INTO public.object_storages (id, name, host, access_key, secret_key, endpoint, region) VALUES
	('` + idObj1 + `', 'os1', 'minio-proxy', 'AK1', 'SK1', 'http://127.0.0.1:9000', 'us-east-1'),
	('` + idObj2 + `', 'os2', 'minio-proxy', 'AK2', 'SK2', 'https://s3.example.com', NULL),
	('` + idObj3 + `', 'os3', 'other-proxy', '', '', 'https://s3.example.org', '');
INSERT INTO public.vfs_storages (id, name, host, base_path) VALUES ('` + idVfs1 + `', 'vfs1', 'local', '/data/vfs');
`

// graphRowsOf puts the two kinds of storage in the permission graph with an edge to a user, a label, a
// field, a share, a role of the storage scope and permissions.
func graphRowsOf(user1, user2 string) string {
	return `
INSERT INTO public.virtual_entities (id, entity_type, entity_id) VALUES
	('0192a1b2-0310-7000-8000-000000000001', 'object_storage', '` + idObj1 + `'),
	('0192a1b2-0310-7000-8000-000000000002', 'vfs_storage', '` + idVfs1 + `');
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES
	('0192a1b2-0310-7000-8000-000000000001', '0192a1b2-0310-7000-8000-000000000001', false),
	('0192a1b2-0310-7000-8000-000000000002', '0192a1b2-0310-7000-8000-000000000002', false);
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id) VALUES
	('0192a1b2-0310-7000-8000-000000000001', '0192a1b2-0310-7000-8000-000000000001'),
	('0192a1b2-0310-7000-8000-000000000002', '0192a1b2-0310-7000-8000-000000000002');
INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('object_storage', '` + idObj1 + `', 'k', 'v');
INSERT INTO public.entity_fields (entity_type, entity_id, field_type, field_id) VALUES ('vfs_storage', '` + idVfs1 + `', 'x', 'y');
INSERT INTO public.entity_shares (recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, status)
	VALUES ('user', '` + user2 + `', 'object_storage', '` + idObj1 + `', 'pending');
INSERT INTO public.roles (id, name, scope_type, scope_id) VALUES
	('` + idRole1 + `', 'r1', 'user', '` + user1 + `'),
	('` + idRole2 + `', 'r2', 'user', '` + user1 + `'),
	('` + idRole3 + `', 'r3', 'object_storage', '` + idObj1 + `');
INSERT INTO public.permissions (id, role_id, entity_type, permission, all_fields) VALUES
	('0192a1b2-0320-7000-8000-000000000001', '` + idRole1 + `', 'object_storage', 1, true),
	('0192a1b2-0320-7000-8000-000000000002', '` + idRole1 + `', 'vfs_storage', 1, true),
	('0192a1b2-0320-7000-8000-000000000003', '` + idRole1 + `', 'object_storage', 2, true),
	('0192a1b2-0320-7000-8000-000000000004', '` + idRole2 + `', 'object_storage', 1, false),
	('0192a1b2-0320-7000-8000-000000000005', '` + idRole2 + `', 'vfs_storage', 1, false),
	('0192a1b2-0320-7000-8000-000000000006', '` + idRole3 + `', 'object_storage', 1, false),
	('0192a1b2-0320-7000-8000-000000000007', '` + idRole3 + `', 'vfs_storage', 1, true);
INSERT INTO public.permission_fields (permission_id, path) VALUES
	('0192a1b2-0320-7000-8000-000000000004', 'a'),
	('0192a1b2-0320-7000-8000-000000000005', 'b'),
	('0192a1b2-0320-7000-8000-000000000006', 'c');
INSERT INTO public.role_presets (id, name, scope_type) VALUES ('` + idPrst + `', 'p', 'user');
INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES
	('` + idPrst + `', 'object_storage', 1), ('` + idPrst + `', 'vfs_storage', 1), ('` + idPrst + `', 'object_storage', 2), ('` + idPrst + `', 'vfolder', 1);
INSERT INTO public.audit_logs (entity_type, operation, action_name, entity_id, action_id, description, status)
	VALUES ('object_storage', 'create', 'x', '` + idObj1 + `', '0192a1b2-0330-7000-8000-000000000001', 'created', 'success');
`
}

func TestMigration0031ArtifactStoragesMergeTheTwoTables(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, storageRows)
	// Through artifact_credentials: the credential of a storage is set there.
	upOK(t, db, "artifact_credentials")

	rows := column(t, db, `SELECT id || ' ' || name || ' ' || type || ' ' || storage_proxy_name || ' ' || settings::text || ' ' || CASE WHEN credential_id IS NULL THEN 'no credential' ELSE 'credential' END
		FROM public.artifact_storages ORDER BY name`)
	want := []string{
		idObj1 + ` os1 object_storage minio-proxy {"region": "us-east-1", "endpoint": "http://127.0.0.1:9000"} credential`,
		idObj2 + ` os2 object_storage minio-proxy {"endpoint": "https://s3.example.com"} credential`,
		idObj3 + ` os3 object_storage other-proxy {"endpoint": "https://s3.example.org"} no credential`,
		idVfs1 + ` vfs1 vfs_storage local {"base_path": "/data/vfs"} no credential`,
	}
	if !slices.Equal(rows, want) {
		t.Errorf("artifact_storages =\n%q\nwant\n%q", rows, want)
	}
	// The keys are in the credential of the storage (artifact_credentials.sql) and the table is gone.
	if got := text(t, db, `SELECT c.settings::text || c.secret FROM public.credentials c JOIN public.artifact_storages s ON s.credential_id = c.id WHERE s.id = $1`, idObj1); got != `{"access_key_id": "AK1"}{"secret_access_key": "SK1"}` {
		t.Errorf("credential = %s", got)
	}
	if n := count(t, db, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'vfs_storages'`); n != 0 {
		t.Errorf("vfs_storages tables = %d, want 0", n)
	}
}

func TestMigration0025ArtifactStorageConstraints(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	upOK(t, db, "artifact_storages")

	exec(t, db, `INSERT INTO public.artifact_storages (name, type, storage_proxy_name) VALUES ('a', 'object_storage', 'p')`)
	refuses(t, db, "uq_artifact_storages_name", `INSERT INTO public.artifact_storages (name, type, storage_proxy_name) VALUES ('a', 'vfs_storage', 'p')`)
	refuses(t, db, "ck_artifact_storages_settings_object", `INSERT INTO public.artifact_storages (name, type, storage_proxy_name, settings) VALUES ('b', 'x', 'p', '[]')`)
	refuses(t, db, "ck_artifact_storages_settings_size", `INSERT INTO public.artifact_storages (name, type, storage_proxy_name, settings) VALUES ('b', 'x', 'p', jsonb_build_object('k', repeat('x', 8200)))`)
	refuses(t, db, "value too long", `INSERT INTO public.artifact_storages (name, type, storage_proxy_name) VALUES (repeat('n', 257), 'x', 'p')`)
}

func TestMigration0025ArtifactStorageSourcesThatCannotBeMergedStopTheMigration(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		setup string
		want  []string
	}{
		"only an access key": {
			setup: `INSERT INTO public.object_storages (name, host, access_key, secret_key, endpoint) VALUES ('half', 'p', 'AK', '', 'http://e')`,
			want:  []string{"only one of the access key and the secret key", "half"},
		},
		"a key over its limit": {
			setup: `INSERT INTO public.object_storages (name, host, access_key, secret_key, endpoint) VALUES ('wide', 'p', repeat('a', 129), 'SK', 'http://e')`,
			want:  []string{"an access key longer than 128", "wide"},
		},
		"a secret over its limit": {
			setup: `INSERT INTO public.object_storages (name, host, access_key, secret_key, endpoint) VALUES ('deep', 'p', 'AK', repeat('s', 1025), 'http://e')`,
			want:  []string{"a secret key longer than 1024", "deep"},
		},
		"a name over 256": {
			setup: `INSERT INTO public.vfs_storages (name, host, base_path) VALUES (repeat('n', 257), 'p', '/x')`,
			want:  []string{"a storage name longer than 256", "vfs_storages"},
		},
		"the same name in both tables": {
			setup: `INSERT INTO public.object_storages (name, host, access_key, secret_key, endpoint) VALUES ('same', 'p', '', '', 'http://e');
				INSERT INTO public.vfs_storages (name, host, base_path) VALUES ('same', 'p', '/x')`,
			want: []string{"an object storage and a VFS storage of the same name", "same"},
		},
		"an endpoint that is not http": {
			setup: `INSERT INTO public.object_storages (name, host, access_key, secret_key, endpoint) VALUES ('ftp', 'p', '', '', 'ftp://e')`,
			want:  []string{"not an http or https URL", "ftp"},
		},
		"a relative base path": {
			setup: `INSERT INTO public.vfs_storages (name, host, base_path) VALUES ('rel', 'p', 'data/vfs')`,
			want:  []string{"not an absolute path", "rel"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := storageDB(t)
			exec(t, db, c.setup)
			upFails(t, db, "artifact_storages", c.want...)
		})
	}
}

// The graph rows of the two types are the rows of artifact_storage: the nodes keep their edges, the
// share and the role of a node follow it, a permission both types held is one, and the audit log stays.
func TestMigration0025ArtifactStorageTypesMoveInThePermissionGraph(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, storageRows)
	exec(t, db, graphRowsOf(stUser1, stUser2))
	upOK(t, db, "artifact_storages")

	if n := count(t, db, `SELECT count(*) FROM public.virtual_entities WHERE entity_type IN ('object_storage', 'vfs_storage')`); n != 0 {
		t.Errorf("nodes of the old types = %d, want 0", n)
	}
	if got := column(t, db, `SELECT entity_id::text FROM public.virtual_entities WHERE entity_type = 'artifact_storage' ORDER BY entity_id`); !slices.Equal(got, []string{idObj1, idVfs1}) {
		t.Errorf("artifact_storage nodes = %v", got)
	}
	if n := count(t, db, `SELECT count(*) FROM public.entity_memberships m JOIN public.virtual_entities n ON n.id = m.virtual_entity_id AND n.id = m.member_entity_id AND n.entity_type = 'artifact_storage'`); n != 2 {
		t.Errorf("self own edges of the new nodes = %d, want 2", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.scope_bindings b JOIN public.virtual_entities n ON n.id = b.virtual_entity_id AND n.id = b.scope_entity_id AND n.entity_type = 'artifact_storage'`); n != 2 {
		t.Errorf("self govern edges of the new nodes = %d, want 2", n)
	}
	if got := text(t, db, `SELECT entity_type FROM public.entity_labels WHERE key = 'k'`); got != "artifact_storage" {
		t.Errorf("label type = %s", got)
	}
	if got := text(t, db, `SELECT entity_type FROM public.entity_fields WHERE field_type = 'x'`); got != "artifact_storage" {
		t.Errorf("field type = %s", got)
	}
	if got := text(t, db, `SELECT target_entity_type FROM public.entity_shares WHERE target_entity_id = $1`, idObj1); got != "artifact_storage" {
		t.Errorf("share target type = %s", got)
	}
	if got := text(t, db, `SELECT scope_type FROM public.roles WHERE id = $1`, idRole3); got != "artifact_storage" {
		t.Errorf("role scope type = %s", got)
	}
	// The permissions: role 1 held permission 1 under both types and holds it once; the others are kept.
	got := column(t, db, `SELECT entity_type || ' ' || permission || ' ' || all_fields || ' ' || coalesce((SELECT string_agg(path, ',' ORDER BY path) FROM public.permission_fields f WHERE f.permission_id = p.id), '-')
		FROM public.permissions p WHERE role_id = $1 ORDER BY permission`, idRole1)
	if !slices.Equal(got, []string{"artifact_storage 1 true -", "artifact_storage 2 true -"}) {
		t.Errorf("permissions of role 1 = %q", got)
	}
	// Two partial permissions are one with the paths of both; a partial and a whole one are the whole one.
	got = column(t, db, `SELECT entity_type || ' ' || permission || ' ' || all_fields || ' ' || coalesce((SELECT string_agg(path, ',' ORDER BY path) FROM public.permission_fields f WHERE f.permission_id = p.id), '-')
		FROM public.permissions p WHERE role_id = $1`, idRole2)
	if !slices.Equal(got, []string{"artifact_storage 1 false a,b"}) {
		t.Errorf("permissions of role 2 = %q", got)
	}
	got = column(t, db, `SELECT entity_type || ' ' || permission || ' ' || all_fields || ' ' || coalesce((SELECT string_agg(path, ',' ORDER BY path) FROM public.permission_fields f WHERE f.permission_id = p.id), '-')
		FROM public.permissions p WHERE role_id = $1`, idRole3)
	if !slices.Equal(got, []string{"artifact_storage 1 true -"}) {
		t.Errorf("permissions of role 3 = %q", got)
	}
	got = column(t, db, `SELECT entity_type || ' ' || permission FROM public.role_permission_presets WHERE role_preset_id = $1 ORDER BY entity_type, permission`, idPrst)
	if !slices.Equal(got, []string{"artifact_storage 1", "artifact_storage 2", "vfolder 1"}) {
		t.Errorf("preset permissions = %q", got)
	}
	// The log of what happened stays as it was written.
	if got := text(t, db, `SELECT entity_type FROM public.audit_logs`); got != "object_storage" {
		t.Errorf("audit log entity type = %s, want object_storage", got)
	}
}
