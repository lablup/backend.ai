package search_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// labelFilter is the filter of the tags of an item in these tests.
type labelFilter struct{ Label *string }

func labelCond(f labelFilter) search.Cond {
	if f.Label == nil {
		return search.Cond{}
	}
	return search.Eq(colLabel, *f.Label)
}

// groupFilter is the filter of the group of an item.
type groupFilter struct{ Name *string }

func groupCond(f groupFilter) search.Cond {
	if f.Name == nil {
		return search.Cond{}
	}
	return search.Eq(colGroupName, *f.Name)
}

// The three shapes of a relation, registered in a function as a store does.
//
//	tags    to-many, one step:  search_tags.item_id = search_items.id
//	group   to-one:             search_groups.id = search_items.group_id
//	items   two steps from a group: search_items.group_id = search_groups.id, search_tags.item_id = search_items.id
func tagsRelation() search.Relation[labelFilter] {
	return search.NewRelation(labelCond, search.Link{Child: colTagItem, Parent: colID})
}

func groupRelation() search.Relation[groupFilter] {
	return search.NewRelation(groupCond, search.Link{Child: colGroupID, Parent: colGroup})
}

func groupTagsRelation() search.Relation[labelFilter] {
	return search.NewRelation(labelCond,
		search.Link{Child: colGroup, Parent: colGroupID},
		search.Link{Child: colTagItem, Parent: colID},
	)
}

func groupSpec(t *testing.T) *search.Spec {
	t.Helper()
	s, err := search.NewSpec(search.SpecOptions{Table: groups, Entity: ownerEntity, Key: []schema.AnyCol{colGroupID}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type groupScanner struct{}

func (groupScanner) Scan(r search.Row) (uuid.UUID, error) {
	var id uuid.UUID
	var name string
	err := r.Scan(&id, &name)
	return id, err
}

type idScanner struct{}

func (idScanner) Scan(r search.Row) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.Scan(&id)
	return id, err
}

func groupQuery(w search.Cond) search.Query {
	return search.Query{Where: w, Columns: []schema.AnyCol{colGroupID, colGroupName}}
}

func groupOrdinals(ids []uuid.UUID) []int {
	out := make([]int, len(ids))
	for i, id := range ids {
		if _, err := fmt.Sscanf(id.String()[24:], "%d", &out[i]); err != nil {
			panic(err)
		}
	}
	return out
}

func TestRelationSQL(t *testing.T) {
	red := "red"
	t.Run("one step", func(t *testing.T) {
		sql, args := whereSQL(t, tagsRelation().Cond(query.Relation[labelFilter]{Some: &labelFilter{Label: &red}}))
		want := `EXISTS (SELECT 1 FROM "search_tags" AS "r1" WHERE "r1"."item_id" = "search_items"."id" AND "r1"."label" = $1)`
		if sql != want || !slices.Equal(args, []any{"red"}) {
			t.Errorf("sql = %s %v, want %s", sql, args, want)
		}
	})
	t.Run("two steps", func(t *testing.T) {
		st, err := groupSpec(t).Statement(groupQuery(groupTagsRelation().Cond(query.Relation[labelFilter]{Some: &labelFilter{Label: &red}})))
		if err != nil {
			t.Fatal(err)
		}
		want := `EXISTS (SELECT 1 FROM "search_items" AS "r1" WHERE "r1"."group_id" = "search_groups"."id" AND ` +
			`EXISTS (SELECT 1 FROM "search_tags" AS "r2" WHERE "r2"."item_id" = "r1"."id" AND "r2"."label" = $1))`
		if !strings.Contains(st.SQL, want) {
			t.Errorf("sql = %s, want it to hold %s", st.SQL, want)
		}
	})
	t.Run("to-one", func(t *testing.T) {
		alpha := "alpha"
		sql, _ := whereSQL(t, groupRelation().Cond(query.Relation[groupFilter]{Some: &groupFilter{Name: &alpha}}))
		want := `EXISTS (SELECT 1 FROM "search_groups" AS "r1" WHERE "r1"."id" = "search_items"."group_id" AND "r1"."name" = $1)`
		if sql != want {
			t.Errorf("sql = %s, want %s", sql, want)
		}
	})
}

func TestRelationInvalid(t *testing.T) {
	cases := map[string]search.Cond{
		"no mode":            tagsRelation().Cond(query.Relation[labelFilter]{}),
		"some without cond":  tagsRelation().Cond(query.Relation[labelFilter]{Some: &labelFilter{}}),
		"every without cond": tagsRelation().Cond(query.Relation[labelFilter]{Every: &labelFilter{}}),
		"none without cond":  tagsRelation().Cond(query.Relation[labelFilter]{None: &labelFilter{}}),
		"no link":            search.Reach(nil, search.Cond{}),
		"nil column":         search.Reach([]search.Link{{Child: colTagItem}}, search.Cond{}),
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := newSpec(t).Statement(search.Query{Columns: itemColumns(), Where: c})
			wantKind(t, err, errcode.InvalidInput)
		})
	}
	t.Run("parent column of another table", func(t *testing.T) {
		c := search.Reach([]search.Link{{Child: colTagItem, Parent: colGroupID}}, search.Cond{})
		_, err := newSpec(t).Statement(search.Query{Columns: itemColumns(), Where: c})
		if !errors.Is(err, search.ErrForeignColumn) {
			t.Fatalf("err = %v, want ErrForeignColumn", err)
		}
	})
	t.Run("condition on a column of the first table of a two-step relation", func(t *testing.T) {
		c := search.Reach([]search.Link{{Child: colGroup, Parent: colGroupID}, {Child: colTagItem, Parent: colID}}, search.Eq(colRank, 1))
		_, err := groupSpec(t).Statement(groupQuery(c))
		if !errors.Is(err, search.ErrForeignColumn) {
			t.Fatalf("err = %v, want ErrForeignColumn", err)
		}
	})
}

