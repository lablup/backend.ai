package frametest

import (
	"context"
	"errors"
	"sort"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// FrameKind is the entity kind of a frame.
type FrameKind struct{}

// Type returns "frame".
func (FrameKind) Type() entity.Type { return "frame" }

// FrameID identifies a frame.
type FrameID = entity.ID[FrameKind]

// Frame is the test entity.
type Frame struct {
	ID   FrameID
	Name string
}

// BrokenID returns the id whose Get fails with an error that is not an errcode.Error.
func BrokenID() FrameID {
	return entity.NewID[FrameKind](uuid.MustParse("00000000-0000-7000-8000-00000000dead"))
}

// Service is the Service interface of the test entity that REST and GraphQL call.
type Service interface {
	Get(ctx context.Context, id FrameID) (Frame, error)
	Search(ctx context.Context, page query.Page) (query.Result[Frame], error)
}

// Memory is a Service over frames held in memory, ordered by id.
type Memory struct {
	frames []Frame
}

// NewMemory returns a Memory of the frames.
func NewMemory(frames ...Frame) *Memory {
	sorted := append([]Frame(nil), frames...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID.String() < sorted[j].ID.String() })
	return &Memory{frames: sorted}
}

// Get returns the frame, errcode.NotFound for an unknown id, and a plain error for BrokenID.
func (m *Memory) Get(_ context.Context, id FrameID) (Frame, error) {
	if id == BrokenID() {
		return Frame{}, errors.New("frame store is down")
	}
	for _, f := range m.frames {
		if f.ID == id {
			return f, nil
		}
	}
	return Frame{}, errcode.NewEntity(FrameKind{}.Type(), errcode.Read, errcode.NotFound).WithMsg("no such frame")
}

// Search returns one page. The cursor form follows the order of the ids.
func (m *Memory) Search(_ context.Context, page query.Page) (query.Result[Frame], error) {
	start, end := 0, len(m.frames)
	if page.Mode() == query.ModeOffset {
		start = min(page.EffectiveOffset(), end)
		end = min(start+page.EffectiveLimit(), end)
	} else {
		if page.After != nil {
			id, err := query.DecodeCursor(*page.After)
			if err != nil {
				return query.Result[Frame]{}, err
			}
			start = sort.Search(len(m.frames), func(i int) bool { return m.frames[i].ID.UUID().String() > id.String() })
		}
		if page.Before != nil {
			id, err := query.DecodeCursor(*page.Before)
			if err != nil {
				return query.Result[Frame]{}, err
			}
			end = sort.Search(len(m.frames), func(i int) bool { return m.frames[i].ID.UUID().String() >= id.String() })
		}
		start = min(start, end)
		switch {
		case page.Last != nil:
			start = max(start, end-*page.Last)
		default:
			end = min(end, start+page.EffectiveLimit())
		}
	}
	items := append([]Frame(nil), m.frames[start:end]...)
	res := query.Result[Frame]{
		Items:       items,
		Total:       len(m.frames),
		HasNext:     end < len(m.frames),
		HasPrevious: start > 0,
	}
	if len(items) > 0 {
		res.StartCursor = query.EncodeCursor(items[0].ID.UUID())
		res.EndCursor = query.EncodeCursor(items[len(items)-1].ID.UUID())
	}
	return res, nil
}
