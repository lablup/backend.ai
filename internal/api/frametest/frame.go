package frametest

import (
	"context"
	"errors"
	"fmt"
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

// CreateInput is the input of Create.
type CreateInput struct {
	Name entity.DomainName
}

// Ops is the interface of the test entity that REST and GraphQL call.
type Ops interface {
	Create(ctx context.Context, in CreateInput) (Frame, error)
	Get(ctx context.Context, id FrameID) (Frame, error)
	Search(ctx context.Context, page query.Page) (query.Result[Frame], error)
}

// Memory implements Ops over frames held in memory, ordered by id.
type Memory struct {
	frames []Frame
}

// NewMemory returns a Memory of the frames.
func NewMemory(frames ...Frame) *Memory {
	sorted := append([]Frame(nil), frames...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID.String() < sorted[j].ID.String() })
	return &Memory{frames: sorted}
}

// Create adds a frame named in.Name and returns it. The id is the next one after the
// ids in memory.
func (m *Memory) Create(_ context.Context, in CreateInput) (Frame, error) {
	f := Frame{ID: entity.NewID[FrameKind](uuid.MustParse(fmt.Sprintf("0192b000-0000-7000-8000-%012d", len(m.frames)+1))), Name: string(in.Name)}
	m.frames = append(m.frames, f)
	return f, nil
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

// Search returns one page.
func (m *Memory) Search(_ context.Context, page query.Page) (query.Result[Frame], error) {
	start := min(page.EffectiveOffset(), len(m.frames))
	end := min(start+page.EffectiveLimit(), len(m.frames))
	return query.Result[Frame]{
		Items:       append([]Frame(nil), m.frames[start:end]...),
		Total:       len(m.frames),
		HasNext:     end < len(m.frames),
		HasPrevious: start > 0,
	}, nil
}
