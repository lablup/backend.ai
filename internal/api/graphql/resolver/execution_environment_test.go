package resolver

import (
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
)

func TestExecutionEnvironmentUpdateInputClearsTheDataGidOnNull(t *testing.T) {
	g := 7
	set := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{DataGid: graphql.OmittableOf[*int](&g)})
	if set.DataGID.IsOmitted() || set.DataGID.IsNull() {
		t.Fatalf("a data gid sent = %+v, want it set", set.DataGID)
	}
	cleared := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{DataGid: graphql.OmittableOf[*int](nil)})
	if !cleared.DataGID.IsNull() {
		t.Fatalf("a data gid of null = %+v, want it cleared", cleared.DataGID)
	}
	if left := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{}); !left.DataGID.IsOmitted() {
		t.Fatalf("a data gid left out = %+v, want it omitted", left.DataGID)
	}
}

func TestExecutionEnvironmentCreateInputKeepsTheResourceGroup(t *testing.T) {
	group := uuid.Must(uuid.NewV7())
	got := executionEnvironmentCreateInput(gen.CreateExecutionEnvironmentInput{Name: "n", Kind: "fake", ResourceGroupID: group})
	if got.ResourceGroupID.UUID() != group || got.Name != "n" {
		t.Fatalf("create input = %+v", got)
	}
}
