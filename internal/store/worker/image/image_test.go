package workerimage_test

import (
	"slices"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/image/imagestoretest"
	workerimage "github.com/lablup/backend.ai/internal/store/worker/image"
)

const (
	limit = 10
	hour  = time.Hour
)

func TestAnImageWhosePurgeIsRequestedIsPurgedInTwoTransitions(t *testing.T) {
	pool := dbtest.New(t)
	api := imagestoretest.New(t, pool)
	store, err := workerimage.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	keep := api.Image(t, api.Namespace(t, "reg"), "keep", `{}`)
	id := api.Image(t, api.Namespace(t, "gone"), "gone", `{}`)
	if _, err := pool.Exec(t.Context(), `INSERT INTO image_aliases (image_id, alias) VALUES ($1, 'g')`, id.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Store.SoftDelete(api.Admin, id); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Store.Purge(api.Admin, id); err != nil {
		t.Fatal(err)
	}

	cands, err := store.BeginPurgeCandidates(ctx, hour, hour, limit)
	if err != nil || !slices.Equal(cands, []entity.ImageID{id}) {
		t.Fatalf("BeginPurgeCandidates = %v, %v, want the image", cands, err)
	}
	moved, err := store.BeginPurge(ctx, []entity.ImageID{id, keep})
	if err != nil || !slices.Equal(moved, []entity.ImageID{id}) {
		t.Fatalf("BeginPurge = %v, %v, want only the requested image", moved, err)
	}
	rows, err := store.Current(ctx, []entity.ImageID{id})
	if err != nil || len(rows) != 1 || rows[0].State != lifecycle.StatePurging || rows[0].Desired != lifecycle.DesiredPurged {
		t.Fatalf("current = %+v, %v, want purging with the purge request", rows, err)
	}

	cands, err = store.PurgeCandidates(ctx, hour, hour, limit)
	if err != nil || !slices.Equal(cands, []entity.ImageID{id}) {
		t.Fatalf("PurgeCandidates = %v, %v, want the image", cands, err)
	}
	res, err := store.Purge(ctx, []entity.ImageID{id, keep})
	if err != nil || !slices.Equal(res.Purged, []entity.ImageID{id}) {
		t.Fatalf("Purge = %+v, %v, want only the purging image", res, err)
	}
	if _, err := api.Store.Get(api.Admin, id); err == nil {
		t.Fatal("the image is still readable after the purge")
	}
	var aliases int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM image_aliases WHERE image_id = $1`, id.UUID()).Scan(&aliases); err != nil || aliases != 0 {
		t.Fatalf("aliases = %d, %v, want none", aliases, err)
	}
	if _, err := api.Store.Get(api.Admin, keep); err != nil {
		t.Fatalf("the other image is gone: %v", err)
	}
}
