package search_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

type numIDScanner struct{}

func (numIDScanner) Scan(r search.Row) (string, error) {
	var id string
	err := r.Scan(&id)
	return id, err
}

// seedTagged adds a varchar[] tags column to the rows of seedNums: a {prod, web}, b {Prod}, c {}, d NULL, e {db}.
func seedTagged(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, _ := seedNums(t)
	stmts := []string{
		`ALTER TABLE search_nums ADD COLUMN tags varchar[]`,
		`UPDATE search_nums SET tags = '{prod,web}' WHERE id = 'a'`,
		`UPDATE search_nums SET tags = '{Prod}' WHERE id = 'b'`,
		`UPDATE search_nums SET tags = '{}' WHERE id = 'c'`,
		`UPDATE search_nums SET tags = '{db}' WHERE id = 'e'`,
	}
	for _, s := range stmts {
		if _, err := pool.Exec(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

// numQuery is a search of search_nums: the scopes of a scoped search and the condition.
type numQuery struct {
	scopes []entity.RuntimeID
	where  search.Cond
}

// numIDs returns the sorted ids of the rows of search_nums that match w in a global search,
// or in a scoped search when scopes is not empty.
func numIDs(t *testing.T, pool *pgxpool.Pool, o search.SpecOptions, in numQuery) []string {
	t.Helper()
	s := search.New(numSpec(t, o), numIDScanner{})
	q := search.Query{Columns: []schema.AnyCol{numID}, Where: in.where}
	var res query.Result[string]
	var err error
	if len(in.scopes) == 0 {
		res, err = s.Global(t.Context(), pool, q)
	} else {
		res, err = s.Scoped(t.Context(), pool, in.scopes, q)
	}
	if err != nil {
		t.Fatal(err)
	}
	ids := slices.Clone(res.Items)
	slices.Sort(ids)
	return ids
}

func TestNewConditionsRunOnTheDatabase(t *testing.T) {
	pool := seedTagged(t)
	none := search.SpecOptions{}
	i64 := func(v int64) *int64 { return &v }
	d := func(v string) *query.Decimal { x := query.Decimal(v); return &x }
	cases := []struct {
		name string
		cond search.Cond
		want []string
	}{
		{"int range", search.Int(numSmall, query.IntFilter{GreaterThanOrEqual: i64(2), LessThan: i64(3)}), []string{"b"}},
		{"int in", search.Int(numSmall, query.IntFilter{In: []int64{1, 3}}), []string{"a", "c"}},
		{"int not in leaves NULL out", search.Int(numSmall, query.IntFilter{NotIn: []int64{1}}), []string{"b", "c"}},
		{"bigint above the int range", search.Int(numBig, query.IntFilter{GreaterThan: i64(3_500_000_000)}), []string{"b"}},
		{"numeric range", search.Numeric(numPrice, query.DecimalFilter{GreaterThanOrEqual: d("0.25"), LessThan: d("1.5")}), []string{"b"}},
		{"numeric equals ignores trailing zeros", search.Numeric(numPrice, query.DecimalFilter{Equals: d("1.5")}), []string{"a"}},
		{"in", search.Match(numName, query.StringFilter{In: []string{"x", "z"}}), []string{"a", "b"}},
		{"not in", search.Match(numName, query.StringFilter{NotIn: []string{"x"}}), []string{"c"}},
		{"in ignoring case", search.Match(numName, query.StringFilter{IIn: []string{"X"}}), []string{"a", "b"}},
		{"not in ignoring case", search.Match(numName, query.StringFilter{INotIn: []string{"X"}}), []string{"c"}},
		{"empty in matches nothing", search.Match(numName, query.StringFilter{In: []string{}}), []string{}},
		{"tag equals", search.ArrayAny(numTags, query.StringFilter{Equals: new("prod")}), []string{"a"}},
		{"tag ignoring case", search.ArrayAny(numTags, query.StringFilter{IEquals: new("prod")}), []string{"a", "b"}},
		{"tag in", search.ArrayAny(numTags, query.StringFilter{In: []string{"db", "web"}}), []string{"a", "e"}},
		{"tag not equals is an element that differs", search.ArrayAny(numTags, query.StringFilter{NotEquals: new("prod")}), []string{"a", "b", "e"}},
		{"tag prefix", search.ArrayAny(numTags, query.StringFilter{StartsWith: new("w")}), []string{"a"}},
		{"tags contain all", search.ArrayContains(numTags, []string{"web", "prod"}), []string{"a"}},
		{"tags contain one", search.ArrayContains(numTags, []string{"db"}), []string{"e"}},
		{"not leaves NULL out", search.Not(search.Eq(numName, "x")), []string{"c"}},
		{"not or null keeps NULL", search.NotOrNull(numName, search.Eq(numName, "x")), []string{"c", "d", "e"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := numIDs(t, pool, none, numQuery{where: c.cond}); !slices.Equal(got, c.want) {
				t.Errorf("ids = %v, want %v", got, c.want)
			}
		})
	}
}

// The kids of seedNums link the rows to an owner: owner A is on a and b, owner B on a and c
// (tag p on a and b, tag q on a and c).
func TestScopeLinkRunsOnTheDatabase(t *testing.T) {
	pool, _ := seedNums(t)
	o := search.SpecOptions{ScopeLinks: map[entity.Type]search.ScopeLink{
		ownerEntity:   {Key: kidParent, Scope: kidOwner},
		projectEntity: {Key: kidParent, Scope: kidOwner, Where: search.Eq(kidTag, "p")},
	}}
	a, b := ownerA(), ownerB()
	scope := func(typ entity.Type, ids ...uuid.UUID) []entity.RuntimeID {
		out := make([]entity.RuntimeID, len(ids))
		for i, id := range ids {
			out[i] = entity.RuntimeID{Type: typ, UUID: id}
		}
		return out
	}
	cases := []struct {
		name   string
		scopes []entity.RuntimeID
		want   []string
	}{
		{"owner A", scope(ownerEntity, a), []string{"a", "b"}},
		{"owner B", scope(ownerEntity, b), []string{"a", "c"}},
		{"both owners count a row once", scope(ownerEntity, a, b), []string{"a", "b", "c"}},
		{"a link condition", scope(projectEntity, a), []string{"a", "b"}},
		{"a link condition that no child meets", scope(projectEntity, b), []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := numIDs(t, pool, o, numQuery{scopes: c.scopes}); !slices.Equal(got, c.want) {
				t.Errorf("ids = %v, want %v", got, c.want)
			}
		})
	}
}

func TestAggregateGroupsByBool(t *testing.T) {
	pool := seedAggs(t)
	q := search.AggregateQuery{Groups: []search.Group{search.BoolGroup(aggFlag)}}
	res, err := aggSpec(t).Aggregate(t.Context(), pool, q)
	if err != nil {
		t.Fatal(err)
	}
	// The keys ascend with NULL last: false (b, e), true (a, d), NULL (c).
	if res.Total.Count != 5 || len(res.Groups) != 3 {
		t.Fatalf("result = %+v", res)
	}
	want := []struct {
		key   *bool
		count int
	}{{flag(false), 2}, {flag(true), 2}, {nil, 1}}
	for i, w := range want {
		g := res.Groups[i]
		if (g.Keys[0].Bool == nil) != (w.key == nil) || (w.key != nil && *g.Keys[0].Bool != *w.key) || g.Values.Count != w.count {
			t.Errorf("group %d = %+v, want %v x %d", i, g, w.key, w.count)
		}
	}

	t.Run("order by the key descending", func(t *testing.T) {
		q := q
		q.Order = []query.AggregateOrder{{By: query.ByKey, Direction: query.Desc}}
		res, err := aggSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || len(res.Groups) != 3 || !*res.Groups[0].Keys[0].Bool || *res.Groups[1].Keys[0].Bool || res.Groups[2].Keys[0].Bool != nil {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
	t.Run("without the null group", func(t *testing.T) {
		q := search.AggregateQuery{Groups: []search.Group{search.BoolGroup(aggFlag).WithoutNull()}}
		res, err := aggSpec(t).Aggregate(t.Context(), pool, q)
		if err != nil || res.Total.Count != 5 || len(res.Groups) != 2 {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
}

func TestTimeNullableRunsOnTheDatabase(t *testing.T) {
	pool, _ := seedNums(t)
	first := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	second := first.Add(time.Hour)
	if _, err := pool.Exec(t.Context(), `ALTER TABLE search_nums ADD COLUMN seen_at timestamptz`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE search_nums SET seen_at = CASE id WHEN 'a' THEN $1::timestamptz ELSE $2::timestamptz END
		WHERE id IN ('a', 'b')`, first, second); err != nil {
		t.Fatal(err)
	}
	seenAt := schema.Col[time.Time]("search_nums.seen_at")
	cases := []struct {
		name   string
		filter query.TimeFilter
		want   []string
	}{
		{"equals", query.TimeFilter{Equals: &first}, []string{"a"}},
		{"not equals matches NULL", query.TimeFilter{NotEquals: &first}, []string{"b", "c", "d", "e"}},
		{"not equals with after leaves NULL out", query.TimeFilter{After: new(first.Add(-time.Hour)), NotEquals: &first}, []string{"b"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := numIDs(t, pool, search.SpecOptions{}, numQuery{where: search.TimeNullable(seenAt, c.filter)})
			if !slices.Equal(got, c.want) {
				t.Errorf("ids = %v, want %v", got, c.want)
			}
		})
	}
}

func TestIntNullableRunsOnTheDatabase(t *testing.T) {
	pool, _ := seedNums(t)
	small := schema.Col[int32]("search_nums.small")
	one := int64(1)
	cases := []struct {
		name   string
		filter query.IntFilter
		want   []string
	}{
		{"equals", query.IntFilter{Equals: &one}, []string{"a"}},
		{"in", query.IntFilter{In: []int64{1, 2}}, []string{"a", "b"}},
		{"greater than", query.IntFilter{GreaterThan: &one}, []string{"b", "c"}},
		{"not equals matches NULL", query.IntFilter{NotEquals: &one}, []string{"b", "c", "d", "e"}},
		{"not in matches NULL", query.IntFilter{NotIn: []int64{1, 2}}, []string{"c", "d", "e"}},
		{"not equals with greater than leaves NULL out", query.IntFilter{GreaterThan: &one, NotEquals: &one}, []string{"b", "c"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := numIDs(t, pool, search.SpecOptions{}, numQuery{where: search.IntNullable(small, c.filter)})
			if !slices.Equal(got, c.want) {
				t.Errorf("ids = %v, want %v", got, c.want)
			}
		})
	}
}

func TestNumericNullableRunsOnTheDatabase(t *testing.T) {
	pool, _ := seedNums(t)
	price := schema.Col[pgtype.Numeric]("search_nums.price")
	low, high := query.Decimal("0.25"), query.Decimal("1.50")
	cases := []struct {
		name   string
		filter query.DecimalFilter
		want   []string
	}{
		{"equals", query.DecimalFilter{Equals: &low}, []string{"b"}},
		{"greater than", query.DecimalFilter{GreaterThan: &low}, []string{"a"}},
		{"not equals matches NULL", query.DecimalFilter{NotEquals: &low}, []string{"a", "c", "d", "e"}},
		{"not equals with less than leaves NULL out", query.DecimalFilter{LessThan: &high, NotEquals: &high}, []string{"b"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := numIDs(t, pool, search.SpecOptions{}, numQuery{where: search.NumericNullable(price, c.filter)})
			if !slices.Equal(got, c.want) {
				t.Errorf("ids = %v, want %v", got, c.want)
			}
		})
	}
}
