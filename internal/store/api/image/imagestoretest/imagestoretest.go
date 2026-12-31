// Package imagestoretest builds the image store on a test database for the tests of the store
// and of the worker store. The gate is the real one unless a PermissionReader is given. The
// audit record is dropped.
package imagestoretest

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	imagestore "github.com/lablup/backend.ai/internal/store/api/image"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// dropWake drops the wake-up notification.
type dropWake struct{}

func (dropWake) Notify(entity.Type) {}

// Env is an image store on a test database with the contexts of two callers.
type Env struct {
	Pool  *pgxpool.Pool
	Store *imagestore.Store
	// Admin is a context of a superadmin and User a context of a user with no permission.
	Admin context.Context
	User  context.Context
}

// New builds the store on pool, which dbtest.New returns, with the real permission reader.
func New(t *testing.T, pool *pgxpool.Pool) *Env {
	t.Helper()
	return NewWithReader(t, pool, rbacstore.NewReader())
}

// NewWithReader is New with the reader the gate decides by.
func NewWithReader(t *testing.T, pool *pgxpool.Pool, reader rbacstore.PermissionReader) *Env {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := imagestore.New(imagestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(reader, singletons), Audit: dropAudit{}, Positions: writepos.New()},
		History:  history.New(),
		Wakeup:   dropWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &Env{Pool: pool, Store: store, Admin: UserContext(rbac.Superadmin), User: UserContext(rbac.User)}
}

// UserContext returns a context of a request by a new user with the system role.
func UserContext(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// Namespace makes a container registry namespace on a new registry and returns its id.
func (e *Env) Namespace(t *testing.T, name string) entity.ContainerRegistryNamespaceID {
	t.Helper()
	var id uuid.UUID
	err := e.Pool.QueryRow(t.Context(),
		`WITH s AS (INSERT INTO container_registries (registry_name, url, type) VALUES ($1, $2, 'docker') RETURNING id) INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM s RETURNING id`,
		name, "https://"+name+".example.com").Scan(&id)
	if err != nil {
		t.Fatalf("namespace %s: %v", name, err)
	}
	return entity.NewID[entity.ContainerRegistryNamespaceKind](id)
}

// Image makes a ready image in the namespace, as a scan would: its labels are the given JSON
// object. The image is a compute image of the architecture x86_64.
func (e *Env) Image(t *testing.T, ns entity.ContainerRegistryNamespaceID, name, labels string) entity.ImageID {
	t.Helper()
	var id uuid.UUID
	err := e.Pool.QueryRow(t.Context(), `INSERT INTO images
		(name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		VALUES ($1, 'registry.example.com', 'lib', $1, 'latest', $2, 'x86_64', repeat('a', 72), 1, 'COMPUTE', $3::json)
		RETURNING id`, name, ns.UUID(), labels).Scan(&id)
	if err != nil {
		t.Fatalf("image %s: %v", name, err)
	}
	return entity.NewID[entity.ImageKind](id)
}
