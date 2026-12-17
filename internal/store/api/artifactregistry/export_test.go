package artifactregistrystore

import (
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[artifactregistry.OrderField]) {
	return s.spec, s.orders
}

// SearchSQL returns the statement of a global search with the filter, built with
// no database.
func SearchSQL(f artifactregistry.Filter) (search.Statement, error) {
	s := &Store{}
	var err error
	if s.exts, err = artifactregistry.NewExtensions(); err != nil {
		return search.Statement{}, err
	}
	if s.spec, err = search.NewSpec(search.SpecOptions{
		Table: schema.ArtifactRegistries, Entity: artifactregistry.Type(), ID: schema.ArtifactRegistriesID, CreatedAt: schema.ArtifactRegistriesCreatedAt,
	}); err != nil {
		return search.Statement{}, err
	}
	return s.spec.Statement(search.Query{Where: s.filterCond(f), Columns: []schema.AnyCol{schema.ArtifactRegistriesID}})
}
