package search_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
	"github.com/lablup/backend.ai/internal/store/postgres/search"
)

const (
	aggs schema.Table = "search_aggs"

	aggID      schema.Col[string]    = "search_aggs.id"
	aggStatus  schema.Col[string]    = "search_aggs.status"
	aggAt      schema.Col[time.Time] = "search_aggs.at"
	aggFlag    schema.Col[bool]      = "search_aggs.flag"
	aggCreated schema.Col[time.Time] = "search_aggs.created_at"
)

// seedAggs creates search_aggs with these rows (status, at, flag):
//
//	a: active  2026-01-01T23:30Z true     b: active  2026-01-02T00:30Z false
//	c: active  2026-01-02T10:00Z NULL     d: deleted 2026-01-02T11:00Z true
//	e: deleted NULL              false
func seedAggs(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	ddl := `CREATE TABLE search_aggs (id text PRIMARY KEY, status text NOT NULL, at timestamptz, flag boolean,
		created_at timestamptz NOT NULL DEFAULT now())`
	if _, err := pool.Exec(t.Context(), ddl); err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		id, status string
		at         *time.Time
		flag       *bool
	}{
		{"a", "active", at(1, 23, 30), flag(true)},
		{"b", "active", at(2, 0, 30), flag(false)},
		{"c", "active", at(2, 10, 0), nil},
		{"d", "deleted", at(2, 11, 0), flag(true)},
		{"e", "deleted", nil, flag(false)},
	}
	for _, r := range rows {
		if _, err := pool.Exec(t.Context(), `INSERT INTO search_aggs (id, status, at, flag) VALUES ($1, $2, $3, $4)`, r.id, r.status, r.at, r.flag); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

// at is the time of a day, hour and minute of January 2026 in UTC.
func at(day, hour, minute int) *time.Time {
	v := time.Date(2026, 1, day, hour, minute, 0, 0, time.UTC)
	return &v
}

func flag(v bool) *bool { return &v }

func aggSpec(t *testing.T, opts ...search.SpecOption) *search.Spec {
	t.Helper()
	s, err := search.NewSpec(aggs, append([]search.SpecOption{
		search.WithEntity(itemEntity), search.WithID(aggID), search.WithCreatedAt(aggCreated),
	}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAggregateTotalWithNoGroup(t *testing.T) {
	pool := seedAggs(t)
	res, err := aggSpec(t).Aggregate(t.Context(), pool, search.AggregateQuery{
		Measures: []search.Measure{search.TimeMeasure(aggAt), search.BoolMeasure(aggFlag)},
	})
	if err != nil {
		t.Fatal(err)
	}
	tv, bv := res.Total.Times[0], res.Total.Bools[0]
	if res.Total.Count != 5 || len(res.Groups) != 0 {
		t.Fatalf("result = %+v", res)
	}
	if tv.Count != 4 || !tv.Min.Equal(*at(1, 23, 30)) || !tv.Max.Equal(*at(2, 11, 0)) {
		t.Errorf("time value = %+v", tv)
	}
	if bv != (query.BoolValue{Count: 4, TrueCount: 2, FalseCount: 2}) {
		t.Errorf("bool value = %+v", bv)
	}
}

func TestAggregateGroupsByText(t *testing.T) {
	pool := seedAggs(t)
	q := search.AggregateQuery{Groups: []search.Group{search.TextGroup(aggStatus)}, Measures: []search.Measure{search.BoolMeasure(aggFlag)}}
	res, err := aggSpec(t).Aggregate(t.Context(), pool, q)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total.Count != 5 || len(res.Groups) != 2 {
		t.Fatalf("result = %+v", res)
	}
	g := res.Groups
	if *g[0].Keys[0].Text != "active" || g[0].Values.Count != 3 || g[0].Values.Bools[0] != (query.BoolValue{Count: 2, TrueCount: 1, FalseCount: 1}) {
		t.Errorf("first group = %+v", g[0])
	}
	if *g[1].Keys[0].Text != "deleted" || g[1].Values.Count != 2 {
		t.Errorf("second group = %+v", g[1])
	}

	t.Run("a limit cuts the groups and not the total", func(t *testing.T) {
		q := q
		q.Limit = new(1)
		q.Order = []query.AggregateOrder{{By: query.ByCount, Direction: query.Asc}}
		res, err := aggSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || res.Total.Count != 5 || len(res.Groups) != 1 || *res.Groups[0].Keys[0].Text != "deleted" {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
	t.Run("order by a value of a measure", func(t *testing.T) {
		q := q
		q.Order = []query.AggregateOrder{{By: query.ByTrueCount, Index: 0, Direction: query.Desc}, {By: query.ByKey, Direction: query.Asc}}
		res, err := aggSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || len(res.Groups) != 2 || res.Groups[0].Values.Bools[0].TrueCount != 1 {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
	t.Run("the condition applies to the total and the groups", func(t *testing.T) {
		q := q
		q.Where = search.Eq(aggStatus, "active")
		res, err := aggSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || res.Total.Count != 3 || len(res.Groups) != 1 {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
	t.Run("no row gives a zero total and no group", func(t *testing.T) {
		q := q
		q.Where = search.Eq(aggStatus, "none")
		res, err := aggSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || res.Total.Count != 0 || len(res.Groups) != 0 {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
}

func TestAggregateGroupsByTimeBucket(t *testing.T) {
	pool := seedAggs(t)
	day := func(tz string) search.AggregateQuery {
		return search.AggregateQuery{Groups: []search.Group{search.TimeGroup(aggAt, query.Day, tz)}}
	}
	type bucket struct {
		start *time.Time
		count int
	}
	read := func(t *testing.T, q search.AggregateQuery) []bucket {
		t.Helper()
		res, err := aggSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil {
			t.Fatal(err)
		}
		var out []bucket
		for _, g := range res.Groups {
			out = append(out, bucket{g.Keys[0].Time, g.Values.Count})
		}
		return out
	}
	t.Run("UTC", func(t *testing.T) {
		got := read(t, day("UTC"))
		if len(got) != 3 || !got[0].start.Equal(*at(1, 0, 0)) || got[0].count != 1 ||
			!got[1].start.Equal(*at(2, 0, 0)) || got[1].count != 3 || got[2].start != nil || got[2].count != 1 {
			t.Errorf("buckets = %+v, want 01-01 (1), 01-02 (3) and NULL (1) last", got)
		}
	})
	t.Run("the bucket follows the time zone", func(t *testing.T) {
		got := read(t, day("Asia/Seoul"))
		seoul := time.Date(2026, 1, 2, 0, 0, 0, 0, time.FixedZone("KST", 9*3600))
		if len(got) != 2 || !got[0].start.Equal(seoul) || got[0].count != 4 || got[1].start != nil {
			t.Errorf("buckets = %+v", got)
		}
	})
	t.Run("hour, week and month", func(t *testing.T) {
		for _, iv := range []query.Interval{query.Hour, query.Week, query.Month} {
			q := search.AggregateQuery{Groups: []search.Group{search.TimeGroup(aggAt, iv, "UTC")}}
			if res, err := aggSpec(t).Aggregate(t.Context(), pool, q); err != nil || res.Total.Count != 5 {
				t.Errorf("interval %d: %+v, %v", iv, res, err)
			}
		}
		month := read(t, search.AggregateQuery{Groups: []search.Group{search.TimeGroup(aggAt, query.Month, "UTC")}})
		if len(month) != 2 || month[0].count != 4 {
			t.Errorf("month = %+v", month)
		}
	})
	t.Run("two group fields", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{search.TextGroup(aggStatus), search.TimeGroup(aggAt, query.Day, "UTC")}}
		res, err := aggSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || res.Total.Count != 5 || len(res.Groups) != 4 {
			t.Fatalf("result = %+v, %v", res, err)
		}
		if *res.Groups[0].Keys[0].Text != "active" || !res.Groups[0].Keys[1].Time.Equal(*at(1, 0, 0)) {
			t.Errorf("first group = %+v", res.Groups[0])
		}
	})
}

func TestAggregateRejectsABadRequest(t *testing.T) {
	pool := seedAggs(t)
	status, day := search.TextGroup(aggStatus), search.TimeGroup(aggAt, query.Day, "UTC")
	cases := []struct {
		name string
		spec *search.Spec
		q    search.AggregateQuery
	}{
		{"an unknown time zone", aggSpec(t), search.AggregateQuery{Groups: []search.Group{search.TimeGroup(aggAt, query.Day, "Mars/Base")}}},
		{"the time zone Local", aggSpec(t), search.AggregateQuery{Groups: []search.Group{search.TimeGroup(aggAt, query.Day, "Local")}}},
		{"an empty time zone", aggSpec(t), search.AggregateQuery{Groups: []search.Group{search.TimeGroup(aggAt, query.Day, "")}}},
		{"an unknown interval", aggSpec(t), search.AggregateQuery{Groups: []search.Group{search.TimeGroup(aggAt, query.Interval(9), "UTC")}}},
		{"more group fields than the spec takes", aggSpec(t), search.AggregateQuery{Groups: []search.Group{status, day, search.TextGroup(aggID)}}},
		{"a group field twice", aggSpec(t), search.AggregateQuery{Groups: []search.Group{status, status}}},
		{"a negative limit", aggSpec(t), search.AggregateQuery{Groups: []search.Group{status}, Limit: new(-1)}},
		{"a limit over the maximum", aggSpec(t, search.WithMaxLimit(5)), search.AggregateQuery{Groups: []search.Group{status}, Limit: new(6)}},
		{"an empty order", aggSpec(t), search.AggregateQuery{Groups: []search.Group{status}, Order: []query.AggregateOrder{}}},
		{"an order by a key that is not requested", aggSpec(t), search.AggregateQuery{Groups: []search.Group{status}, Order: []query.AggregateOrder{{By: query.ByKey, Index: 1}}}},
		{"an order by a value that is not requested", aggSpec(t), search.AggregateQuery{Groups: []search.Group{status}, Order: []query.AggregateOrder{{By: query.ByMax, Index: 0}}}},
		{"an order part of the other value kind", aggSpec(t), search.AggregateQuery{Groups: []search.Group{status}, Measures: []search.Measure{search.BoolMeasure(aggFlag)}, Order: []query.AggregateOrder{{By: query.ByMin}}}},
		{"an order key twice", aggSpec(t), search.AggregateQuery{Groups: []search.Group{status}, Order: []query.AggregateOrder{{By: query.ByCount}, {By: query.ByCount, Direction: query.Desc}}}},
		{"a column of another table", aggSpec(t), search.AggregateQuery{Groups: []search.Group{search.TextGroup(colGroupName)}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := c.spec.Aggregate(t.Context(), pool, c.q)
			if err == nil {
				t.Fatal("err = nil, want a rejection")
			}
			if c.name != "a column of another table" {
				wantKind(t, err, errcode.InvalidInput)
			}
		})
	}
}

func TestAggregateSpecMaxGroupBy(t *testing.T) {
	pool := seedAggs(t)
	spec := aggSpec(t, search.WithMaxGroupBy(1))
	_, err := spec.Aggregate(t.Context(), pool, search.AggregateQuery{Groups: []search.Group{search.TextGroup(aggStatus), search.TimeGroup(aggAt, query.Day, "UTC")}})
	wantKind(t, err, errcode.InvalidInput)
	if _, err := search.NewSpec(aggs, search.WithEntity(entity.Type("x")), search.WithID(aggID), search.WithCreatedAt(aggCreated), search.WithMaxGroupBy(-1)); err == nil {
		t.Error("a negative max group by was accepted")
	}
}

// recordingDB keeps the text of the statements it runs.
type recordingDB struct {
	search.DB
	sql []string
}

func (r *recordingDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	r.sql = append(r.sql, sql)
	return r.DB.Query(ctx, sql, args...)
}

func TestAggregateSQLHasNoStar(t *testing.T) {
	pool := seedAggs(t)
	spec := aggSpec(t)
	cases := map[string]search.AggregateQuery{
		"no group": {Measures: []search.Measure{search.BoolMeasure(aggFlag)}},
		"groups and measures": {
			Groups:   []search.Group{search.TextGroup(aggStatus), search.TimeGroup(aggAt, query.Day, "UTC")},
			Measures: []search.Measure{search.TimeMeasure(aggAt), search.BoolMeasure(aggFlag)},
		},
	}
	for name, q := range cases {
		t.Run(name, func(t *testing.T) {
			db := &recordingDB{DB: pool}
			if _, err := spec.Aggregate(t.Context(), db, q); err != nil {
				t.Fatal(err)
			}
			if len(db.sql) != 1 || strings.Contains(db.sql[0], "SELECT *") {
				t.Errorf("SQL = %v", db.sql)
			}
		})
	}
}
