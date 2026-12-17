package appconfigstore

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func fragmentSQL(t *testing.T, f appconfig.FragmentFilter, readable *[]entity.AppConfigDefinitionID) string {
	t.Helper()
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.AppConfigFragments, Entity: appconfig.FragmentType(),
		ID: schema.AppConfigFragmentsID, CreatedAt: schema.AppConfigFragmentsCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := spec.Statement(search.Query{Columns: []schema.AnyCol{schema.AppConfigFragmentsID}, Where: fragmentFilterCond(f, readable)})
	if err != nil {
		t.Fatal(err)
	}
	return st.SQL
}

func TestFragmentDefinitionRelationSQL(t *testing.T) {
	name := "ui"
	sql := fragmentSQL(t, appconfig.FragmentFilter{Definition: &query.Relation[appconfig.DefinitionFilter]{
		Some: &appconfig.DefinitionFilter{Name: &query.StringFilter{Equals: &name}},
	}}, nil)
	want := `EXISTS (SELECT 1 FROM "app_config_definitions" AS "r1" WHERE "r1"."id" = "app_config_fragments"."definition_id" AND `
	if !strings.Contains(sql, want) {
		t.Errorf("sql = %s, want it to hold %s", sql, want)
	}
}

func TestFragmentLabelsSQL(t *testing.T) {
	key := "env"
	sql := fragmentSQL(t, appconfig.FragmentFilter{Labels: &query.EntityLabelRelationFilter{
		Some: &query.EntityLabelFilter{Key: &query.StringFilter{Equals: &key}},
	}}, nil)
	want := `EXISTS (SELECT 1 FROM "entity_labels" WHERE "entity_labels"."entity_id" = "app_config_fragments"."id" AND ("entity_labels"."entity_type" = $1 AND ("entity_labels"."key" = $2)))`
	if !strings.Contains(sql, want) {
		t.Errorf("sql = %s, want it to hold %s", sql, want)
	}
}

func TestFragmentDefinitionRelationKeepsTheReadableDefinitions(t *testing.T) {
	id := entity.NewID[entity.AppConfigDefinitionKind](uuid.Must(uuid.NewV7()))
	name := "ui"
	sql := fragmentSQL(t, appconfig.FragmentFilter{Definition: &query.Relation[appconfig.DefinitionFilter]{
		Some: &appconfig.DefinitionFilter{Name: &query.StringFilter{Equals: &name}},
	}}, &[]entity.AppConfigDefinitionID{id})
	if want := `EXISTS (SELECT 1 FROM "app_config_definitions" AS "r1" WHERE "r1"."id" = "app_config_fragments"."definition_id" AND ("r1"."id" = ANY($1) AND ("r1"."name" = $2)))`; !strings.Contains(sql, want) {
		t.Errorf("sql = %s, want it to hold %s", sql, want)
	}
}
