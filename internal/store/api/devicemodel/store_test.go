package devicemodelstore_test

import (
	"errors"
	"maps"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	devicemodelstore "github.com/lablup/backend.ai/internal/store/api/devicemodel"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func TestReads(t *testing.T) {
	e := newEnv(t)
	vendor, generation := "nvidia", "Hopper"
	full := e.add(t, deviceModelRow{vendor: &vendor, generation: &generation, name: "H100", memory: 85899345920})
	bare := e.add(t, deviceModelRow{name: "H100", memory: 10737418240})

	page, err := e.store.PublicSearch(e.reader, devicemodel.SearchInput{
		Order: []query.Order[devicemodel.OrderField]{{Field: devicemodel.OrderCreatedAt, Direction: query.Asc}},
	})
	if err != nil || page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("PublicSearch = %+v, %v", page, err)
	}
	got := page.Items[0]
	if got.ID != full || got.Vendor == nil || *got.Vendor != vendor || got.Generation == nil || *got.Generation != generation ||
		got.DisplayName != "H100" || got.Memory != "85899345920" {
		t.Errorf("first = %+v", got)
	}
	if got := page.Items[1]; got.ID != bare || got.Vendor != nil || got.Generation != nil || got.Memory != "10737418240" {
		t.Errorf("second = %+v", got)
	}

	one, err := e.store.Get(e.reader, bare)
	if err != nil || one.Vendor != nil || one.Memory != "10737418240" {
		t.Fatalf("Get = %+v, %v", one, err)
	}
	res, err := e.store.BulkGet(e.reader, []devicemodelentity.DeviceModelID{full, bare})
	if err != nil || len(res.Successes) != 2 {
		t.Fatalf("BulkGet = %+v, %v", res, err)
	}
	if _, err := e.store.Get(e.admin, newID(uuid.Must(uuid.NewV7()))); !errors.Is(err, errcode.NotFound) {
		t.Errorf("Get of no row = %v, want NotFound", err)
	}
}

// A user with no role of the public scope is forbidden, and a request with no login is
// unauthorized.
func TestReadsNeedALoginAndARole(t *testing.T) {
	e := newEnv(t)
	id := e.add(t, deviceModelRow{name: "A100", memory: 1})
	if _, err := e.store.PublicSearch(anonymousCtx(), devicemodel.SearchInput{}); !errors.Is(err, errcode.Unauthorized) {
		t.Errorf("PublicSearch with no login = %v, want Unauthorized", err)
	}
	if _, err := e.store.PublicSearch(e.user, devicemodel.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("PublicSearch with no role = %v, want Forbidden", err)
	}
	if _, err := e.store.Get(e.user, id); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("Get with no role = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(e.reader, devicemodel.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("GlobalSearch by a user = %v, want Forbidden", err)
	}
}

func TestFilterColumns(t *testing.T) {
	spec, _ := devicemodelstore.SpecOf(buildStore(t, nil, rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{})))
	id := uuid.Must(uuid.NewV7())
	text := "a"
	name := &query.StringFilter{Equals: &text}
	searchtest.CheckFilterColumns(t, spec, devicemodelstore.NewFilters(), map[string]searchtest.FilterCase[devicemodel.Filter]{
		"EntityID": {
			Filter: devicemodel.Filter{EntityID: &query.UUIDFilter{Equals: &id}},
			Want:   search.Eq(schema.DeviceModelsID, newID(id)),
		},
		"DisplayName": {Filter: devicemodel.Filter{DisplayName: name}, Want: search.Match(schema.DeviceModelsDisplayName, *name)},
		"Vendor":      {Filter: devicemodel.Filter{Vendor: name}, Want: search.Match(schema.DeviceModelsVendor, *name)},
		"Generation":  {Filter: devicemodel.Filter{Generation: name}, Want: search.Match(schema.DeviceModelsGeneration, *name)},
	})
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	spec, all := devicemodelstore.SpecOf(buildStore(t, pool, rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{})))
	searchtest.CheckOrderIndexes(t, pool, spec, maps.Clone(all))
}

func newID(id uuid.UUID) devicemodelentity.DeviceModelID {
	return entity.NewID[devicemodelentity.Kind](id)
}