func TestRelationRows(t *testing.T) {
	pool := seed(t)
	ctx := t.Context()
	yes, no := true, false
	red, alpha := "red", "alpha"

	items := newSpec(t)
	itemCases := []struct {
		name string
		cond search.Cond
		want []int
	}{
		{"to-many some", tagsRelation().Cond(query.Relation[labelFilter]{Some: &labelFilter{Label: &red}}), []int{3, 1}},
		{"to-one some", groupRelation().Cond(query.Relation[groupFilter]{Some: &groupFilter{Name: &alpha}}), []int{7, 4, 1}},
		{"to-one none", groupRelation().Cond(query.Relation[groupFilter]{None: &groupFilter{Name: &alpha}}), []int{6, 5, 3, 2}},
		{"to-one every", groupRelation().Cond(query.Relation[groupFilter]{Every: &groupFilter{Name: &alpha}}), []int{7, 4, 1}},
		{"to-one exists", groupRelation().Cond(query.Relation[groupFilter]{Exists: &yes}), []int{7, 6, 5, 4, 3, 2, 1}},
	}
	for _, c := range itemCases {
		t.Run(c.name, func(t *testing.T) {
			res, err := search.New(items, itemScanner{}).Global(ctx, pool, globalQuery(nil, query.Page{Limit: new(20)}, c.cond))
			if err != nil {
				t.Fatal(err)
			}
			if got := ordinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("items = %v, want %v", got, c.want)
			}
		})
	}

	groupCases := []struct {
		name string
		f    query.Relation[labelFilter]
		want []int
	}{
		{"two steps some", query.Relation[labelFilter]{Some: &labelFilter{Label: &red}}, []int{1, 3}},
		{"two steps none", query.Relation[labelFilter]{None: &labelFilter{Label: &red}}, []int{2}},
		{"two steps every", query.Relation[labelFilter]{Every: &labelFilter{Label: &red}}, []int{3}},
		{"two steps exists", query.Relation[labelFilter]{Exists: &yes}, []int{1, 2, 3}},
		{"two steps not exists", query.Relation[labelFilter]{Exists: &no}, []int{}},
	}
	for _, c := range groupCases {
		t.Run(c.name, func(t *testing.T) {
			res, err := search.New(groupSpec(t), groupScanner{}).Global(ctx, pool, groupQuery(groupTagsRelation().Cond(c.f)))
			if err != nil {
				t.Fatal(err)
			}
			if got := groupOrdinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("groups = %v, want %v", got, c.want)
			}
		})
	}
}

