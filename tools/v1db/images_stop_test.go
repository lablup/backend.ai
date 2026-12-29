package main

import "testing"

// TestImageMigrationsStop adds to the data one kind of registry, image or artifact value a migration
// of 0025 to 0031 stops on, and checks that the run names it. The upgrade notes list the ones of
// 0027 and 0029.
func TestImageMigrationsStop(t *testing.T) {
	t.Parallel()
	storage := func(n int) string { return "WHERE id = '" + artifactStorageID(n) + "'" }
	s3 := "UPDATE public.object_storages SET "
	regRow := func(n int) string { return " WHERE id = '" + registryID(n) + "'" }
	reg := "UPDATE public.container_registries SET "
	art := "UPDATE public.artifacts SET "
	img := "UPDATE public.images SET resources = "
	image := " WHERE id = '" + imageID(5) + "'"
	long := func(n string) string { return "repeat('x', " + n + ")" }
	ghost := "33490000-ffff-4000-8000-000000000000"
	checkStops(t, map[string]stopCase{
		"0025 storage name": {
			sql:     []string{s3 + "name = " + long("257") + storage(3)},
			version: 25, want: []string{"longer than 256", "xxxx"},
		},
		"0025 same storage name": {
			sql:     []string{s3 + "name = 'vfs-local' " + storage(3)},
			version: 25, want: []string{"same name", "vfs-local"},
		},
		"0025 endpoint": {
			sql:     []string{s3 + "endpoint = 'minio:9000' " + storage(3)},
			version: 25, want: []string{"not an http", "s3-anonymous"},
		},
		"0025 one storage key": {
			sql:     []string{s3 + "access_key = 'AKIAHALF' " + storage(3)},
			version: 25, want: []string{"only one of", "s3-anonymous"},
		},
		"0025 long storage key": {
			sql:     []string{s3 + "access_key = " + long("129") + ", secret_key = 'k' " + storage(3)},
			version: 25, want: []string{"longer than 128", "s3-anonymous"},
		},
		"0025 relative base path": {
			sql:     []string{"UPDATE public.vfs_storages SET base_path = 'artifacts'"},
			version: 25, want: []string{"absolute path", "vfs-local"},
		},
		"0026 namespace of no storage": {
			sql:     []string{"INSERT INTO public.storage_namespace (id, storage_id, namespace) VALUES ('" + ghost + "', '" + ghost + "', 'x')"},
			version: 26, want: []string{"does not exist", ghost},
		},
		"0026 long namespace": {
			sql:     []string{"UPDATE public.storage_namespace SET namespace = " + long("1025") + " WHERE id = '" + artifactNamespaceID(1) + "'"},
			version: 26, want: []string{"longer than 1024", artifactNamespaceID(1)},
		},
		"0026 storage of no revision": {
			sql:     []string{"INSERT INTO public.association_artifacts_storages (id, artifact_revision_id, storage_namespace_id, storage_type) VALUES ('" + ghost + "', '" + ghost + "', '" + artifactNamespaceID(1) + "', 'object_storage')"},
			version: 26, want: []string{"does not exist", ghost},
		},
		"0026 storage type": {
			sql:     []string{"UPDATE public.association_artifacts_storages SET storage_type = 'vfs_storage' WHERE artifact_revision_id = '" + artifactRevisionID(5) + "'"},
			version: 26, want: []string{"differs from the type", "the storage is object_storage"},
		},
		"0027 artifact registry type": {
			sql:     []string{"INSERT INTO public.artifact_registries (id, name, type, registry_id) VALUES ('" + ghost + "', 'ollama', 'ollama', '" + ghost + "')"},
			version: 27, want: []string{"neither huggingface nor reservoir", "ollama"},
		},
		"0027 no registry row": {
			sql:     []string{"INSERT INTO public.artifact_registries (id, name, type, registry_id) VALUES ('" + ghost + "', 'dangling', 'huggingface', '" + ghost + "')"},
			version: 27, want: []string{"registry row does not exist", "dangling"},
		},
		"0027 no artifact registry": {
			sql:     []string{"INSERT INTO public.huggingface_registries (id, url) VALUES ('" + ghost + "', 'https://hf.example.com')"},
			version: 27, want: []string{"no artifact registry points at", ghost},
		},
		"0027 long registry name": {
			sql:     []string{"UPDATE public.artifact_registries SET name = " + long("256") + " WHERE id = '" + artifactRegistryID(2) + "'"},
			version: 27, want: []string{"longer than 255", "name 256"},
		},
		"0027 artifact of no registry": {
			sql:     []string{art + "registry_type = 'reservoir' WHERE id = '" + artifactID(1) + "'"},
			version: 27, want: []string{"no artifact registry replaces", artifactID(1)},
		},
		"0027 same artifact name": {
			sql:     []string{"INSERT INTO public.artifacts (id, type, name, registry_id, registry_type, source_registry_id, source_registry_type, readonly) VALUES ('" + ghost + "', 'MODEL', 'no-revision', '" + artifactKindRegistryID(4) + "', 'reservoir', '" + ghost + "', 'huggingface', true)"},
			version: 27, want: []string{"same registry and name", "no-revision"},
		},
		"0027 availability": {
			sql:     []string{art + "availability = 'ARCHIVED' WHERE id = '" + artifactID(4) + "'"},
			version: 27, want: []string{"neither ALIVE nor DELETED", artifactID(4)},
		},
		// The Reservoir revision main stored with the id of the artifact at the remote.
		"0027 revision of a remote artifact": {
			sql:     []string{"INSERT INTO public.artifact_revisions (id, artifact_id, version, status) VALUES ('" + ghost + "', '" + ghost + "', 'remote', 'AVAILABLE')"},
			version: 27, want: []string{"artifact does not exist", ghost},
		},
		"0027 revision status": {
			sql:     []string{"UPDATE public.artifact_revisions SET status = 'UNSCANNED' WHERE id = '" + artifactRevisionID(1) + "'"},
			version: 27, want: []string{"no counterpart", artifactRevisionID(1)},
		},
		"0029 extra of no object": {
			sql:     []string{reg + "extra = '[1]'" + regRow(4)},
			version: 29, want: []string{"not a JSON object", "index.docker.io"},
		},
		"0029 extra key": {
			sql:     []string{reg + `extra = '{"proxy": "x"}'` + regRow(4)},
			version: 29, want: []string{"the key proxy", "index.docker.io"},
		},
		"0029 extra value": {
			sql:     []string{reg + `extra = '{"region": 1}'` + regRow(4)},
			version: 29, want: []string{"is not a string", "index.docker.io"},
		},
		"0029 registry type": {
			sql:     []string{reg + "type = 'quay'" + regRow(4)},
			version: 29, want: []string{"unknown type quay", "index.docker.io"},
		},
		"0029 one AWS key": {
			sql:     []string{reg + `type = 'ecr', extra = '{"access_key": "AKIAHALF"}'` + regRow(4)},
			version: 29, want: []string{"only one of access_key", "index.docker.io"},
		},
		"0029 password with no username": {
			sql:     []string{reg + "password = 'test-orphan-pass'" + regRow(4)},
			version: 29, want: []string{"no username", "index.docker.io"},
		},
		"0029 long access key": {
			sql:     []string{reg + "type = 'ecr', extra = json_build_object('access_key', " + long("9000") + ", 'secret_access_key', 'test-aws-secret')" + regRow(4)},
			version: 29, want: []string{"8192 bytes", "index.docker.io"},
		},
		"0029 repeated namespace": {
			sql:     []string{reg + "project = 'library'" + regRow(2)},
			version: 29, want: []string{"same registry_name and namespace", registryHarborHost + " / library"},
		},
		"0029 different url": {
			sql:     []string{reg + "url = 'https://mirror.example.com'" + regRow(2)},
			version: 29, want: []string{"different url", registryID(1), registryID(2)},
		},
		"0029 different type": {
			sql:     []string{reg + "type = 'harbor'" + regRow(2)},
			version: 29, want: []string{"different type", registryID(2)},
		},
		"0029 different ssl_verify": {
			sql:     []string{reg + "ssl_verify = false" + regRow(2)},
			version: 29, want: []string{"different ssl_verify", registryID(2)},
		},
		"0029 different server settings": {
			sql:     []string{reg + `type = 'gitlab', registry_name = 'registry.gitlab.example.com', url = 'https://registry.gitlab.example.com', extra = '{"api_endpoint": "https://other.example.com"}'` + regRow(4)},
			version: 29, want: []string{"different server settings", registryID(4)},
		},
		// The files before 0029 limit every such table to other types, so the break drops the limit
		// of one.
		"0029 row on a registry node": {
			sql:   []string{"ALTER TABLE public.auto_generated_files DROP CONSTRAINT ck_auto_generated_files_entity_type; INSERT INTO public.auto_generated_files (entity_type, entity_id, path) VALUES ('container_registry', '" + registryID(4) + "', '.x')"},
			after: 28, version: 29, want: []string{"point at a container registry node", "auto_generated_files (1 rows)"},
		},
		"0029 default registry that does not exist": {
			sql:     []string{`UPDATE public.groups SET container_registry = '{"registry": "gone.example.com"}' WHERE id = '` + registryOtherProjectID + "'"},
			version: 29, want: []string{"do not exist", "registry-other"},
		},
		"0029 default registry with no name": {
			sql:     []string{`UPDATE public.groups SET container_registry = '{"project": "x"}' WHERE id = '` + registryOtherProjectID + "'"},
			version: 29, want: []string{"has no registry", "registry-other"},
		},
		"0030 long alias": {
			sql:     []string{"UPDATE public.image_aliases SET alias = " + long("257") + " WHERE id = '" + registryFixedID(6, 1) + "'"},
			version: 30, want: []string{"over the limit of 256", registryFixedID(6, 1)},
		},
		"0030 resources of no object": {
			sql:     []string{img + "'[]'" + image},
			version: 30, want: []string{"not a JSON object", imageID(5)},
		},
		"0030 slot of no object": {
			sql:     []string{img + `'{"cpu": "1"}'` + image},
			version: 30, want: []string{"images.resources.cpu", imageID(5)},
		},
		"0030 long slot name": {
			sql:     []string{img + "jsonb_build_object(" + long("65") + `, '{"min": "1"}'::jsonb)` + image},
			version: 30, want: []string{"limit of 64", imageID(5)},
		},
		"0030 limit of no number": {
			sql:     []string{img + `'{"cpu": {"min": "many"}}'` + image},
			version: 30, want: []string{"not a number", "min many", imageID(5)},
		},
		// Only a maximum may be infinite.
		"0030 infinite minimum": {
			sql:     []string{img + `'{"cpu": {"min": "Infinity"}}'` + image},
			version: 30, want: []string{"not a number", "min Infinity", imageID(5)},
		},
		"0030 minimum above maximum": {
			sql:     []string{img + `'{"cpu": {"min": "2", "max": "1"}}'` + image},
			version: 30, want: []string{"min above its max", imageID(5)},
		},
		"0031 long reservoir key": {
			sql:     []string{"UPDATE public.reservoir_registries SET access_key = " + long("9000") + " WHERE id = '" + artifactKindRegistryID(3) + "'"},
			version: 31, want: []string{"8192 bytes", "reservoir-keys"},
		},
	})
}

// stopSecrets are the passwords, tokens and keys of the areas, which no error holds.
func stopSecrets() []string {
	secrets := []string{
		"test-harbor-pass", "test-legacy-pass", "test-github-token", "test-gitlab-token", "test-ecr-token", "test-aws-secret",
		"test-webhook-header", "test-legacy-webhook", "test-local-pass", "test-orphan-pass", "test-object-secret", "test-hf-token", "test-reservoir-secret",
	}
	// The secrets of the accounts: the keys, the password hashes and the TOTP keys.
	for _, a := range []area{sessionOwnerArea(), userArea(), keypairArea(), vfolderArea()} {
		for _, r := range a.rows {
			for _, column := range r.secrets {
				if v, ok := r.values[column].(string); ok {
					secrets = append(secrets, v)
				}
			}
		}
	}
	return secrets
}
