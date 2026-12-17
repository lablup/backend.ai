package metricpresetcategorystore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestSearchByThePresetsOfTheCategory(t *testing.T) {
	e := newEnv(t)
	with, err := e.store.Create(e.admin, metricpresetcategory.CreateInput{Name: "with"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, metricpresetcategory.CreateInput{Name: "without"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO metric_presets (id, name, metric_name, query_template, category_id) VALUES ($1, 'cpu', 'cpu_util', 'q', $2)`,
		uuid.Must(uuid.NewV7()), with.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	names := func(r query.Relation[metricpresetcategory.PresetFilter]) []string {
		res, err := e.store.GlobalSearch(e.admin, metricpresetcategory.SearchInput{Filter: metricpresetcategory.Filter{Presets: &r}})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, len(res.Items))
		for i, v := range res.Items {
			out[i] = v.Name
		}
		return out
	}
	cpu := &metricpresetcategory.PresetFilter{Name: stringEq("cpu")}
	for label, c := range map[string]struct {
		rel  query.Relation[metricpresetcategory.PresetFilter]
		want string
	}{
		"exists":     {query.Relation[metricpresetcategory.PresetFilter]{Exists: &yes}, "with"},
		"not exists": {query.Relation[metricpresetcategory.PresetFilter]{Exists: &no}, "without"},
		"some":       {query.Relation[metricpresetcategory.PresetFilter]{Some: cpu}, "with"},
		"none":       {query.Relation[metricpresetcategory.PresetFilter]{None: cpu}, "without"},
	} {
		if got := names(c.rel); len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: categories = %v, want only %s", label, got, c.want)
		}
	}
}