// The membership of a user in a project: two rows of the same table, one for each end.
//
//	project -> search_ve (project) -> search_mem -> search_ve (user) -> user
const (
	ve         schema.Table          = "search_ve"
	mem        schema.Table          = "search_mem"
	colVEID    schema.Col[uuid.UUID] = "search_ve.id"
	colVEType  schema.Col[string]    = "search_ve.entity_type"
	colVEEnt   schema.Col[uuid.UUID] = "search_ve.entity_id"
	colMemVE   schema.Col[uuid.UUID] = "search_mem.virtual_entity_id"
	colMemUser schema.Col[uuid.UUID] = "search_mem.member_entity_id"
)

func usersOfProject() search.Relation[labelFilter] {
	return search.NewRelation(userNameCond,
		search.Link{Child: colVEEnt, Parent: colGroupID, Where: search.Eq(colVEType, "project")},
		search.Link{Child: colMemVE, Parent: colVEID},
		search.Link{Child: colVEID, Parent: colMemUser, Where: search.Eq(colVEType, "user")},
		search.Link{Child: colID, Parent: colVEEnt},
	)
}

func projectsOfUser() search.Relation[groupFilter] {
	return search.NewRelation(groupCond,
		search.Link{Child: colVEEnt, Parent: colID, Where: search.Eq(colVEType, "user")},
		search.Link{Child: colMemUser, Parent: colVEID},
		search.Link{Child: colVEID, Parent: colMemVE, Where: search.Eq(colVEType, "project")},
		search.Link{Child: colGroupID, Parent: colVEEnt},
	)
}

// userNameCond reads labelFilter.Label as the name of the user.
func userNameCond(f labelFilter) search.Cond {
	if f.Label == nil {
		return search.Cond{}
	}
	return search.Eq(colName, *f.Label)
}

func TestSelfJoinRelationSQL(t *testing.T) {
	apple := "apple"
	st, err := groupSpec(t).Statement(groupQuery(usersOfProject().Cond(query.Relation[labelFilter]{Some: &labelFilter{Label: &apple}})))
	if err != nil {
		t.Fatal(err)
	}
	want := `EXISTS (SELECT 1 FROM "search_ve" AS "r1" WHERE "r1"."entity_id" = "search_groups"."id" AND ("r1"."entity_type" = $1 AND ` +
		`EXISTS (SELECT 1 FROM "search_mem" AS "r2" WHERE "r2"."virtual_entity_id" = "r1"."id" AND ` +
		`EXISTS (SELECT 1 FROM "search_ve" AS "r3" WHERE "r3"."id" = "r2"."member_entity_id" AND ("r3"."entity_type" = $2 AND ` +
		`EXISTS (SELECT 1 FROM "search_items" AS "r4" WHERE "r4"."id" = "r3"."entity_id" AND "r4"."name" = $3))))))`
	if !strings.Contains(st.SQL, want) {
		t.Errorf("sql = %s, want it to hold %s", st.SQL, want)
	}
}

