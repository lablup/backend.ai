package workerscan_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func tail() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

// fixture is a scan, its namespace and the target of its server.
type fixture struct {
	scan, namespace uuid.UUID
	registryName    string
	server          registryclient.Target
}

// provisionNode makes the permission graph node of the namespace, as its creation does.
func provisionNode(t *testing.T, pool *pgxpool.Pool, id entity.ContainerRegistryNamespaceID) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, id.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// newScan inserts a ready server whose registry_name differs from the host of its URL and namespace and a pending scan of the whole namespace.
func newScan(t *testing.T, pool *pgxpool.Pool) fixture {
	t.Helper()
	host := "cr" + tail() + ".example.com"
	name := "reg-" + tail()
	var registry uuid.UUID
	if err := pool.QueryRow(t.Context(),
		`INSERT INTO container_registries (registry_name, url, type, settings, ssl_verify) VALUES ($1, $2, 'harbor2', '{}', true) RETURNING id`,
		name, "https://"+host).Scan(&registry); err != nil {
		t.Fatal(err)
	}
	var namespace, scan uuid.UUID
	if err := pool.QueryRow(t.Context(),
		`INSERT INTO container_registry_namespaces (registry_id, namespace, settings, is_global) VALUES ($1, 'library', '{}', true) RETURNING id`,
		registry).Scan(&namespace); err != nil {
		t.Fatal(err)
	}
	provisionNode(t, pool, entity.NewID[entity.ContainerRegistryNamespaceKind](namespace))
	if err := pool.QueryRow(t.Context(),
		`INSERT INTO container_registry_namespace_scans (namespace_id, desired_state, state) VALUES ($1, 'succeeded', 'pending') RETURNING id`,
		namespace).Scan(&scan); err != nil {
		t.Fatal(err)
	}
	return fixture{scan: scan, namespace: namespace, registryName: name, server: registryclient.Target{Type: "harbor2", URL: "https://" + host, Namespace: "library"}}
}
func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}
