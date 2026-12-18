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
	in, err := updateInput(gen.UpdateExecutionEnvironmentInput{DataGid: patch.Null[int](), NodePoolLabel: patch.Set("pool")})
	if err != nil {
		t.Fatal(err)
	}
	if !in.DataGID.IsNull() || in.NodePoolLabel.IsOmitted() {
		t.Fatalf("update input = %+v, want the data gid cleared and the label set", in)
	}
	if left, err := updateInput(gen.UpdateExecutionEnvironmentInput{}); err != nil || !left.DataGID.IsOmitted() || !left.CABundle.IsOmitted() {
		t.Fatalf("a field left out = %+v, want it omitted", left)
	}
}

func TestUpdateRejectsADataGidOutOfRange(t *testing.T) {
	for _, v := range []int{-1, 2147483648, 1 << 40} {
		if _, err := updateInput(gen.UpdateExecutionEnvironmentInput{DataGid: patch.Set(v)}); err == nil {
			t.Errorf("data gid %d was accepted", v)
		}
	}
	if in, err := updateInput(gen.UpdateExecutionEnvironmentInput{DataGid: patch.Set(2147483647)}); err != nil || in.DataGID.IsOmitted() {
		t.Fatalf("the largest data gid = %+v, %v, want it set", in, err)
	}
}

func TestCreateKeepsTheGPUAndPodSettings(t *testing.T) {
	ops := &captureOps{}
	driver, image, off := "gpu.example.com", "cr.example/entrypoint:1", true
	classes := gen.JSON(map[string]any{"cuda.mem": "gpu-class"})
	_, err := (&Handler{ops: ops}).AdminCreateExecutionEnvironment(t.Context(), gen.AdminCreateExecutionEnvironmentRequestObject{Body: &gen.CreateExecutionEnvironmentInput{
		Name: "local", Kind: "fake", ResourceGroupId: uuid.Must(uuid.NewV7()),
		GpuDriver: &driver, EntrypointImage: &image, DisablePodGroups: &off, GpuDeviceClasses: &classes,
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := ops.created
	if c.GPUDriver == nil || *c.GPUDriver != driver || *c.EntrypointImage != image || !c.DisablePodGroups || c.GPUDeviceClasses["cuda.mem"] != "gpu-class" || c.GPUDeviceAttributes != nil {
		t.Fatalf("create input = %+v", c.Settings)
	}
	notObject := gen.JSON([]any{"a"})
	if _, err := (&Handler{ops: ops}).AdminCreateExecutionEnvironment(t.Context(), gen.AdminCreateExecutionEnvironmentRequestObject{Body: &gen.CreateExecutionEnvironmentInput{
		Name: "local", Kind: "fake", ResourceGroupId: uuid.Must(uuid.NewV7()), GpuDeviceAttributes: &notObject,
	}}); err == nil {
		t.Fatal("a list as the device attributes was accepted")
	}
}

func TestUpdateSetsClearsAndLeavesTheSettings(t *testing.T) {
	in, err := updateInput(gen.UpdateExecutionEnvironmentInput{
		GpuDriver: patch.Set("gpu.example.com"), ClusterDomain: patch.Null[string](),
		GpuDeviceClasses: patch.Set(map[string]any{"cuda.mem": "gpu-class"}), GpuDeviceAttributes: patch.Null[map[string]any](),
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := in.GPUDriver.Get(); !ok || v != "gpu.example.com" || !in.ClusterDomain.IsNull() || !in.EntrypointImage.IsOmitted() {
		t.Fatalf("settings = %+v", in.SettingsUpdate)
	}
	if m, ok := in.GPUDeviceClasses.Get(); !ok || m["cuda.mem"] != "gpu-class" || !in.GPUDeviceAttributes.IsNull() {
		t.Fatalf("device maps = %+v", in.SettingsUpdate)
	}
	if _, err := updateInput(gen.UpdateExecutionEnvironmentInput{GpuDeviceClasses: patch.Set(map[string]any{"cuda.mem": 1})}); err == nil {
		t.Fatal("a number as a DeviceClass was accepted")
	}
}

func TestTheResponseHoldsTheSettings(t *testing.T) {
	driver := "gpu.example.com"
	out := response(executionenvironment.ExecutionEnvironment{Settings: executionenvironment.Settings{
		GPUDriver: &driver, GPUDeviceClasses: map[string]string{"cuda.mem": "gpu-class"}, DisablePodGroups: true,
	}})
	if out.GpuDriver == nil || *out.GpuDriver != driver || !out.DisablePodGroups || out.GpuDeviceClasses == nil || out.GpuDeviceAttributes != nil || out.EntrypointImage != nil {
		t.Fatalf("response = %+v", out)
	}
}
