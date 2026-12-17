package artifactstore

import (
	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[artifact.OrderField]) {
	return s.spec, s.orders
}

// SearchSQL returns the statement of a global search with the filter, built with
// no database.
func SearchSQL(f artifact.Filter) (search.Statement, error) {
	s := &Store{}
	var err error
	if s.queryKeys, err = artifactregistry.NewExtensions(); err != nil {
		return search.Statement{}, err
	}
	if s.spec, err = search.NewSpec(search.SpecOptions{
		Table: schema.Artifacts, Entity: artifact.Type(), ID: schema.ArtifactsID, CreatedAt: schema.ArtifactsCreatedAt,
	}); err != nil {
		return search.Statement{}, err
	}
	return s.spec.Statement(search.Query{Where: s.withDefaultState(f), Columns: []schema.AnyCol{schema.ArtifactsID}})
}
