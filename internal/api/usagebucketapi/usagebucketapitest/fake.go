// Package usagebucketapitest holds the fake operations the REST and GraphQL tests of the usage
// buckets use. Only test files import it.
package usagebucketapitest

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
)

// Fake records the input of the last call and answers Result, Aggregate, Got and Err.
type Fake struct {
	Result    query.Result[usagebucket.Bucket]
	Aggregate query.AggregateResult
	Got       query.Partial[uuid.UUID, usagebucket.Bucket]
	Err       error

	Global      *usagebucket.SearchInput
	Scoped      *usagebucket.SearchInput
	Scopes      []entity.ResourceGroupID
	AggregateIn *usagebucket.AggregateInput
	IDs         []uuid.UUID
}

// GlobalSearch records the input.
func (f *Fake) GlobalSearch(_ context.Context, in usagebucket.SearchInput) (query.Result[usagebucket.Bucket], error) {
	f.Global = &in
	return f.Result, f.Err
}

// ScopedSearch records the scopes and the input.
func (f *Fake) ScopedSearch(_ context.Context, scopes []entity.ResourceGroupID, in usagebucket.SearchInput) (query.Result[usagebucket.Bucket], error) {
	f.Scopes, f.Scoped = scopes, &in
	return f.Result, f.Err
}

// GlobalAggregate records the input.
func (f *Fake) GlobalAggregate(_ context.Context, in usagebucket.AggregateInput) (query.AggregateResult, error) {
	f.AggregateIn = &in
	return f.Aggregate, f.Err
}

// BulkGet records the ids.
func (f *Fake) BulkGet(_ context.Context, ids []uuid.UUID) (query.Partial[uuid.UUID, usagebucket.Bucket], error) {
	f.IDs = ids
	return f.Got, f.Err
}

// Bucket returns a bucket of the kind with two slots, one day.
func Bucket(k usagebucket.Kind) usagebucket.Bucket {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	b := usagebucket.Bucket{
		ID:              uuid.MustParse("0192f4a0-0000-7000-8000-000000000001"),
		ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.MustParse("0192f4a0-0000-7000-8000-0000000000a1")),
		DomainID:        entity.NewID[entity.DomainKind](uuid.MustParse("0192f4a0-0000-7000-8000-0000000000d1")),
		PeriodStart:     day,
		PeriodEnd:       day,
		Slots: []usagebucket.Slot{
			{Name: "cpu", Usage: "3600.500000", Capacity: "8.000000"},
			{Name: "mem", Usage: "100", Capacity: "0.000000"},
		},
		CreatedAt: day.Add(time.Hour),
		UpdatedAt: day.Add(2 * time.Hour),
	}
	if k != usagebucket.KindDomain {
		p := entity.NewID[entity.ProjectKind](uuid.MustParse("0192f4a0-0000-7000-8000-0000000000b1"))
		b.ProjectID = &p
	}
	if k == usagebucket.KindUser {
		u := entity.NewID[entity.UserKind](uuid.MustParse("0192f4a0-0000-7000-8000-0000000000c1"))
		b.UserID = &u
	}
	return b
}
