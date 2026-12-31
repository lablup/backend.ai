package resolver_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/domain/domainstoretest"
)

// searchOps keeps the input of every domain search.
type searchOps struct {
	domainapi.Ops
	inputs []domain.SearchInput
}

func (s *searchOps) GlobalSearch(ctx context.Context, in domain.SearchInput) (query.Result[domain.Domain], error) {
	s.inputs = append(s.inputs, in)
	return s.Ops.GlobalSearch(ctx, in)
}

func TestDomainSearchReadsOnlyTheSelectedParts(t *testing.T) {
	env := domainstoretest.New(t, migrationtest.New(t))
	ops := &searchOps{Ops: env.Store}
	res, err := resolver.New(domainapi.Stores{Domains: ops, Registries: env.Store.Registries()}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	a := &api{env: env, h: resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)}
	for _, n := range []string{"alpha", "beta", "gamma"} {
		env.Create(t, n)
	}

	cases := []struct {
		name  string
		field string
		skip  query.Skip
		want  string
	}{
		{"total only", `totalCount`, query.Skip{Items: true}, `{"totalCount":3}`},
		{"items only", `items { name }`, query.Skip{Total: true}, `{"items":[{"name":"gamma"},{"name":"beta"}]}`},
		{"both", `items { name } totalCount`, query.Skip{}, `{"items":[{"name":"gamma"},{"name":"beta"}],"totalCount":3}`},
		{"neither", `__typename`, query.Skip{Total: true, Items: true}, `{"__typename":"DomainPage"}`},
		{"an alias", `n: totalCount`, query.Skip{Items: true}, `{"n":3}`},
		{"a fragment", `... on DomainPage { totalCount }`, query.Skip{Items: true}, `{"totalCount":3}`},
		{"a skipped field", `items @skip(if: true) { name } totalCount`, query.Skip{Items: true}, `{"totalCount":3}`},
		{"an included field", `items @include(if: false) { name } totalCount`, query.Skip{Items: true}, `{"totalCount":3}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ops.inputs = nil
			r := a.admin(t, `{ adminDomains(limit: 2) { `+c.field+` } }`, nil)
			wantOK(t, r)
			if len(ops.inputs) != 1 || ops.inputs[0].Skip != c.skip {
				t.Fatalf("search inputs = %+v, want one with skip %+v", ops.inputs, c.skip)
			}
			if got := string(r.Data["adminDomains"]); got != c.want {
				t.Errorf("data = %s, want %s", got, c.want)
			}
		})
	}
}

func TestHistorySearchReadsOnlyTheSelectedParts(t *testing.T) {
	const target = `target: { type: "domain", id: "0192f4a0-0000-7000-8000-00000000aaaa" }`
	cases := []struct {
		name      string
		selection string
		skip      query.Skip
		want      string
	}{
		{"nodes", `edges { node { id } }`, query.Skip{}, `{"edges":[{"node":{"id":"0192f4a0-0000-7000-8000-000000000001"}},{"node":{"id":"0192f4a0-0000-7000-8000-000000000002"}}]}`},
		{"nodes and page info", `edges { node { id } } pageInfo { hasNextPage }`, query.Skip{}, `{"edges":[{"node":{"id":"0192f4a0-0000-7000-8000-000000000001"}},{"node":{"id":"0192f4a0-0000-7000-8000-000000000002"}}],"pageInfo":{"hasNextPage":true}}`},
		{"cursors only", `edges { cursor }`, query.Skip{Items: true}, `{"edges":[{"cursor":"c1"},{"cursor":"c2"}]}`},
		{"page info only", `pageInfo { hasNextPage startCursor endCursor }`, query.Skip{Items: true}, `{"pageInfo":{"hasNextPage":true,"startCursor":"c1","endCursor":"c2"}}`},
		{"neither", `__typename`, query.Skip{Items: true, Cursors: true}, `{"__typename":"TransitionHistoryConnection"}`},
		{"a fragment", `... on TransitionHistoryConnection { pageInfo { hasNextPage } }`, query.Skip{Items: true}, `{"pageInfo":{"hasNextPage":true}}`},
		{"a skipped edge list", `edges @skip(if: true) { node { id } } pageInfo { hasNextPage }`, query.Skip{Items: true}, `{"pageInfo":{"hasNextPage":true}}`},
	}
	for _, c := range cases {
		t.Run("admin "+c.name, func(t *testing.T) {
			ops := &historyapitest.Fake{Page: history.CursorPage{Items: historyapitest.Items(2), HasNext: true}}
			res := post(t, ops, `{ adminTransitionHistoryConnection(first: 2) { `+c.selection+` } }`, nil)
			if len(res.Errors) > 0 {
				t.Fatalf("errors = %+v", res.Errors)
			}
			if ops.Global == nil || ops.Global.Skip != c.skip {
				t.Fatalf("input = %+v, want skip %+v", ops.Global, c.skip)
			}
			if got := string(res.Data["adminTransitionHistoryConnection"]); got != c.want {
				t.Errorf("data = %s, want %s", got, c.want)
			}
		})
		t.Run("scoped "+c.name, func(t *testing.T) {
			ops := &historyapitest.Fake{Page: history.CursorPage{Items: historyapitest.Items(2), HasNext: true}}
			res := post(t, ops, `{ scopedTransitionHistoryConnection(`+target+`, first: 2) { `+c.selection+` } }`, nil)
			if len(res.Errors) > 0 {
				t.Fatalf("errors = %+v", res.Errors)
			}
			if ops.Scoped == nil || ops.Scoped.Skip != c.skip {
				t.Fatalf("input = %+v, want skip %+v", ops.Scoped, c.skip)
			}
			var got map[string]json.RawMessage
			if err := json.Unmarshal(res.Data["scopedTransitionHistoryConnection"], &got); err != nil {
				t.Fatal(err)
			}
			var want map[string]json.RawMessage
			if err := json.Unmarshal([]byte(c.want), &want); err != nil {
				t.Fatal(err)
			}
			for k, v := range want {
				if !slices.Equal(got[k], v) {
					t.Errorf("%s = %s, want %s", k, got[k], v)
				}
			}
		})
	}
}
