package idlecheckerstore_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/query"
	idlecheckerstore "github.com/lablup/backend.ai/internal/store/api/idlechecker"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func TestFilterColumns(t *testing.T) {
	spec, err := search.NewSpec(search.SpecOptions{Table: schema.IdleCheckers, Entity: idlechecker.Type(),
		ID: schema.IdleCheckersID, CreatedAt: schema.IdleCheckersCreatedAt})
	if err != nil {
		t.Fatal(err)
	}
	id, at, has := uuid.Must(uuid.NewV7()), time.Unix(0, 0), true
	name := &query.StringFilter{Equals: new("a")}
	labels := query.EntityLabelRelationFilter{Exists: &has}
	searchtest.CheckFilterColumns(t, spec, idlecheckerstore.NewFilters(), map[string]searchtest.FilterCase[idlechecker.Filter]{
		"EntityID": {
			Filter: idlechecker.Filter{EntityID: &query.UUIDFilter{Equals: &id}},
			Want:   search.Eq(schema.IdleCheckersID, entity.NewID[entity.IdleCheckerKind](id)),
		},
		"Name": {
			Filter: idlechecker.Filter{Name: name},
			Want:   search.Match(schema.IdleCheckersName, *name),
		},
		"Type": {
			Filter: idlechecker.Filter{Type: name},
			Want:   search.Match(schema.IdleCheckersType, *name),
		},
		"CreatedAt": {
			Filter: idlechecker.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.IdleCheckersCreatedAt, query.TimeFilter{After: &at}),
		},
		"UpdatedAt": {
			Filter: idlechecker.Filter{UpdatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.IdleCheckersUpdatedAt, query.TimeFilter{After: &at}),
		},
		"Labels": {
			Filter: idlechecker.Filter{Labels: &labels},
			Want:   search.Labels(idlechecker.Type(), labels),
		},
	})
}

func TestBindingFilterColumns(t *testing.T) {
	spec, err := search.NewSpec(search.SpecOptions{Table: schema.IdleCheckerBindings, Entity: idlechecker.Type(), Key: []schema.AnyCol{
		schema.IdleCheckerBindingsIdleCheckerID, schema.IdleCheckerBindingsScopeType, schema.IdleCheckerBindingsScopeID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	at, disabled := time.Unix(0, 0), false
	searchtest.CheckFilterColumns(t, spec, idlecheckerstore.NewBindingFilters(), map[string]searchtest.FilterCase[idlechecker.BindingFilter]{
		"Enabled": {
			Filter: idlechecker.BindingFilter{Enabled: &disabled},
			Want:   search.Eq(schema.IdleCheckerBindingsEnabled, false),
		},
		"CreatedAt": {
			Filter: idlechecker.BindingFilter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.IdleCheckerBindingsCreatedAt, query.TimeFilter{After: &at}),
		},
		"UpdatedAt": {
			Filter: idlechecker.BindingFilter{UpdatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.IdleCheckerBindingsUpdatedAt, query.TimeFilter{After: &at}),
		},
	})
}
