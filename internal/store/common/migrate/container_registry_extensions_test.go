package migrate_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// mainRegistry is a container_registries row as main wrote it. A nil value is NULL.
type mainRegistry struct {
	name, typ, url              string
	project, username, password *string
	extra                       *string
	wantNamespace               *string
	wantSettings                string
	wantCredential              *wantCredential
	wantHash                    string // the plaintext the stored hash must verify; empty for none
	skipValidate                bool
}

type wantCredential struct{ typ, principal, secret string }

func s(v string) *string { return &v }

func insertMainRegistry(t *testing.T, db *sql.DB, r mainRegistry) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `INSERT INTO public.container_registries
		(url, registry_name, type, project, username, password, ssl_verify, extra)
		VALUES ($1, $2, $3, $4, $5, $6, true, $7::json)`,
		r.url, r.name, r.typ, r.project, r.username, r.password, r.extra)
	if err != nil {
		t.Fatalf("insert %s: %v", r.name, err)
	}
}

func mainRows() []mainRegistry {
	return []mainRegistry{
		{
			name: "docker-private", typ: "docker", url: "https://reg.example.com", project: s("lib"), username: s("u1"), password: s("p1"),
			wantNamespace: s("lib"), wantSettings: `{}`, wantCredential: &wantCredential{"basic", "u1", "p1"},
		},
		{
			name: "hub-null-project", typ: "docker", url: "https://registry-1.docker.io", username: s("hubuser"), password: s("tok"),
			wantNamespace: s("hubuser"), wantSettings: `{}`, wantCredential: &wantCredential{"basic", "hubuser", "tok"},
		},
		{
			name: "hub-empty-project", typ: "docker", url: "https://hub.docker.io:443/v2", project: s(""), username: s("hubuser2"),
			wantNamespace: s("hubuser2"), wantSettings: `{}`,
		},
		{
			name: "hub-with-project", typ: "docker", url: "https://registry-1.docker.io", project: s("team"), username: s("hubuser3"), password: s("t"),
			wantNamespace: s("team"), wantSettings: `{}`, wantCredential: &wantCredential{"basic", "hubuser3", "t"},
		},
		{
			name: "private-empty-project", typ: "docker", url: "https://reg.example.com", project: s(""), username: s("someone"),
			wantNamespace: nil, wantSettings: `{}`, skipValidate: true,
		},
		{
			name: "not-hub-lookalike", typ: "docker", url: "https://notdocker.io", project: s("x"), username: s("someone"),
			wantNamespace: s("x"), wantSettings: `{}`,
		},
		{
			name: "harbor2", typ: "harbor2", url: "https://harbor.example.com", project: s("proj"), username: s("admin"), password: s("pw"),
			extra:         s(`{"webhook_auth_header": "Bearer abc"}`),
			wantNamespace: s("proj"), wantSettings: `{}`, wantCredential: &wantCredential{"basic", "admin", "pw"}, wantHash: "Bearer abc",
		},
		{
			name: "harbor-anonymous", typ: "harbor", url: "https://harbor1.example.com", project: s("pub"),
			wantNamespace: s("pub"), wantSettings: `{}`,
		},
		{
			name: "harbor-username-only", typ: "harbor", url: "https://harbor1.example.com", project: s("other"), username: s("x"),
			wantNamespace: s("other"), wantSettings: `{}`,
		},
		{
			name: "github", typ: "github", url: "https://ghcr.io", project: s("octo"), username: s("me"), password: s("ghp_x"),
			extra:         s(`{"entity_type": "orgs"}`),
			wantNamespace: s("octo"), wantSettings: `{"owner_kind": "orgs"}`, wantCredential: &wantCredential{"token", "me", "ghp_x"},
		},
		{
			name: "gitlab", typ: "gitlab", url: "https://registry.gitlab.example.com", project: s("g/p"), password: s("glpat"),
			extra:         s(`{"api_endpoint": "https://gl.example.com"}`),
			wantNamespace: s("g/p"), wantSettings: `{"api_endpoint": "https://gl.example.com"}`, wantCredential: &wantCredential{"token", "", "glpat"},
		},
		{
			name: "ecr", typ: "ecr", url: "https://1234.dkr.ecr.ap-northeast-2.amazonaws.com", project: s("repo"),
			extra:         s(`{"access_key": "AK", "secret_access_key": "SK", "region": "ap-northeast-2"}`),
			wantNamespace: s("repo"), wantSettings: `{"region": "ap-northeast-2"}`, wantCredential: &wantCredential{"aws_key", "AK", "SK"},
		},
		{
			name: "ecr-public", typ: "ecr-public", url: "https://public.ecr.aws", project: s("alias"),
			extra:         s(`{"region": "us-east-1"}`),
			wantNamespace: s("alias"), wantSettings: `{"region": "us-east-1"}`,
		},
		{
			name: "local", typ: "local", url: "http://localhost:5000",
			wantNamespace: nil, wantSettings: `{}`,
		},
		{
			// main does not use the login of a local registry.
			name: "local-with-login", typ: "local", url: "http://localhost:5001", username: s("u"), password: s("w"),
			wantNamespace: nil, wantSettings: `{}`,
		},
		{
			name: "ocp", typ: "ocp", url: "https://ocp.example.com", project: s("p"), username: s("u"), password: s("w"),
			wantNamespace: s("p"), wantSettings: `{}`, wantCredential: &wantCredential{"basic", "u", "w"},
		},
		{
			// Keys that main does not read for the type are dropped.
			name: "stale-keys", typ: "docker", url: "https://reg2.example.com", project: s("a"),
			extra:         s(`{"region": "x", "access_key": "y", "secret_access_key": "z", "entity_type": "users", "api_endpoint": "u", "webhook_auth_header": "h"}`),
			wantNamespace: s("a"), wantSettings: `{}`,
		},
		{
			name: "null-extra-values", typ: "docker", url: "https://reg3.example.com", project: s("b"),
			extra:         s(`{"anything": null, "region": null}`),
			wantNamespace: s("b"), wantSettings: `{}`,
		},
		{
			name: "json-null-extra", typ: "docker", url: "https://reg4.example.com", project: s("c"),
			extra:         s(`null`),
			wantNamespace: s("c"), wantSettings: `{}`,
		},
		{
			// A github row without entity_type was unusable in main and stays so: settings {}.
			name: "github-without-entity-type", typ: "github", url: "https://ghcr.io", project: s("nokind"),
			wantNamespace: s("nokind"), wantSettings: `{}`, skipValidate: true,
		},
	}
}

