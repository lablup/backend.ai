package search_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/plan"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// The table of these tests is a temporary table with the columns of an entity table that
// has entity extensions (migrations/AGENTS.md, "Entity extension settings").
const (
	extRows schema.Table = "search_exts"

	colExtID       schema.Col[uuid.UUID]          = "search_exts.id"
	colExtCreated  schema.Col[time.Time]          = "search_exts.created_at"
	colExtName     schema.Col[string]             = "search_exts.name"
	colExtSettings schema.Col[entityext.Settings] = "search_exts.settings"
	colTagSettings schema.Col[entityext.Settings] = "search_tags.settings"
	extEntity      entity.Type                    = "ext_row"
	extDDL         string                         = `CREATE TABLE search_exts (
	id uuid PRIMARY KEY DEFAULT public.uuid_generate_v7(),
	name varchar NOT NULL,
	settings jsonb NOT NULL DEFAULT '{}',
	created_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT ck_search_exts_settings_object CHECK (jsonb_typeof(settings) = 'object'),
	CONSTRAINT ck_search_exts_settings_size CHECK (octet_length(settings::text) <= 8192)
);
CREATE INDEX ix_search_exts_settings ON search_exts USING gin (settings jsonb_path_ops)`
)

type extRow struct {
	ID       uuid.UUID
	Name     string
	Settings entityext.Settings
}

type extScanner struct{}

func (extScanner) Scan(r search.Row) (extRow, error) {
	var v extRow
	err := r.Scan(&v.ID, &v.Name, &v.Settings)
	return v, err
}

func extColumns() []schema.AnyCol {
	return []schema.AnyCol{colExtID, colExtName, colExtSettings}
}

type extSettings struct {
	URL      string `json:"url"`
	Project  string `json:"project,omitempty"`
	Insecure bool   `json:"insecure,omitempty"`
	Retries  int    `json:"retries,omitempty"`
}

type noSpec struct{}

