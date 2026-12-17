package imagestore

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func TestInstalledCondReadsTheRelationRowsOfTheAgent(t *testing.T) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.Images, Entity: image.EntityType(), ID: schema.ImagesID, CreatedAt: schema.ImagesCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	agent := entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7()))
	st, err := spec.Statement(search.Query{Columns: []schema.AnyCol{schema.ImagesID}, Where: installedCond(agent, search.Cond{})})
	if err != nil {
		t.Fatal(err)
	}
	want := `EXISTS (SELECT 1 FROM "agent_image_relations" AS "r1" WHERE "r1"."image_id" = "images"."id" AND "r1"."agent_id" = $1)`
	if !strings.Contains(st.SQL, want) {
		t.Errorf("sql = %s, want it to hold %s", st.SQL, want)
	}
}
