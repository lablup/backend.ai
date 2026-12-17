package metricpresetstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestSearchByTheCategoryOfThePreset(t *testing.T) {
	e := newEnv(t)
	category := e.category(t, "gpu")
	e.category(t, "cpu")
	none := template()
	none.Name = "without"
	if _, err := e.store.Create(e.admin, none); err != nil {
		t.Fatal(err)
	}
	in := template()
	in.Name = "with"
	in.CategoryID = &category
	if _, err := e.store.Create(e.admin, in); err != nil {
		t.Fatal(err)
	}
	gpu := &metricpreset.CategoryFilter{Name: stringEq("gpu")}
	names := func(r query.Relation[metricpreset.CategoryFilter]) []string {
		res, err := e.store.GlobalSearch(e.admin, metricpreset.SearchInput{Filter: metricpreset.Filter{Category: &r}})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, len(res.Items))
		for i, v := range res.Items {
			out[i] = v.Name
		}
		return out
	}
	for label, c := range map[string]struct {
		rel  query.Relation[metricpreset.CategoryFilter]
		want string
	}{
		"some":       {query.Relation[metricpreset.CategoryFilter]{Some: gpu}, "with"},
		"none":       {query.Relation[metricpreset.CategoryFilter]{None: gpu}, "without"},
		"exists":     {query.Relation[metricpreset.CategoryFilter]{Exists: ptr(true)}, "with"},
		"not exists": {query.Relation[metricpreset.CategoryFilter]{Exists: ptr(false)}, "without"},
	} {
		if got := names(c.rel); len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: presets = %v, want only %s", label, got, c.want)
		}
	}
}
