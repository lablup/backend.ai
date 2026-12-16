// Package resourcepolicyapitest holds the fake operations the REST and GraphQL tests of the
// resource policy use. Only test files import it.
package resourcepolicyapitest

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
)

// Fake answers Policies (Policy when Policies is empty) to every operation and records what it got.
type Fake struct {
	Policy   resourcepolicy.ResourcePolicy
	Policies []resourcepolicy.ResourcePolicy
	// Created is the input of the last Create, Updated that of the last Update.
	Created resourcepolicy.CreateInput
	Updated resourcepolicy.UpdateInput
	// Searched is the input of the last GlobalSearch or ScopedSearch, and Scopes its scopes.
	Searched resourcepolicy.SearchInput
	Scopes   []resourcepolicy.Scope
	// Aggregated is the input of the last GlobalAggregate; AggregateRes is its answer.
	Aggregated   resourcepolicy.AggregateInput
	AggregateRes query.AggregateResult
	PurgeErr     error
}

// New returns a Fake with a resource policy of its own.
func New() *Fake { return &Fake{Policy: Policy("default")} }

// Policy returns a resource policy named name with a limit of one cpu slot.
func Policy(name string) resourcepolicy.ResourcePolicy {
	eight := "8"
	return resourcepolicy.ResourcePolicy{
		ID: entity.NewID[entity.ResourcePolicyKind](uuid.Must(uuid.NewV7())), Name: name,
		DefaultForUnspecified: resourcepolicy.Limited,
		TotalResourceSlots:    []resourcepolicy.Limit{{SlotName: "cpu", Quantity: &eight}, {SlotName: "mem"}},
		CreatedAt:             time.Now(), UpdatedAt: time.Now(),
	}
}

func (f *Fake) all() []resourcepolicy.ResourcePolicy {
	if len(f.Policies) > 0 {
		return f.Policies
	}
	return []resourcepolicy.ResourcePolicy{f.Policy}
}

func (f *Fake) Create(_ context.Context, in resourcepolicy.CreateInput) (resourcepolicy.ResourcePolicy, error) {
	f.Created = in
	return f.Policy, nil
}

func (f *Fake) Get(context.Context, entity.ResourcePolicyID) (resourcepolicy.ResourcePolicy, error) {
	return f.Policy, nil
}

func (f *Fake) BulkGet(context.Context, []entity.ResourcePolicyID) (query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy], error) {
	return query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy]{Successes: f.all()}, nil
}

func (f *Fake) Update(_ context.Context, _ entity.ResourcePolicyID, in resourcepolicy.UpdateInput) (resourcepolicy.ResourcePolicy, error) {
	f.Updated = in
	return f.Policy, nil
}

func (f *Fake) PartialBulkUpdate(context.Context, []resourcepolicy.UpdateItem) (query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy], error) {
	return query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy]{Successes: f.all()}, nil
}

func (f *Fake) Purge(context.Context, entity.ResourcePolicyID) (resourcepolicy.ResourcePolicy, error) {
	return f.Policy, f.PurgeErr
}

func (f *Fake) PartialBulkPurge(context.Context, []entity.ResourcePolicyID) (query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy], error) {
	return query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy]{Successes: f.all()}, nil
}

func (f *Fake) GlobalSearch(_ context.Context, in resourcepolicy.SearchInput) (query.Result[resourcepolicy.ResourcePolicy], error) {
	f.Searched = in
	return query.Result[resourcepolicy.ResourcePolicy]{Items: f.all(), Total: len(f.all())}, nil
}

func (f *Fake) ScopedSearch(_ context.Context, scopes []resourcepolicy.Scope, in resourcepolicy.SearchInput) (query.Result[resourcepolicy.ResourcePolicy], error) {
	f.Searched, f.Scopes = in, scopes
	return query.Result[resourcepolicy.ResourcePolicy]{Items: f.all(), Total: len(f.all())}, nil
}

func (f *Fake) GlobalAggregate(_ context.Context, in resourcepolicy.AggregateInput) (query.AggregateResult, error) {
	f.Aggregated = in
	return f.AggregateRes, nil
}
