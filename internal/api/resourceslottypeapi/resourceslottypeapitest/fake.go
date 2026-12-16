// Package resourceslottypeapitest holds the fake operations the REST and GraphQL tests of the
// resource slot type use. Only test files import it.
package resourceslottypeapitest

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
)

// Fake answers Types (Slot when Types is empty) to every operation and records what it got.
type Fake struct {
	Slot  resourceslottype.ResourceSlotType
	Types []resourceslottype.ResourceSlotType
	// Created is the input of the last Create, Updated that of the last Update.
	Created resourceslottype.CreateInput
	Updated resourceslottype.UpdateInput
	// Searched is the input of the last GlobalSearch or PublicSearch.
	Searched resourceslottype.SearchInput
	// Aggregated is the input of the last GlobalAggregate; AggregateRes is its answer.
	Aggregated   resourceslottype.AggregateInput
	AggregateRes query.AggregateResult
	PurgeErr     error
}

// New returns a Fake with a resource slot type of its own.
func New() *Fake { return &Fake{Slot: Slot("cpu")} }

// Slot returns a resource slot type named name.
func Slot(name string) resourceslottype.ResourceSlotType {
	return resourceslottype.ResourceSlotType{
		ID: entity.NewID[entity.ResourceSlotTypeKind](uuid.Must(uuid.NewV7())), SlotName: name,
		SlotType: resourceslottype.KindCount, Enabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
}

func (f *Fake) all() []resourceslottype.ResourceSlotType {
	if len(f.Types) > 0 {
		return f.Types
	}
	return []resourceslottype.ResourceSlotType{f.Slot}
}

func (f *Fake) Create(_ context.Context, in resourceslottype.CreateInput) (resourceslottype.ResourceSlotType, error) {
	f.Created = in
	return f.Slot, nil
}

func (f *Fake) Get(context.Context, entity.ResourceSlotTypeID) (resourceslottype.ResourceSlotType, error) {
	return f.Slot, nil
}

func (f *Fake) BulkGet(context.Context, []entity.ResourceSlotTypeID) (query.Partial[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType], error) {
	return query.Partial[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType]{Successes: f.all()}, nil
}

func (f *Fake) Update(_ context.Context, _ entity.ResourceSlotTypeID, in resourceslottype.UpdateInput) (resourceslottype.ResourceSlotType, error) {
	f.Updated = in
	return f.Slot, nil
}

func (f *Fake) PartialBulkUpdate(context.Context, []resourceslottype.UpdateItem) (query.Partial[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType], error) {
	return query.Partial[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType]{Successes: f.all()}, nil
}

func (f *Fake) Purge(context.Context, entity.ResourceSlotTypeID) (resourceslottype.ResourceSlotType, error) {
	return f.Slot, f.PurgeErr
}

func (f *Fake) PartialBulkPurge(context.Context, []entity.ResourceSlotTypeID) (query.Partial[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType], error) {
	return query.Partial[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType]{Successes: f.all()}, nil
}

func (f *Fake) GlobalSearch(_ context.Context, in resourceslottype.SearchInput) (query.Result[resourceslottype.ResourceSlotType], error) {
	f.Searched = in
	return query.Result[resourceslottype.ResourceSlotType]{Items: f.all(), Total: len(f.all())}, nil
}

func (f *Fake) PublicSearch(ctx context.Context, in resourceslottype.SearchInput) (query.Result[resourceslottype.ResourceSlotType], error) {
	return f.GlobalSearch(ctx, in)
}

func (f *Fake) GlobalAggregate(_ context.Context, in resourceslottype.AggregateInput) (query.AggregateResult, error) {
	f.Aggregated = in
	return f.AggregateRes, nil
}
