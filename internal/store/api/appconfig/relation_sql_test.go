package appconfigstore

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func fragmentSQL(t *testing.T, f appconfig.FragmentFilter) string {
	t.Helper()
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.AppConfigFragments, Entity: appconfig.FragmentType(),
		ID: schema.AppConfigFragmentsID, CreatedAt: schema.AppConfigFragmentsCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := spec.Statement(search.Query{Columns: []schema.AnyCol{schema.AppConfigFragmentsID}, Where: fragmentFilterCond(f)})
	if err != nil {
		t.Fatal(err)
	}
	return st.SQL
}

func TestFragmentDefinitionRelationSQL(t *testing.T) {
	name := "ui"
	sql := fragmentSQL(t, appconfig.FragmentFilter{Definition: &query.Relation[appconfig.DefinitionFilter]{
		Some: &appconfig.DefinitionFilter{Name: &query.StringFilter{Equals: &name}},
	}})
	want := `EXISTS (SELECT 1 FROM "app_config_definitions" AS "r1" WHERE "r1"."id" = "app_config_fragments"."definition_id" AND `
	if !strings.Contains(sql, want) {
		t.Errorf("sql = %s, want it to hold %s", sql, want)
	}
}

func TestFragmentLabelsSQL(t *testing.T) {
	key := "env"
	sql := fragmentSQL(t, appconfig.FragmentFilter{Labels: &query.EntityLabelRelationFilter{
		Some: &query.EntityLabelFilter{Key: &query.StringFilter{Equals: &key}},
	}})
	if !strings.Contains(sql, `"entity_labels"`) || !strings.Contains(sql, `"app_config_fragments"."id"`) {
		t.Errorf("sql = %s, want a condition on the labels of the fragment", sql)
	}
}

func TestLabelsOfTheDefinitionOfAFragmentReadTheDefinitionRow(t *testing.T) {
	key := "env"
	sql := fragmentSQL(t, appconfig.FragmentFilter{Definition: &query.Relation[appconfig.DefinitionFilter]{
		Some: &appconfig.DefinitionFilter{Labels: &query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: &query.StringFilter{Equals: &key}}}},
	}})
	if !strings.Contains(sql, `"r1"."id"`) || !strings.Contains(sql, `"entity_labels"`) {
		t.Errorf("sql = %s, want the labels read through the id of the definition row", sql)
	}
}
