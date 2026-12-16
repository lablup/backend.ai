package resourcegroupapitest

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// RelationFake answers Items to every read of the relations of one scope kind and records
// what it got. Err is answered by Link and Unlink, and a pair of Failing is in Failed of the
// partial bulk operations with Err.
type RelationFake[K resourcegroup.ScopeKind] struct {
	Items   []resourcegroup.Relation[K]
	Err     error
	Failing map[resourcegroup.Relation[K]]error

	Linked, Unlinked []resourcegroup.Relation[K]
	Searched         resourcegroup.RelationSearchInput[K]
	Listed           resourcegroup.RelationListInput[K]
	// ListCalls counts the calls of List.
	ListCalls int
}

func (f *RelationFake[K]) Link(_ context.Context, item resourcegroup.Relation[K]) (resourcegroup.Relation[K], error) {
	f.Linked = append(f.Linked, item)
	return item, f.Err
}

func (f *RelationFake[K]) Unlink(_ context.Context, item resourcegroup.Relation[K]) (resourcegroup.Relation[K], error) {
	f.Unlinked = append(f.Unlinked, item)
	return item, f.Err
}

func (f *RelationFake[K]) BulkGet(_ context.Context, items []resourcegroup.Relation[K]) (query.Partial[resourcegroup.Relation[K], resourcegroup.Relation[K]], error) {
	return f.partial(items), nil
}

func (f *RelationFake[K]) PartialBulkLink(_ context.Context, items []resourcegroup.Relation[K]) (query.Partial[resourcegroup.Relation[K], resourcegroup.Relation[K]], error) {
	f.Linked = append(f.Linked, items...)
	return f.partial(items), nil
}

func (f *RelationFake[K]) PartialBulkUnlink(_ context.Context, items []resourcegroup.Relation[K]) (query.Partial[resourcegroup.Relation[K], resourcegroup.Relation[K]], error) {
	f.Unlinked = append(f.Unlinked, items...)
	return f.partial(items), nil
}

func (f *RelationFake[K]) partial(items []resourcegroup.Relation[K]) query.Partial[resourcegroup.Relation[K], resourcegroup.Relation[K]] {
	var out query.Partial[resourcegroup.Relation[K], resourcegroup.Relation[K]]
	for _, it := range items {
		if err, ok := f.Failing[it]; ok {
			out.Failed = append(out.Failed, query.Failure[resourcegroup.Relation[K]]{ID: it, Err: err})
			continue
		}
		out.Successes = append(out.Successes, it)
	}
	return out
}

func (f *RelationFake[K]) GlobalSearch(_ context.Context, in resourcegroup.RelationSearchInput[K]) (query.Result[resourcegroup.Relation[K]], error) {
	f.Searched = in
	return query.Result[resourcegroup.Relation[K]]{Items: f.Items, Total: len(f.Items)}, nil
}

func (f *RelationFake[K]) List(_ context.Context, in resourcegroup.RelationListInput[K]) (query.Partial[entity.ResourceGroupID, resourcegroup.RelationList[K]], error) {
	f.Listed = in
	f.ListCalls++
	var out query.Partial[entity.ResourceGroupID, resourcegroup.RelationList[K]]
	for _, id := range in.ResourceGroups {
		out.Successes = append(out.Successes, resourcegroup.RelationList[K]{
			ResourceGroupID: id, Page: query.Result[resourcegroup.Relation[K]]{Items: f.Items, Total: len(f.Items)},
		})
	}
	return out, nil
}

// VolumeFake answers Items to every read of the relations of storage volumes and records what
// it got.
type VolumeFake struct {
	Items []resourcegroup.StorageVolumeRelation
	Err   error

	Linked   resourcegroup.StorageVolumeLinkInput
	Updated  resourcegroup.StorageVolumeUpdateInput
	Pairs    []resourcegroup.StorageVolumePair
	Searched resourcegroup.StorageVolumeSearchInput
	Listed   resourcegroup.StorageVolumeListInput
}

