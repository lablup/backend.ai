package resolver

import (
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
)

func TestExecutionEnvironmentUpdateInputClearsTheDataGidOnNull(t *testing.T) {
	g := 7
	set, err := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{DataGid: graphql.OmittableOf[*int](&g)})
	if err != nil {
		t.Fatal(err)
	}
	if set.DataGID.IsOmitted() || set.DataGID.IsNull() {
		t.Fatalf("a data gid sent = %+v, want it set", set.DataGID)
	}
	cleared, err := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{DataGid: graphql.OmittableOf[*int](nil)})
	if err != nil {
		t.Fatal(err)
	}
	if !cleared.DataGID.IsNull() {
		t.Fatalf("a data gid of null = %+v, want it cleared", cleared.DataGID)
	}
	if left, err := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{}); err != nil || !left.DataGID.IsOmitted() {
		t.Fatalf("a data gid left out = %+v, want it omitted", left.DataGID)
	}
}

func TestExecutionEnvironmentCreateInputKeepsTheResourceGroup(t *testing.T) {
	group := uuid.Must(uuid.NewV7())
	got, err := executionEnvironmentCreateInput(gen.CreateExecutionEnvironmentInput{Name: "n", Kind: "fake", ResourceGroupID: group})
	if err != nil {
		t.Fatal(err)
	}
	if got.ResourceGroupID.UUID() != group || got.Name != "n" {
		t.Fatalf("create input = %+v", got)
	}
}

func TestExecutionEnvironmentUpdateInputRejectsADataGidOutOfRange(t *testing.T) {
	for _, v := range []int{-1, 2147483648, 1 << 40} {
		if _, err := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{DataGid: graphql.OmittableOf[*int](&v)}); err == nil {
			t.Errorf("data gid %d was accepted", v)
		}
	}
}
