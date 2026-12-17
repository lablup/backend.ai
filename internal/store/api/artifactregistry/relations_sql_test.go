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
	deleted := &artifactregistry.ArtifactFilter{State: &query.EnumFilter[lifecycle.State]{Equals: new(lifecycle.StateDeleted)}}
	for _, c := range []struct {
		what      string
		r         query.Relation[artifactregistry.ArtifactFilter]
		wantReady int
		wantState int
	}{
		{"some by name is ready only", query.Relation[artifactregistry.ArtifactFilter]{Some: &artifactregistry.ArtifactFilter{Name: &query.StringFilter{Equals: &name}}}, 1, 0},
		{"some by state is not limited", query.Relation[artifactregistry.ArtifactFilter]{Some: deleted}, 0, 1},
		{"mixed", query.Relation[artifactregistry.ArtifactFilter]{Some: deleted, None: &artifactregistry.ArtifactFilter{Name: &query.StringFilter{Equals: &name}}}, 1, 1},
		{"exists is ready only", query.Relation[artifactregistry.ArtifactFilter]{Exists: new(true)}, 1, 0},
	} {
		st, err := artifactregistrystore.SearchSQL(artifactregistry.Filter{Artifacts: &c.r})
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if !strings.Contains(st.SQL, `EXISTS (SELECT 1 FROM "artifacts"`) {
			t.Errorf("%s: sql = %s, want an EXISTS on the artifacts", c.what, st.SQL)
		}
		if got := countArg(st.Args, "ready"); got != c.wantReady {
			t.Errorf("%s: %d ready conditions, want %d (%v)", c.what, got, c.wantReady, st.Args)
		}
		if got := countArg(st.Args, "deleted"); got != c.wantState {
			t.Errorf("%s: %d deleted conditions, want %d (%v)", c.what, got, c.wantState, st.Args)
		}
	}
}

func countArg(args []any, v string) int {
	n := 0
	for _, a := range args {
		if a == v {
			n++
		}
	}
	return n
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