func TestMainRowsMoveToTheEntityExtensionColumns(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.UpFS(ctx, db, before(t, "0012")); err != nil {
		t.Fatal(err)
	}
	rows := mainRows()
	for _, r := range rows {
		insertMainRegistry(t, db, r)
	}
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	reg := entityext.NewRegistry[containerregistry.Spec](containerregistry.Kind)
	if err := containerregistry.Register(reg); err != nil {
		t.Fatal(err)
	}
	for _, w := range rows {
		t.Run(w.name, func(t *testing.T) {
			var (
				typ, url         string
				ns               sql.NullString
				settings         []byte
				credID           sql.NullString
				ctype, principal sql.NullString
				secretValue      sql.NullString
				hash             []byte
			)
			err := db.QueryRowContext(ctx, `SELECT r.type, r.url, r.namespace, r.settings, r.credential_id, c.type, c.principal, c.secret, r.webhook_secret_hash
				FROM public.container_registries r LEFT JOIN public.credentials c ON c.id = r.credential_id
				WHERE r.registry_name = $1`, w.name).
				Scan(&typ, &url, &ns, &settings, &credID, &ctype, &principal, &secretValue, &hash)
			if err != nil {
				t.Fatal(err)
			}
			if typ != w.typ {
				t.Errorf("type = %s, want %s", typ, w.typ)
			}
			if (w.wantNamespace == nil) == ns.Valid || (w.wantNamespace != nil && ns.String != *w.wantNamespace) {
				t.Errorf("namespace = %v, want %v", ns, deref(w.wantNamespace))
			}
			if !jsonEqual(t, settings, w.wantSettings) {
				t.Errorf("settings = %s, want %s", settings, w.wantSettings)
			}
			switch {
			case w.wantCredential == nil && credID.Valid:
				t.Errorf("has a credential %s/%s, want anonymous", ctype.String, principal.String)
			case w.wantCredential != nil && !credID.Valid:
				t.Error("has no credential")
			case w.wantCredential != nil:
				got := wantCredential{ctype.String, principal.String, secretValue.String}
				if got != *w.wantCredential {
					t.Errorf("credential = %+v, want %+v", got, *w.wantCredential)
				}
			}
			if w.wantHash == "" && hash != nil {
				t.Errorf("webhook hash = %x, want none", hash)
			}
			if w.wantHash != "" && !containerregistry.VerifyWebhook(hash, w.wantHash) {
				t.Errorf("webhook hash %x does not verify %q", hash, w.wantHash)
			}
			if w.skipValidate {
				return
			}
			// The row passes the checks of a write of its entity extension: a shape change is
			// a DB test that decodes every row.
			in := containerregistry.Input{Type: entityext.Name(typ), URL: url, Settings: settings}
			if ns.Valid {
				in.Namespace = &ns.String
			}
			in.Credential = containerregistry.CredentialType(ctype.String)
			if _, err := containerregistry.Validate(reg, errcode.Update, in); err != nil {
				t.Errorf("the migrated row fails the checks of its entity extension: %v", err)
			}
		})
	}
	if n := count(t, db, `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public'
		AND table_name = 'container_registries' AND column_name IN ('username', 'password', 'extra', 'project')`); n != 0 {
		t.Errorf("%d old columns are still there", n)
	}
	// 9 of the rows have a login; the credentials are exactly those.
	want := 0
	for _, r := range rows {
		if r.wantCredential != nil {
			want++
		}
	}
	if got := count(t, db, `SELECT count(*) FROM public.credentials`); got != want {
		t.Errorf("credentials = %d, want %d", got, want)
	}
}

