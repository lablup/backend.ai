package migrate_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

// registrySplit returns the file name of the first migration of the registry split. The tests
// build the schema before it, insert rows as main wrote them and apply the rest.
func registrySplit(t *testing.T) string {
	t.Helper()
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), "_container_registry_split.sql") {
			return e.Name()
		}
	}
	t.Fatal("no migration of the registry split")
	return ""
}

// mainRegistry is a container_registries row as main wrote it. A nil value is NULL.
type mainRegistry struct {
	name, typ, url              string
	sslNull, sslOff             bool
	project, username, password *string
	extra                       *string
}

func ptr(v string) *string { return &v }

func insertMainRegistry(t *testing.T, db *sql.DB, r mainRegistry) string {
	t.Helper()
	var ssl any = !r.sslOff
	if r.sslNull {
		ssl = nil
	}
	var id string
	err := db.QueryRowContext(t.Context(), `INSERT INTO public.container_registries
		(url, registry_name, type, project, username, password, ssl_verify, extra)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::json) RETURNING id`,
		r.url, r.name, r.typ, r.project, r.username, r.password, ssl, r.extra).Scan(&id)
	if err != nil {
		t.Fatalf("insert %s: %v", r.name, err)
	}
	return id
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// beforeRegistrySplit is a database in the schema before the split.
func beforeRegistrySplit(t *testing.T) *sql.DB {
	t.Helper()
	db := openFrom(t, migrationsBefore(t, registrySplit(t)))
	return db
}

func plain(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	var s sql.NullString
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return s.String
}

// migrateRows inserts the rows into the schema before the split and applies the split. The ids
// are keyed by `<registry_name>/<project>`.
func migrateRows(t *testing.T, rows []mainRegistry) (*sql.DB, map[string]string) {
	t.Helper()
	db := beforeRegistrySplit(t)
	ids := map[string]string{}
	for _, r := range rows {
		ids[r.name+"/"+deref(r.project)] = insertMainRegistry(t, db, r)
	}
	mustUpThrough(t, db, "container_registry_split")
	return db, ids
}

type namespaceRow struct {
	server, namespace, settings, serverSettings, serverType, url string
	registryID                                                   string
	ssl                                                          bool
	hash                                                         []byte
	isGlobal                                                     bool
}

func readNamespace(t *testing.T, db *sql.DB, id string) namespaceRow {
	t.Helper()
	var r namespaceRow
	err := db.QueryRowContext(t.Context(), `SELECT s.registry_name, n.namespace, n.settings, s.settings, s.type, s.url, s.id, s.ssl_verify, n.webhook_secret_hash, n.is_global
		FROM public.container_registry_namespaces n JOIN public.container_registries s ON s.id = n.registry_id
		WHERE n.id = $1`, id).Scan(&r.server, &r.namespace, &r.settings, &r.serverSettings, &r.serverType, &r.url, &r.registryID, &r.ssl, &r.hash, &r.isGlobal)
	if err != nil {
		t.Fatalf("namespace %s: %v", id, err)
	}
	return r
}

type credentialRow struct {
	id, typ, settings, secret string
	namespaces                []string
}

// credentialsOf returns the credentials that serve the server, with the namespaces they reach.
func credentialsOf(t *testing.T, db *sql.DB, registryID string) []credentialRow {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT c.id, c.type, c.settings::text, c.secret
		FROM public.container_registry_credentials l JOIN public.credentials c ON c.id = l.credential_id
		WHERE l.registry_id = $1 ORDER BY c.id`, registryID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []credentialRow
	for rows.Next() {
		var c credentialRow
		if err := rows.Scan(&c.id, &c.typ, &c.settings, &c.secret); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for i := range out {
		out[i].namespaces = stringsOf(t, db, `SELECT namespace_id::text FROM public.container_registry_credential_namespaces WHERE credential_id = $1 ORDER BY 1`, out[i].id)
	}
	return out
}

func stringsOf(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), query, args...)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func jsonEqual(t *testing.T, got, want string) bool {
	t.Helper()
	var a, b map[string]any
	if err := json.Unmarshal([]byte(got), &a); err != nil {
		t.Fatalf("%q: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("%q: %v", want, err)
	}
	return reflect.DeepEqual(a, b)
}

// Two rows of one server become one server and two namespaces; the images, the domain
// relations and the project relations point to the namespace that was the row.
func TestMigration0029RowsOfOneServerBecomeOneServerAndTheNamespacesKeepTheirIds(t *testing.T) {
	t.Parallel()
	db := beforeRegistrySplit(t)
	rows := []mainRegistry{
		{name: "harbor", typ: "harbor2", url: "https://harbor.example.com", project: ptr("a"), username: ptr("admin"), password: ptr("pw"),
			extra: ptr(`{"webhook_auth_header": "Bearer abc"}`)},
		{name: "harbor", typ: "harbor2", url: "https://harbor.example.com", project: ptr("b"), username: ptr("admin"), password: ptr("pw")},
		{name: "other", typ: "harbor", url: "https://other.example.com", project: ptr("c")},
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = insertMainRegistry(t, db, r)
	}
	exec(t, db, `INSERT INTO public.domains (name, state) VALUES ('d', 'ready')`)
	exec(t, db, `INSERT INTO public.domain_container_registry_relations (domain_id, container_registry_id)
		SELECT id, $1 FROM public.domains WHERE name = 'd'`, ids[1])
	exec(t, db, `INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0)`)
	exec(t, db, `INSERT INTO public.projects (name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles)
		VALUES ('p', 'd', 'general', 'pp', '{}', '{}', ''::bytea)`)
	exec(t, db, `INSERT INTO public.association_container_registries_groups (registry_id, project_id, is_default)
		SELECT $1, id, true FROM public.projects WHERE name = 'p'`, ids[0])
	exec(t, db, `INSERT INTO public.images (name, image, registry, registry_id, architecture, config_digest, size_bytes, type, labels, resources)
		VALUES ('i', 'i', 'harbor', $1, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}', '{}')`, ids[0])
	mustUpThrough(t, db, "container_registry_split")

	a, b, c := readNamespace(t, db, ids[0]), readNamespace(t, db, ids[1]), readNamespace(t, db, ids[2])
	if a.registryID != b.registryID || a.registryID == c.registryID {
		t.Fatalf("servers: a=%s b=%s c=%s", a.registryID, b.registryID, c.registryID)
	}
	if a.server != "harbor" || a.namespace != "a" || b.namespace != "b" || a.serverType != "harbor2" || a.url != "https://harbor.example.com" {
		t.Errorf("a = %+v, b = %+v", a, b)
	}
	if n := count(t, db, `SELECT count(*) FROM public.container_registries`); n != 2 {
		t.Errorf("servers = %d, want 2", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.container_registry_namespaces`); n != 3 {
		t.Errorf("namespaces = %d, want 3", n)
	}
	if len(a.hash) != 32 || b.hash != nil {
		t.Errorf("hashes: a = %x, b = %x", a.hash, b.hash)
	}
	if got := plain(t, db, `SELECT encode(webhook_secret_hash, 'hex') = encode(sha256('Bearer abc'::bytea), 'hex') FROM public.container_registry_namespaces WHERE id = $1`, ids[0]); got != "true" {
		t.Errorf("the hash of the header = %s, want the SHA-256 of Bearer abc", got)
	}
	if got := plain(t, db, `SELECT namespace_id::text FROM public.images`); got != ids[0] {
		t.Errorf("image namespace = %s, want %s", got, ids[0])
	}
	if got := plain(t, db, `SELECT registry FROM public.images`); got != "harbor" {
		t.Errorf("image registry host = %s, want harbor", got)
	}
	if got := plain(t, db, `SELECT namespace_id::text FROM public.domain_container_registry_relations`); got != ids[1] {
		t.Errorf("domain relation namespace = %s, want %s", got, ids[1])
	}
	if got := plain(t, db, `SELECT namespace_id::text FROM public.project_container_registry_relations WHERE is_default`); got != ids[0] {
		t.Errorf("project relation namespace = %s, want %s", got, ids[0])
	}
	// One credential serves the server and reaches both namespaces.
	creds := credentialsOf(t, db, a.registryID)
	if len(creds) != 1 {
		t.Fatalf("credentials = %d, want 1", len(creds))
	}
	if cr := creds[0]; cr.typ != "basic" || !jsonEqual(t, cr.settings, `{"username": "admin"}`) || !jsonEqual(t, cr.secret, `{"password": "pw"}`) ||
		!slices.Equal(cr.namespaces, sortedStrings(ids[0], ids[1])) {
		t.Errorf("credential = %+v", cr)
	}
	if got := credentialsOf(t, db, c.registryID); len(got) != 0 {
		t.Errorf("credentials of the anonymous server = %+v", got)
	}
	if n := count(t, db, `SELECT count(*) FROM public.credentials`); n != 1 {
		t.Errorf("credentials = %d, want 1", n)
	}
	// A server and a namespace start in the ready state without a request, and a new namespace is public.
	if n := count(t, db, `SELECT count(*) FROM public.container_registries WHERE state = 'ready' AND desired_state IS NULL`); n != 2 {
		t.Errorf("ready servers = %d, want 2", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.container_registry_namespaces WHERE state = 'ready' AND desired_state IS NULL AND is_global`); n != 3 {
		t.Errorf("ready public namespaces = %d, want 3", n)
	}
}

func sortedStrings(v ...string) []string {
	slices.Sort(v)
	return v
}

// A seed of a freshly installed main database (seeds/manager/container_registry) migrates as it is.
func TestMigration0029TheSeedRowsOfAFreshInstallMigrate(t *testing.T) {
	t.Parallel()
	rows := []mainRegistry{
		{name: "cr.backend.ai", typ: "harbor2", url: "https://cr.backend.ai", project: ptr("stable")},
		{name: "cr.backend.ai", typ: "harbor2", url: "https://cr.backend.ai", project: ptr("community")},
		{name: "cr.backend.ai", typ: "harbor2", url: "https://cr.backend.ai", project: ptr("multiarch")},
	}
	db, ids := migrateRows(t, rows)
	server := readNamespace(t, db, ids["cr.backend.ai/stable"]).registryID
	for _, p := range []string{"stable", "community", "multiarch"} {
		if n := readNamespace(t, db, ids["cr.backend.ai/"+p]); n.registryID != server || n.namespace != p || !n.isGlobal || n.ssl != true {
			t.Errorf("%s = %+v", p, n)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM public.container_registries`) + count(t, db, `SELECT count(*) FROM public.credentials`); n != 1 {
		t.Errorf("servers and credentials = %d, want 1 server and no credential", n)
	}
}

// The seed rows of main, entered before the first migration of the session area, migrate with
// the whole sequence applied after them.
func TestTheSeedRowsEnteredBeforeTheSessionAreaMigrate(t *testing.T) {
	t.Parallel()
	db := openFrom(t, migrationsBefore(t, "0015"))
	var ids []string
	for _, p := range []string{"stable", "community", "multiarch"} {
		ids = append(ids, insertMainRegistry(t, db, mainRegistry{name: "cr.backend.ai", typ: "harbor2", url: "https://cr.backend.ai", project: ptr(p)}))
	}
	exec(t, db, `INSERT INTO public.domains (name, state) VALUES ('default', 'ready')`)
	for _, id := range ids {
		exec(t, db, `INSERT INTO public.domain_container_registry_relations (domain_id, container_registry_id)
			SELECT id, $1 FROM public.domains WHERE name = 'default'`, id)
	}
	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM public.container_registry_namespaces`); n != 3 {
		t.Errorf("namespaces = %d, want 3", n)
	}
	if n := count(t, db, `SELECT count(DISTINCT registry_id) FROM public.container_registry_namespaces`); n != 1 {
		t.Errorf("servers = %d, want 1", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.domain_container_registry_relations r
		JOIN public.container_registry_namespaces n ON n.id = r.namespace_id`); n != 3 {
		t.Errorf("domain relations that reach a namespace = %d, want 3", n)
	}
}

// The migrations apply to an empty database too, and leave the tables of the split.
func TestMigration0030TheSplitTablesExistOnAnEmptyDatabase(t *testing.T) {
	t.Parallel()
	// Through image_lifecycle_and_limits: image_aliases and image_resource_limits are made there.
	db := openThrough(t, "image_lifecycle_and_limits")
	for _, table := range []string{
		"container_registries", "container_registry_namespaces", "credentials", "container_registry_credentials",
		"container_registry_credential_namespaces", "container_registry_namespace_scans",
		"domain_container_registry_relations", "project_container_registry_relations",
		"images", "image_aliases", "image_resource_limits",
	} {
		if n := count(t, db, fmt.Sprintf(`SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = '%s'`, table)); n != 1 {
			t.Errorf("the table %s is missing", table)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'association_container_registries_groups'`); n != 0 {
		t.Error("the old project relation table is still there")
	}
}

func TestMigration0029EachKindOfRowMigratesToItsCredentialAndSettings(t *testing.T) {
	t.Parallel()
	rows := []mainRegistry{
		{name: "ecr", typ: "ecr", url: "https://1234.dkr.ecr.ap-northeast-2.amazonaws.com", project: ptr("repo"),
			extra: ptr(`{"access_key": "AK", "secret_access_key": "SK", "region": "ap-northeast-2"}`)},
		{name: "ecr-public", typ: "ecr-public", url: "https://public.ecr.aws", project: ptr("alias"), extra: ptr(`{"region": "us-east-1"}`)},
		{name: "ecr-public-key", typ: "ecr-public", url: "https://public.ecr.aws", project: ptr("alias"), extra: ptr(`{"access_key": "PK", "secret_access_key": "PS"}`)},
		{name: "github", typ: "github", url: "https://ghcr.io", project: ptr("octo"), username: ptr("me"), password: ptr("ghp_x"), extra: ptr(`{"entity_type": "orgs"}`)},
		{name: "gitlab", typ: "gitlab", url: "https://registry.gitlab.example.com", project: ptr("g/p"), password: ptr("glpat"),
			extra: ptr(`{"api_endpoint": "https://gl.example.com"}`)},
		{name: "docker", typ: "docker", url: "https://reg.example.com", project: ptr("lib"), username: ptr("u1"), password: ptr("p1")},
		{name: "user-only", typ: "docker", url: "https://reg3.example.com", project: ptr("lib"), username: ptr("u1")},
		{name: "ocp", typ: "ocp", url: "https://ocp.example.com", username: ptr("u2"), password: ptr("p2"), sslNull: true},
		{name: "local", typ: "local", url: "http://localhost:5000", username: ptr("u"), password: ptr("w")},
		{name: "stale-keys", typ: "docker", url: "https://reg2.example.com", project: ptr("a"),
			extra: ptr(`{"region": "x", "access_key": "y", "secret_access_key": "z", "entity_type": "users", "api_endpoint": "u", "webhook_auth_header": "h", "x": null}`)},
	}
	db, ids := migrateRows(t, rows)
	type cred struct{ typ, settings, secret string }
	type want struct {
		namespace, settings, serverSettings string
		credential                          *cred
	}
	cases := map[string]want{
		"ecr/repo":             {"repo", `{}`, `{"region": "ap-northeast-2"}`, &cred{"aws_key", `{"access_key_id": "AK"}`, `{"secret_access_key": "SK"}`}},
		"ecr-public/alias":     {"alias", `{}`, `{}`, nil},
		"ecr-public-key/alias": {"alias", `{}`, `{}`, &cred{"aws_key", `{"access_key_id": "PK"}`, `{"secret_access_key": "PS"}`}},
		"github/octo":          {"octo", `{"owner_kind": "orgs"}`, `{}`, &cred{"token", `{"username": "me"}`, `{"token": "ghp_x"}`}},
		"gitlab/g/p":           {"g/p", `{}`, `{"api_endpoint": "https://gl.example.com"}`, &cred{"token", `{}`, `{"token": "glpat"}`}},
		"docker/lib":           {"lib", `{}`, `{}`, &cred{"basic", `{"username": "u1"}`, `{"password": "p1"}`}},
		"user-only/lib":        {"lib", `{}`, `{}`, nil},
		"ocp/":                 {"", `{}`, `{}`, &cred{"basic", `{"username": "u2"}`, `{"password": "p2"}`}},
		"local/":               {"", `{}`, `{}`, nil},
		"stale-keys/a":         {"a", `{}`, `{}`, nil},
	}
	for key, w := range cases {
		t.Run(key, func(t *testing.T) {
			n := readNamespace(t, db, ids[key])
			if n.namespace != w.namespace || !jsonEqual(t, n.settings, w.settings) || !jsonEqual(t, n.serverSettings, w.serverSettings) {
				t.Errorf("row = %+v, want %+v", n, w)
			}
			got := credentialsOf(t, db, n.registryID)
			if w.credential == nil {
				if len(got) != 0 {
					t.Fatalf("credentials = %+v, want none", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("credentials = %d, want 1", len(got))
			}
			if got[0].typ != w.credential.typ || !jsonEqual(t, got[0].settings, w.credential.settings) || !jsonEqual(t, got[0].secret, w.credential.secret) {
				t.Errorf("credential = %+v, want %+v", got[0], w.credential)
			}
			if !slices.Equal(got[0].namespaces, []string{ids[key]}) {
				t.Errorf("the credential reaches %v, want the row it came from", got[0].namespaces)
			}
		})
	}
	// An ssl_verify that main left NULL is true.
	if n := readNamespace(t, db, ids["ocp/"]); !n.ssl {
		t.Error("a NULL ssl_verify is not true")
	}
}

// The rows of one server with the same login share one credential, and different logins do not.
func TestMigration0029SameLoginsOfOneServerShareACredential(t *testing.T) {
	t.Parallel()
	db, ids := migrateRows(t, []mainRegistry{
		{name: "r", typ: "docker", url: "https://r.example.com", project: ptr("a"), username: ptr("u"), password: ptr("p")},
		{name: "r", typ: "docker", url: "https://r.example.com", project: ptr("b"), username: ptr("u"), password: ptr("p")},
		{name: "r", typ: "docker", url: "https://r.example.com", project: ptr("c"), username: ptr("v"), password: ptr("q")},
	})
	creds := credentialsOf(t, db, readNamespace(t, db, ids["r/a"]).registryID)
	if len(creds) != 2 {
		t.Fatalf("credentials = %d, want 2", len(creds))
	}
	got := map[int]bool{}
	for _, c := range creds {
		got[len(c.namespaces)] = true
	}
	if !got[1] || !got[2] {
		t.Errorf("credentials = %+v, want one that reaches two namespaces and one that reaches one", creds)
	}
}

func TestMigration0029TheGraphRowsOfTheRegistriesMoveToTheNamespaceType(t *testing.T) {
	t.Parallel()
	db := beforeRegistrySplit(t)
	id := insertMainRegistry(t, db, mainRegistry{name: "r", typ: "docker", url: "https://r.example.com", project: ptr("a"), username: ptr("u"), password: ptr("p")})
	exec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('container_registry', $1)`, id)
	// A domain that owns the registry, a role of that scope that reads registries and one that
	// holds a permission on them, a preset of the permission and a label and a field of the registry.
	exec(t, db, `INSERT INTO public.domains (name, state) VALUES ('d', 'ready')`)
	exec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) SELECT 'domain', id FROM public.domains`)
	exec(t, db, `INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
		SELECT d.id, r.id, false FROM public.virtual_entities d, public.virtual_entities r WHERE d.entity_type = 'domain' AND r.entity_type = 'container_registry'`)
	exec(t, db, `WITH r AS (INSERT INTO public.roles (name, scope_type, scope_id) SELECT 'dom-role', 'domain', id FROM public.domains RETURNING id)
		INSERT INTO public.permissions (role_id, entity_type, permission) SELECT id, 'container_registry', 1 FROM r`)
	exec(t, db, `INSERT INTO public.roles (name, scope_type, scope_id) VALUES ('reg-role', 'container_registry', $1)`, id)
	exec(t, db, `WITH p AS (INSERT INTO public.role_presets (name, scope_type) VALUES ('p', 'domain') RETURNING id)
		INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) SELECT id, 'container_registry', 1 FROM p`)
	exec(t, db, `INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('container_registry', $1, 'k', 'v')`, id)
	exec(t, db, `INSERT INTO public.entity_fields (entity_type, entity_id, field_type, field_id) VALUES ('container_registry', $1, 'f', 'x')`, id)
	mustUpThrough(t, db, "container_registry_split")

	typeOf := func(table, column string) []string {
		return stringsOf(t, db, fmt.Sprintf(`SELECT DISTINCT %s FROM public.%s WHERE %s LIKE 'container_registry%%' ORDER BY 1`, column, table, column))
	}
	for _, c := range [][2]string{{"permissions", "entity_type"}, {"role_permission_presets", "entity_type"}, {"entity_labels", "entity_type"},
		{"entity_fields", "entity_type"}, {"roles", "scope_type"}} {
		if got := typeOf(c[0], c[1]); !slices.Equal(got, []string{"container_registry_namespace"}) {
			t.Errorf("%s.%s = %v, want container_registry_namespace", c[0], c[1], got)
		}
	}
	// The node of the namespace keeps its id and the domain still owns it, so the roles of the
	// domain read the namespace.
	if got := plain(t, db, `SELECT entity_type FROM public.virtual_entities WHERE entity_id = $1`, id); got != "container_registry_namespace" {
		t.Errorf("node type = %s", got)
	}
	if n := count(t, db, `SELECT count(*) FROM public.entity_memberships m
		JOIN public.virtual_entities d ON d.id = m.virtual_entity_id AND d.entity_type = 'domain'
		JOIN public.virtual_entities r ON r.id = m.member_entity_id AND r.entity_type = 'container_registry_namespace'`); n != 1 {
		t.Errorf("the domain owns %d namespaces, want 1", n)
	}
	// The node and the edges of the new server and credential.
	nodes := stringsOf(t, db, `SELECT entity_type || ':' || count(*) FROM public.virtual_entities WHERE entity_type IN ('container_registry', 'credential') GROUP BY entity_type ORDER BY 1`)
	if !slices.Equal(nodes, []string{"container_registry:1", "credential:1"}) {
		t.Errorf("nodes = %v", nodes)
	}
	for _, typ := range []string{"container_registry", "credential"} {
		q := func(f string) int {
			return count(t, db, fmt.Sprintf(f, typ))
		}
		if n := q(`SELECT count(*) FROM public.entity_memberships m JOIN public.virtual_entities v ON v.id = m.virtual_entity_id AND v.id = m.member_entity_id
			WHERE v.entity_type = '%s' AND NOT m.capped`); n != 1 {
			t.Errorf("%s self own rows = %d, want 1", typ, n)
		}
		if n := q(`SELECT count(*) FROM public.scope_bindings b JOIN public.virtual_entities v ON v.id = b.virtual_entity_id AND v.id = b.scope_entity_id
			WHERE v.entity_type = '%s' AND b.permission_cap IS NULL`); n != 1 {
			t.Errorf("%s self govern rows = %d, want 1", typ, n)
		}
		if n := q(`SELECT count(*) FROM public.entity_memberships m
			JOIN public.virtual_entities g ON g.id = m.virtual_entity_id AND g.entity_type = 'global'
			JOIN public.global_entities ge ON ge.id = g.entity_id AND ge.name = 'global'
			JOIN public.virtual_entities v ON v.id = m.member_entity_id AND v.entity_type = '%s' WHERE NOT m.capped`); n != 1 {
			t.Errorf("the global scope owns %d %s rows, want 1", n, typ)
		}
		if n := q(`SELECT count(*) FROM public.scope_bindings b
			JOIN public.virtual_entities g ON g.id = b.scope_entity_id AND g.entity_type = 'global'
			JOIN public.global_entities ge ON ge.id = g.entity_id AND ge.name = 'global'
			JOIN public.virtual_entities v ON v.id = b.virtual_entity_id AND v.entity_type = '%s' WHERE b.permission_cap IS NULL`); n != 1 {
			t.Errorf("the global scope governs %d %s rows, want 1", n, typ)
		}
	}
}

// The nodes exist for every server and credential, whatever their number.
func TestMigration0029EveryServerAndCredentialHasANode(t *testing.T) {
	t.Parallel()
	db, _ := migrateRows(t, []mainRegistry{
		{name: "a", typ: "docker", url: "https://a.example.com", project: ptr("x"), username: ptr("u"), password: ptr("p")},
		{name: "b", typ: "docker", url: "https://b.example.com", project: ptr("x"), username: ptr("u"), password: ptr("p")},
		{name: "c", typ: "docker", url: "https://c.example.com", project: ptr("x")},
	})
	if n := count(t, db, `SELECT count(*) FROM public.container_registries s WHERE NOT EXISTS
		(SELECT 1 FROM public.virtual_entities v WHERE v.entity_type = 'container_registry' AND v.entity_id = s.id)`); n != 0 {
		t.Errorf("%d servers have no node", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.credentials c WHERE NOT EXISTS
		(SELECT 1 FROM public.virtual_entities v WHERE v.entity_type = 'credential' AND v.entity_id = c.id)`); n != 0 {
		t.Errorf("%d credentials have no node", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'container_registry_namespace'`); n != 0 {
		t.Errorf("namespaces gained %d nodes: a namespace keeps the node of its row, and these rows had none", n)
	}
}

func projectOf(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	exec(t, db, `INSERT INTO public.projects (name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles)
		VALUES ($1, 'd', 'general', 'pp', '{}', '{}', ''::bytea)`, name)
}

func seedProjects(t *testing.T, db *sql.DB) {
	t.Helper()
	exec(t, db, `INSERT INTO public.domains (name, state) VALUES ('d', 'ready')`)
	exec(t, db, `INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0)`)
}

// relation is a row of the project relation table before the split.
type relation struct {
	project, registry string
	isDefault         bool
}

func relate(t *testing.T, db *sql.DB, r relation) {
	t.Helper()
	exec(t, db, `INSERT INTO public.association_container_registries_groups (registry_id, project_id, is_default)
		SELECT $1, id, $3 FROM public.projects WHERE name = $2`, r.registry, r.project, r.isDefault)
}

func TestMigration0029TheProjectRelationTableIsRenamedAndKeyedByItsEnds(t *testing.T) {
	t.Parallel()
	db := beforeRegistrySplit(t)
	seedProjects(t, db)
	a := insertMainRegistry(t, db, mainRegistry{name: "r", typ: "docker", url: "https://r.example.com", project: ptr("a")})
	b := insertMainRegistry(t, db, mainRegistry{name: "r", typ: "docker", url: "https://r.example.com", project: ptr("b")})
	projectOf(t, db, "p")
	relate(t, db, relation{"p", a, true})
	relate(t, db, relation{"p", b, false})
	mustUpThrough(t, db, "container_registry_split")
	cols := stringsOf(t, db, `SELECT column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'project_container_registry_relations' ORDER BY 1`)
	if !slices.Equal(cols, []string{"is_default", "namespace_id", "project_id"}) {
		t.Errorf("columns = %v", cols)
	}
	pk := stringsOf(t, db, `SELECT a.attname FROM pg_index i JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
		WHERE i.indrelid = 'public.project_container_registry_relations'::regclass AND i.indisprimary ORDER BY array_position(i.indkey::int2[], a.attnum)`)
	if !slices.Equal(pk, []string{"project_id", "namespace_id"}) {
		t.Errorf("primary key = %v", pk)
	}
	if got := stringsOf(t, db, `SELECT namespace_id::text FROM public.project_container_registry_relations WHERE is_default`); !slices.Equal(got, []string{a}) {
		t.Errorf("default = %v, want %s", got, a)
	}
	// A second default of the project is refused, a duplicate pair too.
	if _, err := db.ExecContext(t.Context(), `UPDATE public.project_container_registry_relations SET is_default = true WHERE namespace_id = $1`, b); err == nil {
		t.Error("two defaults of one project were accepted")
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO public.project_container_registry_relations (project_id, namespace_id) SELECT project_id, namespace_id FROM public.project_container_registry_relations LIMIT 1`); err == nil {
		t.Error("a duplicate pair was accepted")
	}
	// The relation goes with the namespace and with the project.
	exec(t, db, `DELETE FROM public.container_registry_namespaces WHERE id = $1`, b)
	if n := count(t, db, `SELECT count(*) FROM public.project_container_registry_relations`); n != 1 {
		t.Errorf("relations after deleting a namespace = %d, want 1", n)
	}
}

func TestMigration0029TheProjectRegistryValueSetsTheDefaultOfTheRelation(t *testing.T) {
	t.Parallel()
	db := beforeRegistrySplit(t)
	seedProjects(t, db)
	main := insertMainRegistry(t, db, mainRegistry{name: "cr", typ: "harbor2", url: "https://cr.example.com", project: ptr("stable")})
	other := insertMainRegistry(t, db, mainRegistry{name: "cr", typ: "harbor2", url: "https://cr.example.com", project: ptr("community")})
	bare := insertMainRegistry(t, db, mainRegistry{name: "bare", typ: "local", url: "http://localhost:5000"})
	setProject := func(name, value string) {
		projectOf(t, db, name)
		if value != "" {
			exec(t, db, `UPDATE public.projects SET container_registry = $1::jsonb WHERE name = $2`, value, name)
		}
	}
	setProject("names-it", `{"registry": "cr", "project": "stable"}`)
	relate(t, db, relation{"names-it", main, false})
	relate(t, db, relation{"names-it", other, false})
	setProject("has-default", `{"registry": "cr", "project": "stable"}`)
	relate(t, db, relation{"has-default", main, false})
	relate(t, db, relation{"has-default", other, true})
	setProject("has-default-bad-value", `["unreadable"]`)
	relate(t, db, relation{"has-default-bad-value", main, true})
	setProject("not-related", `{"registry": "cr", "project": "stable"}`)
	setProject("no-namespace", `{"registry": "bare"}`)
	relate(t, db, relation{"no-namespace", bare, false})
	setProject("empty-object", `{}`)
	relate(t, db, relation{"empty-object", main, false})
	setProject("unset", "")
	relate(t, db, relation{"unset", main, false})
	setProject("json-null", `null`)
	mustUpThrough(t, db, "container_registry_split")
	defaultOf := func(project string) string {
		return plain(t, db, `SELECT string_agg(r.namespace_id::text, ',') FROM public.project_container_registry_relations r
			JOIN public.projects p ON p.id = r.project_id WHERE p.name = $1 AND r.is_default`, project)
	}
	for project, want := range map[string]string{
		"names-it": main, "has-default": other, "has-default-bad-value": main, "not-related": "", "no-namespace": bare, "empty-object": "", "unset": "", "json-null": "",
	} {
		if got := defaultOf(project); got != want {
			t.Errorf("default of %s = %q, want %q", project, got, want)
		}
	}
}

func TestMigration0029TheProjectRegistryValueFailsTheMigrationNamingTheProject(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		value   string
		related bool
		want    []string
	}{
		"no such registry":              {`{"registry": "gone", "project": "stable"}`, true, []string{"lonely", "do not exist"}},
		"no such namespace":             {`{"registry": "cr", "project": "gone"}`, true, []string{"lonely", "do not exist"}},
		"no registry key":               {`{"project": "stable"}`, true, []string{"lonely", "has no registry"}},
		"a value that is not an object": {`["cr"]`, true, []string{"lonely", "has no registry"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := beforeRegistrySplit(t)
			seedProjects(t, db)
			id := insertMainRegistry(t, db, mainRegistry{name: "cr", typ: "harbor2", url: "https://cr.example.com", project: ptr("stable")})
			projectOf(t, db, "lonely")
			exec(t, db, `UPDATE public.projects SET container_registry = $1::jsonb WHERE name = 'lonely'`, c.value)
			if c.related {
				relate(t, db, relation{"lonely", id, false})
			}
			wantFailure(t, db, c.want...)
		})
	}
}

// wantFailure applies the migrations through the split, expects the failure to say each word, and
// expects the failed file to leave nothing behind.
func wantFailure(t *testing.T, db *sql.DB, words ...string) {
	t.Helper()
	err := upThrough(t, db, "container_registry_split")
	if err == nil {
		t.Fatal("the migration passed")
	}
	for _, w := range words {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q does not say %q", err, w)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public'
		AND table_name = 'container_registries' AND column_name IN ('username', 'password', 'extra', 'project')`); n != 4 {
		t.Errorf("the old columns are %d of 4: the failed migration left changes", n)
	}
	if n := count(t, db, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'credentials'`); n != 0 {
		t.Error("the credentials table is left behind")
	}
}

func failingRows(t *testing.T, rows []mainRegistry, words ...string) {
	t.Helper()
	db := beforeRegistrySplit(t)
	for _, r := range rows {
		insertMainRegistry(t, db, r)
	}
	wantFailure(t, db, words...)
}

func TestMigration0029RowsOfOneServerWithDifferentValuesFailTheMigrationNamingThem(t *testing.T) {
	t.Parallel()
	failingRows(t, []mainRegistry{
		{name: "split-url", typ: "docker", url: "https://a.example.com", project: ptr("a")},
		{name: "split-url", typ: "docker", url: "https://b.example.com", project: ptr("b")},
	}, "split-url", "different url", "https://a.example.com", "https://b.example.com")
	failingRows(t, []mainRegistry{
		{name: "split-type", typ: "harbor", url: "https://a.example.com", project: ptr("a")},
		{name: "split-type", typ: "harbor2", url: "https://a.example.com", project: ptr("b")},
	}, "split-type", "different type")
	failingRows(t, []mainRegistry{
		{name: "split-ssl", typ: "docker", url: "https://a.example.com", project: ptr("a")},
		{name: "split-ssl", typ: "docker", url: "https://a.example.com", project: ptr("b"), sslOff: true},
	}, "split-ssl", "different ssl_verify")
	failingRows(t, []mainRegistry{
		{name: "split-region", typ: "ecr", url: "https://a.example.com", project: ptr("a"), extra: ptr(`{"region": "us-east-1"}`)},
		{name: "split-region", typ: "ecr", url: "https://a.example.com", project: ptr("b"), extra: ptr(`{"region": "eu-west-1"}`)},
	}, "split-region", "different server settings")
}

func TestMigration0029DuplicateNameAndNamespaceFailTheMigrationListingThem(t *testing.T) {
	t.Parallel()
	failingRows(t, []mainRegistry{
		{name: "dup", typ: "docker", url: "https://a.example.com", project: ptr("x")},
		{name: "dup", typ: "docker", url: "https://a.example.com", project: ptr("x")},
		{name: "twice-none", typ: "local", url: "http://e"},
		{name: "twice-none", typ: "local", url: "http://e", project: ptr("")},
	}, "dup / x", "twice-none / <none>")
}

func TestMigration0029AnUnknownOrMalformedExtraFailsTheMigrationNamingTheRow(t *testing.T) {
	t.Parallel()
	failingRows(t, []mainRegistry{
		{name: "ok", typ: "docker", url: "https://a.example.com", project: ptr("a")},
		{name: "bad-one", typ: "harbor2", url: "https://b.example.com", project: ptr("b"), extra: ptr(`{"region": "x", "webhook_url": "https://hook"}`)},
	}, "webhook_url", "bad-one")
	failingRows(t, []mainRegistry{
		{name: "array-extra", typ: "docker", url: "https://a.example.com", project: ptr("a"), extra: ptr(`["region"]`)},
	}, "array-extra", "not a JSON object")
	failingRows(t, []mainRegistry{
		{name: "number-region", typ: "ecr", url: "https://a.example.com", project: ptr("a"), extra: ptr(`{"region": 5}`)},
	}, "number-region", "region", "not a string")
}

func TestMigration0029TheLoginsThatHaveNoPlaceFailTheMigrationNamingTheRow(t *testing.T) {
	t.Parallel()
	failingRows(t, []mainRegistry{
		{name: "half-key", typ: "ecr", url: "https://a.example.com", project: ptr("a"), extra: ptr(`{"access_key": "AK"}`)},
	}, "half-key", "access_key", "secret_access_key")
	failingRows(t, []mainRegistry{
		{name: "other-half", typ: "ecr-public", url: "https://a.example.com", project: ptr("a"), extra: ptr(`{"secret_access_key": "SK"}`)},
	}, "other-half", "access_key", "secret_access_key")
	failingRows(t, []mainRegistry{
		{name: "ecr-no-user", typ: "ecr", url: "https://a.example.com", project: ptr("a"), password: ptr("token")},
	}, "ecr-no-user", "password and no username")
	failingRows(t, []mainRegistry{
		{name: "odd-type", typ: "quay", url: "https://a.example.com", project: ptr("a")},
	}, "odd-type", "unknown type", "quay")
	failingRows(t, []mainRegistry{
		{name: "no-user", typ: "docker", url: "https://a.example.com", project: ptr("a"), password: ptr("pw")},
	}, "no-user", "password and no username")
}

// A share of a registry goes to the namespace of the same id, whichever side the registry is on.
func TestMigration0029TheSharesOfARegistryMoveToItsNamespace(t *testing.T) {
	t.Parallel()
	db := beforeRegistrySplit(t)
	id := insertMainRegistry(t, db, mainRegistry{name: "r", typ: "docker", url: "https://r.example.com", project: ptr("a")})
	exec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('container_registry', $1)`, id)
	exec(t, db, `INSERT INTO public.entity_shares (recipient_email, target_entity_type, target_entity_id) VALUES ('a@example.com', 'container_registry', $1)`, id)
	exec(t, db, `INSERT INTO public.entity_shares (recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id)
		VALUES ('container_registry', $1, 'container_registry', $1)`, id)
	before := stringsOf(t, db, `SELECT conname || ' ' || pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'public.entity_shares'::regclass AND contype = 'f' ORDER BY 1`)
	mustUpThrough(t, db, "container_registry_split")
	if got := stringsOf(t, db, `SELECT target_entity_type || ' ' || COALESCE(recipient_entity_type, '-') FROM public.entity_shares ORDER BY 1`); !slices.Equal(got,
		[]string{"container_registry_namespace -", "container_registry_namespace container_registry_namespace"}) {
		t.Errorf("shares = %v", got)
	}
	after := stringsOf(t, db, `SELECT conname || ' ' || pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'public.entity_shares'::regclass AND contype = 'f' ORDER BY 1`)
	if !slices.Equal(before, after) {
		t.Errorf("foreign keys of the shares changed:\n%v\n%v", before, after)
	}
}

// What the schema keeps after the split: the lifecycle checks, the key and the unique indexes.
func TestMigration0029TheLifecycleAndTheUniquenessOfTheSplitTables(t *testing.T) {
	t.Parallel()
	db, ids := migrateRows(t, []mainRegistry{{name: "r", typ: "docker", url: "https://r.example.com", project: ptr("a")}})
	server := readNamespace(t, db, ids["r/a"]).registryID
	failing := map[string]string{
		"a server with the same name":                 `INSERT INTO public.container_registries (registry_name, url, type) VALUES ('r', 'https://x', 'docker')`,
		"a server with an unknown state":              `UPDATE public.container_registries SET state = 'deleted'`,
		"a purging server without a request":          `UPDATE public.container_registries SET state = 'purging'`,
		"a server request that is not a purge":        `UPDATE public.container_registries SET desired_state = 'ready'`,
		"server settings that are not an object":      `UPDATE public.container_registries SET settings = '[]'`,
		"server settings over the size limit":         `UPDATE public.container_registries SET settings = jsonb_build_object('k', repeat('x', 9000))`,
		"a namespace twice in one server":             `INSERT INTO public.container_registry_namespaces (registry_id, namespace) SELECT registry_id, namespace FROM public.container_registry_namespaces`,
		"a namespace on a server that is not there":   `INSERT INTO public.container_registry_namespaces (registry_id, namespace) VALUES (gen_random_uuid(), 'x')`,
		"a purging namespace without a request":       `UPDATE public.container_registry_namespaces SET state = 'purging'`,
		"a webhook hash of the wrong length":          `UPDATE public.container_registry_namespaces SET webhook_secret_hash = '\x00'::bytea`,
		"namespace settings that are not an object":   `UPDATE public.container_registry_namespaces SET settings = '1'`,
		"a credential of an unknown state":            `INSERT INTO public.credentials (name, type, secret, state) VALUES ('c', 'basic', '{}', 'deleted')`,
		"a credential on a server that is not there":  `WITH c AS (INSERT INTO public.credentials (name, type, secret) VALUES ('c', 'basic', '{}') RETURNING id) INSERT INTO public.container_registry_credentials (credential_id, registry_id) SELECT id, gen_random_uuid() FROM c`,
		"a scan of a state that does not exist":       `INSERT INTO public.container_registry_namespace_scans (namespace_id, state) SELECT id, 'queued' FROM public.container_registry_namespaces`,
		"a scan with a negative count":                `INSERT INTO public.container_registry_namespace_scans (namespace_id, scanned_count) SELECT id, -1 FROM public.container_registry_namespaces`,
		"a scan request that is not a success":        `INSERT INTO public.container_registry_namespace_scans (namespace_id, desired_state) SELECT id, 'failed' FROM public.container_registry_namespaces`,
		"a server that is purged with a namespace in": `DELETE FROM public.container_registries`,
	}
	for name, q := range failing {
		t.Run(name, func(t *testing.T) {
			if _, err := db.ExecContext(t.Context(), q); err == nil {
				t.Error("the statement was accepted")
			}
		})
	}
	// A credential relates to one server and reaches namespaces of any server.
	exec(t, db, `WITH c AS (INSERT INTO public.credentials (name, type, secret) VALUES ('c', 'basic', '{}') RETURNING id)
		INSERT INTO public.container_registry_credentials (credential_id, registry_id) SELECT id, $1 FROM c`, server)
	if _, err := db.ExecContext(t.Context(), `INSERT INTO public.container_registry_credentials (credential_id, registry_id)
		SELECT credential_id, registry_id FROM public.container_registry_credentials LIMIT 1`); err == nil {
		t.Error("a credential on one server twice was accepted")
	}
	// One whole scan of a namespace runs at a time; a scan of a reference is not limited.
	ns := ids["r/a"]
	exec(t, db, `INSERT INTO public.container_registry_namespace_scans (namespace_id, desired_state, state) VALUES ($1, 'succeeded', 'pending')`, ns)
	if _, err := db.ExecContext(t.Context(), `INSERT INTO public.container_registry_namespace_scans (namespace_id, desired_state, state) VALUES ($1, 'succeeded', 'running')`, ns); err == nil {
		t.Error("two whole scans were running")
	}
	exec(t, db, `INSERT INTO public.container_registry_namespace_scans (namespace_id, reference, desired_state, state) VALUES ($1, 'img:1', 'succeeded', 'pending'), ($1, 'img:2', 'succeeded', 'pending')`, ns)
	exec(t, db, `UPDATE public.container_registry_namespace_scans SET state = 'succeeded', desired_state = NULL WHERE reference IS NULL`)
	exec(t, db, `INSERT INTO public.container_registry_namespace_scans (namespace_id, desired_state, state) VALUES ($1, 'succeeded', 'pending')`, ns)
	// The scans go with their namespace.
	exec(t, db, `DELETE FROM public.container_registry_namespaces WHERE id = $1`, ns)
	if n := count(t, db, `SELECT count(*) FROM public.container_registry_namespace_scans`); n != 0 {
		t.Errorf("scans after the namespace is gone = %d, want 0", n)
	}
}

// The table of the lifecycle columns, and of the pairs of values the tables take.
func TestMigration0029TheSplitTablesHaveTheColumnsOfTheSpec(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	mustUpThrough(t, db, "container_registry_split")
	want := map[string][]string{
		"container_registries": {"created_at timestamp with time zone NO", "desired_state character varying YES", "id uuid NO", "registry_name character varying NO",
			"settings jsonb NO", "ssl_verify boolean NO", "state character varying NO", "type character varying NO", "updated_at timestamp with time zone NO", "url character varying NO"},
		"container_registry_namespaces": {"created_at timestamp with time zone NO", "desired_state character varying YES", "id uuid NO", "is_global boolean NO",
			"namespace character varying NO", "registry_id uuid NO", "settings jsonb NO", "state character varying NO", "updated_at timestamp with time zone NO", "webhook_secret_hash bytea YES"},
		"credentials": {"created_at timestamp with time zone NO", "desired_state character varying YES", "id uuid NO", "name character varying NO", "secret text NO",
			"settings jsonb NO", "state character varying NO", "type character varying NO", "updated_at timestamp with time zone NO"},
		"container_registry_credentials":           {"credential_id uuid NO", "registry_id uuid NO"},
		"container_registry_credential_namespaces": {"credential_id uuid NO", "namespace_id uuid NO"},
		"project_container_registry_relations":     {"is_default boolean NO", "namespace_id uuid NO", "project_id uuid NO"},
		"domain_container_registry_relations":      {"domain_id uuid NO", "namespace_id uuid NO"},
		"container_registry_namespace_scans": {"created_at timestamp with time zone NO", "cursor text YES", "desired_state character varying YES", "failed_count integer NO", "id uuid NO",
			"namespace_id uuid NO", "reference character varying YES", "scanned_count integer NO", "skipped_count integer NO", "state character varying NO", "updated_at timestamp with time zone NO"},
	}
	for table, cols := range want {
		got := stringsOf(t, db, `SELECT column_name || ' ' || data_type || ' ' || CASE is_nullable WHEN 'YES' THEN 'YES' ELSE 'NO' END
			FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 ORDER BY column_name`, table)
		if !slices.Equal(got, cols) {
			t.Errorf("%s columns:\n got  %v\n want %v", table, got, cols)
		}
	}
	lengths := map[string]int{
		"container_registries.registry_name": 255, "container_registries.url": 512, "container_registries.type": 64, "container_registries.state": 16,
		"container_registry_namespaces.namespace": 255, "credentials.name": 255, "credentials.type": 64, "container_registry_namespace_scans.reference": 512,
	}
	for col, n := range lengths {
		table, column, _ := strings.Cut(col, ".")
		if got := count(t, db, fmt.Sprintf(`SELECT character_maximum_length FROM information_schema.columns WHERE table_schema = 'public' AND table_name = '%s' AND column_name = '%s'`, table, column)); got != n {
			t.Errorf("%s length = %d, want %d", col, got, n)
		}
	}
	indexes := stringsOf(t, db, `SELECT indexname FROM pg_indexes WHERE schemaname = 'public' AND (tablename LIKE 'container_registr%' OR tablename = 'credentials' OR tablename = 'project_container_registry_relations') ORDER BY 1`)
	for _, name := range []string{
		"ix_container_registries_created_at", "ix_container_registries_updated_at", "ix_container_registries_desired_state", "ix_container_registries_settings",
		"ix_container_registry_namespaces_created_at", "ix_container_registry_namespaces_updated_at", "ix_container_registry_namespaces_desired_state",
		"ix_credentials_created_at", "ix_credentials_updated_at", "ix_credentials_desired_state", "ix_credentials_settings",
		"ix_container_registry_credential_namespaces_namespace_id", "ix_container_registry_credentials_registry_id",
		"ix_project_container_registry_relations_namespace_id", "uq_project_default_registry",
		"ix_container_registry_namespace_scans_namespace_id_created_at", "ix_container_registry_namespace_scans_desired_state", "uq_container_registry_namespace_scans_whole_running",
	} {
		if !slices.Contains(indexes, name) {
			t.Errorf("the index %s is missing", name)
		}
	}
}

func TestMigration0029ThePublicScopeKeepsNoRegistryReadAndTheEdgesStay(t *testing.T) {
	t.Parallel()
	db := beforeRegistrySplit(t)
	id := insertMainRegistry(t, db, mainRegistry{name: "r", typ: "docker", url: "https://r.example.com", project: ptr("a")})
	exec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('container_registry', $1)`, id)
	exec(t, db, `INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
		SELECT g.id, r.id, false FROM public.virtual_entities g
		JOIN public.global_entities ge ON ge.id = g.entity_id AND ge.name = 'public', public.virtual_entities r
		WHERE g.entity_type = 'global' AND r.entity_type = 'container_registry'`)
	exec(t, db, `WITH r AS (INSERT INTO public.roles (name, scope_type, scope_id) SELECT 'public-role', 'global', id FROM public.global_entities WHERE name = 'public' RETURNING id)
		INSERT INTO public.permissions (role_id, entity_type, permission) SELECT id, 'container_registry', 1 FROM r`)
	exec(t, db, `WITH r AS (INSERT INTO public.roles (name, scope_type, scope_id) SELECT 'global-role', 'global', id FROM public.global_entities WHERE name = 'global' RETURNING id)
		INSERT INTO public.permissions (role_id, entity_type, permission) SELECT id, 'container_registry', 1 FROM r`)
	exec(t, db, `WITH p AS (INSERT INTO public.role_presets (name, scope_type, scope_id) SELECT 'public-preset', 'global', id FROM public.global_entities WHERE name = 'public' RETURNING id)
		INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) SELECT id, 'container_registry', 1 FROM p`)
	exec(t, db, `WITH p AS (INSERT INTO public.role_presets (name, scope_type, scope_id) SELECT 'global-preset', 'global', id FROM public.global_entities WHERE name = 'global' RETURNING id)
		INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) SELECT id, 'container_registry', 1 FROM p`)
	mustUpThrough(t, db, "container_registry_split")
	if got := stringsOf(t, db, `SELECT r.name FROM public.permissions p JOIN public.roles r ON r.id = p.role_id
		WHERE p.entity_type = 'container_registry_namespace' ORDER BY 1`); !slices.Equal(got, []string{"global-role"}) {
		t.Errorf("roles with a namespace permission = %v, want only global-role", got)
	}
	if got := stringsOf(t, db, `SELECT r.name FROM public.role_permission_presets p JOIN public.role_presets r ON r.id = p.role_preset_id
		WHERE p.entity_type = 'container_registry_namespace' ORDER BY 1`); !slices.Equal(got, []string{"global-preset"}) {
		t.Errorf("presets with a namespace permission = %v, want only global-preset", got)
	}
	if n := count(t, db, `SELECT count(*) FROM public.entity_memberships m
		JOIN public.virtual_entities g ON g.id = m.virtual_entity_id JOIN public.global_entities ge ON ge.id = g.entity_id AND ge.name = 'public'
		JOIN public.virtual_entities r ON r.id = m.member_entity_id WHERE r.entity_type = 'container_registry_namespace'`); n != 1 {
		t.Errorf("public edges of the namespace = %d, want 1: the image read depends on it", n)
	}
}

// An access key over the size of the credential settings stops the migration with the name of the
// registry and without the secret key.
func TestMigration0029AnAccessKeyOverTheSizeOfTheCredentialSettingsStopsTheMigrationWithoutTheSecret(t *testing.T) {
	t.Parallel()
	db := beforeRegistrySplit(t)
	insertMainRegistry(t, db, mainRegistry{name: "wide", typ: "ecr", url: "https://r.example.com", project: ptr("a"),
		extra: ptr(`{"access_key": "` + strings.Repeat("k", 9000) + `", "secret_access_key": "TOP-SECRET"}`)})
	err := upThrough(t, db, "container_registry_split")
	if err == nil {
		t.Fatal("the migration passed")
	}
	if !strings.Contains(err.Error(), "wide") || !strings.Contains(err.Error(), "8192") {
		t.Errorf("error = %.300s, want the registry and the limit", err)
	}
	if strings.Contains(err.Error(), "TOP-SECRET") || strings.Contains(err.Error(), "kkkkkkkk") {
		t.Error("the error holds the access key or the secret")
	}
}

// A row that points at a registry node by a foreign key that cannot be deferred stops the migration
// with the table and the number of rows.
func TestMigration0029ARowThatPointsAtARegistryNodeByAnUndeferrableKeyStopsTheMigration(t *testing.T) {
	t.Parallel()
	db := beforeRegistrySplit(t)
	id := insertMainRegistry(t, db, mainRegistry{name: "r", typ: "docker", url: "https://r.example.com", project: ptr("a")})
	exec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('container_registry', $1)`, id)
	exec(t, db, `CREATE TABLE public.registry_pointers (entity_type varchar(32) NOT NULL, entity_id uuid NOT NULL,
		CONSTRAINT fk_registry_pointers FOREIGN KEY (entity_type, entity_id) REFERENCES public.virtual_entities(entity_type, entity_id))`)
	exec(t, db, `INSERT INTO public.registry_pointers VALUES ('container_registry', $1)`, id)
	wantFailure(t, db, "registry_pointers", "1 rows")
}

// An accepted share keeps its recipient, its cap and the edge that the acceptance made, now on the
// namespace.
func TestMigration0029AnAcceptedShareOfARegistryKeepsItsEdgeAndCap(t *testing.T) {
	t.Parallel()
	db := beforeRegistrySplit(t)
	id := insertMainRegistry(t, db, mainRegistry{name: "r", typ: "docker", url: "https://r.example.com", project: ptr("a")})
	exec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('container_registry', $1)`, id)
	exec(t, db, `INSERT INTO public.domains (name, state) VALUES ('d', 'ready')`)
	exec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) SELECT 'domain', id FROM public.domains`)
	exec(t, db, `INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
		SELECT d.id, r.id, true FROM public.virtual_entities d, public.virtual_entities r
		WHERE d.entity_type = 'domain' AND r.entity_type = 'container_registry'`)
	exec(t, db, `INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
		SELECT r.id, d.id, 1 FROM public.virtual_entities d, public.virtual_entities r
		WHERE d.entity_type = 'domain' AND r.entity_type = 'container_registry'`)
	exec(t, db, `INSERT INTO public.entity_shares (recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, permission_cap, status)
		SELECT 'domain', id, 'container_registry', $1, 1, 'accepted' FROM public.domains`, id)
	mustUpThrough(t, db, "container_registry_split")
	if got := stringsOf(t, db, `SELECT recipient_entity_type || ' ' || target_entity_type || ' ' || permission_cap || ' ' || status FROM public.entity_shares`); !slices.Equal(got,
		[]string{"domain container_registry_namespace 1 accepted"}) {
		t.Errorf("share = %v", got)
	}
	if n := count(t, db, `SELECT count(*) FROM public.entity_memberships m
		JOIN public.virtual_entities d ON d.id = m.virtual_entity_id AND d.entity_type = 'domain'
		JOIN public.virtual_entities r ON r.id = m.member_entity_id AND r.entity_type = 'container_registry_namespace' AND r.entity_id = '`+id+`'
		WHERE m.capped`); n != 1 {
		t.Errorf("capped edges of the share = %d, want 1", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.scope_bindings b
		JOIN public.virtual_entities r ON r.id = b.virtual_entity_id AND r.entity_type = 'container_registry_namespace' AND r.entity_id = '`+id+`'
		WHERE b.permission_cap = 1`); n != 1 {
		t.Errorf("scope bindings with the cap of the share = %d, want 1", n)
	}
}

// An ecr row of main reads both its username and password and the AWS keys of extra. The
// template keys access_token and secret_access_token are read by no code of main.
func TestMigration0029AnEcrRowKeepsItsPasswordAndItsAwsKeysAndDropsTheTemplateTokens(t *testing.T) {
	t.Parallel()
	db, ids := migrateRows(t, []mainRegistry{
		{name: "public.ecr.aws", typ: "ecr", url: "https://public.ecr.aws", project: ptr("alias"), username: ptr("AWS"), password: ptr("pw"),
			extra: ptr(`{"access_token": "T", "secret_access_token": "S", "region": "us-east-1"}`)},
		{name: "both", typ: "ecr", url: "https://1234.dkr.ecr.ap-northeast-2.amazonaws.com", project: ptr("repo"), username: ptr("AWS"), password: ptr("pw2"),
			extra: ptr(`{"access_key": "AK", "secret_access_key": "SK"}`)},
	})
	n := readNamespace(t, db, ids["public.ecr.aws/alias"])
	got := credentialsOf(t, db, n.registryID)
	if len(got) != 1 || got[0].typ != "basic" || !jsonEqual(t, got[0].settings, `{"username": "AWS"}`) || !jsonEqual(t, got[0].secret, `{"password": "pw"}`) {
		t.Fatalf("credentials of the template shape = %+v, want one basic login", got)
	}
	if !jsonEqual(t, n.serverSettings, `{"region": "us-east-1"}`) {
		t.Errorf("server settings = %s", n.serverSettings)
	}
	both := credentialsOf(t, db, readNamespace(t, db, ids["both/repo"]).registryID)
	types := make([]string, 0, len(both))
	for _, c := range both {
		types = append(types, c.typ)
		if !slices.Equal(c.namespaces, []string{ids["both/repo"]}) {
			t.Errorf("the credential %s reaches %v", c.typ, c.namespaces)
		}
	}
	slices.Sort(types)
	if !slices.Equal(types, []string{"aws_key", "basic"}) {
		t.Errorf("credential types = %v, want aws_key and basic", types)
	}
}

// The seed template of a local registry names the namespace stable.
func TestMigration0029ALocalRegistryKeepsItsNamespaceAndHasNoCredential(t *testing.T) {
	t.Parallel()
	db, ids := migrateRows(t, []mainRegistry{
		{name: "local", typ: "local", url: "http://localhost", project: ptr("stable")},
	})
	n := readNamespace(t, db, ids["local/stable"])
	if n.namespace != "stable" || n.serverType != "local" {
		t.Errorf("row = %+v, want the namespace stable of a local server", n)
	}
	if got := credentialsOf(t, db, n.registryID); len(got) != 0 {
		t.Errorf("credentials = %+v, want none", got)
	}
}
