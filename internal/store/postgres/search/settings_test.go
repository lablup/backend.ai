package search_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/api/implshape"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/implementation"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
	"github.com/lablup/backend.ai/internal/store/postgres/search"
)

const (
	implRows schema.Table = "search_impls"

	colImplID       schema.Col[uuid.UUID]               = "search_impls.id"
	colImplCreated  schema.Col[time.Time]               = "search_impls.created_at"
	colImplName     schema.Col[string]                  = "search_impls.name"
	colImplSettings schema.Col[implementation.Settings] = "search_impls.settings"
	colTagSettings  schema.Col[implementation.Settings] = "search_tags.settings"

	implEntity entity.Type = "impl_row"
)

type implRow struct {
	ID       uuid.UUID
	Name     string
	Settings implementation.Settings
}

func scanImpl(r search.Row) (implRow, error) {
	var v implRow
	err := r.Scan(&v.ID, &v.Name, &v.Settings)
	return v, err
}

func implColumns() []schema.AnyCol { return []schema.AnyCol{colImplID, colImplName, colImplSettings} }

type implSettings struct {
	URL      string `json:"url"`
	Project  string `json:"project,omitempty"`
	Insecure bool   `json:"insecure,omitempty"`
	Retries  int    `json:"retries,omitempty"`
}

type noBehavior struct{}

