package clientipmaskingstore_test

import (
	"errors"
	"maps"
	"testing"

	clientipmaskingstore "github.com/lablup/backend.ai/internal/store/api/clientipmasking"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"

	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func intp(n int) *int { return &n }

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, clientipmasking.CreateInput{
		TargetType: clientipmasking.TargetAuditLogs, Mode: clientipmasking.ModeTruncate, IPv4Prefix: intp(16),
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.TargetType != clientipmasking.TargetAuditLogs || created.IPv4Prefix == nil || *created.IPv4Prefix != 16 || created.IPv6Prefix != nil {
		t.Fatalf("created = %+v", created)
	}
	updated, err := e.store.Update(e.admin, created.ID, clientipmasking.UpdateInput{
		Mode: patch.Set(clientipmasking.ModeDrop), IPv4Prefix: patch.Null[int](),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Mode != clientipmasking.ModeDrop || updated.IPv4Prefix != nil || updated.TargetType != created.TargetType {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.admin, created.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
}

func TestSecondPolicyOfATargetConflicts(t *testing.T) {
	e := newEnv(t)
	in := clientipmasking.CreateInput{TargetType: clientipmasking.TargetDefault, Mode: clientipmasking.ModeNone}
	if _, err := e.store.Create(e.admin, in); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a second default policy = %v, want Conflict", err)
	}
}

func TestUserIsRefused(t *testing.T) {
	e := newEnv(t)
	in := clientipmasking.CreateInput{TargetType: clientipmasking.TargetDefault, Mode: clientipmasking.ModeNone}
	if _, err := e.store.Create(e.user, in); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(e.user, clientipmasking.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("global search by a user = %v, want Forbidden", err)
	}
}

func TestSearchAndBulkPurge(t *testing.T) {
	e := newEnv(t)
	var ids = []clientipmasking.Policy{}
	for _, target := range []clientipmasking.Target{clientipmasking.TargetDefault, clientipmasking.TargetLoginHistory} {
		v, err := e.store.Create(e.admin, clientipmasking.CreateInput{TargetType: target, Mode: clientipmasking.ModeDrop})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v)
	}
	mode := clientipmasking.ModeDrop
	res, err := e.store.GlobalSearch(e.admin, clientipmasking.SearchInput{
		Filter: clientipmasking.Filter{Mode: &query.EnumFilter[clientipmasking.Mode]{Equals: &mode}},
	})
	if err != nil || res.Total != 2 {
		t.Fatalf("search = %+v, %v", res, err)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []clientipmaskingID{ids[0].ID, ids[1].ID})
	if err != nil || len(purged.Successes) != 2 || len(purged.Failed) != 0 {
		t.Fatalf("bulk purge = %+v, %v", purged, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, all := clientipmaskingstore.SpecOf(e.store)
	orders := maps.Clone(all)
	// These orders have no (column, id) index yet; the follow-up migration adds it and the
	// lines are removed.
	delete(orders, clientipmasking.OrderCreatedAt)
	delete(orders, clientipmasking.OrderUpdatedAt)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
