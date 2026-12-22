package datasourcestore_test

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/secret"
	datasourcestore "github.com/lablup/backend.ai/internal/store/api/datasource"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

func encrypting(t *testing.T) *secret.Pool {
	t.Helper()
	p, err := secretcol.Config{
		WriteProviderType: secret.ProviderConfig,
		ConfigProvider: &secret.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{
			"v1": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, secret.KeySize)),
		}},
	}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func newStore(t *testing.T, pool *pgxpool.Pool) *datasourcestore.Store {
	t.Helper()
	s, err := datasourcestore.New(pool, encrypting(t))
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

	// The mapping needs an agent row; the foreign key of the data source is checked without one.
	must(exec(`ALTER TABLE agent_data_sources DROP CONSTRAINT fk_agent_data_sources_agent_id_agents`))
	const mapping = `INSERT INTO agent_data_sources (agent_id, signal, data_source_id)
		SELECT uuid_generate_v7(), $1, id FROM data_sources WHERE name = $2`
	rejected(exec(mapping, "log", "a"), "fk_agent_data_sources_data_source_id_data_sources")
	must(exec(mapping, "metric", "a"))
	rejected(exec(`DELETE FROM data_sources WHERE name = 'a'`), "fk_agent_data_sources_data_source_id_data_sources")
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
