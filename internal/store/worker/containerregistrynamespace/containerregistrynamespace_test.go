package workercontainerregistrynamespace_test

import (
	"slices"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/image/imagestoretest"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workernamespace "github.com/lablup/backend.ai/internal/store/worker/containerregistrynamespace"
)

const (
	limit = 10
	hour  = time.Hour
)

func TestANamespaceWhosePurgeIsRequestedSoftDeletesItsImagesFirst(t *testing.T) {
	pool := dbtest.New(t)
	api := imagestoretest.New(t, pool)
	wake, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := workernamespace.New(pool, wake)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	gone := api.Namespace(t, "gone")
	keep := api.Namespace(t, "keep")
	image := api.Image(t, gone, "img", `{}`)
	if _, err := pool.Exec(ctx, `UPDATE container_registry_namespaces SET desired_state = 'purged' WHERE id = $1`, gone.UUID()); err != nil {
		t.Fatal(err)
	}

	cands, err := store.BeginPurgeCandidates(ctx, hour, hour, limit)
	if err != nil || !slices.Equal(cands, []entity.ContainerRegistryNamespaceID{gone}) {
		t.Fatalf("BeginPurgeCandidates = %v, %v, want the namespace", cands, err)
	}
	moved, err := store.BeginPurge(ctx, []entity.ContainerRegistryNamespaceID{gone, keep})
	if err != nil || !slices.Equal(moved, []entity.ContainerRegistryNamespaceID{gone}) {
		t.Fatalf("BeginPurge = %v, %v, want only the requested namespace", moved, err)
	}
	rows, err := store.Current(ctx, []entity.ContainerRegistryNamespaceID{gone})
	if err != nil || len(rows) != 1 || rows[0].State != lifecycle.StatePurging {
		t.Fatalf("current = %+v, %v, want purging", rows, err)
	}
	if res, err := store.Purge(ctx, []entity.ContainerRegistryNamespaceID{gone}); err != nil || len(res.Purged) != 0 || len(res.WithChildren) != 1 {
		t.Fatalf("Purge = %+v, %v, want the namespace left with its image", res, err)
	}

	changed, err := store.RequestChildren(ctx, []entity.ContainerRegistryNamespaceID{gone})
	if err != nil || !slices.Equal(changed, []entity.ContainerRegistryNamespaceID{gone}) {
		t.Fatalf("RequestChildren = %v, %v, want the namespace", changed, err)
	}
	var state, desired string
	if err := pool.QueryRow(ctx, `SELECT state, desired_state FROM images WHERE id = $1`, image.UUID()).Scan(&state, &desired); err != nil || state != "deleted" || desired != "purged" {
		t.Fatalf("image = %q %q, %v, want deleted and purged", state, desired, err)
	}
	if again, err := store.RequestChildren(ctx, []entity.ContainerRegistryNamespaceID{gone}); err != nil || len(again) != 0 {
		t.Fatalf("a second RequestChildren = %v, %v, want no change", again, err)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM images WHERE id = $1`, image.UUID()); err != nil {
		t.Fatal(err)
	}
	res, err := store.Purge(ctx, []entity.ContainerRegistryNamespaceID{gone, keep})
	if err != nil || !slices.Equal(res.Purged, []entity.ContainerRegistryNamespaceID{gone}) {
		t.Fatalf("Purge = %+v, %v, want only the purging namespace", res, err)
	}
}
