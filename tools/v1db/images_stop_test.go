package main

import (
	"io"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// imageStop is data a migration stops on. break adds it to the database as it is before the file, undo
// takes it out again, and names is what the error has to name.
type imageStop struct {
	file, name   string
	break_, undo string
	names        []string
}

// Every registry, image and artifact data a migration of 0025 to 0031 is meant to stop on. The
// upgrade notes list the ones of 0027 and 0029.
func imageStops() []imageStop {
	storage := func(n int) string { return "WHERE id = '" + artifactStorageID(n) + "'" }
	s3 := "UPDATE public.object_storages SET "
	regRow := func(n int) string { return " WHERE id = '" + registryID(n) + "'" }
	reg := "UPDATE public.container_registries SET "
	art := "UPDATE public.artifacts SET "
	img := "UPDATE public.images SET resources = "
	image := " WHERE id = '" + imageID(5) + "'"
	long := func(n string) string { return "repeat('x', " + n + ")" }
	ghost := "33490000-ffff-4000-8000-000000000000"
	return []imageStop{
		{"0025", "storage name", s3 + "name = " + long("257") + storage(3), s3 + "name = 's3-anonymous' " + storage(3), []string{"longer than 256", "xxxx"}},
		{"0025", "same storage name", s3 + "name = 'vfs-local' " + storage(3), s3 + "name = 's3-anonymous' " + storage(3), []string{"same name", "vfs-local"}},
		{"0025", "endpoint", s3 + "endpoint = 'minio:9000' " + storage(3), s3 + "endpoint = 'https://s3.example.com' " + storage(3), []string{"not an http", "s3-anonymous"}},
		{"0025", "one storage key", s3 + "access_key = 'AKIAHALF' " + storage(3), s3 + "access_key = '' " + storage(3), []string{"only one of", "s3-anonymous"}},
		{"0025", "long storage key", s3 + "access_key = " + long("129") + ", secret_key = 'k' " + storage(3), s3 + "access_key = '', secret_key = '' " + storage(3), []string{"longer than 128", "s3-anonymous"}},
		{
			"0025", "relative base path", "UPDATE public.vfs_storages SET base_path = 'artifacts'",
			"UPDATE public.vfs_storages SET base_path = '/mnt/artifacts'", []string{"absolute path", "vfs-local"},
		},

		{
			"0026", "namespace of no storage", "INSERT INTO public.storage_namespace (id, storage_id, namespace) VALUES ('" + ghost + "', '" + ghost + "', 'x')",
			"DELETE FROM public.storage_namespace WHERE id = '" + ghost + "'", []string{"does not exist", ghost},
		},
		{
			"0026", "long namespace", "UPDATE public.storage_namespace SET namespace = " + long("1025") + " WHERE id = '" + artifactNamespaceID(1) + "'",
			"UPDATE public.storage_namespace SET namespace = 'models' WHERE id = '" + artifactNamespaceID(1) + "'", []string{"longer than 1024", artifactNamespaceID(1)},
		},
		{
			"0026", "storage of no revision", "INSERT INTO public.association_artifacts_storages (id, artifact_revision_id, storage_namespace_id, storage_type) VALUES ('" + ghost + "', '" + ghost + "', '" + artifactNamespaceID(1) + "', 'object_storage')",
			"DELETE FROM public.association_artifacts_storages WHERE id = '" + ghost + "'", []string{"does not exist", ghost},
		},
		{
			"0026", "storage type", "UPDATE public.association_artifacts_storages SET storage_type = 'vfs_storage' WHERE artifact_revision_id = '" + artifactRevisionID(5) + "'",
			"UPDATE public.association_artifacts_storages SET storage_type = 'object_storage' WHERE artifact_revision_id = '" + artifactRevisionID(5) + "'",
			[]string{"differs from the type", "the storage is object_storage"},
		},

		{
			"0027", "artifact registry type", "INSERT INTO public.artifact_registries (id, name, type, registry_id) VALUES ('" + ghost + "', 'ollama', 'ollama', '" + ghost + "')",
			"DELETE FROM public.artifact_registries WHERE id = '" + ghost + "'", []string{"neither huggingface nor reservoir", "ollama"},
		},
		{
			"0027", "no registry row", "INSERT INTO public.artifact_registries (id, name, type, registry_id) VALUES ('" + ghost + "', 'dangling', 'huggingface', '" + ghost + "')",
			"DELETE FROM public.artifact_registries WHERE id = '" + ghost + "'", []string{"registry row does not exist", "dangling"},
		},
		{
			"0027", "no artifact registry", "INSERT INTO public.huggingface_registries (id, url) VALUES ('" + ghost + "', 'https://hf.example.com')",
			"DELETE FROM public.huggingface_registries WHERE id = '" + ghost + "'", []string{"no artifact registry points at", ghost},
		},
		{
			"0027", "long registry name", "UPDATE public.artifact_registries SET name = " + long("256") + " WHERE id = '" + artifactRegistryID(2) + "'",
			"UPDATE public.artifact_registries SET name = 'hf-anonymous' WHERE id = '" + artifactRegistryID(2) + "'", []string{"longer than 255", "name 256"},
		},
		{
			"0027", "artifact of no registry", art + "registry_type = 'reservoir' WHERE id = '" + artifactID(1) + "'",
			art + "registry_type = 'huggingface' WHERE id = '" + artifactID(1) + "'", []string{"no artifact registry replaces", artifactID(1)},
		},
		{
			"0027", "same artifact name",
			"INSERT INTO public.artifacts (id, type, name, registry_id, registry_type, source_registry_id, source_registry_type, readonly) VALUES ('" + ghost + "', 'MODEL', 'no-revision', '" + artifactKindRegistryID(4) + "', 'reservoir', '" + ghost + "', 'huggingface', true)",
			"DELETE FROM public.artifacts WHERE id = '" + ghost + "'", []string{"same registry and name", "no-revision"},
		},
		{
			"0027", "availability", art + "availability = 'ARCHIVED' WHERE id = '" + artifactID(4) + "'",
			art + "availability = 'ALIVE' WHERE id = '" + artifactID(4) + "'", []string{"neither ALIVE nor DELETED", artifactID(4)},
		},
		// The Reservoir revision main stored with the id of the artifact at the remote.
		{
			"0027", "revision of a remote artifact", "INSERT INTO public.artifact_revisions (id, artifact_id, version, status) VALUES ('" + ghost + "', '" + ghost + "', 'remote', 'AVAILABLE')",
			"DELETE FROM public.artifact_revisions WHERE id = '" + ghost + "'", []string{"artifact does not exist", ghost},
		},
		{
			"0027", "revision status", "UPDATE public.artifact_revisions SET status = 'UNSCANNED' WHERE id = '" + artifactRevisionID(1) + "'",
			"UPDATE public.artifact_revisions SET status = 'SCANNED' WHERE id = '" + artifactRevisionID(1) + "'", []string{"no counterpart", artifactRevisionID(1)},
		},

		{"0029", "extra of no object", reg + "extra = '[1]'" + regRow(4), reg + "extra = NULL" + regRow(4), []string{"not a JSON object", "index.docker.io"}},
		{"0029", "extra key", reg + `extra = '{"proxy": "x"}'` + regRow(4), reg + "extra = NULL" + regRow(4), []string{"the key proxy", "index.docker.io"}},
		{"0029", "extra value", reg + `extra = '{"region": 1}'` + regRow(4), reg + "extra = NULL" + regRow(4), []string{"is not a string", "index.docker.io"}},
		{"0029", "registry type", reg + "type = 'quay'" + regRow(4), reg + "type = 'docker'" + regRow(4), []string{"unknown type quay", "index.docker.io"}},
		{"0029", "one AWS key", reg + `type = 'ecr', extra = '{"access_key": "AKIAHALF"}'` + regRow(4), reg + "type = 'docker', extra = NULL" + regRow(4), []string{"only one of access_key", "index.docker.io"}},
		{"0029", "password with no username", reg + "password = 'test-orphan-pass'" + regRow(4), reg + "password = NULL" + regRow(4), []string{"no username", "index.docker.io"}},
		{
			"0029", "long access key", reg + "type = 'ecr', extra = json_build_object('access_key', " + long("9000") + ", 'secret_access_key', 'test-aws-secret')" + regRow(4),
			reg + "type = 'docker', extra = NULL" + regRow(4), []string{"8192 bytes", "index.docker.io"},
		},
		{"0029", "repeated namespace", reg + "project = 'library'" + regRow(2), reg + "project = 'team'" + regRow(2), []string{"same registry_name and namespace", registryHarborHost + " / library"}},
		{"0029", "different url", reg + "url = 'https://mirror.example.com'" + regRow(2), reg + "url = 'https://" + registryHarborHost + "'" + regRow(2), []string{"different url", registryID(1), registryID(2)}},
		{"0029", "different type", reg + "type = 'harbor'" + regRow(2), reg + "type = 'harbor2'" + regRow(2), []string{"different type", registryID(2)}},
		{"0029", "different ssl_verify", reg + "ssl_verify = false" + regRow(2), reg + "ssl_verify = true" + regRow(2), []string{"different ssl_verify", registryID(2)}},
		{
			"0029", "different server settings", reg + `type = 'gitlab', registry_name = 'registry.gitlab.example.com', url = 'https://registry.gitlab.example.com', extra = '{"api_endpoint": "https://other.example.com"}'` + regRow(4),
			reg + "type = 'docker', registry_name = 'index.docker.io', url = 'https://index.docker.io', extra = NULL" + regRow(4), []string{"different server settings", registryID(4)},
		},
		// The files before 0029 limit every such table to other types, so the break drops the limit
		// of one.
		{
			"0029", "row on a registry node",
			"ALTER TABLE public.auto_generated_files DROP CONSTRAINT ck_auto_generated_files_entity_type; INSERT INTO public.auto_generated_files (entity_type, entity_id, path) VALUES ('container_registry', '" + registryID(4) + "', '.x')",
			"DELETE FROM public.auto_generated_files WHERE entity_type = 'container_registry'", []string{"point at a container registry node", "auto_generated_files (1 rows)"},
		},
		{
			"0029", "default registry that does not exist",
			`UPDATE public.projects SET container_registry = '{"registry": "gone.example.com"}' WHERE id = '` + registryOtherProjectID + "'",
			"UPDATE public.projects SET container_registry = NULL WHERE id = '" + registryOtherProjectID + "'", []string{"do not exist", "registry-other"},
		},
		{
			"0029", "default registry with no name", `UPDATE public.projects SET container_registry = '{"project": "x"}' WHERE id = '` + registryOtherProjectID + "'",
			"UPDATE public.projects SET container_registry = NULL WHERE id = '" + registryOtherProjectID + "'", []string{"has no registry", "registry-other"},
		},

		{
			"0030", "long alias", "UPDATE public.image_aliases SET alias = " + long("257") + " WHERE id = '" + registryFixedID(6, 1) + "'",
			"UPDATE public.image_aliases SET alias = 'python' WHERE id = '" + registryFixedID(6, 1) + "'", []string{"over the limit of 256", registryFixedID(6, 1)},
		},
		{"0030", "resources of no object", img + "'[]'" + image, img + "'{}'" + image, []string{"not a JSON object", imageID(5)}},
		{"0030", "slot of no object", img + `'{"cpu": "1"}'` + image, img + "'{}'" + image, []string{"images.resources.cpu", imageID(5)}},
		{"0030", "long slot name", img + "jsonb_build_object(" + long("65") + `, '{"min": "1"}'::jsonb)` + image, img + "'{}'" + image, []string{"limit of 64", imageID(5)}},
		{"0030", "limit of no number", img + `'{"cpu": {"min": "many"}}'` + image, img + "'{}'" + image, []string{"not a number", "min many", imageID(5)}},
		// Only a maximum may be infinite.
		{"0030", "infinite minimum", img + `'{"cpu": {"min": "Infinity"}}'` + image, img + "'{}'" + image, []string{"not a number", "min Infinity", imageID(5)}},
		{"0030", "minimum above maximum", img + `'{"cpu": {"min": "2", "max": "1"}}'` + image, img + "'{}'" + image, []string{"min above its max", imageID(5)}},

		{
			"0031", "long reservoir key", "UPDATE public.reservoir_registries SET access_key = " + long("9000") + " WHERE id = '" + artifactKindRegistryID(3) + "'",
			"UPDATE public.reservoir_registries SET access_key = 'AKIAEXAMPLERSV' WHERE id = '" + artifactKindRegistryID(3) + "'", []string{"8192 bytes", "reservoir-keys"},
		},
	}
}

// imageStopSecrets are the passwords, tokens and keys of the areas, which no error holds.
func imageStopSecrets() []string {
	return []string{
		"test-harbor-pass", "test-legacy-pass", "test-github-token", "test-gitlab-token", "test-ecr-token", "test-aws-secret",
		"test-webhook-header", "test-local-pass", "test-orphan-pass", "test-object-secret", "test-hf-token", "test-reservoir-secret",
	}
}

// TestImageMigrationsStop breaks the rows before each file that has to stop on them, one at a time, and
// applies the rest once every break is taken out.
func TestImageMigrationsStop(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewEmpty(t)
	ctx := t.Context()
	args := []string{"-schema", string(upgradedSchema), "-database-url", dbtest.URL(t, pool), "-schema-dir", "schema"}
	if err := run(ctx, args, io.Discard, time.Now()); err != nil {
		t.Fatal(err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	all := after0001(t)
	// upTo applies the files before end.
	upTo := func(end string) error {
		names, err := fs.Glob(all, "*.sql")
		if err != nil {
			return err
		}
		files := fstest.MapFS{}
		for _, name := range names {
			if name >= end {
				continue
			}
			data, err := fs.ReadFile(all, name)
			if err != nil {
				return err
			}
			files[name] = &fstest.MapFile{Data: data}
		}
		return migrate.UpFS(ctx, sqlDB, files)
	}
	exec := func(query string) {
		t.Helper()
		tag, err := pool.Exec(ctx, query)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		if tag.RowsAffected() != 1 {
			t.Fatalf("%s: %d rows, want 1", query, tag.RowsAffected())
		}
	}
	for _, s := range imageStops() {
		if err := upTo(s.file); err != nil {
			t.Fatalf("before %s: %v", s.file, err)
		}
		exec(s.break_)
		err := upTo(s.file + "a")
		if err == nil {
			t.Fatalf("%s %s: applied, want a stop", s.file, s.name)
		}
		for _, name := range s.names {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("%s %s: %v, want %q in it", s.file, s.name, err, name)
			}
		}
		for _, secret := range imageStopSecrets() {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s %s: the error holds a secret", s.file, s.name)
			}
		}
		exec(s.undo)
	}
	if err := upTo("a"); err != nil {
		t.Fatal(err)
	}
}
