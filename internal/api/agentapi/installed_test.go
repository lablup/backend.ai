package agentapi_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type fakeAgents struct {
	agentapi.Ops
	ids []entity.ImageID
}

func (f fakeAgents) InstalledImages(context.Context, entity.AgentID) ([]entity.ImageID, error) {
	return f.ids, nil
}

// fakeImages answers every id but the ones in hidden, and fails a call over the bulk limit.
type fakeImages struct {
	t      *testing.T
	hidden map[entity.ImageID]bool
	calls  int
}

func (f *fakeImages) BulkGet(_ context.Context, ids []entity.ImageID) (query.Partial[entity.ImageID, image.Image], error) {
	f.calls++
	if len(ids) > image.MaxBulkItems {
		f.t.Fatalf("BulkGet of %d ids, over the limit %d", len(ids), image.MaxBulkItems)
	}
	var out query.Partial[entity.ImageID, image.Image]
	for _, id := range ids {
		if !f.hidden[id] {
			out.Successes = append(out.Successes, image.Image{ID: id})
		}
	}
	return out, nil
}

func TestInstalledImagePageReadsInChunksAndPages(t *testing.T) {
	const count = 250
	ids := make([]entity.ImageID, count)
	for i := range ids {
		ids[i] = entity.NewID[entity.ImageKind](uuid.Must(uuid.NewV7()))
	}
	hidden := map[entity.ImageID]bool{ids[3]: true}
	images := &fakeImages{t: t, hidden: hidden}
	limit, offset := 10, 5
	page := query.Page{Limit: &limit, Offset: &offset}
	res, err := agentapi.InstalledImageReader{Agents: fakeAgents{ids: ids}, Images: images}.Page(t.Context(), entity.AgentID{}, page)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != count-1 || len(res.Items) != 10 {
		t.Fatalf("total = %d, items = %d, want %d and 10", res.Total, len(res.Items), count-1)
	}
	if res.Items[0].ID != ids[6] {
		t.Fatalf("first item = %v, want the 6th readable image %v", res.Items[0].ID, ids[6])
	}
	if images.calls != 3 {
		t.Fatalf("BulkGet calls = %d, want 3", images.calls)
	}
}

func TestInstalledImagePageRejectsALimitOverTheMaximum(t *testing.T) {
	limit := 101
	_, err := agentapi.InstalledImageReader{Agents: fakeAgents{}, Images: &fakeImages{t: t}}.Page(t.Context(), entity.AgentID{}, query.Page{Limit: &limit})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("limit 101 = %v, want InvalidInput", err)
	}
	huge := math.MaxInt
	if _, err = (agentapi.InstalledImageReader{Agents: fakeAgents{}, Images: &fakeImages{t: t}}).Page(t.Context(), entity.AgentID{}, query.Page{Limit: &huge}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("the largest limit = %v, want InvalidInput", err)
	}
}

func TestInstalledImagePageOffsetPastTheEnd(t *testing.T) {
	ids := []entity.ImageID{entity.NewID[entity.ImageKind](uuid.Must(uuid.NewV7()))}
	offset := 5
	res, err := agentapi.InstalledImageReader{Agents: fakeAgents{ids: ids}, Images: &fakeImages{t: t}}.Page(t.Context(), entity.AgentID{}, query.Page{Offset: &offset})
	if err != nil || len(res.Items) != 0 || res.Total != 1 {
		t.Fatalf("page past the end = %+v, %v, want no items and total 1", res, err)
	}
}
