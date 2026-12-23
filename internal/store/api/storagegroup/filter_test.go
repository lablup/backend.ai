package storagegroupstore_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	storagegroupstore "github.com/lablup/backend.ai/internal/store/api/storagegroup"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func TestFilterColumns(t *testing.T) {
	spec, err := storagegroupstore.NewSpec()
	if err != nil {
		t.Fatal(err)
	}
	id, at, has := uuid.Must(uuid.NewV7()), time.Unix(0, 0), true
	name := stringEq("a")
	labels := query.EntityLabelRelationFilter{Exists: &has}
	searchtest.CheckFilterColumns(t, spec, storagegroupstore.NewFilters(), map[string]searchtest.FilterCase[storagegroup.Filter]{
		"EntityID": {
			Filter: storagegroup.Filter{EntityID: &query.UUIDFilter{Equals: &id}},
			Want:   search.Eq(schema.StorageGroupsID, entity.NewID[entity.StorageGroupKind](id)),
		},
		"Name": {
			Filter: storagegroup.Filter{Name: name},
			Want:   search.Match(schema.StorageGroupsName, *name),
		},
		"CreatedAt": {
			Filter: storagegroup.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.StorageGroupsCreatedAt, query.TimeFilter{After: &at}),
		},
		"Labels": {
			Filter: storagegroup.Filter{Labels: &labels},
			Want:   search.Labels(storagegroup.Type(), labels),
		},
	})
}