func extRegistry(t testing.TB) *entityext.Registry[noSpec] {
	t.Helper()
	r := entityext.NewRegistry[noSpec]("item")
	shape, err := entityext.NewShape[extSettings](nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []entityext.Extension[noSpec]{
		{Name: "docker", Settings: shape, QueryKeys: []entityext.QueryKey{
			{Name: "project", Type: entityext.KeyString},
			{Name: "insecure", Type: entityext.KeyBoolean},
			{Name: "retries", Type: entityext.KeyInteger},
		}},
		{Name: "harbor", Settings: shape, QueryKeys: []entityext.QueryKey{
			{Name: "project", Type: entityext.KeyString},
		}},
	} {
		if err := r.Register(e); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func extSpec(t testing.TB) *search.Spec {
	t.Helper()
	s, err := search.NewSpec(search.SpecOptions{Table: extRows, Entity: extEntity, ID: colExtID, CreatedAt: colExtCreated})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func contains(r entityext.QueryChecker, name *entityext.Name, conds ...entityext.KeyValue) search.Cond {
	return search.SettingsContains(
		search.SettingsColumns{Name: colExtName, Settings: colExtSettings},
		search.SettingsFilter{Keys: r, Name: name, Conds: conds})
}

func nameOf(n entityext.Name) *entityext.Name { return &n }

func kv(key string, v entityext.QueryValue) entityext.KeyValue {
	return entityext.KeyValue{Key: key, Value: v}
}

// SettingsContains matches by the declared keys only and binds the values.
func TestSettingsContainsUsesDeclaredKeysOnly(t *testing.T) {
	t.Parallel()
	r := extRegistry(t)
	s := extSpec(t)
	docker, harbor := nameOf("docker"), nameOf("harbor")

	st, err := s.Statement(search.Query{Columns: extColumns(), Where: contains(r, docker,
		kv("project", entityext.StringValue("p1")),
		kv("retries", entityext.IntegerValue(3)),
	)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(st.SQL, `"search_exts"."settings" @> $2::jsonb`) {
		t.Fatalf("SQL: %s", st.SQL)
	}
	if len(st.Args) < 2 || st.Args[1] != `{"project":"p1","retries":3}` {
		t.Fatalf("args: %v", st.Args)
	}

	// Without a name the search is limited to the entity extensions that declare the key.
	nameless, err := s.Statement(search.Query{Columns: extColumns(), Where: contains(r, nil,
		kv("project", entityext.StringValue("p1")))})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := nameless.Args[0].([]string); !ok || len(got) != 2 || got[0] != "docker" || got[1] != "harbor" {
		t.Fatalf("names %v", nameless.Args[0])
	}
	only, err := s.Statement(search.Query{Columns: extColumns(), Where: contains(r, nil,
		kv("insecure", entityext.BooleanValue(true)))})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := only.Args[0].([]string); !ok || len(got) != 1 || got[0] != "docker" {
		t.Fatalf("names %v", only.Args[0])
	}

	rejected := map[string]search.Cond{
		"undeclared key":                contains(r, docker, kv("url", entityext.StringValue("u"))),
		"undeclared key without a name": contains(r, nil, kv("url", entityext.StringValue("u"))),
		"key of another extension":      contains(r, harbor, kv("retries", entityext.IntegerValue(1))),
		"value of another type":         contains(r, docker, kv("project", entityext.IntegerValue(1))),
		"key given twice": contains(r, docker,
			kv("project", entityext.StringValue("a")), kv("project", entityext.StringValue("b"))),
		"no condition":      contains(r, docker),
		"unknown extension": contains(r, nameOf("gitlab"), kv("project", entityext.StringValue("p"))),
		"invalid inside Or": search.Or(contains(r, docker, kv("url", entityext.StringValue("u")))),
	}
	for name, cond := range rejected {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			q := search.Query{Columns: extColumns(), Where: cond}
			_, err := s.Statement(q)
			wantKind(t, err, errcode.InvalidInput)
			_, err = search.New(s, extScanner{}).Global(t.Context(), nil, q)
			wantKind(t, err, errcode.InvalidInput)
		})
	}

	t.Run("column of another table", func(t *testing.T) {
		t.Parallel()
		other := search.SettingsContains(search.SettingsColumns{Name: colExtName, Settings: colTagSettings}, search.SettingsFilter{
			Keys: r, Conds: []entityext.KeyValue{kv("insecure", entityext.BooleanValue(true))}})
		_, err := s.Statement(search.Query{Columns: extColumns(), Where: other})
		if err == nil || !strings.Contains(err.Error(), "another table") {
			t.Fatalf("err = %v", err)
		}
	})
}

func extPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), extDDL); err != nil {
		t.Fatal(err)
	}
	return pool
}

func insertExt(t *testing.T, pool *pgxpool.Pool, name, raw string) {
	t.Helper()
	s, err := entityext.NewSettings([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO search_exts (name, settings) VALUES ($1, $2)`, name, s); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsContainsSearchesRows(t *testing.T) {
	pool := extPool(t)
	r := extRegistry(t)
	s := extSpec(t)
	for _, row := range []struct{ name, json string }{
		{"docker", `{"url":"a","project":"p1","retries":1}`},
		{"docker", `{"url":"b","project":"p2","insecure":true,"retries":1}`},
		{"harbor", `{"url":"c","project":"p1"}`},
		{"harbor", `{"url":"d","project":"p2"}`},
		// harbor does not declare retries, so this row is not a match of a retries search.
		{"harbor", `{"url":"e","retries":1}`},
	} {
		insertExt(t, pool, row.name, row.json)
	}
	urls := func(where search.Cond) []string {
		t.Helper()
		res, err := search.New(s, extScanner{}).Global(t.Context(), pool, search.Query{Columns: extColumns(), Where: where})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range res.Items {
			v, err := entityext.DecodeSettings[extSettings](it.Settings)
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
	project := func(v string) entityext.KeyValue { return kv("project", entityext.StringValue(v)) }
	insecure := kv("insecure", entityext.BooleanValue(true))
	retries1 := kv("retries", entityext.IntegerValue(1))

	// Without a name, rows of every entity extension that declares the key match.
	sameSet(urls(contains(r, nil, project("p1"))), "a", "c")
	// With a name, the name condition narrows them.
	sameSet(urls(search.And(search.Eq(colExtName, "docker"), contains(r, nameOf("docker"), project("p1")))), "a")
	// Several keys are AND.
	sameSet(urls(contains(r, nameOf("docker"), project("p2"), insecure)), "b")
	sameSet(urls(contains(r, nameOf("docker"), project("p1"), insecure)))
	// One of a list is Or.
	sameSet(urls(search.Or(contains(r, nil, project("p1")), contains(r, nil, project("p2")))), "a", "b", "c", "d")
	// An integer matches as a number, not as a string.
	sameSet(urls(contains(r, nameOf("docker"), retries1)), "a", "b")
	// A row of an entity extension that does not declare the key is left out without a name.
	sameSet(urls(contains(r, nil, retries1)), "a", "b")
	// A value is a bind argument and cannot change the query.
	sameSet(urls(contains(r, nil, project(`p1"} OR 1=1 --`))))
	// Pagination uses the common columns.
	res, err := search.New(s, extScanner{}).Global(t.Context(), pool, search.Query{
		Columns: extColumns(),
		Where:   contains(r, nil, project("p1")),
		Page:    query.Page{Limit: new(1)},
	})
	if err != nil || len(res.Items) != 1 || res.Total != 2 {
		t.Fatalf("page: %+v, %v", res, err)
	}
}

// A condition on a declared key is answered by the GIN index of `settings`.
func TestSettingsContainsUsesTheGINIndex(t *testing.T) {
	pool := extPool(t)
	r := extRegistry(t)
	s := extSpec(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO search_exts (name, settings)
		SELECT 'docker', jsonb_build_object('url', i::text, 'project', 'p' || (i % 50)) FROM generate_series(1, 500) AS i`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE search_exts`); err != nil {
		t.Fatal(err)
	}
	st, err := s.Statement(search.Query{Columns: extColumns(), Where: contains(r, nil,
		kv("project", entityext.StringValue("p7")))})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := tx.QueryRow(ctx, `EXPLAIN (FORMAT JSON) `+st.SQL, st.Args...).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	rels, err := plan.SeqScans(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 0 || !strings.Contains(string(raw), "ix_search_exts_settings") {
		t.Fatalf("the GIN index is not used (seq scans %v): %s", rels, raw)
	}
}

// The CHECKs of the `settings` column agree with the Go type.
func TestSettingsColumnChecks(t *testing.T) {
	pool := extPool(t)
	ctx := t.Context()
	insertExt(t, pool, "docker", `{"url":"u"}`)

	for name, raw := range map[string]string{"array": `[1]`, "string": `"x"`, "number": `1`, "null": `null`} {
		if _, err := pool.Exec(ctx, `INSERT INTO search_exts (name, settings) VALUES ('x', $1::jsonb)`, raw); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
	over := `{"k":"` + strings.Repeat("x", 8192) + `"}`
	if _, err := pool.Exec(ctx, `INSERT INTO search_exts (name, settings) VALUES ('x', $1::jsonb)`, over); err == nil {
		t.Error("a value over 8KB is accepted")
	}
	// The limit of the Go type is the limit of the CHECK.
	fit := `{"k":"` + strings.Repeat("x", entityext.MaxSettingsSize-9) + `"}`
	if _, err := pool.Exec(ctx, `INSERT INTO search_exts (name, settings) VALUES ('x', $1::jsonb)`, fit); err != nil {
		t.Errorf("a value at the limit is rejected: %v", err)
	}
	// The Go check and the CHECK agree on a number with an exponent and on escaped characters.
	for _, raw := range []string{`{"n":1e9000}`, `{"n":1e-9000}`} {
		if _, err := entityext.NewSettings([]byte(raw)); err == nil {
			t.Errorf("Go accepts %s", raw)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO search_exts (name, settings) VALUES ('x', $1::jsonb)`, raw); err == nil {
			t.Errorf("the CHECK accepts %s", raw)
		}
	}
	for _, raw := range []string{`{"n":1.5e2}`, `{"v":"` + strings.Repeat(`&`, 1500) + `"}`, `{"v":"` + strings.Repeat("\n", 3000) + `"}`} {
		_, goErr := entityext.NewSettings([]byte(raw))
		_, dbErr := pool.Exec(ctx, `INSERT INTO search_exts (name, settings) VALUES ('x', $1::jsonb)`, raw)
		if (goErr == nil) != (dbErr == nil) {
			t.Errorf("Go %v, CHECK %v for %.40s", goErr, dbErr, raw)
		}
	}
	var def string
	if _, err := pool.Exec(ctx, `INSERT INTO search_exts (name) VALUES ('d')`); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT settings::text FROM search_exts WHERE name = 'd'`).Scan(&def); err != nil || def != "{}" {
		t.Fatalf("default: %q, %v", def, err)
	}
}

func TestSettingsTypeRoundTripsThroughJsonb(t *testing.T) {
	pool := extPool(t)
	in, err := entityext.EncodeSettings(extSettings{URL: "https://r", Project: "p", Retries: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO search_exts (name, settings) VALUES ('docker', $1)`, in); err != nil {
		t.Fatal(err)
	}
	var out entityext.Settings
	if err := pool.QueryRow(t.Context(), `SELECT settings FROM search_exts`).Scan(&out); err != nil {
		t.Fatal(err)
	}
	got, err := entityext.DecodeSettings[extSettings](out)
	if err != nil || got.URL != "https://r" || got.Project != "p" || got.Retries != 2 {
		t.Fatalf("read back %+v, %v", got, err)
	}
}
