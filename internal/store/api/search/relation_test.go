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
		"self link":          search.Reach([]search.Link{{Child: colGroup, Parent: colID}}, search.Cond{}),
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
