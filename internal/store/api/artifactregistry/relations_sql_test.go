package artifactregistrystore_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	artifactregistrystore "github.com/lablup/backend.ai/internal/store/api/artifactregistry"
)

func TestArtifactsRelationBecomesExists(t *testing.T) {
	name := "x"
	some := artifactregistry.Filter{Artifacts: &query.Relation[artifactregistry.ArtifactFilter]{Some: &artifactregistry.ArtifactFilter{Name: &query.StringFilter{Equals: &name}}}}
	st, err := artifactregistrystore.SearchSQL(some)
	sql := st.SQL
	if err != nil {
		t.Fatal(err)
	}
	want := `EXISTS (SELECT 1 FROM "artifacts" AS "r1" WHERE "r1"."registry_id" = "artifact_registries"."id" AND `
	if !strings.Contains(sql, want) || !strings.Contains(sql, `"r1"."state"`) {
		t.Errorf("sql = %s, want it to hold %s and the default state", sql, want)
	}
	named := artifactregistry.Filter{Artifacts: &query.Relation[artifactregistry.ArtifactFilter]{Some: &artifactregistry.ArtifactFilter{
		State: &query.EnumFilter[lifecycle.State]{Equals: new(lifecycle.StateDeleted)},
	}}}
	st, err = artifactregistrystore.SearchSQL(named)
	sql, args := st.SQL, st.Args
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(sql, `"r1"."state"`) != 2 || args[0] != "deleted" {
		t.Errorf("args = %v, sql = %s, want the deleted state in place of the default", args, sql)
	}
}

func TestSettingsFilterBecomesContainment(t *testing.T) {
	st, err := artifactregistrystore.SearchSQL(artifactregistry.Filter{
		Settings: []entityext.KeyValue{{Key: "api_version", Value: entityext.StringValue("v2")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(st.SQL, `"artifact_registries"."settings" @>`) {
		t.Errorf("sql = %s, want a containment on settings", st.SQL)
	}
	_, err = artifactregistrystore.SearchSQL(artifactregistry.Filter{
		Settings: []entityext.KeyValue{{Key: "token", Value: entityext.StringValue("x")}},
	})
	if err == nil {
		t.Error("an undeclared key is invalid")
	}
}