func TestSelfJoinRelationRows(t *testing.T) {
	pool := seed(t)
	ctx := t.Context()
	for _, q := range []string{
		`CREATE TABLE search_ve (id uuid PRIMARY KEY, entity_type text NOT NULL, entity_id uuid NOT NULL)`,
		`CREATE TABLE search_mem (virtual_entity_id uuid NOT NULL, member_entity_id uuid NOT NULL)`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for g := 1; g <= 3; g++ {
		if _, err := pool.Exec(ctx, `INSERT INTO search_ve VALUES ($1, 'project', $2)`, uid(300+g), uid(g)); err != nil {
			t.Fatal(err)
		}
	}
	for n := 1; n <= 7; n++ {
		if _, err := pool.Exec(ctx, `INSERT INTO search_ve VALUES ($1, 'user', $2)`, uid(400+n), uid(n)); err != nil {
			t.Fatal(err)
		}
	}
	// group 1 holds users 1 and 2, group 2 holds user 5, group 3 none.
	// group 3 has a membership row whose member is a project entity (group 2, whose id is also the
	// id of user 2): only the entity type of Link.Where keeps it out.
	if _, err := pool.Exec(ctx, `INSERT INTO search_mem VALUES ($1, $2)`, uid(303), uid(302)); err != nil {
		t.Fatal(err)
	}
	for _, m := range [][2]int{{1, 1}, {1, 2}, {2, 5}} {
		if _, err := pool.Exec(ctx, `INSERT INTO search_mem VALUES ($1, $2)`, uid(300+m[0]), uid(400+m[1])); err != nil {
			t.Fatal(err)
		}
	}
	apple, banana, alpha := "apple", "banana", "alpha"
	for name, c := range map[string]struct {
		f    query.Relation[labelFilter]
		want []int
	}{
		"some":   {query.Relation[labelFilter]{Some: &labelFilter{Label: &apple}}, []int{1}},
		"none":   {query.Relation[labelFilter]{None: &labelFilter{Label: &apple}}, []int{2, 3}},
		"every":  {query.Relation[labelFilter]{Every: &labelFilter{Label: &banana}}, []int{3}},
		"exists": {query.Relation[labelFilter]{Exists: new(true)}, []int{1, 2}},
	} {
		t.Run("users of a project "+name, func(t *testing.T) {
			res, err := search.New(groupSpec(t), groupScanner{}).Global(ctx, pool, groupQuery(usersOfProject().Cond(c.f)))
			if err != nil {
				t.Fatal(err)
			}
			if got := groupOrdinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("projects = %v, want %v", got, c.want)
			}
		})
	}
	t.Run("projects of a user", func(t *testing.T) {
		f := query.Relation[groupFilter]{Some: &groupFilter{Name: &alpha}}
		res, err := search.New(newSpec(t), itemScanner{}).Global(ctx, pool, globalQuery(nil, query.Page{Limit: new(20)}, projectsOfUser().Cond(f)))
		if err != nil {
			t.Fatal(err)
		}
		if got := ordinals(res.Items); !slices.Equal(got, []int{2, 1}) {
			t.Errorf("users = %v, want [2 1]", got)
		}
	})
}

// A relation inside the condition of a relation: each EXISTS has its own alias, so the inner
// one does not shadow the row of the outer one.
func itemsOfGroupWithTag() search.Relation[labelFilter] {
	return search.NewRelation(func(f labelFilter) search.Cond {
		return tagsRelation().Cond(query.Relation[labelFilter]{Some: &f})
	}, search.Link{Child: colGroup, Parent: colGroupID, ID: colID})
}

func TestRelationInsideRelation(t *testing.T) {
	red := "red"
	f := query.Relation[labelFilter]{Some: &labelFilter{Label: &red}}
	st, err := groupSpec(t).Statement(groupQuery(itemsOfGroupWithTag().Cond(f)))
	if err != nil {
		t.Fatal(err)
	}
	want := `EXISTS (SELECT 1 FROM "search_items" AS "r1" WHERE "r1"."group_id" = "search_groups"."id" AND ` +
		`EXISTS (SELECT 1 FROM "search_tags" AS "r2" WHERE "r2"."item_id" = "r1"."id" AND "r2"."label" = $1))`
	if !strings.Contains(st.SQL, want) {
		t.Errorf("sql = %s, want it to hold %s", st.SQL, want)
	}
	t.Run("rows", func(t *testing.T) {
		pool := seed(t)
		res, err := search.New(groupSpec(t), groupScanner{}).Global(t.Context(), pool, groupQuery(itemsOfGroupWithTag().Cond(f)))
		if err != nil {
			t.Fatal(err)
		}
		if got := groupOrdinals(res.Items); !slices.Equal(got, []int{1, 3}) {
			t.Errorf("groups = %v, want [1 3]", got)
		}
		every := query.Relation[labelFilter]{Every: &labelFilter{Label: &red}}
		none := query.Relation[labelFilter]{None: &labelFilter{Label: &red}}
		for name, c := range map[string]struct {
			f    query.Relation[labelFilter]
			want []int
		}{"every": {every, []int{}}, "none": {none, []int{2}}} {
			res, err := search.New(groupSpec(t), groupScanner{}).Global(t.Context(), pool, groupQuery(itemsOfGroupWithTag().Cond(c.f)))
			if err != nil {
				t.Fatal(name, err)
			}
			if got := groupOrdinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("%s: groups = %v, want %v", name, got, c.want)
			}
		}
	})
}

