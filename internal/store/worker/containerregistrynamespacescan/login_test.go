package workerscan_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/secret"
	workerscan "github.com/lablup/backend.ai/internal/store/worker/containerregistrynamespacescan"
	scanmachine "github.com/lablup/backend.ai/internal/worker/machines/containerregistrynamespacescan"
)

func plainSecrets(t *testing.T) *secret.Pool {
	t.Helper()
	pool, err := secret.NewPool(nil, secret.ProviderPlain)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

// login is the user name of a credential and whether it reaches the namespace.
type login struct {
	user    string
	reaches bool
}

// credentialOf inserts a basic credential that serves the server of the namespace. It reaches
// the namespace when reaches is true.
func credentialOf(t *testing.T, pool *pgxpool.Pool, f fixture, who login) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(),
		`INSERT INTO credentials (name, type, settings, secret) VALUES ($1, 'basic', jsonb_build_object('username', $2::text), $3) RETURNING id`,
		"cred-"+tail(), who.user, `{"password":"pw-`+who.user+`"}`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO container_registry_credentials (credential_id, registry_id)
		SELECT $1, registry_id FROM container_registry_namespaces WHERE id = $2`, id, f.namespace)
	if who.reaches {
		exec(t, pool, `INSERT INTO container_registry_credential_namespaces (credential_id, namespace_id) VALUES ($1, $2)`, id, f.namespace)
	}
	return id
}

func TestTargetsCarryTheLoginOfTheNamespace(t *testing.T) {
	pool := dbtest.New(t)
	f := newScan(t, pool)
	exec(t, pool, `UPDATE container_registry_namespace_scans SET state = 'running' WHERE id = $1`, f.scan)
	store, err := workerscan.New(pool, plainSecrets(t))
	if err != nil {
		t.Fatal(err)
	}
	current := func() registryclient.Credential {
		t.Helper()
		targets, err := store.Targets(t.Context(), []scanmachine.ID{entity.NewFieldID[entity.ContainerRegistryNamespaceScanKind](f.scan)})
		if err != nil || len(targets) != 1 {
			t.Fatalf("targets = %+v, err = %v", targets, err)
		}
		return targets[0].Server.Credential
	}
	if c := current(); !c.IsZero() {
		t.Fatalf("a namespace no credential serves has the login %v", c)
	}
	serving := credentialOf(t, pool, f, login{user: "serving"})
	if c := current(); c.Username != "serving" || c.Secret != "pw-serving" || c.Kind != registryclient.KindBasic {
		t.Fatalf("login = %+v, want the credential that serves the server", c)
	}
	credentialOf(t, pool, f, login{user: "reaching", reaches: true})
	if c := current(); c.Username != "reaching" {
		t.Fatalf("login = %+v, want the credential that reaches the namespace first", c)
	}
	exec(t, pool, `UPDATE credentials SET state = 'purging', desired_state = 'purged'
		WHERE id IN (SELECT credential_id FROM container_registry_credential_namespaces WHERE namespace_id = $1)`, f.namespace)
	if c := current(); c.Username != "serving" {
		t.Fatalf("login = %+v, want the credential whose purge is not requested (%s)", c, serving)
	}
}
