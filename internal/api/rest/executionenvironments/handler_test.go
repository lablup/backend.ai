package executionenvironmentsrest

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/executionenvironmentapi"
	"github.com/lablup/backend.ai/internal/api/rest/executionenvironments/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

type captureOps struct {
	executionenvironmentapi.Ops
	created executionenvironment.CreateInput
	updated executionenvironment.UpdateInput
}

func (c *captureOps) Create(_ context.Context, in executionenvironment.CreateInput) (executionenvironment.ExecutionEnvironment, error) {
	c.created = in
	return executionenvironment.ExecutionEnvironment{}, nil
}

func (c *captureOps) Update(_ context.Context, _ entity.ExecutionEnvironmentID, in executionenvironment.UpdateInput) (executionenvironment.ExecutionEnvironment, error) {
	c.updated = in
	return executionenvironment.ExecutionEnvironment{}, nil
}

func TestCreateKeepsTheDataGidAndTheResourceGroup(t *testing.T) {
	ops := &captureOps{}
	g := 1000
	group := uuid.Must(uuid.NewV7())
	_, err := (&Handler{ops: ops}).AdminCreateExecutionEnvironment(t.Context(), gen.AdminCreateExecutionEnvironmentRequestObject{Body: &gen.CreateExecutionEnvironmentInput{
		Name: "local", Kind: "fake", ResourceGroupId: group, DataGid: &g,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if ops.created.DataGID == nil || *ops.created.DataGID != 1000 || ops.created.ResourceGroupID.UUID() != group || ops.created.Name != "local" {
		t.Fatalf("create input = %+v", ops.created)
	}
}

func TestUpdateKeepsTheClearOfTheDataGid(t *testing.T) {
	in := updateInput(gen.UpdateExecutionEnvironmentInput{DataGid: patch.Null[int](), NodePoolLabel: patch.Set("pool")})
	if !in.DataGID.IsNull() || in.NodePoolLabel.IsOmitted() {
		t.Fatalf("update input = %+v, want the data gid cleared and the label set", in)
	}
	if left := updateInput(gen.UpdateExecutionEnvironmentInput{}); !left.DataGID.IsOmitted() || !left.CABundle.IsOmitted() {
		t.Fatalf("a field left out = %+v, want it omitted", left)
	}
}
