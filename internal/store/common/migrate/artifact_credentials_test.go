package migrate_test

import (
	"database/sql"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

const (
	idHFEmpty  = "0192a1b2-0500-7000-8000-000000000001"
	idHFNull   = "0192a1b2-0500-7000-8000-000000000002"
	idResHalf  = "0192a1b2-0500-7000-8000-000000000003"
	idResNone  = "0192a1b2-0500-7000-8000-000000000004"
	idObjSame  = "0192a1b2-0500-7000-8000-000000000006"
	idObjOther = "0192a1b2-0500-7000-8000-000000000007"
)

// The rows of main that the conversion has to leave without a credential, and two storages that
// share the keys of os1 or only the access key of it. A storage with one key is stopped by the
// migration that merges the storages.
const edgeCredentialRows = `
INSERT INTO public.object_storages (id, name, host, access_key, secret_key, endpoint) VALUES
	('` + idObjSame + `', 'os1b', 'minio-proxy', 'AK1', 'SK1', 'http://other:9000'),
	('` + idObjOther + `', 'os1c', 'minio-proxy', 'AK1', 'SK1-OTHER', 'http://third:9000');
INSERT INTO public.huggingface_registries (id, url, token) VALUES
	('` + idHFEmpty + `', 'https://hf-empty.example.com', ''),
	('` + idHFNull + `', 'https://hf-null.example.com', NULL);
INSERT INTO public.reservoir_registries (id, endpoint, access_key, secret_key, api_version) VALUES
	('` + idResHalf + `', 'https://half.example.com', 'RAK-HALF', '', 'v1'),
	('` + idResNone + `', 'https://none.example.com', '', '', 'v1');
INSERT INTO public.artifact_registries (id, name, registry_id, type) VALUES
	('0192a1b2-0500-7000-8000-000000000011', 'hf-empty', '` + idHFEmpty + `', 'huggingface'),
	('0192a1b2-0500-7000-8000-000000000012', 'hf-null', '` + idHFNull + `', 'huggingface'),
	('0192a1b2-0500-7000-8000-000000000013', 'res-half', '` + idResHalf + `', 'reservoir'),
	('0192a1b2-0500-7000-8000-000000000014', 'res-none', '` + idResNone + `', 'reservoir');
`

// noticeStorageDB is storageDB on a connection that logs the notices, and the function that reads them.
func noticeStorageDB(t *testing.T) (*sql.DB, func() []string) {
	t.Helper()
	pool := migrationtest.NewSeeded(t, migrationFiles(t, "unfinished_sessions", false), storageFixture, migrationFiles(t, "storage_volumes", false))
	var mu sync.Mutex
	var details []string
	previous := slog.Default()
	slog.SetDefault(slog.New(handlerFunc(func(r slog.Record) {
		mu.Lock()
		defer mu.Unlock()
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "detail" {
				details = append(details, a.Value.String())
			}
			return true
		})
	})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	db := migrate.Open(pool.Config().ConnConfig)
	t.Cleanup(func() { _ = db.Close() })
	return db, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(details)
	}
}

