package search_test

import (
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

const (
	nums     schema.Table               = "search_nums"
	numKids  schema.Table               = "search_num_kids"
	numID    schema.Col[string]         = "search_nums.id"
	numName  schema.Col[string]         = "search_nums.name"
	numOwner schema.Col[uuid.UUID]      = "search_nums.owner"
	numUser  schema.Col[entity.UserID]  = "search_nums.owner"
	numSmall schema.Col[int32]          = "search_nums.small"
	numBig   schema.Col[int64]          = "search_nums.big"
	numPrice schema.Col[pgtype.Numeric] = "search_nums.price"
	numAt    schema.Col[time.Time]      = "search_nums.created_at"

	kidParent schema.Col[string]    = "search_num_kids.parent_id"
	kidTag    schema.Col[string]    = "search_num_kids.tag"
	kidOwner  schema.Col[uuid.UUID] = "search_num_kids.owner"
)

// ownerA and ownerB are the two owners of the rows.
func ownerA() uuid.UUID { return uuid.MustParse("00000000-0000-0000-0000-00000000000a") }
func ownerB() uuid.UUID { return uuid.MustParse("00000000-0000-0000-0000-00000000000b") }

// numRow is a row of search_nums.
type numRow struct {
	id    string
	name  *string
	owner *uuid.UUID
	small *int32
	big   *int64
	price *string
}

func ptr[T any](v T) *T { return &v }

// seedNums creates search_nums and its children search_num_kids with these rows:
//
//	id  name  owner small big            price   kids (tag, owner)
//	a   x     A     1     3000000000     1.50    (p, A) (q, B)
//	b   x     A     2     4000000000     0.25    (p, A)
//	c   y     B     3     NULL           NULL    (q, B) (q, B)
//	d   NULL  NULL  NULL  NULL           NULL    none
//	e   NULL  NULL  NULL  NULL           NULL    (NULL, NULL)
func seedNums(t *testing.T) (*pgxpool.Pool, []numRow) {
	t.Helper()
	pool := dbtest.New(t)
	ddl := []string{
		`CREATE TABLE search_nums (id text PRIMARY KEY, name text, owner uuid, small int, big bigint, price numeric,
			created_at timestamptz NOT NULL DEFAULT now())`,
		`CREATE TABLE search_num_kids (id serial PRIMARY KEY, parent_id text NOT NULL REFERENCES search_nums (id), tag text, owner uuid)`,
	}
	for _, s := range ddl {
		if _, err := pool.Exec(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
	rows := []numRow{
		{"a", ptr("x"), ptr(ownerA()), ptr(int32(1)), ptr(int64(3_000_000_000)), ptr("1.50")},
		{"b", ptr("x"), ptr(ownerA()), ptr(int32(2)), ptr(int64(4_000_000_000)), ptr("0.25")},
		{"c", ptr("y"), ptr(ownerB()), ptr(int32(3)), nil, nil},
		{"d", nil, nil, nil, nil, nil},
		{"e", nil, nil, nil, nil, nil},
	}
	for _, r := range rows {
		if _, err := pool.Exec(t.Context(), `INSERT INTO search_nums (id, name, owner, small, big, price) VALUES ($1, $2, $3, $4, $5, $6::numeric)`,
			r.id, r.name, r.owner, r.small, r.big, r.price); err != nil {
			t.Fatal(err)
		}
	}
	kids := []struct {
		parent string
		tag    *string
		owner  *uuid.UUID
	}{
		{"a", ptr("p"), ptr(ownerA())}, {"a", ptr("q"), ptr(ownerB())}, {"b", ptr("p"), ptr(ownerA())},
		{"c", ptr("q"), ptr(ownerB())}, {"c", ptr("q"), ptr(ownerB())}, {"e", nil, nil},
	}
	for _, k := range kids {
		if _, err := pool.Exec(t.Context(), `INSERT INTO search_num_kids (parent_id, tag, owner) VALUES ($1, $2, $3)`, k.parent, k.tag, k.owner); err != nil {
			t.Fatal(err)
		}
	}
	return pool, rows
}

func numSpec(t *testing.T, extra ...search.SpecOptions) *search.Spec {
	t.Helper()
	var o search.SpecOptions
	if len(extra) > 0 {
		o = extra[0]
	}
	o.Table, o.Entity, o.ID, o.CreatedAt = nums, itemEntity, numID, numAt
	s, err := search.NewSpec(o)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func dec(t *testing.T, v *query.Decimal) string {
	t.Helper()
	if v == nil {
		return "nil"
	}
	return string(*v)
}

func TestAggregateDecimalMeasure(t *testing.T) {
	pool, rows := seedNums(t)
	measures := []search.Measure{search.DecimalMeasure(numSmall), search.DecimalMeasure(numBig), search.DecimalMeasure(numPrice)}

	// want is the count, sum, min and max of the rows, added up here and not by the database.
	type sums struct {
		count       int
		sum, lo, hi string
	}
	want := func(pick func(numRow) *big.Rat, in func(numRow) bool) sums {
		var count int
		var sum, lo, hi *big.Rat
		for _, r := range rows {
			v := pick(r)
			if !in(r) || v == nil {
				continue
			}
			count++
			if sum == nil {
				sum, lo, hi = new(big.Rat), v, v
			}
			sum = new(big.Rat).Add(sum, v)
			if v.Cmp(lo) < 0 {
				lo = v
			}
			if v.Cmp(hi) > 0 {
				hi = v
			}
		}
		if count == 0 {
			return sums{0, "nil", "nil", "nil"}
		}
		return sums{count, sum.RatString(), lo.RatString(), hi.RatString()}
	}
	picks := []func(numRow) *big.Rat{
		func(r numRow) *big.Rat {
			if r.small == nil {
				return nil
			}
			return big.NewRat(int64(*r.small), 1)
		},
		func(r numRow) *big.Rat {
			if r.big == nil {
				return nil
			}
			return big.NewRat(*r.big, 1)
		},
		func(r numRow) *big.Rat {
			if r.price == nil {
				return nil
			}
			v, _ := new(big.Rat).SetString(*r.price)
			return v
		},
	}
	// rat reads a decimal text the way the expectation is written.
	rat := func(v *query.Decimal) string {
		if v == nil {
			return "nil"
		}
		r, ok := new(big.Rat).SetString(string(*v))
		if !ok {
			t.Fatalf("not a decimal: %q", *v)
		}
		return r.RatString()
	}
	check := func(t *testing.T, label string, vals query.AggregateValues, in func(numRow) bool) {
		t.Helper()
		if len(vals.Decimals) != 3 {
			t.Fatalf("%s: %d decimal values, want 3", label, len(vals.Decimals))
		}
		for i, v := range vals.Decimals {
			w := want(picks[i], in)
			if v.Count != w.count || rat(v.Sum) != w.sum || rat(v.Min) != w.lo || rat(v.Max) != w.hi {
				t.Errorf("%s measure %d = count %d sum %s min %s max %s, want %d %s %s %s",
					label, i, v.Count, rat(v.Sum), rat(v.Min), rat(v.Max), w.count, w.sum, w.lo, w.hi)
			}
		}
	}

	t.Run("the total", func(t *testing.T) {
		res, err := numSpec(t).Aggregate(t.Context(), pool, search.AggregateQuery{Measures: measures})
		if err != nil {
			t.Fatal(err)
		}
		check(t, "total", res.Total, func(numRow) bool { return true })
		if got := dec(t, res.Total.Decimals[1].Sum); got != "7000000000" {
			t.Errorf("a sum over an int32 is %s, want 7000000000", got)
		}
	})
	t.Run("each group and the total", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{search.TextGroup(numName)}, Measures: measures}
		res, err := numSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil {
			t.Fatal(err)
		}
		check(t, "total", res.Total, func(numRow) bool { return true })
		if len(res.Groups) != 3 {
			t.Fatalf("%d groups, want 3", len(res.Groups))
		}
		names := []*string{ptr("x"), ptr("y"), nil}
		for i, g := range res.Groups {
			n := names[i]
			check(t, "group", g.Values, func(r numRow) bool {
				if n == nil {
					return r.name == nil
				}
				return r.name != nil && *r.name == *n
			})
		}
		last := res.Groups[2]
		if last.Keys[0].Text != nil || last.Values.Count != 2 || last.Values.Decimals[0].Sum != nil || last.Values.Decimals[0].Count != 0 {
			t.Errorf("the group of no name = %+v", last)
		}
	})
	t.Run("order by the sum, the minimum and the maximum", func(t *testing.T) {
		for _, by := range []query.AggregateBy{query.BySum, query.ByMin, query.ByMax} {
			q := search.AggregateQuery{
				Groups:   []search.Group{search.TextGroup(numName)},
				Measures: []search.Measure{search.DecimalMeasure(numSmall)},
				Order:    []query.AggregateOrder{{By: by, Index: 0, Direction: query.Desc}},
			}
			res, err := numSpec(t).Aggregate(t.Context(), pool, q)
			if err != nil {
				t.Fatalf("by %d: %v", by, err)
			}
			// y holds 3 and x holds 1 and 2: y is first by the minimum and the maximum, and ties x
			// by the sum 3, where the keys ascending put x first.
			want := "y"
			if by == query.BySum {
				want = "x"
			}
			if got := *res.Groups[0].Keys[0].Text; got != want {
				t.Errorf("by %d desc: first group %s, want %s", by, got, want)
			}
		}
		// The sum compares as a number: 10 > 9, which a text order reverses.
		if _, err := pool.Exec(t.Context(), `UPDATE search_nums SET small = 9 WHERE id = 'c'`); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(t.Context(), `UPDATE search_nums SET small = 5 WHERE id IN ('a', 'b')`); err != nil {
			t.Fatal(err)
		}
		q := search.AggregateQuery{
			Groups:   []search.Group{search.TextGroup(numName)},
			Measures: []search.Measure{search.DecimalMeasure(numSmall)},
			Order:    []query.AggregateOrder{{By: query.BySum, Index: 0, Direction: query.Desc}},
		}
		res, err := numSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || *res.Groups[0].Keys[0].Text != "x" || dec(t, res.Groups[0].Values.Decimals[0].Sum) != "10" {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
	t.Run("a part that does not fit the value kind", func(t *testing.T) {
		q := search.AggregateQuery{Measures: []search.Measure{search.DecimalMeasure(numSmall)}, Groups: []search.Group{search.TextGroup(numName)},
			Order: []query.AggregateOrder{{By: query.ByTrueCount, Index: 0}}}
		_, err := numSpec(t).Aggregate(t.Context(), pool, q)
		wantKind(t, err, errcode.InvalidInput)
		q = search.AggregateQuery{Measures: []search.Measure{search.TimeMeasure(aggAt)}, Groups: []search.Group{search.TextGroup(numName)},
			Order: []query.AggregateOrder{{By: query.BySum, Index: 0}}}
		_, err = numSpec(t).Aggregate(t.Context(), pool, q)
		if err == nil {
			t.Error("a sum of a time measure was accepted")
		}
	})
}

func TestAggregateGroupsByUUIDAndString(t *testing.T) {
	pool, _ := seedNums(t)
	t.Run("a uuid column", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{search.UUIDGroup(numOwner)}}
		res, err := numSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil {
			t.Fatal(err)
		}
		if res.Total.Count != 5 || len(res.Groups) != 3 {
			t.Fatalf("result = %+v", res)
		}
		g := res.Groups
		if *g[0].Keys[0].UUID != ownerA() || g[0].Values.Count != 2 || *g[1].Keys[0].UUID != ownerB() || g[1].Values.Count != 1 {
			t.Errorf("groups = %+v", g)
		}
		if g[2].Keys[0].UUID != nil || g[2].Values.Count != 2 {
			t.Errorf("the null group = %+v, want one group with 2 rows", g[2])
		}
	})
	t.Run("a column of a typed id", func(t *testing.T) {
		res, err := numSpec(t).Aggregate(t.Context(), pool, search.AggregateQuery{Groups: []search.Group{search.IDGroup(numUser)}})
		if err != nil || len(res.Groups) != 3 || *res.Groups[0].Keys[0].UUID != ownerA() {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
	t.Run("a string column", func(t *testing.T) {
		res, err := numSpec(t).Aggregate(t.Context(), pool, search.AggregateQuery{Groups: []search.Group{search.TextGroup(numName)}})
		if err != nil || len(res.Groups) != 3 {
			t.Fatalf("result = %+v, %v", res, err)
		}
		g := res.Groups
		if *g[0].Keys[0].Text != "x" || g[0].Values.Count != 2 || *g[1].Keys[0].Text != "y" || g[1].Values.Count != 1 ||
			g[2].Keys[0].Text != nil || g[2].Values.Count != 2 {
			t.Errorf("groups = %+v", g)
		}
	})
	t.Run("without the null group", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{search.UUIDGroup(numOwner).WithoutNull()}}
		res, err := numSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || res.Total.Count != 5 || len(res.Groups) != 2 {
			t.Fatalf("result = %+v, %v: want the total of 5 and 2 groups", res, err)
		}
	})
	t.Run("a uuid and a string together", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{search.UUIDGroup(numOwner), search.TextGroup(numName)}}
		res, err := numSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || res.Total.Count != 5 || len(res.Groups) != 3 {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
}

func TestAggregateToManyGroup(t *testing.T) {
	pool, _ := seedNums(t)
	tag := search.ToManyGroup(kidParent, search.TextGroup(kidTag))

	t.Run("a row with two children is in both groups and once in the total", func(t *testing.T) {
		res, err := numSpec(t).Aggregate(t.Context(), pool, search.AggregateQuery{Groups: []search.Group{tag}})
		if err != nil {
			t.Fatal(err)
		}
		// a: p, q   b: p   c: q, q   d: no child   e: NULL tag
		if res.Total.Count != 5 || len(res.Groups) != 3 {
			t.Fatalf("result = %+v", res)
		}
		g := res.Groups
		if *g[0].Keys[0].Text != "p" || g[0].Values.Count != 2 {
			t.Errorf("group p = %+v, want a and b", g[0])
		}
		if *g[1].Keys[0].Text != "q" || g[1].Values.Count != 2 {
			t.Errorf("group q = %+v, want a and c: c has two children of q and counts once", g[1])
		}
		if g[2].Keys[0].Text != nil || g[2].Values.Count != 2 {
			t.Errorf("the null group = %+v, want d (no child) and e (a child of no tag)", g[2])
		}
	})
	t.Run("the measures count a row once in a group", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{tag}, Measures: []search.Measure{search.DecimalMeasure(numSmall)}}
		res, err := numSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil {
			t.Fatal(err)
		}
		// q holds a (1) and c (3) once each: the sum is 4 and not 1+1+3+3.
		if got := dec(t, res.Groups[1].Values.Decimals[0].Sum); got != "4" {
			t.Errorf("sum of group q = %s, want 4", got)
		}
		if got := dec(t, res.Total.Decimals[0].Sum); got != "6" {
			t.Errorf("sum of the total = %s, want 6", got)
		}
	})
	t.Run("a uuid column of the children", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{search.ToManyGroup(kidParent, search.UUIDGroup(kidOwner))}}
		res, err := numSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || res.Total.Count != 5 || len(res.Groups) != 3 {
			t.Fatalf("result = %+v, %v", res, err)
		}
		g := res.Groups
		if *g[0].Keys[0].UUID != ownerA() || g[0].Values.Count != 2 || *g[1].Keys[0].UUID != ownerB() || g[1].Values.Count != 2 {
			t.Errorf("groups = %+v", g)
		}
	})
	t.Run("with another group field", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{search.TextGroup(numName), tag}}
		res, err := numSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || res.Total.Count != 5 {
			t.Fatalf("result = %+v, %v", res, err)
		}
		// x: p (a, b), q (a)   y: q (c)   NULL name: NULL tag (d, e)
		if len(res.Groups) != 4 || *res.Groups[0].Keys[1].Text != "p" || res.Groups[0].Values.Count != 2 {
			t.Errorf("groups = %+v", res.Groups)
		}
	})
	t.Run("two columns of the same children group the same child row", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{tag, search.ToManyGroup(kidParent, search.UUIDGroup(kidOwner))}}
		res, err := numSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil {
			t.Fatal(err)
		}
		// a has the children (p, A) and (q, B): it is not in (p, B) or (q, A).
		if res.Total.Count != 5 || len(res.Groups) != 3 {
			t.Fatalf("result = %+v, want the total of 5 and the groups (p, A), (q, B) and (NULL, NULL)", res)
		}
		g := res.Groups
		if *g[0].Keys[0].Text != "p" || *g[0].Keys[1].UUID != ownerA() || g[0].Values.Count != 2 ||
			*g[1].Keys[0].Text != "q" || *g[1].Keys[1].UUID != ownerB() || g[1].Values.Count != 2 ||
			g[2].Keys[0].Text != nil || g[2].Keys[1].UUID != nil || g[2].Values.Count != 2 {
			t.Errorf("groups = %+v", g)
		}
	})
	t.Run("the condition applies to the total and the groups", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{tag}, Where: search.Eq(numName, "y")}
		res, err := numSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || res.Total.Count != 1 || len(res.Groups) != 1 || *res.Groups[0].Keys[0].Text != "q" {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
	t.Run("a limit cuts the groups and not the total", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{tag}, Limit: ptr(1)}
		res, err := numSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || res.Total.Count != 5 || len(res.Groups) != 1 {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
	t.Run("without the null group", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{search.ToManyGroup(kidParent, search.TextGroup(kidTag).WithoutNull())}}
		res, err := numSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || res.Total.Count != 5 || len(res.Groups) != 2 {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
	t.Run("the total of the search of the same condition", func(t *testing.T) {
		res, err := numSpec(t).Aggregate(t.Context(), pool, search.AggregateQuery{Groups: []search.Group{tag}})
		if err != nil {
			t.Fatal(err)
		}
		plain, err := numSpec(t).Aggregate(t.Context(), pool, search.AggregateQuery{})
		if err != nil || plain.Total.Count != res.Total.Count {
			t.Errorf("total with a to-many group = %d, without = %d, %v", res.Total.Count, plain.Total.Count, err)
		}
	})
}

func TestAggregateRejectsABadToManyGroup(t *testing.T) {
	pool, _ := seedNums(t)
	tag := search.ToManyGroup(kidParent, search.TextGroup(kidTag))
	cases := []struct {
		name string
		q    search.AggregateQuery
	}{
		{"a to-many group of a to-many group", search.AggregateQuery{Groups: []search.Group{search.ToManyGroup(kidParent, tag)}}},
		{"a join column of the table of the spec", search.AggregateQuery{Groups: []search.Group{search.ToManyGroup(numID, search.TextGroup(numName))}}},
		{"the same child column twice", search.AggregateQuery{Groups: []search.Group{tag, tag}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := numSpec(t).Aggregate(t.Context(), pool, c.q)
			wantKind(t, err, errcode.InvalidInput)
		})
	}
	t.Run("a group column of another table than the join", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{search.ToManyGroup(kidParent, search.TextGroup(numName))}}
		if _, err := numSpec(t).Aggregate(t.Context(), pool, q); err == nil {
			t.Error("err = nil, want a foreign column")
		}
	})
	t.Run("a decimal measure of a column of another table", func(t *testing.T) {
		q := search.AggregateQuery{Measures: []search.Measure{search.DecimalMeasure(schema.Col[int32]("other.n"))}}
		if _, err := numSpec(t).Aggregate(t.Context(), pool, q); err == nil {
			t.Error("err = nil, want a foreign column")
		}
	})
	t.Run("a Spec with a composite key", func(t *testing.T) {
		spec, err := search.NewSpec(search.SpecOptions{Table: numKids, Entity: itemEntity, Key: []schema.AnyCol{kidParent, kidTag}})
		if err != nil {
			t.Fatal(err)
		}
		q := search.AggregateQuery{Groups: []search.Group{search.ToManyGroup(numID, search.TextGroup(numName))}}
		_, err = spec.Aggregate(t.Context(), pool, q)
		wantKind(t, err, errcode.InvalidInput)
	})
}

func TestAggregateToManySQLHasNoStar(t *testing.T) {
	pool, _ := seedNums(t)
	db := &recordingDB{DB: pool}
	q := search.AggregateQuery{
		Groups:   []search.Group{search.TextGroup(numName), search.ToManyGroup(kidParent, search.TextGroup(kidTag))},
		Measures: []search.Measure{search.DecimalMeasure(numSmall)},
	}
	if _, err := numSpec(t).Aggregate(t.Context(), db, q); err != nil {
		t.Fatal(err)
	}
	if len(db.sql) != 1 || strings.Contains(db.sql[0], "*") && strings.Contains(strings.ReplaceAll(db.sql[0], "count(*)", ""), "*") {
		t.Errorf("SQL = %v", db.sql)
	}
}
