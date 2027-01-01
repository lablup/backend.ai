package migrate_test

import (
	"slices"
	"testing"
)

const (
	idHF       = "0192a1b2-0400-7000-8000-000000000001"
	idRes      = "0192a1b2-0400-7000-8000-000000000002"
	idRegHF    = "0192a1b2-0400-7000-8000-000000000011"
	idRegRes   = "0192a1b2-0400-7000-8000-000000000012"
	idArtHF    = "0192a1b2-0400-7000-8000-000000000021"
	idArtRes   = "0192a1b2-0400-7000-8000-000000000022"
	idRevHF    = "0192a1b2-0400-7000-8000-000000000031"
	idRevRes   = "0192a1b2-0400-7000-8000-000000000032"
	idRevOther = "0192a1b2-0400-7000-8000-000000000033"
	idNS       = "0192a1b2-0400-7000-8000-000000000041"
	idAssoc    = "0192a1b2-0400-7000-8000-000000000051"
)

const registryRows = `
INSERT INTO public.huggingface_registries (id, url, token) VALUES ('` + idHF + `', 'https://huggingface.co', 'hf-token');
INSERT INTO public.reservoir_registries (id, endpoint, access_key, secret_key, api_version) VALUES ('` + idRes + `', 'https://res.example.com', 'RAK', 'RSK', 'v1');
INSERT INTO public.artifact_registries (id, name, registry_id, type) VALUES
	('` + idRegHF + `', 'hf', '` + idHF + `', 'huggingface'),
	('` + idRegRes + `', 'res', '` + idRes + `', 'reservoir');
`

const artifactRows = `
INSERT INTO public.artifacts (id, type, name, registry_id, registry_type, source_registry_id, source_registry_type, description, readonly, extra, scanned_at, updated_at, availability) VALUES
	('` + idArtHF + `', 'MODEL', 'org/model', '` + idHF + `', 'huggingface', '` + idHF + `', 'huggingface', 'd', true, '{"k": 1}', '2026-01-01T00:00:00Z', '2026-01-03T00:00:00Z', 'ALIVE'),
	('` + idArtRes + `', 'IMAGE', 'org/image', '` + idRes + `', 'reservoir', '` + idRes + `', 'reservoir', NULL, false, NULL, '2026-02-01T00:00:00Z', '2026-01-01T00:00:00Z', 'DELETED');
INSERT INTO public.artifact_revisions (id, artifact_id, version, readme, size, digest, status, remote_status, created_at, updated_at, verification_result) VALUES
	('` + idRevHF + `', '` + idArtHF + `', 'main', 'r', 10, 'sha', 'PULLING', NULL, '2026-01-02T00:00:00Z', '2026-01-02T01:00:00Z', '{"ok": true}'),
	('` + idRevRes + `', '` + idArtRes + `', 'v1', NULL, NULL, NULL, 'AVAILABLE', 'SCANNED', NULL, NULL, NULL),
	('` + idRevOther + `', '` + idArtHF + `', 'v2', NULL, NULL, NULL, 'SCANNED', NULL, NULL, NULL, NULL);
`

func TestMigration0031ArtifactRegistriesGetTheirFieldsFromTheKindTables(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, registryRows)
	// Through artifact_credentials: the credential of a registry is set there.
	upOK(t, db, "artifact_credentials")

	got := column(t, db, `SELECT id || ' ' || name || ' ' || type || ' ' || url || ' ' || settings::text || ' ' || CASE WHEN credential_id IS NULL THEN 'none' ELSE 'credential' END FROM public.artifact_registries ORDER BY name`)
	want := []string{
		idRegHF + ` hf huggingface https://huggingface.co {} credential`,
		idRegRes + ` res reservoir https://res.example.com {"api_version": "v1"} credential`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("artifact_registries =\n%q\nwant\n%q", got, want)
	}
	// The token and the keys are in the credentials of the registries (artifact_credentials.sql).
	if got := text(t, db, `SELECT c.secret FROM public.credentials c JOIN public.artifact_registries r ON r.credential_id = c.id WHERE r.id = $1`, idRegHF); got != `{"token": "hf-token"}` {
		t.Errorf("token = %s", got)
	}
	if got := text(t, db, `SELECT c.secret FROM public.credentials c JOIN public.artifact_registries r ON r.credential_id = c.id WHERE r.id = $1`, idRegRes); got != `{"secret_key": "RSK"}` {
		t.Errorf("keys = %s", got)
	}
}

