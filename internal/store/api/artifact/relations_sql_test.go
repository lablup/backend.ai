package artifactstore_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/query"
	artifactstore "github.com/lablup/backend.ai/internal/store/api/artifact"
)

func TestRelationFiltersBecomeExists(t *testing.T) {
	name := "x"
	for _, c := range []struct {
		what string
		f    artifact.Filter
		want string
	}{
		{
			"revisions some",
			artifact.Filter{Revisions: &query.Relation[artifact.RevisionFilter]{Some: &artifact.RevisionFilter{Version: &query.StringFilter{Equals: &name}}}},
			`EXISTS (SELECT 1 FROM "artifact_revisions" AS "r1" WHERE "r1"."artifact_id" = "artifacts"."id" AND `,
		},
		{
			"registry some",
			artifact.Filter{Registry: &query.Relation[artifact.RegistryFilter]{Some: &artifact.RegistryFilter{Name: &query.StringFilter{Equals: &name}}}},
			`EXISTS (SELECT 1 FROM "artifact_registries" AS "r1" WHERE "r1"."id" = "artifacts"."registry_id" AND `,
		},
		{
			"registry settings",
			artifact.Filter{Registry: &query.Relation[artifact.RegistryFilter]{Some: &artifact.RegistryFilter{
				Settings: []entityext.KeyValue{{Key: "api_version", Value: entityext.StringValue("v2")}},
			}}},
			`"r1"."settings" @>`,
		},
	} {
		st, err := artifactstore.SearchSQL(c.f)
		sql := st.SQL
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if !strings.Contains(sql, c.want) {
			t.Errorf("%s: sql = %s, want it to hold %s", c.what, sql, c.want)
		}
	}
}

func TestRelationWithNoConditionIsInvalid(t *testing.T) {
	_, err := artifactstore.SearchSQL(artifact.Filter{Revisions: &query.Relation[artifact.RevisionFilter]{Some: &artifact.RevisionFilter{}}})
	if err == nil {
		t.Error("a some with no condition is invalid")
	}
}
