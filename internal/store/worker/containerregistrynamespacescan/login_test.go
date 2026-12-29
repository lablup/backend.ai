package workerscan_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	workerscan "github.com/lablup/backend.ai/internal/store/worker/containerregistrynamespacescan"
	scanstoretest "github.com/lablup/backend.ai/internal/store/worker/containerregistrynamespacescan/containerregistrynamespacescanstoretest"
)

// login is the user name of a credential and whether it reaches the namespace.
type login struct {
	user    string
	reaches bool
}

// credentialOf inserts a basic credential that serves the server of the namespace. It reaches
// the namespace when reaches is true.
func credentialOf(t *testing.T, pool *pgxpool.Pool, f scanstoretest.Fixture, who login) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(),
		`INSERT INTO credentials (name, type, settings, secret) VALUES ($1, 'basic', jsonb_build_object('username', $2::text), $3) RETURNING id`,
		"cred-"+scanstoretest.Tail(), who.user, `{"password":"pw-`+who.user+`"}`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	scanstoretest.Exec(t, pool, `INSERT INTO container_registry_credentials (credential_id, registry_id)
		SELECT @id, registry_id FROM container_registry_namespaces WHERE id = @namespace`,
		pgx.NamedArgs{"id": id, "namespace": f.Namespace})
	if who.reaches {
		scanstoretest.Exec(t, pool, `INSERT INTO container_registry_credential_namespaces (credential_id, namespace_id) VALUES (@id, @namespace)`,
			pgx.NamedArgs{"id": id, "namespace": f.Namespace})
	}
	return id
}

func TestTargetsCarryTheLoginOfTheNamespace(t *testing.T) {
	pool := dbtest.New(t)
	f := scanstoretest.New(t, pool)
	scanstoretest.Exec(t, pool, `UPDATE container_registry_namespace_scans SET state = 'running' WHERE id = @scan`, pgx.NamedArgs{"scan": f.Scan})
	store, err := workerscan.New(pool, scanstoretest.Secrets(t))
	if err != nil {
		t.Fatal(err)
	}
	current := func() registryclient.Credential {
		t.Helper()
		targets, err := store.Targets(t.Context(), []entity.ContainerRegistryNamespaceScanID{entity.NewFieldID[entity.ContainerRegistryNamespaceScanKind](f.Scan)})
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
	scanstoretest.Exec(t, pool, `UPDATE credentials SET state = 'purging', desired_state = 'purged'
		WHERE id IN (SELECT credential_id FROM container_registry_credential_namespaces WHERE namespace_id = @namespace)`, pgx.NamedArgs{"namespace": f.Namespace})
	if c := current(); c.Username != "serving" {
		t.Fatalf("login = %+v, want the credential whose purge is not requested (%s)", c, serving)
	}
}