func TestMigration0027ArtifactsFollowTheRegistryAndTheStateRules(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, registryRows)
	exec(t, db, artifactRows)
	upOK(t, db, "artifacts")

	got := column(t, db, `SELECT name || ' ' || registry_id || ' ' || type || ' ' || state || ' ' || (deleted_at IS NOT NULL)::text || ' ' || created_at::text || ' ' || coalesce(source_registry_id::text, 'none') || ' ' || coalesce(description, 'none')
		FROM public.artifacts ORDER BY name DESC`)
	if len(got) != 2 {
		t.Fatalf("artifacts = %q", got)
	}
	// The registry is the meta row; a huggingface artifact has no source columns; the creation time is the earlier of the two.
	wantHF := "org/model " + idRegHF + " model ready false 2026-01-01 00:00:00+00 none d"
	if got[0] != wantHF {
		t.Errorf("huggingface artifact = %q, want %q", got[0], wantHF)
	}
	if got[1][:len("org/image "+idRegRes+" image deleted true")] != "org/image "+idRegRes+" image deleted true" {
		t.Errorf("reservoir artifact = %q", got[1])
	}
	if n := count(t, db, `SELECT count(*) FROM public.artifacts WHERE source_registry_id = '`+idRes+`'`); n != 1 {
		t.Errorf("reservoir artifact source registry = %d, want 1", n)
	}
}

func TestMigration0027ArtifactRevisionsMapTheirStatuses(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, registryRows)
	exec(t, db, artifactRows)
	upOK(t, db, "artifacts")

	got := column(t, db, `SELECT version || ' ' || state || ' ' || coalesce(remote_state, 'none') || ' ' || coalesce(remote_revision_id::text, 'none') || ' ' || coalesce(size_bytes::text, 'none') || ' ' || coalesce(verification_result::text, 'none')
		FROM public.artifact_revisions ORDER BY version`)
	want := []string{
		"main failed none none 10 {\"ok\": true}",
		"v1 available scanned " + idRevRes + " none none",
		"v2 scanned none none none none",
	}
	if !slices.Equal(got, want) {
		t.Errorf("artifact_revisions =\n%q\nwant\n%q", got, want)
	}
	if got := text(t, db, `SELECT source_created_at::text FROM public.artifact_revisions WHERE version = 'main'`); got != "2026-01-02 00:00:00+00" {
		t.Errorf("source_created_at = %s", got)
	}
	// The times of the row are the scan time of the artifact.
	if got := text(t, db, `SELECT created_at::text || ' ' || updated_at::text FROM public.artifact_revisions WHERE version = 'main'`); got != "2026-01-01 00:00:00+00 2026-01-01 00:00:00+00" {
		t.Errorf("created_at and updated_at = %s", got)
	}
}

func TestMigration0027ArtifactSourcesThatCannotBeMappedStopTheMigration(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		setup string
		want  []string
	}{
		"a registry of another type": {
			setup: `INSERT INTO public.artifact_registries (name, registry_id, type) VALUES ('odd', gen_random_uuid(), 'other')`,
			want:  []string{"neither huggingface nor reservoir", "odd"},
		},
		"a registry without its kind row": {
			setup: `INSERT INTO public.artifact_registries (name, registry_id, type) VALUES ('lost', gen_random_uuid(), 'huggingface')`,
			want:  []string{"registry row does not exist", "lost"},
		},
		"a kind row without a registry": {
			setup: `INSERT INTO public.huggingface_registries (url) VALUES ('https://orphan.example.com')`,
			want:  []string{"no artifact registry points at", "huggingface"},
		},
		"an availability outside ALIVE and DELETED": {
			setup: registryRows + `INSERT INTO public.artifacts (type, name, registry_id, registry_type, source_registry_id, source_registry_type, readonly, availability)
				VALUES ('MODEL', 'a', '` + idHF + `', 'huggingface', '` + idHF + `', 'huggingface', true, 'GONE')`,
			want: []string{"availability", "GONE"},
		},
		"a revision without an artifact": {
			setup: `INSERT INTO public.artifact_revisions (artifact_id, version, digest, status) VALUES (gen_random_uuid(), 'v9', 'sha256:abc', 'AVAILABLE')`,
			want:  []string{"artifact does not exist", "version v9", "digest sha256:abc", "1 revisions", "scan the registry again"},
		},
		"a registry name over 255": {
			setup: `INSERT INTO public.huggingface_registries (id, url) VALUES ('` + idHF + `', 'https://h');
				INSERT INTO public.artifact_registries (name, registry_id, type) VALUES (repeat('n', 256), '` + idHF + `', 'huggingface')`,
			want: []string{"longer than 255", "url is longer than 512"},
		},
		"a registry url over 512": {
			setup: `INSERT INTO public.huggingface_registries (id, url) VALUES ('` + idHF + `', 'https://' || repeat('u', 510));
				INSERT INTO public.artifact_registries (name, registry_id, type) VALUES ('longurl', '` + idHF + `', 'huggingface')`,
			want: []string{"longurl", "url 518 characters"},
		},
		"a status without a counterpart": {
			setup: registryRows + `INSERT INTO public.artifacts (id, type, name, registry_id, registry_type, source_registry_id, source_registry_type, readonly)
				VALUES ('` + idArtHF + `', 'MODEL', 'a', '` + idHF + `', 'huggingface', '` + idHF + `', 'huggingface', true);
				INSERT INTO public.artifact_revisions (artifact_id, version, status) VALUES ('` + idArtHF + `', 'v', 'WEIRD')`,
			want: []string{"status", "WEIRD"},
		},
		"the same name twice in a registry": {
			setup: registryRows + `INSERT INTO public.artifacts (type, name, registry_id, registry_type, source_registry_id, source_registry_type, readonly) VALUES
				('MODEL', 'dup', '` + idHF + `', 'huggingface', '` + idHF + `', 'huggingface', true),
				('MODEL', 'dup', '` + idHF + `', 'huggingface', '` + idHF + `', 'huggingface', true)`,
			want: []string{"dup"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := storageDB(t)
			exec(t, db, c.setup)
			upFails(t, db, "artifacts", c.want...)
		})
	}
}

