package workercontainerregistry_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workercontainerregistry "github.com/lablup/backend.ai/internal/store/worker/containerregistry"
)

const (
	limit = 10
	hour  = time.Hour
)

func TestARegistryWhosePurgeIsRequestedIsPurgedAfterItsNamespaces(t *testing.T) {
	pool := dbtest.New(t)
	wake, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := workercontainerregistry.New(pool, wake)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	var gone, keep uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO container_registries (registry_name, url, type, desired_state) VALUES ('gone', 'https://gone', 'docker', 'purged') RETURNING id`).Scan(&gone); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO container_registries (registry_name, url, type) VALUES ('keep', 'https://keep', 'docker') RETURNING id`).Scan(&keep); err != nil {
		t.Fatal(err)
	}
	var ns uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO container_registry_namespaces (registry_id, namespace) VALUES ($1, 'lib') RETURNING id`, gone).Scan(&ns); err != nil {
		t.Fatal(err)
	}
	id := entity.NewID[entity.ContainerRegistryKind](gone)
	other := entity.NewID[entity.ContainerRegistryKind](keep)

	cands, err := store.BeginPurgeCandidates(ctx, hour, hour, limit)
	if err != nil || !slices.Equal(cands, []entity.ContainerRegistryID{id}) {
		t.Fatalf("BeginPurgeCandidates = %v, %v, want the registry", cands, err)
	}
	moved, err := store.BeginPurge(ctx, []entity.ContainerRegistryID{id, other})
	if err != nil || !slices.Equal(moved, []entity.ContainerRegistryID{id}) {
		t.Fatalf("BeginPurge = %v, %v, want only the requested registry", moved, err)
	}
	rows, err := store.Current(ctx, []entity.ContainerRegistryID{id})
	if err != nil || len(rows) != 1 || rows[0].State != lifecycle.StatePurging {
		t.Fatalf("current = %+v, %v, want purging", rows, err)
	}

	cands, err = store.PurgeCandidates(ctx, hour, hour, limit)
	if err != nil || len(cands) != 0 {
		t.Fatalf("PurgeCandidates = %v, %v, want none while a namespace remains", cands, err)
	}
	res, err := store.Purge(ctx, []entity.ContainerRegistryID{id})
	if err != nil || len(res.Purged) != 0 || !slices.Equal(res.WithChildren, []entity.ContainerRegistryID{id}) {
		t.Fatalf("Purge = %+v, %v, want the registry left with its namespace", res, err)
	}

	cands, err = store.RequestChildrenCandidates(ctx, hour, hour, limit)
	if err != nil || !slices.Equal(cands, []entity.ContainerRegistryID{id}) {
		t.Fatalf("RequestChildrenCandidates = %v, %v, want the registry", cands, err)
	}
	changed, err := store.RequestChildren(ctx, []entity.ContainerRegistryID{id})
	if err != nil || !slices.Equal(changed, []entity.ContainerRegistryID{id}) {
		t.Fatalf("RequestChildren = %v, %v, want the registry", changed, err)
	}
	var desired string
	if err := pool.QueryRow(ctx, `SELECT desired_state FROM container_registry_namespaces WHERE id = $1`, ns).Scan(&desired); err != nil || desired != "purged" {
		t.Fatalf("namespace desired_state = %q, %v, want purged", desired, err)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM container_registry_namespaces WHERE id = $1`, ns); err != nil {
		t.Fatal(err)
	}
	res, err = store.Purge(ctx, []entity.ContainerRegistryID{id, other})
	if err != nil || !slices.Equal(res.Purged, []entity.ContainerRegistryID{id}) {
		t.Fatalf("Purge = %+v, %v, want only the purging registry", res, err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM container_registries WHERE id = ANY($1)`, []uuid.UUID{gone, keep}).Scan(&left); err != nil || left != 1 {
		t.Fatalf("registries left = %d, %v, want the other one", left, err)
	}
}