func implRegistry(t testing.TB) *implementation.Registry[noBehavior] {
	t.Helper()
	r := implementation.NewRegistry[noBehavior]("item")
	shape, err := implshape.NewStruct[implSettings](nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []implementation.Definition[noBehavior]{
		{Name: "docker", BuiltIn: true, Settings: shape, QueryKeys: []implementation.QueryKey{
			{Name: "project", Type: implementation.KeyString},
			{Name: "insecure", Type: implementation.KeyBoolean},
			{Name: "retries", Type: implementation.KeyInteger},
		}},
		{Name: "harbor", BuiltIn: true, Settings: shape, QueryKeys: []implementation.QueryKey{
			{Name: "project", Type: implementation.KeyString},
		}},
	} {
		if err := r.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func implSpec(t testing.TB) *search.Spec {
	t.Helper()
	s, err := search.NewSpec(implRows,
		search.WithEntity(implEntity), search.WithID(colImplID), search.WithCreatedAt(colImplCreated))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func contains(r implementation.QueryChecker, name *implementation.Name, conds ...implementation.KeyValue) search.Cond {
	return search.SettingsContains(
		search.SettingsColumns{Name: colImplName, Settings: colImplSettings},
		search.SettingsFilter{Keys: r, Name: name, Conds: conds})
}

func ptrName(n implementation.Name) *implementation.Name { return &n }

func TestSettingsContainsUsesDeclaredKeysOnly(t *testing.T) {
	t.Parallel()
	r := implRegistry(t)
	s := implSpec(t)
	docker, harbor := ptrName("docker"), ptrName("harbor")

	st, err := s.Statement(search.Query{Columns: implColumns(), Where: contains(r, docker,
		implementation.KeyValue{Key: "project", Value: implementation.StringValue("p1")},
		implementation.KeyValue{Key: "retries", Value: implementation.IntegerValue(3)},
	)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(st.SQL, `"search_impls"."settings" @> $2::jsonb`) {
		t.Fatalf("SQL: %s", st.SQL)
	}
	if len(st.Args) < 2 || st.Args[1] != `{"project":"p1","retries":3}` {
		t.Fatalf("args: %v", st.Args)
	}

	// Without a name the search is limited to the implementations that declare the key.
	nameless, err := s.Statement(search.Query{Columns: implColumns(), Where: contains(r, nil,
		implementation.KeyValue{Key: "project", Value: implementation.StringValue("p1")})})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := nameless.Args[0].([]string); !ok || len(got) != 2 || got[0] != "docker" || got[1] != "harbor" {
		t.Fatalf("names %v", nameless.Args[0])
	}
	only, err := s.Statement(search.Query{Columns: implColumns(), Where: contains(r, nil,
		implementation.KeyValue{Key: "insecure", Value: implementation.BooleanValue(true)})})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := only.Args[0].([]string); !ok || len(got) != 1 || got[0] != "docker" {
		t.Fatalf("names %v", only.Args[0])
	}

	rejected := map[string]search.Cond{
		"undeclared key": contains(r, docker,
			implementation.KeyValue{Key: "url", Value: implementation.StringValue("u")}),
		"undeclared key without a name": contains(r, nil,
			implementation.KeyValue{Key: "url", Value: implementation.StringValue("u")}),
		"key of another implementation": contains(r, harbor,
			implementation.KeyValue{Key: "retries", Value: implementation.IntegerValue(1)}),
		"value of another type": contains(r, docker,
			implementation.KeyValue{Key: "project", Value: implementation.IntegerValue(1)}),
		"no condition": contains(r, docker),
		"invalid inside Or": search.Or(contains(r, docker,
			implementation.KeyValue{Key: "url", Value: implementation.StringValue("u")})),
	}
	for name, cond := range rejected {
		t.Run(name, func(t *testing.T) {
			q := search.Query{Columns: implColumns(), Where: cond}
			_, err := s.Statement(q)
			wantKind(t, err, errcode.InvalidInput)
			_, err = search.New(s, scanImpl).Admin(t.Context(), nil, q)
			wantKind(t, err, errcode.InvalidInput)
		})
	}

	t.Run("column of another table", func(t *testing.T) {
		other := search.SettingsContains(search.SettingsColumns{Name: colImplName, Settings: colTagSettings}, search.SettingsFilter{
			Keys: r, Conds: []implementation.KeyValue{{Key: "insecure", Value: implementation.BooleanValue(true)}}})
		_, err := s.Statement(search.Query{Columns: implColumns(), Where: other})
		if err == nil || !strings.Contains(err.Error(), "another table") {
			t.Fatalf("err = %v", err)
		}
	})
}

// The DDL below is the migration pattern of an entity with implementations
// (migrations/AGENTS.md, "Implementation settings").
const implDDL = `CREATE TABLE search_impls (
	id uuid PRIMARY KEY DEFAULT public.uuid_generate_v7(),
	name varchar NOT NULL,
	settings jsonb NOT NULL DEFAULT '{}',
	created_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT ck_search_impls_settings_object CHECK (jsonb_typeof(settings) = 'object'),
	CONSTRAINT ck_search_impls_settings_size CHECK (octet_length(settings::text) <= 8192)
);
CREATE INDEX ix_search_impls_settings ON search_impls USING gin (settings jsonb_path_ops)`

func implPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), implDDL); err != nil {
		t.Fatal(err)
	}
	return pool
}

func insertImpl(t *testing.T, pool *pgxpool.Pool, name string, s implementation.Settings) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `INSERT INTO search_impls (name, settings) VALUES ($1, $2)`, name, s); err != nil {
		t.Fatal(err)
	}
}

func mustSettings(t *testing.T, raw string) implementation.Settings {
	t.Helper()
	s, err := implementation.NewSettings([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSettingsColumnChecks(t *testing.T) {
	pool := implPool(t)
	ctx := t.Context()
	insertImpl(t, pool, "docker", mustSettings(t, `{"url":"u"}`))

	for name, raw := range map[string]string{
		"array":  `[1]`,
		"string": `"x"`,
		"number": `1`,
		"null":   `null`,
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO search_impls (name, settings) VALUES ('x', $1::jsonb)`, raw); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
	over := `{"k":"` + strings.Repeat("x", 8192) + `"}`
	if _, err := pool.Exec(ctx, `INSERT INTO search_impls (name, settings) VALUES ('x', $1::jsonb)`, over); err == nil {
		t.Error("a value over 8KB is accepted")
	}
	// The limit of the Go type is the limit of the CHECK.
	fit := `{"k":"` + strings.Repeat("x", implementation.MaxSettingsSize-9) + `"}`
	if _, err := pool.Exec(ctx, `INSERT INTO search_impls (name, settings) VALUES ('x', $1::jsonb)`, fit); err != nil {
		t.Errorf("a value at the limit is rejected: %v", err)
	}
	// The Go check and the CHECK agree on a number with an exponent and on escaped characters.
	for _, raw := range []string{`{"n":1e9000}`, `{"n":1e-9000}`} {
		if _, err := implementation.NewSettings([]byte(raw)); err == nil {
			t.Errorf("Go accepts %s", raw)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO search_impls (name, settings) VALUES ('x', $1::jsonb)`, raw); err == nil {
			t.Errorf("the CHECK accepts %s", raw)
		}
	}
	for _, raw := range []string{`{"n":1.5e2}`, `{"v":"` + strings.Repeat(`\u0026`, 1500) + `"}`, `{"v":"` + strings.Repeat("\n", 3000) + `"}`} {
		_, goErr := implementation.NewSettings([]byte(raw))
		_, dbErr := pool.Exec(ctx, `INSERT INTO search_impls (name, settings) VALUES ('x', $1::jsonb)`, raw)
		if (goErr == nil) != (dbErr == nil) {
			t.Errorf("Go %v, CHECK %v for %.40s", goErr, dbErr, raw)
		}
	}
	var def string
	if _, err := pool.Exec(ctx, `INSERT INTO search_impls (name) VALUES ('d')`); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT settings::text FROM search_impls WHERE name = 'd'`).Scan(&def); err != nil || def != "{}" {
		t.Fatalf("default: %q, %v", def, err)
	}
}

func TestSettingsTypeRoundTripsThroughJsonb(t *testing.T) {
	pool := implPool(t)
	in, err := implementation.EncodeSettings(implSettings{URL: "https://r", Project: "p", Retries: 2})
	if err != nil {
		t.Fatal(err)
	}
	insertImpl(t, pool, "docker", in)
	var out implementation.Settings
	if err := pool.QueryRow(t.Context(), `SELECT settings FROM search_impls`).Scan(&out); err != nil {
		t.Fatal(err)
	}
	got, err := implementation.DecodeSettings[implSettings](out)
	if err != nil || got.URL != "https://r" || got.Project != "p" || got.Retries != 2 {
		t.Fatalf("read back %+v, %v", got, err)
	}
}

func TestSettingsContainsSearchesRows(t *testing.T) {
	pool := implPool(t)
	r := implRegistry(t)
	s := implSpec(t)
	rows := []struct{ name, json string }{
		{"docker", `{"url":"a","project":"p1","retries":1}`},
		{"docker", `{"url":"b","project":"p2","insecure":true,"retries":1}`},
		{"harbor", `{"url":"c","project":"p1"}`},
		{"harbor", `{"url":"d","project":"p2"}`},
		// harbor does not declare retries, so this row is not a match of a retries search.
		{"harbor", `{"url":"e","retries":1}`},
	}
	for _, row := range rows {
		insertImpl(t, pool, row.name, mustSettings(t, row.json))
	}
	urls := func(where search.Cond) []string {
		t.Helper()
		res, err := search.New(s, scanImpl).Admin(t.Context(), pool, search.Query{Columns: implColumns(), Where: where})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range res.Items {
			v, err := implementation.DecodeSettings[implSettings](it.Settings)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, v.URL)
		}
		return out
	}
	sameSet := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for _, w := range want {
			found := false
			for _, g := range got {
				found = found || g == w
			}
			if !found {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	}
	str := func(v string) implementation.QueryValue { return implementation.StringValue(v) }
	project := func(v string) implementation.KeyValue { return implementation.KeyValue{Key: "project", Value: str(v)} }
	name := func(n implementation.Name) search.Cond {
		return search.Eq(colImplName, string(n))
	}

	// Without a name, rows of every implementation that declares the key match.
	sameSet(urls(contains(r, nil, project("p1"))), "a", "c")
	// With a name, the name condition narrows them.
	sameSet(urls(search.And(name("docker"), contains(r, ptrName("docker"), project("p1")))), "a")
	// Several keys are AND.
	sameSet(urls(contains(r, ptrName("docker"), project("p2"),
		implementation.KeyValue{Key: "insecure", Value: implementation.BooleanValue(true)})), "b")
	sameSet(urls(contains(r, ptrName("docker"), project("p1"),
		implementation.KeyValue{Key: "insecure", Value: implementation.BooleanValue(true)})))
	// One of a list is Or.
	sameSet(urls(search.Or(
		contains(r, nil, project("p1")),
		contains(r, nil, project("p2")),
	)), "a", "b", "c", "d")
	// An integer matches as a number, not as a string.
	sameSet(urls(contains(r, ptrName("docker"),
		implementation.KeyValue{Key: "retries", Value: implementation.IntegerValue(1)})), "a", "b")
	// A row of an implementation that does not declare the key is left out without a name.
	sameSet(urls(contains(r, nil, implementation.KeyValue{Key: "retries", Value: implementation.IntegerValue(1)})), "a", "b")
	// A value that is a bind argument cannot change the query.
	sameSet(urls(contains(r, nil, project(`p1"} OR 1=1 --`))))
	// Sorting and pagination use the common columns.
	res, err := search.New(s, scanImpl).Admin(t.Context(), pool, search.Query{
		Columns: implColumns(),
		Where:   contains(r, nil, project("p1")),
		Page:    query.Page{Limit: new(1)},
	})
	if err != nil || len(res.Items) != 1 || res.Total != 2 {
		t.Fatalf("page: %+v, %v", res, err)
	}
}

func TestSettingsContainsUsesTheGINIndex(t *testing.T) {
	pool := implPool(t)
	r := implRegistry(t)
	s := implSpec(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO search_impls (name, settings)
		SELECT 'docker', jsonb_build_object('url', i::text, 'project', 'p' || (i % 50)) FROM generate_series(1, 500) AS i`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE search_impls`); err != nil {
		t.Fatal(err)
	}
	st, err := s.Statement(search.Query{Columns: implColumns(), Where: contains(r, nil,
		implementation.KeyValue{Key: "project", Value: implementation.StringValue("p7")})})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SET enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	var plan []byte
	if err := conn.QueryRow(ctx, `EXPLAIN (FORMAT JSON) `+st.SQL, st.Args...).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plan), "ix_search_impls_settings") {
		t.Fatalf("the GIN index is not used: %s", json.RawMessage(plan))
	}
}