func deref(p *string) string {
	if p == nil {
		return "<null>"
	}
	return *p
}

func jsonEqual(t *testing.T, got []byte, want string) bool {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(got, &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}

func TestMigratedSecretsOpenAsLegacyPlaintextAndNewOnesAreEncrypted(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.UpFS(ctx, db, before(t, "0012")); err != nil {
		t.Fatal(err)
	}
	insertMainRegistry(t, db, mainRegistry{name: "old", typ: "docker", url: "https://r.example.com", project: s("a"), username: s("u"), password: s("plain:pw")})
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	p, err := secret.NewConfigProvider(secret.ConfigProviderOptions{
		ActiveKeyID: "v1", Keys: map[string]string{"v1": "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="},
	})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := secret.NewPool([]secret.KeyProvider{p}, secret.ProviderConfig)
	if err != nil {
		t.Fatal(err)
	}

	col, err := secretcol.New(pool, schema.CredentialsSecret)
	if err != nil {
		t.Fatal(err)
	}

	var migrated string
	if err := db.QueryRowContext(ctx, `SELECT secret FROM public.credentials`).Scan(&migrated); err != nil {
		t.Fatal(err)
	}
	if got, err := col.Decrypt(ctx, migrated); err != nil || got != "plain:pw" {
		t.Fatalf("migrated secret opens as %q, %v", got, err)
	}

	sealed, err := col.Encrypt(ctx, "new-secret")
	if err != nil {
		t.Fatal(err)
	}
	var id string
	if err := db.QueryRowContext(ctx, `INSERT INTO public.credentials (type, principal, secret) VALUES ('basic', 'me', $1) RETURNING id`, sealed).Scan(&id); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := db.QueryRowContext(ctx, `SELECT secret FROM public.credentials WHERE id = $1`, id).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stored, "bai-enc:1:config:v1:") || strings.Contains(stored, "new-secret") {
		t.Fatalf("stored = %q", stored)
	}
	if got, err := col.Decrypt(ctx, stored); err != nil || got != "new-secret" {
		t.Fatalf("read back %q, %v", got, err)
	}
}

