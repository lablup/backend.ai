// Package resourcegroupapitest holds the fake operations the REST and GraphQL tests of the
// resource group use. Only test files import it.
package resourcegroupapitest

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// Fake answers Groups (RG when Groups is empty) to every operation and records what it got.
// Info answers InfoErr, or a failure for each id of InfoFailed, or a capacity of one cpu slot.
type Fake struct {
	RG       resourcegroup.ResourceGroup
	Groups   []resourcegroup.ResourceGroup
	Created  resourcegroup.CreateInput
	Updated  resourcegroup.UpdateInput
	Searched resourcegroup.SearchInput
	// Aggregated is the input of the last GlobalAggregate; AggregateRes is its answer.
	Aggregated   resourcegroup.AggregateInput
	AggregateRes query.AggregateResult
	PurgeErr     error
	// Scoped and ScopedIn are the scopes and the input of the last ScopedSearch.
	Scoped   []resourcegroup.Scope
	ScopedIn resourcegroup.SearchInput
	// Usable and UsableIn are the project and the input of the last SearchUsable.
	Usable   entity.ProjectID
	UsableIn resourcegroup.SearchInput
	// InfoCalls counts the calls of Info, which fields of one request may make together.
	InfoCalls  int
	infoMu     sync.Mutex
	InfoErr    error
	InfoFailed map[entity.ResourceGroupID]error
	// InfoDevices are the devices Info answers for each id.
	InfoDevices []resourcegroup.DeviceCount

	// The fakes of the relations and of the assignments, which Stores gives to the API.
	Domains            *RelationFake[entity.DomainKind]
	Projects           *RelationFake[entity.ProjectKind]
	Users              *RelationFake[entity.UserKind]
	Volumes            *VolumeFake
	DomainAssignments  *AssignmentFake[entity.DomainKind]
	ProjectAssignments *AssignmentFake[entity.ProjectKind]
	UserAssignments    *AssignmentFake[entity.UserKind]
}

// New returns a Fake with a resource group of its own.
func New() *Fake {
	return &Fake{
		RG:      Group("gpu"),
		Domains: &RelationFake[entity.DomainKind]{}, Projects: &RelationFake[entity.ProjectKind]{}, Users: &RelationFake[entity.UserKind]{},
		Volumes:           &VolumeFake{},
		DomainAssignments: &AssignmentFake[entity.DomainKind]{}, ProjectAssignments: &AssignmentFake[entity.ProjectKind]{}, UserAssignments: &AssignmentFake[entity.UserKind]{},
	}
}

// Group returns a resource group named name.
func Group(name string) resourcegroup.ResourceGroup {
	return resourcegroup.ResourceGroup{
		ID:                  entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())),
		Name:                name,
		IsActive:            true,
		SchedulingProfileID: entity.NewID[entity.SchedulingProfileKind](uuid.Must(uuid.NewV7())),
		AllowedSessionTypes: []resourcegroup.SessionType{resourcegroup.SessionBatch},
		CreatedAt:           time.Now(),
		UpdatedAt:           time.Now(),
	}
}

func (f *Fake) all() []resourcegroup.ResourceGroup {
	if len(f.Groups) > 0 {
		return f.Groups
	}
	return []resourcegroup.ResourceGroup{f.RG}
}

func (f *Fake) Create(_ context.Context, in resourcegroup.CreateInput) (resourcegroup.ResourceGroup, error) {
	f.Created = in
	return f.RG, nil
}

func (f *Fake) Get(context.Context, entity.ResourceGroupID) (resourcegroup.ResourceGroup, error) {
	return f.RG, nil
}

func (f *Fake) BulkGet(context.Context, []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], error) {
	return query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]{Successes: f.all()}, nil
}

func (f *Fake) Update(_ context.Context, _ entity.ResourceGroupID, in resourcegroup.UpdateInput) (resourcegroup.ResourceGroup, error) {
	f.Updated = in
	return f.RG, nil
}

func (f *Fake) PartialBulkUpdate(context.Context, []resourcegroup.UpdateItem) (query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], error) {
	return query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]{Successes: f.all()}, nil
}

func (f *Fake) Purge(context.Context, entity.ResourceGroupID) (resourcegroup.ResourceGroup, error) {
	return f.RG, f.PurgeErr
}

func (f *Fake) PartialBulkPurge(context.Context, []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], error) {
	return query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]{Successes: f.all()}, nil
}

func (f *Fake) GlobalSearch(_ context.Context, in resourcegroup.SearchInput) (query.Result[resourcegroup.ResourceGroup], error) {
	f.Searched = in
	return query.Result[resourcegroup.ResourceGroup]{Items: f.all(), Total: len(f.all())}, nil
}

func (f *Fake) ScopedSearch(_ context.Context, scopes []resourcegroup.Scope, in resourcegroup.SearchInput) (query.Result[resourcegroup.ResourceGroup], error) {
	f.Scoped, f.ScopedIn = scopes, in
	return query.Result[resourcegroup.ResourceGroup]{Items: f.all(), Total: len(f.all())}, nil
}

func (f *Fake) SearchUsable(_ context.Context, id entity.ProjectID, in resourcegroup.SearchInput) (query.Result[resourcegroup.ResourceGroup], error) {
	f.Usable, f.UsableIn = id, in
	return query.Result[resourcegroup.ResourceGroup]{Items: f.all(), Total: len(f.all())}, nil
}

func (f *Fake) ListUnder(ctx context.Context, scope resourcegroup.Scope, in resourcegroup.SearchInput) (query.Result[resourcegroup.ResourceGroup], error) {
	return f.ScopedSearch(ctx, []resourcegroup.Scope{scope}, in)
}

func (f *Fake) GlobalAggregate(_ context.Context, in resourcegroup.AggregateInput) (query.AggregateResult, error) {
	f.Aggregated = in
	return f.AggregateRes, nil
}

// ListSessions answers an empty page for each resource group.
func (f *Fake) ListSessions(_ context.Context, in resourcegroupapi.SessionListInput) (resourcegroup.SessionLists, error) {
	var out resourcegroup.SessionLists
	for _, id := range in.ResourceGroups {
		out.Successes = append(out.Successes, resourcegroup.SessionList{ResourceGroupID: id, Page: query.Result[entity.SessionID]{Items: []entity.SessionID{}}})
	}
	return out, nil
}

func (f *Fake) Info(_ context.Context, ids []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.Info], error) {
	f.infoMu.Lock()
	defer f.infoMu.Unlock()
	f.InfoCalls++
	if f.InfoErr != nil {
		return query.Partial[entity.ResourceGroupID, resourcegroup.Info]{}, f.InfoErr
	}
	out := query.Partial[entity.ResourceGroupID, resourcegroup.Info]{}
	for _, id := range ids {
		if err, ok := f.InfoFailed[id]; ok {
			out.Failed = append(out.Failed, query.Failure[entity.ResourceGroupID]{ID: id, Err: err})
			continue
		}
		out.Successes = append(out.Successes, resourcegroup.Info{ID: id, Capacity: []resourcegroup.Slot{{Name: "cpu", Quantity: "8"}}, Devices: f.InfoDevices})
	}
	return out, nil
}

// Stores returns the stores of the resource group with the fakes of f, its relations and its
// assignments.
func (f *Fake) Stores() resourcegroupapi.Stores {
	return resourcegroupapi.Stores{
		ResourceGroups: f, Domains: f.Domains, Projects: f.Projects, Users: f.Users, StorageVolumes: f.Volumes,
		DomainAssignments: f.DomainAssignments, ProjectAssignments: f.ProjectAssignments, UserAssignments: f.UserAssignments,
	}
}
