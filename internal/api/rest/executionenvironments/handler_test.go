package executionenvironmentsrest

import (
	"context"
	"reflect"
	"testing"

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

func TestCreateKeepsTheDataGidAndTheNodeLabelKey(t *testing.T) {
	ops := &captureOps{}
	g := 1000
	key := "pool"
	_, err := (&Handler{ops: ops}).AdminCreateExecutionEnvironment(t.Context(), gen.AdminCreateExecutionEnvironmentRequestObject{Body: &gen.CreateExecutionEnvironmentInput{
		Name: "local", Kind: "fake", NodeLabelKey: &key, DataGid: &g,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if ops.created.DataGID == nil || *ops.created.DataGID != 1000 || ops.created.NodeLabelKey == nil || *ops.created.NodeLabelKey != key || ops.created.Name != "local" {
		t.Fatalf("create input = %+v", ops.created)
	}
}

func TestUpdateKeepsTheClearOfTheDataGid(t *testing.T) {
	in, err := updateInput(gen.UpdateExecutionEnvironmentInput{DataGid: patch.Null[int](), NodeLabelKey: patch.Set("pool")})
	if err != nil {
		t.Fatal(err)
	}
	if !in.DataGID.IsNull() || in.NodeLabelKey.IsOmitted() {
		t.Fatalf("update input = %+v, want the data gid cleared and the key set", in)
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
	attributes := gen.JSON(map[string]any{"type": "gpu"})
	_, err := (&Handler{ops: ops}).AdminCreateExecutionEnvironment(t.Context(), gen.AdminCreateExecutionEnvironmentRequestObject{Body: &gen.CreateExecutionEnvironmentInput{
		Name: "local", Kind: "fake",
		GpuDriver: &driver, GpuModelAttribute: &driver, GpuGenerationAttribute: &driver, GpuUuidAttribute: &driver, EntrypointImage: &image, DisablePodGroups: &off, GpuDeviceAttributes: &attributes,
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := ops.created
	if !reflect.DeepEqual([]*string{c.GPUModelAttribute, c.GPUGenerationAttribute, c.GPUUUIDAttribute}, []*string{&driver, &driver, &driver}) {
		t.Fatalf("attribute names = %+v", c.Settings)
	}
	if c.GPUDriver == nil || *c.GPUDriver != driver || *c.EntrypointImage != image || !c.DisablePodGroups || c.GPUDeviceAttributes["type"] != "gpu" {
		t.Fatalf("create input = %+v", c.Settings)
	}
	notObject := gen.JSON([]any{"a"})
	if _, err := (&Handler{ops: ops}).AdminCreateExecutionEnvironment(t.Context(), gen.AdminCreateExecutionEnvironmentRequestObject{Body: &gen.CreateExecutionEnvironmentInput{
		Name: "local", Kind: "fake", GpuDeviceAttributes: &notObject,
	}}); err == nil {
		t.Fatal("a list as the device attributes was accepted")
	}
}

func TestUpdateSetsClearsAndLeavesTheSettings(t *testing.T) {
	in, err := updateInput(gen.UpdateExecutionEnvironmentInput{
		GpuDriver: patch.Set("gpu.example.com"), ClusterDomain: patch.Null[string](),
		GpuModelAttribute: patch.Set("model"), GpuUuidAttribute: patch.Null[string](),
		GpuDeviceAttributes: patch.Set(map[string]any{"type": "gpu"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := in.GPUDriver.Get(); !ok || v != "gpu.example.com" || !in.ClusterDomain.IsNull() || !in.EntrypointImage.IsOmitted() {
		t.Fatalf("settings = %+v", in.SettingsUpdate)
	}
	if v, ok := in.GPUModelAttribute.Get(); !ok || v != "model" || !in.GPUUUIDAttribute.IsNull() || !in.GPUGenerationAttribute.IsOmitted() {
		t.Fatalf("attribute names = %+v", in.SettingsUpdate)
	}
	if m, ok := in.GPUDeviceAttributes.Get(); !ok || m["type"] != "gpu" {
		t.Fatalf("device attributes = %+v", in.SettingsUpdate)
	}
	if _, err := updateInput(gen.UpdateExecutionEnvironmentInput{GpuDeviceAttributes: patch.Set(map[string]any{"type": 1})}); err == nil {
		t.Fatal("a number as a DeviceClass was accepted")
	}
}

func TestTheResponseHoldsTheSettings(t *testing.T) {
	driver := "gpu.example.com"
	out := response(executionenvironment.ExecutionEnvironment{Settings: executionenvironment.Settings{
		GPUDriver: &driver, GPUDeviceAttributes: map[string]string{"type": "gpu"}, DisablePodGroups: true,
		GPUModelAttribute: &driver, GPUGenerationAttribute: &driver, GPUUUIDAttribute: &driver,
	}})
	if out.GpuDriver == nil || *out.GpuDriver != driver || !out.DisablePodGroups || out.GpuDeviceAttributes == nil || out.EntrypointImage != nil {
		t.Fatalf("response = %+v", out)
	}
	if !reflect.DeepEqual([]*string{out.GpuModelAttribute, out.GpuGenerationAttribute, out.GpuUuidAttribute}, []*string{&driver, &driver, &driver}) {
		t.Fatalf("response attribute names = %+v", out)
	}
}

func TestTheNetworkIsolationIsOnByDefaultAndTheGatewayNamespaceIsKept(t *testing.T) {
	ops := &captureOps{}
	ns, off := "gateways", false
	_, err := (&Handler{ops: ops}).AdminCreateExecutionEnvironment(t.Context(), gen.AdminCreateExecutionEnvironmentRequestObject{Body: &gen.CreateExecutionEnvironmentInput{
		Name: "local", Kind: "fake", GatewayNamespace: &ns,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if c := ops.created; !c.NetworkIsolation || c.GatewayNamespace == nil || *c.GatewayNamespace != ns {
		t.Fatalf("create input = %+v, want the isolation on and the namespace", c.Settings)
	}
	if _, err = (&Handler{ops: ops}).AdminCreateExecutionEnvironment(t.Context(), gen.AdminCreateExecutionEnvironmentRequestObject{Body: &gen.CreateExecutionEnvironmentInput{
		Name: "local", Kind: "fake", NetworkIsolation: &off,
	}}); err != nil || ops.created.NetworkIsolation {
		t.Fatalf("create input = %+v, %v, want the isolation off", ops.created.Settings, err)
	}
	in, err := updateInput(gen.UpdateExecutionEnvironmentInput{NetworkIsolation: &off, GatewayNamespace: patch.Null[string]()})
	if err != nil || in.NetworkIsolation == nil || *in.NetworkIsolation || !in.GatewayNamespace.IsNull() {
		t.Fatalf("update input = %+v, %v, want the isolation off and the namespace cleared", in.SettingsUpdate, err)
	}
	out := response(executionenvironment.ExecutionEnvironment{Settings: executionenvironment.Settings{NetworkIsolation: true, GatewayNamespace: &ns}})
	if !out.NetworkIsolation || out.GatewayNamespace == nil || *out.GatewayNamespace != ns {
		t.Fatalf("response = %+v", out)
	}
}
