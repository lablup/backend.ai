package standard_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// catalogRows is probeRows read as a catalog open to every signed-in user.
type catalogRows struct {
	probeRows
	read rbac.Permission
}

func (r catalogRows) Ops() standard.Ops {
	op := func(name string) rbac.Operation {
		return rbac.Operation{EntityType: domain.Type(), Permission: r.read, ActionName: name, CodeOperation: errcode.Read}
	}
	return standard.Ops{Get: rbac.SingleOp{Operation: op("get_probe")}, BulkGet: rbac.BulkOp{Operation: op("bulk_get_probes")}}
}

type publicRows struct{ searchRows }

func (publicRows) PublicSearchOp() rbac.Operation {
	return rbac.Operation{EntityType: domain.Type(), Permission: rbac.PermissionRead, ActionName: "public_search_probes", CodeOperation: errcode.Search}
}

func TestAUserReadsACatalogWithNoPermission(t *testing.T) {
	e := newEnv(t)
	rows := catalogRows{read: rbac.PermissionRead}
	ids := []entity.DomainID{e.add(t, "a"), e.add(t, "b")}
	missing := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	ctx := actor(rbac.User)

	got, err := standard.SignedInGet(ctx, e.std, rows, ids[0])
	if err != nil || got != "a" {
		t.Errorf("get = %q, %v, want a", got, err)
	}
	if _, err := standard.SignedInGet(ctx, e.std, rows, missing); !errors.Is(err, errcode.NotFound) {
		t.Errorf("get of a missing row: error = %v, want NotFound", err)
	}
	res, err := standard.SignedInBulkGet(ctx, e.std, rows, []entity.DomainID{ids[0], missing, ids[1]})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 2 || res.Successes[0] != "a" || res.Successes[1] != "b" {
		t.Errorf("successes = %v, want a and b in order", res.Successes)
	}
	if len(res.Failed) != 1 || res.Failed[0].ID != missing || !errors.Is(res.Failed[0].Err, errcode.NotFound) {
		t.Errorf("failed = %+v, want the missing row as NotFound", res.Failed)
	}
}

func TestASignedInReadRejectsWhatIsNotARead(t *testing.T) {
	e := newEnv(t)
	id := e.add(t, "a")
	read, write := catalogRows{read: rbac.PermissionRead}, catalogRows{read: rbac.PermissionUpdate}

	if _, err := standard.SignedInGet(context.Background(), e.std, read, id); !errors.Is(err, errcode.Unauthorized) {
		t.Errorf("no actor: error = %v, want Unauthorized", err)
	}
	if _, err := standard.SignedInGet(actor(rbac.User), e.std, write, id); err == nil {
		t.Error("get with a write permission: no error")
	}
	if _, err := standard.SignedInBulkGet(actor(rbac.User), e.std, write, []entity.DomainID{id}); err == nil {
		t.Error("bulk get with a write permission: no error")
	}
	if _, err := standard.SignedInBulkGet(actor(rbac.User), e.std, read, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("no item: error = %v, want InvalidInput", err)
	}
	if _, err := standard.SignedInBulkGet(actor(rbac.User), e.std, read, []entity.DomainID{id, id}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an item twice: error = %v, want InvalidInput", err)
	}
}

func TestSignedInSearchSearchesTheWholeTableForAUser(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO domains (name, state) VALUES ('public-a', 'ready')`); err != nil {
		t.Fatal(err)
	}
	spec, err := search.NewSpec(search.SpecOptions{Table: schema.Domains, Entity: domain.Type(), ID: schema.DomainsID, CreatedAt: schema.DomainsCreatedAt})
	if err != nil {
		t.Fatal(err)
	}
	rows := publicRows{searchRows{searcher: search.New(spec, foundScanner{})}}

	res, err := standard.SignedInSearch(actor(rbac.User), e.std, rows, pageInput{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total < 1 || len(res.Items) == 0 {
		t.Errorf("result = %+v, want the rows of the table", res)
	}
}
