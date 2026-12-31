package resolver_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/domain/domainstoretest"
)

// countingOps counts the bulk reads the node loaders make.
type countingOps struct {
	domainapi.Ops
	domains atomic.Int64
}

// countingRegistries counts the bulk reads of the relations the node loaders make.
type countingRegistries struct {
	domainapi.RegistryOps
	relations atomic.Int64
}

func (c *countingOps) BulkGet(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	c.domains.Add(1)
	return c.Ops.BulkGet(ctx, ids)
}

func (c *countingRegistries) BulkGet(ctx context.Context, items []domain.RegistryRelation) (query.Partial[domain.RegistryRelation, domain.RegistryRelation], error) {
	c.relations.Add(1)
	return c.RegistryOps.BulkGet(ctx, items)
}

// Every `node` and `nodes` field of one request reads each type once.
func TestNodesOfOneRequestAreOneBulkReadPerType(t *testing.T) {
	env := domainstoretest.New(t, migrationtest.New(t))
	ops := &countingOps{Ops: env.Store}
	regs := &countingRegistries{RegistryOps: env.Store.Registries()}
	res, err := resolver.New(domainapi.Stores{Domains: ops, Registries: regs}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	res.Options.NodeWait = 200 * time.Millisecond
	a := &api{env: env, h: resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)}

	one, two := env.Create(t, "one"), env.Create(t, "two")
	reg := env.Registry(t, "reg")
	for _, d := range []domain.Domain{one, two} {
		wantOK(t, a.admin(t, linkMutation, map[string]any{"input": map[string]any{"domainId": idOf(d), "containerRegistryId": reg.UUID().String()}}))
	}
	pairOne := compat.EncodePairID("DomainContainerRegistry", one.ID.UUID(), reg.UUID())
	pairTwo := compat.EncodePairID("DomainContainerRegistry", two.ID.UUID(), reg.UUID())
	missing := compat.EncodeRelayID("Domain", reg.UUID())

	const q = `query($d1: ID!, $d2: ID!, $p1: ID!, $p2: ID!, $none: ID!, $all: [ID!]!) {
		a: node(id: $d1) { id } b: node(id: $d2) { id } c: node(id: $p1) { id } d: node(id: $p2) { id } e: node(id: $none) { id }
		all: nodes(ids: $all) { id } }`
	r := a.admin(t, q, map[string]any{
		"d1": relayID(one), "d2": relayID(two), "p1": pairOne, "p2": pairTwo, "none": missing,
		"all": []string{relayID(two), pairTwo, relayID(one), pairOne, missing},
	})
	wantOK(t, r)
	if got := ops.domains.Load(); got != 1 {
		t.Errorf("domain bulk reads = %d, want 1", got)
	}
	if got := regs.relations.Load(); got != 1 {
		t.Errorf("relation bulk reads = %d, want 1", got)
	}
	if n := node(t, r, "a"); n["id"] != relayID(one) {
		t.Errorf("a = %v", n)
	}
	if n := node(t, r, "d"); n["id"] != pairTwo {
		t.Errorf("d = %v", n)
	}
	if string(r.Data["e"]) != "null" {
		t.Errorf("e = %s, want null", r.Data["e"])
	}
	var all []map[string]any
	if err := json.Unmarshal(r.Data["all"], &all); err != nil {
		t.Fatal(err)
	}
	if len(all) != 5 || all[0]["id"] != relayID(two) || all[1]["id"] != pairTwo || all[2]["id"] != relayID(one) || all[3]["id"] != pairOne || all[4] != nil {
		t.Errorf("nodes = %v, want the order of the ids with null for the missing one", all)
	}

	// Another request has its own loaders and reads again.
	wantOK(t, a.admin(t, `query($id: ID!) { node(id: $id) { id } }`, map[string]any{"id": relayID(one)}))
	if got := ops.domains.Load(); got != 2 {
		t.Errorf("domain bulk reads after a second request = %d, want 2", got)
	}
}