func TestWebhookSecretIsStoredOnlyAsAHash(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	ws, err := containerregistry.NewWebhookSecret()
	if err != nil {
		t.Fatal(err)
	}
	var id string
	err = db.QueryRowContext(ctx, `INSERT INTO public.container_registries (url, registry_name, type, namespace, webhook_secret_hash)
		VALUES ('https://h', 'h', 'harbor2', 'p', $1) RETURNING id`, ws.Hash()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	var hash []byte
	if err := db.QueryRowContext(ctx, `SELECT webhook_secret_hash FROM public.container_registries WHERE id = $1`, id).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !containerregistry.VerifyWebhook(hash, ws.Plain()) || containerregistry.VerifyWebhook(hash, ws.Plain()+"x") {
		t.Error("the stored hash does not verify the secret and only the secret")
	}
	// No column holds the plain value.
	if n := count(t, db, fmt.Sprintf(`SELECT count(*) FROM public.container_registries WHERE position(%s in convert_from(webhook_secret_hash, 'LATIN1')) > 0`, "'"+ws.Plain()+"'")); n != 0 {
		t.Error("the plain value is in the row")
	}
}

func runFailing(t *testing.T, rows []mainRegistry, want ...string) {
	t.Helper()
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.UpFS(ctx, db, before(t, "0012")); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		insertMainRegistry(t, db, r)
	}
	err := migrate.Up(ctx, db)
	if err == nil {
		t.Fatal("the migration passed")
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q does not say %q", err, w)
		}
	}
	assertNothingApplied(ctx, t, db)
}

