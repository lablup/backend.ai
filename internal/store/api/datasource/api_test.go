package datasourcestore_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/lablup/backend.ai/internal/datasourceplugin/datasourceplugintest"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	datasourcestore "github.com/lablup/backend.ai/internal/store/api/datasource"
	"github.com/lablup/backend.ai/internal/store/api/datasource/datasourcestoretest"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
)

func input(name string, isDefault bool) datasource.CreateInput {
	return datasource.CreateInput{
		Name: name, Signal: datasource.SignalMetric, Kind: "prometheus",
		Config: json.RawMessage(`{"query_url":"http://prometheus:9090"}`), IsDefault: isDefault,
	}
}

func create(t *testing.T, e *datasourcestoretest.Env, in datasource.CreateInput) datasource.DataSource {
	t.Helper()
	v, err := e.Store.Create(e.Admin, in)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func wantKind(t *testing.T, err error, kind errcode.Kind) {
	t.Helper()
	var e *errcode.Error
	if !errors.As(err, &e) || e.Kind != kind {
		t.Fatalf("err = %v, want %v", err, kind)
	}
}

func setDefault(v bool) datasource.UpdateInput { return datasource.UpdateInput{IsDefault: &v} }

func TestTheDefaultOfASignalIsOne(t *testing.T) {
	e := datasourcestoretest.New(t, dbtest.New(t), datasourceplugintest.Kinds(t))
	a := create(t, e, input("a", true))
	_, err := e.Store.Create(e.Admin, input("b", true))
	wantKind(t, err, errcode.Conflict)
	b, c := create(t, e, input("b", false)), create(t, e, input("c", false))
	const defaults = `SELECT count(*) FROM data_sources WHERE is_default`

	moved, err := e.Store.Update(e.Admin, b.ID, setDefault(true))
	if err != nil || !moved.IsDefault || e.Count(t, defaults) != 1 {
		t.Fatalf("moved = %+v, err = %v", moved, err)
	}
	if old, err := e.Store.Get(e.Admin, a.ID); err != nil || old.IsDefault {
		t.Fatalf("old default = %+v, %v", old, err)
	}

	var wg sync.WaitGroup
	for range 4 {
		for _, id := range []datasourceentity.DataSourceID{a.ID, b.ID, c.ID} {
			wg.Go(func() {
				if _, err := e.Store.Update(e.Admin, id, setDefault(true)); err != nil {
					t.Errorf("concurrent move: %v", err)
				}
			})
		}
	}
	wg.Wait()
	if n := e.Count(t, defaults); n != 1 {
		t.Fatalf("%d defaults after concurrent moves, want one", n)
	}

	for _, id := range []datasourceentity.DataSourceID{a.ID, b.ID, c.ID} {
		if _, err := e.Store.Update(e.Admin, id, setDefault(false)); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.Count(t, defaults); n != 0 {
		t.Fatalf("%d defaults, want none", n)
	}
}

func TestTheSecretIsWriteOnly(t *testing.T) {
	e := datasourcestoretest.New(t, dbtest.New(t), datasourceplugintest.Kinds(t))
	in := input("a", false)
	in.Secret = json.RawMessage(`{"username":"reader","password":"pa55word"}`)
	v := create(t, e, in)
	if !v.HasSecret {
		t.Fatalf("created = %+v, want a secret", v)
	}
	update := func(in datasource.UpdateInput) datasource.DataSource {
		t.Helper()
		got, err := e.Store.Update(e.Admin, v.ID, in)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	config := datasource.UpdateInput{Config: json.RawMessage(`{"query_url":"http://other:9090"}`)}
	if got := update(config); !got.HasSecret {
		t.Fatalf("after a config change = %+v, want the secret kept", got)
	}
	got, err := e.Store.Get(e.Admin, v.ID)
	if err != nil || !got.HasSecret {
		t.Fatalf("got = %+v, %v", got, err)
	}
	page, err := e.Store.GlobalSearch(e.Monitor, datasource.SearchInput{})
	if err != nil || len(page.Items) != 1 || !page.Items[0].HasSecret {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if got := update(datasource.UpdateInput{Secret: patch.Null[json.RawMessage]()}); got.HasSecret {
		t.Fatalf("after null = %+v, want no secret", got)
	}
	if got := update(datasource.UpdateInput{Secret: patch.Set(json.RawMessage(`{"password":"pa55word"}`))}); !got.HasSecret {
		t.Fatalf("after set = %+v, want a secret", got)
	}
	if n := e.Count(t, `SELECT count(*) FROM audit_logs`); n == 0 {
		t.Fatal("no audit record of the writes")
	}
	if n := e.Count(t, `SELECT count(*) FROM audit_logs a WHERE a::text LIKE '%pa55word%'`); n != 0 {
		t.Fatalf("%d audit records hold the secret", n)
	}
}

func TestAWrongKindConfigOrSecretIsInvalid(t *testing.T) {
	e := datasourcestoretest.New(t, dbtest.New(t), datasourceplugintest.Kinds(t))
	v := create(t, e, input("a", false))
	unknown := input("b", false)
	unknown.Kind = "tape"
	config := input("b", false)
	config.Config = json.RawMessage(`{"query_url":"http://u:pa55word@prometheus:9090"}`)
	secret := input("b", false)
	secret.Secret = json.RawMessage(`{"token":"pa55word"}`)
	signal := input("b", false)
	signal.Signal = datasource.SignalLog
	for name, in := range map[string]datasource.CreateInput{"kind": unknown, "config": config, "secret": secret, "signal": signal} {
		t.Run(name, func(t *testing.T) {
			_, err := e.Store.Create(e.Admin, in)
			wantKind(t, err, errcode.InvalidInput)
		})
	}
	_, err := e.Store.Update(e.Admin, v.ID, datasource.UpdateInput{Config: json.RawMessage(`{"query_url":"ftp://x"}`)})
	wantKind(t, err, errcode.InvalidInput)
}

func TestLinksAndPurge(t *testing.T) {
	e := datasourcestoretest.New(t, dbtest.New(t), datasourceplugintest.Kinds(t))
	def := create(t, e, input("default", true))
	a, b := create(t, e, input("a", false)), create(t, e, input("b", false))
	agent := e.Agent(t)
	link := func(s datasource.DataSource) datasource.AgentPair {
		return datasource.AgentPair{DataSourceID: s.ID, AgentID: agent}
	}
	for _, s := range []datasource.DataSource{a, a, b} {
		if _, err := e.Store.Link(e.Admin, link(s)); err != nil {
			t.Fatal(err)
		}
	}
	of, err := e.Store.ListByAgents(e.Admin, []entity.AgentID{agent})
	if err != nil || len(of.Successes) != 1 || len(of.Successes[0].Links) != 1 || of.Successes[0].Links[0].DataSourceID != b.ID {
		t.Fatalf("links of the agent = %+v, %v, want the second data source", of, err)
	}
	under, err := e.Store.ListAgents(e.Monitor, datasource.AgentListInput{DataSources: []datasourceentity.DataSourceID{a.ID, b.ID}})
	if err != nil || len(under.Successes) != 2 || under.Successes[0].Page.Total != 0 || under.Successes[1].Page.Total != 1 {
		t.Fatalf("agents under = %+v, %v", under, err)
	}
	all, err := e.Store.SearchAgents(e.Admin, datasource.AgentSearchInput{Filter: datasource.AgentFilter{DataSourceID: &query.UUIDFilter{Equals: new(b.ID.UUID())}}})
	if err != nil || all.Total != 1 || all.Items[0].Signal != datasource.SignalMetric {
		t.Fatalf("search = %+v, %v", all, err)
	}

	_, err = e.Store.Purge(e.Admin, def.ID)
	wantKind(t, err, errcode.Conflict)
	_, err = e.Store.Purge(e.Admin, b.ID)
	wantKind(t, err, errcode.Conflict)
	_, err = e.Store.Purge(e.Admin, entity.NewID[datasourceentity.Kind](agent.UUID()))
	wantKind(t, err, errcode.NotFound)
	if _, err := e.Store.Unlink(e.Admin, link(b)); err != nil {
		t.Fatal(err)
	}
	_, err = e.Store.Unlink(e.Admin, link(b))
	wantKind(t, err, errcode.NotFound)
	if _, err := e.Store.Purge(e.Admin, b.ID); err != nil {
		t.Fatal(err)
	}

	res, err := e.Store.PartialBulkLink(e.Admin, []datasource.AgentPair{link(a), link(b)})
	if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 {
		t.Fatalf("partial link = %+v, %v", res, err)
	}
	if res, err = e.Store.PartialBulkUnlink(e.Admin, []datasource.AgentPair{link(a)}); err != nil || len(res.Successes) != 1 {
		t.Fatalf("partial unlink = %+v, %v", res, err)
	}
}

func TestOnlyASuperadminWritesAndAMonitorReads(t *testing.T) {
	e := datasourcestoretest.New(t, dbtest.New(t), datasourceplugintest.Kinds(t))
	v := create(t, e, input("a", false))
	agent := e.Agent(t)
	pair := datasource.AgentPair{DataSourceID: v.ID, AgentID: agent}
	for name, ctx := range map[string]context.Context{"user": e.User, "monitor": e.Monitor} {
		t.Run(name, func(t *testing.T) {
			_, err := e.Store.Create(ctx, input("b", false))
			wantKind(t, err, errcode.Forbidden)
			_, err = e.Store.Update(ctx, v.ID, setDefault(true))
			wantKind(t, err, errcode.Forbidden)
			_, err = e.Store.Purge(ctx, v.ID)
			wantKind(t, err, errcode.Forbidden)
			_, err = e.Store.Link(ctx, pair)
			wantKind(t, err, errcode.Forbidden)
			_, err = e.Store.Unlink(ctx, pair)
			wantKind(t, err, errcode.Forbidden)
		})
	}
	if _, err := e.Store.Get(e.Monitor, v.ID); err != nil {
		t.Fatalf("monitor get: %v", err)
	}
	_, err := e.Store.Get(e.User, v.ID)
	wantKind(t, err, errcode.Forbidden)
	_, err = e.Store.GlobalSearch(e.User, datasource.SearchInput{})
	wantKind(t, err, errcode.Forbidden)
	_, err = e.Store.SearchAgents(e.User, datasource.AgentSearchInput{})
	wantKind(t, err, errcode.Forbidden)
}

func TestTheDataSourceOfTheStartUpIsInTheAPI(t *testing.T) {
	e := datasourcestoretest.New(t, dbtest.New(t), datasourceplugintest.Kinds(t))
	if _, err := e.Store.EnsureDefault(t.Context(), bootstrap(t, "http://reader:pa55word@prometheus:9090")); err != nil {
		t.Fatal(err)
	}
	page, err := e.Store.GlobalSearch(e.Admin, datasource.SearchInput{})
	if err != nil || len(page.Items) != 1 || !page.Items[0].IsDefault || !page.Items[0].HasSecret {
		t.Fatalf("page = %+v, %v", page, err)
	}
}

func TestTheSearchOrdersOfDataSourcesAreServedByAnIndex(t *testing.T) {
	e := datasourcestoretest.New(t, dbtest.New(t), datasourceplugintest.Kinds(t))
	spec, orders := datasourcestore.SpecOf(e.Store)
	searchtest.CheckOrderIndexes(t, e.Pool, spec, orders)
}