func TestMigration0031TheKeysOfTheArtifactSidesBecomeCredentials(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, storageRows)
	exec(t, db, registryRows)
	exec(t, db, `INSERT INTO public.object_storages (name, host, access_key, secret_key, endpoint) VALUES ('os1b', 'minio-proxy', 'AK1', 'SK1', 'http://other:9000')`)
	upOK(t, db, "artifact_credentials")

	got := sortedColumn(t, db, `SELECT c.type || ' ' || c.name || ' ' || c.settings::text || ' ' || c.secret FROM public.credentials c`)
	want := []string{
		`aws_key os1 / AK1 {"access_key_id": "AK1"} {"secret_access_key": "SK1"}`,
		`aws_key os2 / AK2 {"access_key_id": "AK2"} {"secret_access_key": "SK2"}`,
		`keypair res {"access_key": "RAK"} {"secret_key": "RSK"}`,
		`token hf {} {"token": "hf-token"}`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("credentials =\n%q\nwant\n%q", got, want)
	}
	if n := count(t, db, `SELECT count(DISTINCT credential_id) FROM public.artifact_storages WHERE name IN ('os1', 'os1b')`); n != 1 {
		t.Errorf("credentials of the storages with the same keys = %d, want 1", n)
	}
	if got := sortedColumn(t, db, `SELECT s.name || ' ' || COALESCE(c.name, '-') FROM public.artifact_storages s
		LEFT JOIN public.credentials c ON c.id = s.credential_id WHERE s.type = 'object_storage'`); !slices.Equal(got,
		[]string{"os1 os1 / AK1", "os1b os1 / AK1", "os2 os2 / AK2", "os3 -"}) {
		t.Errorf("storage credentials = %v", got)
	}
	if got := sortedColumn(t, db, `SELECT r.name || ' ' || COALESCE(c.type, '-') FROM public.artifact_registries r
		LEFT JOIN public.credentials c ON c.id = r.credential_id`); !slices.Equal(got, []string{"hf token", "res keypair"}) {
		t.Errorf("registry credentials = %v", got)
	}
	for _, name := range []string{"object_storages", "huggingface_registries", "reservoir_registries"} {
		if n := count(t, db, fmt.Sprintf(`SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = '%s'`, name)); n != 0 {
			t.Errorf("table %s is left", name)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'artifact_registries' AND column_name = 'registry_id'`); n != 0 {
		t.Error("artifact_registries.registry_id is left")
	}
}

func TestMigration0031TheCredentialsOfTheArtifactSidesHaveTheNodeAndTheEdgesOfAGlobalEntity(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, storageRows)
	exec(t, db, registryRows)
	upOK(t, db, "artifact_credentials")
	const credentialNode = `JOIN public.virtual_entities n ON n.entity_type = 'credential'`
	if n := count(t, db, `SELECT count(*) FROM public.virtual_entities v WHERE v.entity_type = 'credential'
		AND EXISTS (SELECT 1 FROM public.credentials c WHERE c.id = v.entity_id)`); n != 4 {
		t.Errorf("credential nodes = %d, want 4", n)
	}
	// The self edge (own and govern) and the global scope's edge (own and govern) of each node.
	if n := count(t, db, `SELECT count(*) FROM public.entity_memberships m `+credentialNode+` AND n.id = m.member_entity_id AND NOT m.capped`); n != 8 {
		t.Errorf("own edges of the credentials = %d, want 8", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.scope_bindings b `+credentialNode+` AND n.id = b.virtual_entity_id AND b.permission_cap IS NULL`); n != 8 {
		t.Errorf("govern edges of the credentials = %d, want 8", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.entity_memberships m `+credentialNode+` AND n.id = m.member_entity_id
		JOIN public.virtual_entities g ON g.id = m.virtual_entity_id JOIN public.global_entities ge ON ge.id = g.entity_id
		WHERE g.entity_type = 'global' AND ge.name <> 'global'`); n != 0 {
		t.Errorf("credentials in the public scope = %d, want 0", n)
	}
	// The key columns refer to the credentials and keep the index of the spec.
	for _, table := range []string{"artifact_storages", "artifact_registries"} {
		if n := count(t, db, fmt.Sprintf(`SELECT count(*) FROM pg_indexes WHERE schemaname = 'public' AND indexname = 'ix_%s_credential_id'`, table)); n != 1 {
			t.Errorf("%s has no index on credential_id", table)
		}
	}
	exec(t, db, `UPDATE public.artifact_storages SET credential_id = NULL`)
	if _, err := db.ExecContext(t.Context(), `DELETE FROM public.credentials WHERE id = (SELECT credential_id FROM public.artifact_registries WHERE credential_id IS NOT NULL LIMIT 1)`); err == nil {
		t.Error("a credential that a registry uses was deleted")
	}
}

// sortedColumn is column in the byte order of the strings. An ORDER BY follows the collation of
// the database, which differs between databases.
func sortedColumn(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	out := column(t, db, query, args...)
	slices.Sort(out)
	return out
}

func TestMigration0031KeysThatAreEmptyOrHalfAreLeftWithoutACredentialAndNamedInANotice(t *testing.T) {
	db, notices := noticeStorageDB(t)
	exec(t, db, storageRows)
	exec(t, db, registryRows)
	exec(t, db, edgeCredentialRows)
	upOK(t, db, "artifact_credentials")

	// The same keys share a credential; the same access key with another secret is another one.
	if got := sortedColumn(t, db, `SELECT s.name || ' ' || COALESCE(c.secret, '-') FROM public.artifact_storages s
		LEFT JOIN public.credentials c ON c.id = s.credential_id WHERE s.type = 'object_storage'`); !slices.Equal(got, []string{
		`os1 {"secret_access_key": "SK1"}`,
		`os1b {"secret_access_key": "SK1"}`,
		`os1c {"secret_access_key": "SK1-OTHER"}`,
		`os2 {"secret_access_key": "SK2"}`,
		`os3 -`,
	}) {
		t.Errorf("storage credentials = %q", got)
	}
	if n := count(t, db, `SELECT count(DISTINCT credential_id) FROM public.artifact_storages WHERE name IN ('os1', 'os1b')`); n != 1 {
		t.Errorf("credentials of os1 and os1b = %d, want 1", n)
	}
	if got := sortedColumn(t, db, `SELECT r.name || ' ' || COALESCE(c.type, '-') FROM public.artifact_registries r
		LEFT JOIN public.credentials c ON c.id = r.credential_id`); !slices.Equal(got, []string{
		"hf token", "hf-empty -", "hf-null -", "res keypair", "res-half -", "res-none -",
	}) {
		t.Errorf("registry credentials = %v", got)
	}

	got := notices()
	var named []string
	for _, n := range got {
		if strings.Contains(n, "only one of its two keys") {
			named = append(named, n)
		}
	}
	if len(named) != 1 || !strings.Contains(named[0], "reservoir registry res-half") {
		t.Errorf("notices of a half key = %q", named)
	}
	for _, n := range got {
		for _, secret := range []string{"SK1", "SK2", "SK1-OTHER", "RSK", "hf-token", "RAK-HALF"} {
			if strings.Contains(n, secret) {
				t.Errorf("a notice holds %q: %q", secret, n)
			}
		}
	}
}

// A key too long for the settings of a credential stops the migration with the name of the
// registry and without the key or the secret.
func TestMigration0031AKeyOverTheSizeOfTheCredentialSettingsStopsTheMigrationWithoutTheSecret(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, `INSERT INTO public.reservoir_registries (id, endpoint, access_key, secret_key, api_version)
		VALUES ('`+idRes+`', 'https://res.example.com', repeat('k', 9000), 'TOP-SECRET', 'v1');
		INSERT INTO public.artifact_registries (id, name, registry_id, type) VALUES ('`+idRegRes+`', 'wide-res', '`+idRes+`', 'reservoir');`)
	err := upThrough(t, db, "artifact_credentials")
	if err == nil {
		t.Fatal("the migration passed")
	}
	if !strings.Contains(err.Error(), "wide-res") || !strings.Contains(err.Error(), "8192") {
		t.Errorf("error = %.300s, want the registry and the limit", err)
	}
	if strings.Contains(err.Error(), "TOP-SECRET") || strings.Contains(err.Error(), "kkkkkkkk") {
		t.Error("the error holds the key or the secret")
	}
}