// The labels of the row of a relation, and a to-one relation to the table of the Spec, are valid
// conditions.
func TestRelationConditionsKeepWorking(t *testing.T) {
	labels := func(f labelFilter) search.Cond {
		return search.Labels("item", query.EntityLabelRelationFilter{Exists: new(true)})
	}
	rel := search.NewRelation(labels, search.Link{Child: colGroup, Parent: colGroupID, ID: colID})
	st, err := groupSpec(t).Statement(groupQuery(rel.Cond(query.Relation[labelFilter]{Some: &labelFilter{Label: new("x")}})))
	if err != nil {
		t.Fatal(err)
	}
	want := `"r1"."group_id" = "search_groups"."id" AND EXISTS (SELECT 1 FROM "entity_labels" WHERE "entity_labels"."entity_id" = "r1"."id" AND`
	if !strings.Contains(st.SQL, want) {
		t.Errorf("sql = %s, want it to hold %s", st.SQL, want)
	}
	noID := search.NewRelation(labels, search.Link{Child: colGroup, Parent: colGroupID})
	_, err = groupSpec(t).Statement(groupQuery(noID.Cond(query.Relation[labelFilter]{Some: &labelFilter{Label: new("x")}})))
	wantKind(t, err, errcode.InvalidInput)

	self := search.Reach([]search.Link{{Child: colID, Parent: colOwner}}, search.Eq(colRank, 1))
	sql, _ := whereSQL(t, self)
	if want := `EXISTS (SELECT 1 FROM "search_items" AS "r1" WHERE "r1"."id" = "search_items"."owner_id" AND "r1"."rank" = $1)`; sql != want {
		t.Errorf("sql = %s, want %s", sql, want)
	}
}

// A to-one relation whose foreign key is NULL: some is false and every is true.
func TestToOneRelationWithANullKey(t *testing.T) {
	pool := seed(t)
	ctx := t.Context()
	for _, q := range []string{
		`CREATE TABLE search_nul (id uuid PRIMARY KEY, group_id uuid REFERENCES search_groups (id))`,
		`INSERT INTO search_nul VALUES ('` + uid(1).String() + `', '` + uid(1).String() + `'), ('` + uid(2).String() + `', NULL)`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	const (
		nul      schema.Table          = "search_nul"
		colNulID schema.Col[uuid.UUID] = "search_nul.id"
		colNulGr schema.Col[uuid.UUID] = "search_nul.group_id"
	)
	spec, err := search.NewSpec(search.SpecOptions{Table: nul, Entity: itemEntity, Key: []schema.AnyCol{colNulID}})
	if err != nil {
		t.Fatal(err)
	}
	rel := search.NewRelation(groupCond, search.Link{Child: colGroupID, Parent: colNulGr})
	alpha := "alpha"
	for name, c := range map[string]struct {
		f    query.Relation[groupFilter]
		want []int
	}{
		"some":  {query.Relation[groupFilter]{Some: &groupFilter{Name: &alpha}}, []int{1}},
		"every": {query.Relation[groupFilter]{Every: &groupFilter{Name: &alpha}}, []int{1, 2}},
		"none":  {query.Relation[groupFilter]{None: &groupFilter{Name: &alpha}}, []int{2}},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := search.New(spec, idScanner{}).Global(ctx, pool, search.Query{Where: rel.Cond(c.f), Columns: []schema.AnyCol{colNulID}})
			if err != nil {
				t.Fatal(err)
			}
			if got := groupOrdinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("rows = %v, want %v", got, c.want)
			}
		})
	}
}

// withDefault is the default condition of the tests: a filter that names no label is limited to
// the label "base".
func withDefault(f labelFilter) search.Cond {
	if f.Label != nil {
		return search.Cond{}
	}
	return search.Eq(colLabel, "base")
}

