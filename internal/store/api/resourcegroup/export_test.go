package resourcegroupstore

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[resourcegroup.OrderField]) {
	return s.spec, s.orders
}

// SessionSpecOf exposes the search Spec and the order map of the sessions list to the tests.
func SessionSpecOf(s *Store) (*search.Spec, search.OrderMap[session.OrderField]) {
	return s.sessions.spec, s.sessions.orders
}

// FilterCond exposes the condition of a filter to the tests.
func FilterCond(f resourcegroup.Filter) search.Cond { return filterCond(f) }

// UsableCond exposes the condition of the usable resource groups of a project to the tests.
func UsableCond(id entity.ProjectID) search.Cond { return usableCond(id) }

// NewFilters, NewRelationFilters and NewVolumeFilters build the filter declarations, which need
// no database.
func NewFilters() search.FilterSpec[resourcegroup.Filter] { return newFilters(readableRelated{}) }

func NewRelationFilters[K resourcegroup.ScopeKind](r *RelationStore[K]) search.FilterSpec[resourcegroup.RelationFilter[K]] {
	return newRelationFilters(r.scope, r.group)
}

func NewVolumeFilters() search.FilterSpec[resourcegroup.StorageVolumeFilter] {
	return newVolumeFilters()
}

// RelationSpecOf and VolumeSpecOf expose the search Specs of the relations to the tests.
func RelationSpecOf[K resourcegroup.ScopeKind](r *RelationStore[K]) *search.Spec { return r.spec }

func VolumeSpecOf(v *StorageVolumeStore) *search.Spec { return v.spec }