func assertNothingApplied(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()
	if n := count(t, db, `SELECT count(*) FROM public.goose_db_version WHERE version_id = 12 AND is_applied`); n != 0 {
		t.Error("0012 is recorded as applied")
	}
	if n := count(t, db, `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public'
		AND table_name = 'container_registries' AND column_name IN ('username', 'password', 'extra', 'project')`); n != 4 {
		t.Errorf("the old columns are %d of 4: the failed migration left changes", n)
	}
	if n := count(t, db, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'credentials'`); n != 0 {
		t.Error("the credentials table is left behind")
	}
}

func TestAnUnknownExtraKeyFailsTheMigrationNamingIt(t *testing.T) {
	runFailing(t, []mainRegistry{
		{name: "ok", typ: "docker", url: "https://a.example.com", project: s("a")},
		{name: "bad-one", typ: "harbor2", url: "https://b.example.com", project: s("b"), extra: s(`{"region": "x", "webhook_url": "https://hook"}`)},
	}, "webhook_url", "bad-one")
}

func TestAnExtraThatIsNotAnObjectFailsTheMigration(t *testing.T) {
	runFailing(t, []mainRegistry{
		{name: "array-extra", typ: "docker", url: "https://a.example.com", project: s("a"), extra: s(`["region"]`)},
	}, "array-extra", "not a JSON object")
}

func TestAnExtraValueThatIsNotAStringFailsTheMigration(t *testing.T) {
	runFailing(t, []mainRegistry{
		{name: "number-region", typ: "ecr", url: "https://a.example.com", project: s("a"), extra: s(`{"region": 5}`)},
	}, "number-region", "region", "not a string")
}

func TestAnEcrRowWithOnlyOneOfTheKeysFailsTheMigration(t *testing.T) {
	runFailing(t, []mainRegistry{
		{name: "half-key", typ: "ecr", url: "https://a.example.com", project: s("a"), extra: s(`{"access_key": "AK"}`)},
	}, "half-key", "access_key", "secret_access_key")
}

func TestDuplicateNameAndNamespaceFailTheMigrationListingThem(t *testing.T) {
	runFailing(t, []mainRegistry{
		{name: "dup", typ: "docker", url: "https://a.example.com", project: s("x")},
		{name: "dup", typ: "harbor", url: "https://b.example.com", project: s("x")},
		{name: "same-name-other-ns", typ: "docker", url: "https://c.example.com", project: s("x")},
		{name: "same-name-other-ns", typ: "docker", url: "https://d.example.com", project: s("y")},
		{name: "twice-none-a", typ: "local", url: "http://e"},
		{name: "twice-none-a", typ: "local", url: "http://f"},
	}, "dup / x (2 registries)", "twice-none-a / <none> (2 registries)")
}

func TestDuplicatesThatAppearOnlyAfterTheNamespaceMovesAreFound(t *testing.T) {
	// An empty project becomes NULL, and a Docker Hub row takes its username: both can collide.
	runFailing(t, []mainRegistry{
		{name: "hub", typ: "docker", url: "https://registry-1.docker.io", username: s("same")},
		{name: "hub", typ: "docker", url: "https://hub.docker.io", project: s("same")},
		{name: "empty-and-null", typ: "docker", url: "https://a.example.com", project: s("")},
		{name: "empty-and-null", typ: "docker", url: "https://b.example.com"},
	}, "hub / same", "empty-and-null / <none>")
}

func TestRegistryEntityExtensionConstraints(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	var credID string
	if err := db.QueryRowContext(ctx, `INSERT INTO public.credentials (type, principal, secret) VALUES ('basic', 'u', 's') RETURNING id`).Scan(&credID); err != nil {
		t.Fatal(err)
	}
	insert := func(name, typ string, ns any, settings string, cred any, hash any) error {
		_, err := db.ExecContext(ctx, `INSERT INTO public.container_registries (url, registry_name, type, namespace, settings, credential_id, webhook_secret_hash)
			VALUES ('https://r', $1, $2, $3, $4::jsonb, $5, $6)`, name, typ, ns, settings, cred, hash)
		return err
	}
	bigSettings := `{"k": "` + strings.Repeat("x", 8190) + `"}`
	limitSettings := `{"k": "` + strings.Repeat("x", 8192-9) + `"}`
	cases := []struct {
		name string
		run  func() error
		code string
	}{
		{"settings object", func() error { return insert("a1", "docker", "n", `{"k": 1}`, nil, nil) }, ""},
		{"settings default is an empty object", func() error {
			_, err := db.ExecContext(ctx, `INSERT INTO public.container_registries (url, registry_name, type) VALUES ('u', 'defaulted', 'local')`)
			return err
		}, ""},
		{"settings array", func() error { return insert("a2", "docker", "n", `[]`, nil, nil) }, "ck_container_registries_settings_object"},
		{"settings string", func() error { return insert("a3", "docker", "n", `"x"`, nil, nil) }, "ck_container_registries_settings_object"},
		{"settings null", func() error { return insert("a4", "docker", "n", `null`, nil, nil) }, "ck_container_registries_settings_object"},
		{"settings at the limit", func() error { return insert("a5", "docker", "n", limitSettings, nil, nil) }, ""},
		{"settings over the limit", func() error { return insert("a6", "docker", "n", bigSettings, nil, nil) }, "ck_container_registries_settings_size"},
		{"credential in use", func() error { return insert("a7", "docker", "n", `{}`, credID, nil) }, ""},
		{"unknown credential", func() error {
			return insert("a8", "docker", "n", `{}`, "00000000-0000-7000-8000-000000000000", nil)
		}, "fk_container_registries_credential_id"},
		{"hash of 32 bytes", func() error { return insert("a9", "harbor2", "n", `{}`, nil, make([]byte, 32)) }, ""},
		{"hash of 31 bytes", func() error { return insert("b1", "harbor2", "n", `{}`, nil, make([]byte, 31)) }, "ck_container_registries_webhook_secret_hash"},
		{"no entity extension name", func() error {
			_, err := db.ExecContext(ctx, `INSERT INTO public.container_registries (url, registry_name) VALUES ('u', 'untyped')`)
			return err
		}, "null value in column \"type\""},
		{"same name and namespace", func() error { return insert("a1", "harbor", "n", `{}`, nil, nil) }, "uq_container_registries_registry_name_namespace"},
		{"same name, other namespace", func() error { return insert("a1", "docker", "other", `{}`, nil, nil) }, ""},
		{"same name, no namespace, twice (nulls are not distinct)", func() error {
			if err := insert("c1", "local", nil, `{}`, nil, nil); err != nil {
				return err
			}
			return insert("c1", "local", nil, `{}`, nil, nil)
		}, "uq_container_registries_registry_name_namespace"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.run()
			if c.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.code) {
				t.Fatalf("err = %v, want %s", err, c.code)
			}
		})
	}

	t.Run("a credential in use is not deleted", func(t *testing.T) {
		_, err := db.ExecContext(ctx, `DELETE FROM public.credentials WHERE id = $1`, credID)
		if err == nil || !strings.Contains(err.Error(), "fk_container_registries_credential_id") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("credential type", func(t *testing.T) {
		for typ, ok := range map[string]bool{"basic": true, "token": true, "aws_key": true, "oauth": false} {
			_, err := db.ExecContext(ctx, `INSERT INTO public.credentials (type, principal, secret) VALUES ($1, '', 's')`, typ)
			if (err == nil) != ok {
				t.Errorf("type %s: err = %v", typ, err)
			}
		}
	})
	t.Run("one GIN index on settings", func(t *testing.T) {
		var def string
		err := db.QueryRowContext(ctx, `SELECT indexdef FROM pg_indexes WHERE schemaname = 'public' AND tablename = 'container_registries' AND indexname = 'ix_container_registries_settings'`).Scan(&def)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(def, "USING gin (settings jsonb_path_ops)") {
			t.Errorf("indexdef = %s", def)
		}
		if n := count(t, db, `SELECT count(*) FROM pg_indexes WHERE schemaname = 'public' AND tablename = 'container_registries' AND indexdef LIKE '%settings%'`); n != 1 {
			t.Errorf("%d indexes on settings, want 1", n)
		}
	})
	t.Run("the limit is the Go limit", func(t *testing.T) {
		if entityext.MaxSettingsSize != 8192 {
			t.Fatalf("MaxSettingsSize = %d, the CHECK says 8192", entityext.MaxSettingsSize)
		}
	})
}

func TestAnEcrRowWithAUsernameOrPasswordFailsTheMigration(t *testing.T) {
	runFailing(t, []mainRegistry{
		{name: "ecr-password-only", typ: "ecr", url: "https://a.example.com", project: s("a"), username: s("AWS"), password: s("token")},
	}, "ecr-password-only", "username or a password")
	runFailing(t, []mainRegistry{
		{name: "ecr-pub-with-keys", typ: "ecr-public", url: "https://b.example.com", project: s("b"), password: s("token"),
			extra: s(`{"access_key": "AK", "secret_access_key": "SK"}`)},
	}, "ecr-pub-with-keys", "username or a password")
}

func TestALocalRowWithAProjectFailsTheMigration(t *testing.T) {
	runFailing(t, []mainRegistry{
		{name: "local-stable", typ: "local", url: "http://localhost:5000", project: s("stable")},
	}, "local-stable", "project")
}
