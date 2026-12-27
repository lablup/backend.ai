package resolver

import (
	"reflect"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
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

func TestExecutionEnvironmentInputsKeepTheNodeLabelKey(t *testing.T) {
	key := "pool"
	got, err := executionEnvironmentCreateInput(gen.CreateExecutionEnvironmentInput{Name: "n", Kind: "fake", NodeLabelKey: &key})
	if err != nil || got.NodeLabelKey == nil || *got.NodeLabelKey != key || got.Name != "n" {
		t.Fatalf("create input = %+v, %v", got, err)
	}
	set, err := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{NodeLabelKey: graphql.OmittableOf[*string](&key)})
	if v, ok := set.NodeLabelKey.Get(); err != nil || !ok || v != key {
		t.Fatalf("update input = %+v, %v, want the key set", set.NodeLabelKey, err)
	}
	cleared, err := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{NodeLabelKey: graphql.OmittableOf[*string](nil)})
	if err != nil || !cleared.NodeLabelKey.IsNull() {
		t.Fatalf("a key of null = %+v, %v, want null", cleared.NodeLabelKey, err)
	}
	node := executionEnvironmentNode(executionenvironment.ExecutionEnvironment{NodeLabelKey: &key})
	if node.NodeLabelKey == nil || *node.NodeLabelKey != key {
		t.Fatalf("node = %+v", node)
	}
}

func TestExecutionEnvironmentUpdateInputRejectsADataGidOutOfRange(t *testing.T) {
	for _, v := range []int{-1, 2147483648, 1 << 40} {
		if _, err := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{DataGid: graphql.OmittableOf[*int](&v)}); err == nil {
			t.Errorf("data gid %d was accepted", v)
		}
	}
}

func TestExecutionEnvironmentSettingsOfAnUpdateAreSetClearedOrOmitted(t *testing.T) {
	driver, image := "gpu.example.com", "cr.example/entrypoint:1"
	off := false
	got, err := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{
		GpuDriver:           graphql.OmittableOf[*string](&driver),
		EntrypointImage:     graphql.OmittableOf[*string](&image),
		ClusterDomain:       graphql.OmittableOf[*string](nil),
		GpuModelAttribute:   graphql.OmittableOf[*string](&driver),
		GpuUUIDAttribute:    graphql.OmittableOf[*string](nil),
		GpuDeviceAttributes: graphql.OmittableOf[any](map[string]any{"type": "gpu"}),
		DisablePodGroups:    &off,
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := got.GPUDriver.Get(); !ok || v != driver || got.EntrypointImage.IsOmitted() || !got.ClusterDomain.IsNull() || !got.GPUMemoryCapacity.IsOmitted() {
		t.Fatalf("settings = %+v, want the driver and the image set, the domain cleared and the capacity omitted", got.SettingsUpdate)
	}
	if v, ok := got.GPUModelAttribute.Get(); !ok || v != driver || !got.GPUUUIDAttribute.IsNull() || !got.GPUGenerationAttribute.IsOmitted() {
		t.Fatalf("attribute names = %+v", got.SettingsUpdate)
	}
	if m, ok := got.GPUDeviceAttributes.Get(); !ok || m["type"] != "gpu" {
		t.Fatalf("device attributes = %+v, want the map set", got.SettingsUpdate)
	}
	if got.DisablePodGroups == nil || *got.DisablePodGroups {
		t.Fatal("disablePodGroups false was not kept")
	}
	cleared, err := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{GpuDeviceAttributes: graphql.OmittableOf[any](nil)})
	if err != nil || !cleared.GPUDeviceAttributes.IsNull() {
		t.Fatalf("attributes of null = %+v, %v, want them cleared", cleared.GPUDeviceAttributes, err)
	}
	for _, bad := range []map[string]any{{"type": 1}, {"type": []string{"a"}}} {
		if _, err := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{GpuDeviceAttributes: graphql.OmittableOf[any](bad)}); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}

func TestExecutionEnvironmentSettingsOfACreateAndTheNode(t *testing.T) {
	driver := "gpu.example.com"
	on := true
	in, err := executionEnvironmentCreateInput(gen.CreateExecutionEnvironmentInput{
		Name: "n", Kind: "fake", GpuDriver: &driver, DisablePodGroups: &on,
		GpuModelAttribute: &driver, GpuGenerationAttribute: &driver, GpuUUIDAttribute: &driver,
		GpuDeviceAttributes: map[string]any{"type": "gpu"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if in.GPUDriver == nil || *in.GPUDriver != driver || !in.DisablePodGroups || in.GPUDeviceAttributes["type"] != "gpu" {
		t.Fatalf("create input = %+v", in.Settings)
	}
	if _, err := executionEnvironmentCreateInput(gen.CreateExecutionEnvironmentInput{Name: "n", Kind: "fake", GpuDeviceAttributes: []any{"a"}}); err == nil {
		t.Fatal("a list as the device classes was accepted")
	}
	node := executionEnvironmentNode(executionenvironment.ExecutionEnvironment{Settings: in.Settings})
	if node.GpuDriver == nil || *node.GpuDriver != driver || !node.DisablePodGroups || node.GpuDeviceAttributes == nil {
		t.Fatalf("node = %+v", node)
	}
	if !reflect.DeepEqual([]*string{node.GpuModelAttribute, node.GpuGenerationAttribute, node.GpuUUIDAttribute}, []*string{&driver, &driver, &driver}) {
		t.Fatalf("node attribute names = %+v", node)
	}
}

func TestExecutionEnvironmentIsolationIsOnByDefaultAndTheGatewayNamespaceIsCleared(t *testing.T) {
	ns := "gateways"
	in, err := executionEnvironmentCreateInput(gen.CreateExecutionEnvironmentInput{Name: "n", Kind: "fake", GatewayNamespace: &ns})
	if err != nil {
		t.Fatal(err)
	}
	if !in.NetworkIsolation || in.GatewayNamespace == nil || *in.GatewayNamespace != ns {
		t.Fatalf("create input = %+v, want the isolation on and the namespace", in.Settings)
	}
	off := false
	in, err = executionEnvironmentCreateInput(gen.CreateExecutionEnvironmentInput{Name: "n", Kind: "fake", NetworkIsolation: &off})
	if err != nil || in.NetworkIsolation {
		t.Fatalf("create input = %+v, %v, want the isolation off", in.Settings, err)
	}
	got, err := executionEnvironmentUpdateInput(gen.UpdateExecutionEnvironmentInput{NetworkIsolation: &off, GatewayNamespace: graphql.OmittableOf[*string](nil)})
	if err != nil || got.NetworkIsolation == nil || *got.NetworkIsolation || !got.GatewayNamespace.IsNull() {
		t.Fatalf("update input = %+v, %v, want the isolation off and the namespace cleared", got.SettingsUpdate, err)
	}
	node := executionEnvironmentNode(executionenvironment.ExecutionEnvironment{Settings: executionenvironment.Settings{NetworkIsolation: true, GatewayNamespace: &ns}})
	if !node.NetworkIsolation || node.GatewayNamespace == nil || *node.GatewayNamespace != ns {
		t.Fatalf("node = %+v", node)
	}
}
