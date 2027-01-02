package workerdatasource_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	workerdatasource "github.com/lablup/backend.ai/internal/store/worker/datasource"
)

func TestTheWorkerCreatesAndReadsTheDefaultDataSource(t *testing.T) {
	pool := dbtest.New(t)
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	s, err := workerdatasource.New(pool, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.Default(t.Context(), datasource.SignalMetric); err != nil || found {
		t.Fatalf("found = %v, err = %v, want none", found, err)
	}
	// The data source the prometheus plugin bootstraps from an address with user information.
	config, err := entityext.EncodeSettings(struct {
		QueryURL string `json:"query_url"`
	}{"http://prometheus:9090"})
	if err != nil {
		t.Fatal(err)
	}
	b := datasource.Bootstrap{
		Name: "default-metric", Signal: datasource.SignalMetric, Kind: "prometheus", Config: config,
		Secret: []byte(`{"username":"reader","password":"pa55word"}`),
	}
	for i, want := range []bool{true, false} {
		if created, err := s.EnsureDefault(t.Context(), b); err != nil || created != want {
			t.Fatalf("start %d: created = %v, err = %v", i, created, err)
		}
	}
	conn, found, err := s.Default(t.Context(), datasource.SignalMetric)
	if err != nil || !found || conn.Kind != "prometheus" || string(conn.Secret) != string(b.Secret) {
		t.Fatalf("default = %+v, %v, %v", conn, found, err)
	}
}

func TestTheNodeLinksFollowTheLinkOfTheAgent(t *testing.T) {
	pool := dbtest.New(t)
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	s, err := workerdatasource.New(pool, secrets)
	if err != nil {
		t.Fatal(err)
	}
	id := func(query string, args ...any) uuid.UUID {
		t.Helper()
		var out uuid.UUID
		if err := pool.QueryRow(t.Context(), query, args...).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	env := id(`INSERT INTO execution_environments (name, kind) VALUES ('cluster-a', 'fake') RETURNING id`)
	profile := id(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('p', 'fifo', '{}') RETURNING id`)
	group := id(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('g', $1) RETURNING id`, profile)
	agent := id(`INSERT INTO agents (name, resource_group_id, execution_environment_id, version, architecture)
		VALUES ('cluster-a_node-1', $1, $2, '1', 'x86_64') RETURNING id`, group, env)
	source := func(name string) uuid.UUID {
		return id(`INSERT INTO data_sources (name, signal, kind, config, secret)
			VALUES ($1, 'metric', 'prometheus', jsonb_build_object('query_url', $2::text), '{"password":"pa55word"}') RETURNING id`, name, "http://"+name)
	}
	a, b := source("a"), source("b")
	environment := entity.NewID[entity.ExecutionEnvironmentKind](env)
	linked := func() string {
		t.Helper()
		links, err := s.NodeLinks(t.Context(), environment, datasource.SignalMetric)
		if err != nil {
			t.Fatal(err)
		}
		if len(links) != 1 || links[0].Node != "node-1" || string(links[0].Source.Secret) != `{"password":"pa55word"}` {
			t.Fatalf("links = %+v", links)
		}
		return links[0].Source.Name
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO agent_data_sources (agent_id, signal, data_source_id) VALUES ($1, 'metric', $2)`, agent, a); err != nil {
		t.Fatal(err)
	}
	if got := linked(); got != "a" {
		t.Fatalf("linked = %s, want a", got)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE agent_data_sources SET data_source_id = $1`, b); err != nil {
		t.Fatal(err)
	}
	if got := linked(); got != "b" {
		t.Fatalf("linked = %s, want b", got)
	}
}