func TestRelationDefaultCondition(t *testing.T) {
	red, yes, no := "red", true, false
	rel := tagsRelation().WithDefault(withDefault)
	tests := []struct {
		name string
		f    query.Relation[labelFilter]
		want string
		args []any
	}{
		{"an empty filter is invalid whatever the default is", query.Relation[labelFilter]{Some: &labelFilter{}},
			"", nil},
		{"some that names a label has none", query.Relation[labelFilter]{Some: &labelFilter{Label: &red}},
			`EXISTS (SELECT 1 FROM "search_tags" AS "r1" WHERE "r1"."item_id" = "search_items"."id" AND "r1"."label" = $1)`, []any{"red"}},
		{"exists counts the default", query.Relation[labelFilter]{Exists: &yes},
			`EXISTS (SELECT 1 FROM "search_tags" AS "r1" WHERE "r1"."item_id" = "search_items"."id" AND "r1"."label" = $1)`, []any{"base"}},
		{"not exists", query.Relation[labelFilter]{Exists: &no},
			`NOT (EXISTS (SELECT 1 FROM "search_tags" AS "r1" WHERE "r1"."item_id" = "search_items"."id" AND "r1"."label" = $1))`, []any{"base"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.want == "" {
				// A filter with no condition is invalid whatever the default is.
				if _, err := groupSpec(t).Statement(search.Query{Where: rel.Cond(tc.f)}); err == nil {
					t.Fatal("want an error for an empty filter")
				}
				return
			}
			sql, args := whereSQL(t, rel.Cond(tc.f))
			if sql != tc.want || !slices.Equal(args, tc.args) {
				t.Errorf("sql = %s %v, want %s %v", sql, args, tc.want, tc.args)
			}
		})
	}
	t.Run("a mode that names a label does not lift the default of another", func(t *testing.T) {
		other := "blue"
		rel := search.NewRelation(func(f labelFilter) search.Cond {
			if f.Label == nil {
				return search.Cond{}
			}
			return search.Eq(colLabel, *f.Label)
		}, search.Link{Child: colTagItem, Parent: colID}).WithDefault(func(f labelFilter) search.Cond {
			if f.Label != nil && *f.Label == "red" {
				return search.Cond{}
			}
			return search.Eq(colLabel, "base")
		})
		sql, args := whereSQL(t, rel.Cond(query.Relation[labelFilter]{Some: &labelFilter{Label: &red}, None: &labelFilter{Label: &other}}))
		if !slices.Equal(args, []any{"red", "blue", "base"}) {
			t.Errorf("sql = %s %v, want the default on the none mode only", sql, args)
		}
	})
	t.Run("every reads the default of its own filter", func(t *testing.T) {
		sql, _ := whereSQL(t, rel.Cond(query.Relation[labelFilter]{Every: &labelFilter{Label: &red}}))
		want := `NOT (EXISTS (SELECT 1 FROM "search_tags" AS "r1" WHERE "r1"."item_id" = "search_items"."id" AND NOT ("r1"."label" = $1)))`
		if sql != want {
			t.Errorf("sql = %s, want %s", sql, want)
		}
	})
	t.Run("no default is the plain relation", func(t *testing.T) {
		plain, _ := whereSQL(t, tagsRelation().Cond(query.Relation[labelFilter]{Exists: &yes}))
		if want := `EXISTS (SELECT 1 FROM "search_tags" AS "r1" WHERE "r1"."item_id" = "search_items"."id")`; plain != want {
			t.Errorf("sql = %s, want %s", plain, want)
		}
	})
}

// A default condition that is not empty sits beside the negated condition of every, inside the
// NOT EXISTS: the rows counted are the related rows that meet the default and do not match.
func TestRelationDefaultConditionOfEvery(t *testing.T) {
	red := "red"
	rel := tagsRelation().WithDefault(func(labelFilter) search.Cond { return search.Eq(colLabel, "base") })
	sql, args := whereSQL(t, rel.Cond(query.Relation[labelFilter]{Every: &labelFilter{Label: &red}}))
	want := `NOT (EXISTS (SELECT 1 FROM "search_tags" AS "r1" WHERE "r1"."item_id" = "search_items"."id" AND (NOT ("r1"."label" = $1) AND "r1"."label" = $2)))`
	if sql != want || !slices.Equal(args, []any{"red", "base"}) {
		t.Errorf("sql = %s %v, want %s [red base]", sql, args, want)
	}
}