func TestMigration0027StorageNamespacesMoveAndAssociationsBecomeAColumn(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, storageRows)
	exec(t, db, registryRows)
	exec(t, db, artifactRows)
	exec(t, db, `INSERT INTO public.storage_namespace (id, storage_id, namespace) VALUES ('`+idNS+`', '`+idObj1+`', 'bucket/a')`)
	exec(t, db, `INSERT INTO public.association_artifacts_storages (id, artifact_revision_id, storage_namespace_id, storage_type) VALUES ('`+idAssoc+`', '`+idRevHF+`', '`+idNS+`', 'object_storage')`)
	// Through artifacts: the association becomes a column of the revision there.
	upOK(t, db, "artifacts")

	if got := text(t, db, `SELECT artifact_storage_id || ' ' || namespace FROM public.storage_namespaces WHERE id = $1`, idNS); got != idObj1+" bucket/a" {
		t.Errorf("storage_namespaces = %s", got)
	}
	if got := text(t, db, `SELECT storage_namespace_id::text FROM public.artifact_revisions WHERE id = $1`, idRevHF); got != idNS {
		t.Errorf("revision namespace = %s, want %s", got, idNS)
	}
	if n := count(t, db, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name IN ('storage_namespace', 'association_artifacts_storages')`); n != 0 {
		t.Errorf("old tables = %d, want 0", n)
	}
	refuses(t, db, "storage_namespaces_artifact_storage_id_namespace", `INSERT INTO public.storage_namespaces (artifact_storage_id, namespace) VALUES ($1, 'bucket/a')`, idObj1)
}

func TestMigration0027StorageNamespaceSourcesThatCannotBeMovedStopTheMigration(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		setup string
		want  []string
	}{
		"a namespace of a missing storage": {
			setup: `INSERT INTO public.storage_namespace (storage_id, namespace) VALUES (gen_random_uuid(), 'x')`,
			want:  []string{"storage", "x"},
		},
		"a namespace over 1024": {
			setup: storageRows + `INSERT INTO public.storage_namespace (storage_id, namespace) VALUES ('` + idObj1 + `', repeat('n', 1025))`,
			want:  []string{"1024"},
		},
		"an association of a revision that does not exist": {
			setup: storageRows + `INSERT INTO public.storage_namespace (id, storage_id, namespace) VALUES ('` + idNS + `', '` + idObj1 + `', 'x');
				INSERT INTO public.association_artifacts_storages (id, artifact_revision_id, storage_namespace_id, storage_type)
				VALUES ('` + idAssoc + `', gen_random_uuid(), '` + idNS + `', 'object_storage')`,
			want: []string{"revision or a namespace that does not exist", idAssoc},
		},
		"an association of a namespace that does not exist": {
			setup: storageRows + registryRows + artifactRows +
				`INSERT INTO public.association_artifacts_storages (id, artifact_revision_id, storage_namespace_id, storage_type)
				VALUES ('` + idAssoc + `', '` + idRevHF + `', gen_random_uuid(), 'object_storage')`,
			want: []string{"revision or a namespace that does not exist", idAssoc},
		},
		"a storage type that is not the type of the storage": {
			setup: storageRows + registryRows + artifactRows +
				`INSERT INTO public.storage_namespace (id, storage_id, namespace) VALUES ('` + idNS + `', '` + idObj1 + `', 'x');
				INSERT INTO public.association_artifacts_storages (artifact_revision_id, storage_namespace_id, storage_type) VALUES ('` + idRevHF + `', '` + idNS + `', 'vfs_storage')`,
			want: []string{"storage_type"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := storageDB(t)
			exec(t, db, c.setup)
			// Through artifacts: the association becomes a column there, and a row that cannot move stops that file.
			upFails(t, db, "artifacts", c.want...)
		})
	}
}

func TestMigration0027ArtifactRegistryScansConstraints(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, registryRows)
	// Through artifacts: artifact_registry_scans is made there.
	upOK(t, db, "artifacts")

	const insert = `INSERT INTO public.artifact_registry_scans (artifact_registry_id, options, desired_state, state) VALUES ($1, '{}', $2, $3)`
	exec(t, db, insert, idRegHF, nil, "pending")
	refuses(t, db, "uq_artifact_registry_scans_active", insert, idRegHF, nil, "running")
	exec(t, db, insert, idRegHF, nil, "failed")
	exec(t, db, insert, idRegRes, "succeeded", "pending")
	refuses(t, db, "ck_artifact_registry_scans_state", insert, idRegRes, nil, "gone")
	refuses(t, db, "ck_artifact_registry_scans_desired_state", insert, idRegRes, "failed", "failed")
	refuses(t, db, "fk_artifact_registry_scans_artifact_registry_id", insert, "0192a1b2-0400-7000-8000-0000000000ff", nil, "failed")
}

// The node of a registry is keyed by the row of its kind in main; it is keyed by the artifact registry
// from now on, with the edges, the share, the role, the label and the field.
func TestMigration0027ArtifactRegistryNodeMovesToTheRegistryID(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, registryRows)
	exec(t, db, `INSERT INTO public.virtual_entities (id, entity_type, entity_id) VALUES ('0192a1b2-0410-7000-8000-000000000001', 'artifact_registry', '`+idHF+`')`)
	exec(t, db, `INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES
		('0192a1b2-0410-7000-8000-000000000001', '0192a1b2-0410-7000-8000-000000000001', false)`)
	exec(t, db, `INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id) VALUES
		('0192a1b2-0410-7000-8000-000000000001', '0192a1b2-0410-7000-8000-000000000001')`)
	exec(t, db, `INSERT INTO public.entity_shares (id, recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, status)
		VALUES ('0192a1b2-0410-7000-8000-000000000011', 'user', '`+stUser2+`', 'artifact_registry', '`+idHF+`', 'pending')`)
	exec(t, db, `INSERT INTO public.roles (id, name, scope_type, scope_id) VALUES ('0192a1b2-0410-7000-8000-000000000012', 'r', 'artifact_registry', '`+idHF+`')`)
	exec(t, db, `INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('artifact_registry', '`+idHF+`', 'k', 'v')`)
	exec(t, db, `INSERT INTO public.entity_fields (entity_type, entity_id, field_type, field_id) VALUES ('artifact_registry', '`+idHF+`', 'x', 'y')`)
	upOK(t, db, "artifacts")

	if n := count(t, db, `SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'artifact_registry' AND entity_id = '`+idHF+`'`); n != 0 {
		t.Errorf("node of the kind row = %d, want 0", n)
	}
	node := text(t, db, `SELECT id::text FROM public.virtual_entities WHERE entity_type = 'artifact_registry' AND entity_id = $1`, idRegHF)
	if node == "<null>" {
		t.Fatal("no node for the artifact registry")
	}
	if n := count(t, db, `SELECT count(*) FROM public.entity_memberships WHERE virtual_entity_id = '`+node+`' AND member_entity_id = '`+node+`'`); n != 1 {
		t.Errorf("own edge of the new node = %d, want 1", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.scope_bindings WHERE virtual_entity_id = '`+node+`' AND scope_entity_id = '`+node+`'`); n != 1 {
		t.Errorf("govern edge of the new node = %d, want 1", n)
	}
	if got := text(t, db, `SELECT target_entity_id::text FROM public.entity_shares WHERE id = '0192a1b2-0410-7000-8000-000000000011'`); got != idRegHF {
		t.Errorf("share target = %s, want %s", got, idRegHF)
	}
	if got := text(t, db, `SELECT scope_id::text FROM public.roles WHERE id = '0192a1b2-0410-7000-8000-000000000012'`); got != idRegHF {
		t.Errorf("role scope = %s, want %s", got, idRegHF)
	}
	if got := text(t, db, `SELECT entity_id::text FROM public.entity_labels WHERE key = 'k'`); got != idRegHF {
		t.Errorf("label entity = %s", got)
	}
	if got := text(t, db, `SELECT entity_id FROM public.entity_fields WHERE field_type = 'x'`); got != idRegHF {
		t.Errorf("field entity = %s", got)
	}
}
