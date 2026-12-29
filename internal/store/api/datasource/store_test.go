package datasourcestore_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	"github.com/lablup/backend.ai/internal/datasourceplugin/datasourceplugintest"
	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	datasourcestore "github.com/lablup/backend.ai/internal/store/api/datasource"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

func encrypting(t *testing.T) *secret.Pool {
	t.Helper()
	return keyed(t, 1)
}

// keyed returns a secret pool whose key is made of the byte b.
func keyed(t *testing.T, b byte) *secret.Pool {
	t.Helper()
	p, err := secretcol.Config{
		WriteProviderType: secret.ProviderConfig,
		ConfigProvider: &secret.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{
			"v1": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, secret.KeySize)),
		}},
	}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func newStore(t *testing.T, pool *pgxpool.Pool) *datasourcestore.Store {
	t.Helper()
	return storeWith(t, pool, encrypting(t))
}

func storeWith(t *testing.T, pool *pgxpool.Pool, secrets *secret.Pool) *datasourcestore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := datasourcestore.New(datasourcestore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     clientipmaskingstoretest.Recorder(t),
		Graph:     graph.New(),
		Positions: writepos.New(),
		Secrets:   secrets,
		Kinds:     datasourceplugintest.Kinds(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func bootstrap(t *testing.T, address string) datasource.Bootstrap {
	t.Helper()
	b, err := datasourceprometheus.Bootstrap(address)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func count(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM data_sources`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestProcessesThatStartAtOnceCreateOneDefaultAndALaterAddressChangesNothing(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	first := bootstrap(t, "http://first:9090")
	var wg sync.WaitGroup
	created := make(chan bool, 8)
	for range cap(created) {
		wg.Go(func() {
			ok, err := s.EnsureDefault(t.Context(), first)
			if err != nil {
				t.Error(err)
			}
			created <- ok
		})
	}
	wg.Wait()
	close(created)
	n := 0
	for ok := range created {
		if ok {
			n++
		}
	}
	if n != 1 || count(t, pool) != 1 {
		t.Fatalf("created %d times, %d rows, want one", n, count(t, pool))
	}
	if ok, err := s.EnsureDefault(t.Context(), bootstrap(t, "http://second:9090")); err != nil || ok {
		t.Fatalf("a later start created = %v, err = %v", ok, err)
	}
	conn, found, err := s.Default(t.Context(), datasource.SignalMetric)
	if err != nil || !found || !strings.Contains(string(conn.Config.JSON()), "first") {
		t.Fatalf("default = %s, %v, %v, want the first address", conn.Config.JSON(), found, err)
	}
	if _, found, err := s.Default(t.Context(), datasource.SignalLog); err != nil || found {
		t.Fatalf("log default found = %v, err = %v", found, err)
	}
}

func TestTheSecretIsStoredEncrypted(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	if _, err := s.EnsureDefault(t.Context(), bootstrap(t, "http://reader:pa55word@prometheus:9090")); err != nil {
		t.Fatal(err)
	}
	var config, stored string
	if err := pool.QueryRow(t.Context(), `SELECT config::text, secret FROM data_sources`).Scan(&config, &stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(config+stored, "pa55word") || !strings.HasPrefix(stored, "bai-enc:") {
		t.Fatalf("config = %s, secret = %s, want the password encrypted", config, stored)
	}
	conn, _, err := s.Default(t.Context(), datasource.SignalMetric)
	if err != nil || !strings.Contains(string(conn.Secret), "pa55word") {
		t.Fatalf("decrypted secret = %s, err = %v", conn.Secret, err)
	}
	byID, found, err := s.Connection(t.Context(), conn.ID)
	if err != nil || !found || string(byID.Secret) != string(conn.Secret) || byID.Name != conn.Name {
		t.Fatalf("by id = %+v, %v, %v", byID, found, err)
	}
	if _, found, err := s.Connection(t.Context(), entity.NewID[datasourceentity.Kind](uuid.Must(uuid.NewV7()))); err != nil || found {
		t.Fatalf("missing: found = %v, %v", found, err)
	}
}

func TestTheSchemaRejectsASecondDefaultAndANodeMappingOfAnotherSignal(t *testing.T) {
	pool := dbtest.New(t)
	exec := func(sql string, args ...any) error {
		_, err := pool.Exec(t.Context(), sql, args...)
		return err
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	rejected := func(err error, constraint string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), constraint) {
			t.Fatalf("err = %v, want the constraint %s", err, constraint)
		}
	}
	const insert = `INSERT INTO data_sources (name, signal, kind, is_default) VALUES ($1, $2, 'prometheus', $3)`
	must(exec(insert, "a", "metric", true))
	must(exec(insert, "b", "metric", false))
	must(exec(insert, "c", "log", true))
	rejected(exec(insert, "d", "metric", true), "uq_data_sources_default_signal")
	rejected(exec(insert, "a", "metric", false), "uq_data_sources_name")

	var profile, group, agent string
	scan := func(dst *string, sql string, args ...any) {
		t.Helper()
		must(pool.QueryRow(t.Context(), sql, args...).Scan(dst))
	}
	scan(&profile, `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	scan(&group, `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile)
	scan(&agent, `INSERT INTO agents (name, resource_group_id, version, architecture) VALUES ('a1', $1, '1', 'x86_64') RETURNING id`, group)
	const mapping = `INSERT INTO agent_data_sources (agent_id, signal, data_source_id)
		SELECT $1, $2, id FROM data_sources WHERE name = $3`
	rejected(exec(mapping, agent, "log", "a"), "fk_agent_data_sources_data_source_id_data_sources")
	must(exec(mapping, agent, "metric", "a"))
	rejected(exec(`DELETE FROM data_sources WHERE name = 'a'`), "fk_agent_data_sources_data_source_id_data_sources")
	must(exec(`DELETE FROM agents WHERE id = $1`, agent))
	var left int
	must(pool.QueryRow(t.Context(), `SELECT count(*) FROM agent_data_sources`).Scan(&left))
	if left != 0 {
		t.Fatalf("%d mappings left after the agent was deleted, want none", left)
	}
	must(exec(`DELETE FROM data_sources WHERE name = 'a'`))
}

func TestASecretThatCannotBeReadAnswers503(t *testing.T) {
	pool := dbtest.New(t)
	if _, err := newStore(t, pool).EnsureDefault(t.Context(), bootstrap(t, "http://reader:pa55word@prometheus:9090")); err != nil {
		t.Fatal(err)
	}
	other := storeWith(t, pool, keyed(t, 2))
	_, found, err := other.Default(t.Context(), datasource.SignalMetric)
	var unreadable *datasource.SecretError
	if !found || !errors.As(err, &unreadable) {
		t.Fatalf("found = %v, err = %v, want a SecretError", found, err)
	}
	metrics, err := datasourceplugin.NewDefaultMetrics(other, datasourceplugin.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	_, err = metrics.Instant(t.Context(), "1", time.Now())
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code() != "metric-preset_read_unavailable" || !strings.Contains(err.Error(), "the secret cannot be read") {
		t.Fatalf("err = %v, want unavailable with the secret as the reason", err)
	}
}

// A data source of the bootstrap name that is not the default leaves the signal without one.
func TestANameThatIsTakenCreatesNoDefault(t *testing.T) {
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO data_sources (name, signal, kind) VALUES ($1, 'metric', 'prometheus')`, datasourceprometheus.DefaultName); err != nil {
		t.Fatal(err)
	}
	done, err := datasourceplugin.EnsureDefault(t.Context(), newStore(t, pool), bootstrap(t, "http://first:9090"))
	if err != nil || done {
		t.Fatalf("done = %v, err = %v, want no default", done, err)
	}
}

// The queries go to the default data source as the row is at each query.
func TestTheDefaultMetricsFollowTheRow(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	registry := datasourceplugin.NewRegistry()
	provider, err := datasourceprometheus.NewProvider(datasourceprometheus.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := datasourceplugin.Register(registry, provider); err != nil {
		t.Fatal(err)
	}
	metrics, err := datasourceplugin.NewDefaultMetrics(s, registry)
	if err != nil {
		t.Fatal(err)
	}
	serve := func(value string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"scalar","result":[1,"` + value + `"]}}`))
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	query := func() string {
		t.Helper()
		got, err := metrics.Instant(t.Context(), "1", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return got.Result[0].Values[0].Value
	}
	if _, err := metrics.Instant(t.Context(), "1", time.Now()); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("err = %v, want not configured", err)
	}
	if _, err := s.EnsureDefault(t.Context(), bootstrap(t, serve("1"))); err != nil {
		t.Fatal(err)
	}
	if got := query(); got != "1" {
		t.Fatalf("value = %s, want 1", got)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE data_sources SET config = jsonb_build_object('query_url', $1::text)`, serve("2")); err != nil {
		t.Fatal(err)
	}
	if got := query(); got != "2" {
		t.Fatalf("value = %s, want the changed address to apply", got)
	}
}

func TestAConfigTheSchemaRejectsNamesTheField(t *testing.T) {
	pool := dbtest.New(t)
	for config, want := range map[string]string{
		`[]`: "config must be a JSON object",
		`{"query_url":"` + strings.Repeat("a", 8192) + `"}`: "config is over the size limit",
	} {
		_, err := pool.Exec(t.Context(), `INSERT INTO data_sources (name, signal, kind, config) VALUES ('a', 'metric', 'prometheus', $1::jsonb)`, config)
		var e *errcode.Error
		if got := db.TranslateError(err, datasourceentity.Kind{}.Type(), errcode.Create); !errors.As(got, &e) || e.Kind != errcode.InvalidInput || e.Msg != want {
			t.Errorf("error = %v, want InvalidInput %q", got, want)
		}
	}
}