func (f *VolumeFake) first(p resourcegroup.StorageVolumePair) resourcegroup.StorageVolumeRelation {
	return resourcegroup.StorageVolumeRelation{StorageVolumePair: p, Enabled: true}
}

func (f *VolumeFake) Link(_ context.Context, in resourcegroup.StorageVolumeLinkInput) (resourcegroup.StorageVolumeRelation, error) {
	f.Linked = in
	rel := f.first(in.StorageVolumePair)
	rel.IsDefault = in.IsDefault != nil && *in.IsDefault
	return rel, f.Err
}

func (f *VolumeFake) Unlink(_ context.Context, p resourcegroup.StorageVolumePair) (resourcegroup.StorageVolumeRelation, error) {
	f.Pairs = append(f.Pairs, p)
	return f.first(p), f.Err
}

func (f *VolumeFake) Update(_ context.Context, in resourcegroup.StorageVolumeUpdateInput) (resourcegroup.StorageVolumeRelation, error) {
	f.Updated = in
	rel := f.first(in.StorageVolumePair)
	rel.IsDefault = in.IsDefault != nil && *in.IsDefault
	return rel, f.Err
}

func (f *VolumeFake) Enable(_ context.Context, p resourcegroup.StorageVolumePair) (resourcegroup.StorageVolumeRelation, error) {
	f.Pairs = append(f.Pairs, p)
	return f.first(p), f.Err
}

func (f *VolumeFake) Disable(_ context.Context, p resourcegroup.StorageVolumePair) (resourcegroup.StorageVolumeRelation, error) {
	f.Pairs = append(f.Pairs, p)
	rel := f.first(p)
	rel.Enabled = false
	return rel, f.Err
}

func (f *VolumeFake) BulkGet(_ context.Context, items []resourcegroup.StorageVolumePair) (query.Partial[resourcegroup.StorageVolumePair, resourcegroup.StorageVolumeRelation], error) {
	var out query.Partial[resourcegroup.StorageVolumePair, resourcegroup.StorageVolumeRelation]
	for _, it := range items {
		out.Successes = append(out.Successes, f.first(it))
	}
	return out, nil
}

func (f *VolumeFake) GlobalSearch(_ context.Context, in resourcegroup.StorageVolumeSearchInput) (query.Result[resourcegroup.StorageVolumeRelation], error) {
	f.Searched = in
	return query.Result[resourcegroup.StorageVolumeRelation]{Items: f.Items, Total: len(f.Items)}, nil
}

func (f *VolumeFake) List(_ context.Context, in resourcegroup.StorageVolumeListInput) (query.Partial[entity.ResourceGroupID, resourcegroup.StorageVolumeList], error) {
	f.Listed = in
	var out query.Partial[entity.ResourceGroupID, resourcegroup.StorageVolumeList]
	for _, id := range in.ResourceGroups {
		out.Successes = append(out.Successes, resourcegroup.StorageVolumeList{
			ResourceGroupID: id, Page: query.Result[resourcegroup.StorageVolumeRelation]{Items: f.Items, Total: len(f.Items)},
		})
	}
	return out, nil
}

// AssignmentFake answers one assignment for each item of a replace and records the input.
type AssignmentFake[K resourcegroup.ScopeKind] struct {
	Err      error
	Replaced resourcegroup.ReplaceAssignmentsInput[K]
}

func (f *AssignmentFake[K]) Replace(_ context.Context, in resourcegroup.ReplaceAssignmentsInput[K]) ([]resourcegroup.Assignment[K], error) {
	f.Replaced = in
	if f.Err != nil {
		return nil, f.Err
	}
	out := make([]resourcegroup.Assignment[K], len(in.Items))
	for i, it := range in.Items {
		out[i] = resourcegroup.Assignment[K]{
			ScopeID: in.ScopeID, ResourceGroupID: it.ResourceGroupID, ResourcePolicyID: it.ResourcePolicyID, SessionProfileID: it.SessionProfileID,
		}
	}
	return out, nil
}
