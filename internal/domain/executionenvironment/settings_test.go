package executionenvironment_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func TestSettingsValidate(t *testing.T) {
	for _, c := range []struct {
		name   string
		mutate func(*executionenvironment.Settings)
		valid  bool
	}{
		{"no setting", func(*executionenvironment.Settings) {}, true},
		{"every setting", func(s *executionenvironment.Settings) {
			s.GPUDriver, s.GPUDeviceClass, s.GPUMemoryCapacity = ptr("gpu.example.com"), ptr("gpu.example.com"), ptr("example.com/memory")
			s.GPUDeviceClasses = map[string]string{"cuda.mem": "gpu.example.com"}
			s.GPUDeviceAttributes = map[string]string{"type": "gpu", "example.com/model": "a100"}
			s.EntrypointImage, s.KernelServiceAccount = ptr("cr.example/entrypoint:1"), ptr("kernel")
			s.VolumePVCPrefix, s.ClusterDomain, s.DisablePodGroups = ptr("vol-"), ptr("cluster.example.com"), true
		}, true},
		{"an empty device class map", func(s *executionenvironment.Settings) { s.GPUDeviceClasses = map[string]string{} }, true},
		{"an upper case driver", func(s *executionenvironment.Settings) { s.GPUDriver = ptr("GPU.example.com") }, false},
		{"an empty driver", func(s *executionenvironment.Settings) { s.GPUDriver = ptr("") }, false},
		{"a driver with an empty label", func(s *executionenvironment.Settings) { s.GPUDriver = ptr("gpu..com") }, false},
		{"a DeviceClass with a slash", func(s *executionenvironment.Settings) { s.GPUDeviceClass = ptr("a/b") }, false},
		{"a capacity name with an empty domain", func(s *executionenvironment.Settings) { s.GPUMemoryCapacity = ptr("/memory") }, false},
		{"a capacity name with two slashes", func(s *executionenvironment.Settings) { s.GPUMemoryCapacity = ptr("a.com/b/c") }, false},
		{"a capacity name with no name", func(s *executionenvironment.Settings) { s.GPUMemoryCapacity = ptr("a.com/") }, false},
		{"an attribute name with an empty domain", func(s *executionenvironment.Settings) { s.GPUDeviceAttributes = map[string]string{"/type": "gpu"} }, false},
		{"a slot that is not the GPU slot", func(s *executionenvironment.Settings) { s.GPUDeviceClasses = map[string]string{"cuda.shares": "gpu"} }, false},
		{"an empty DeviceClass of the slot", func(s *executionenvironment.Settings) { s.GPUDeviceClasses = map[string]string{"cuda.mem": ""} }, false},
		{"an image with a space", func(s *executionenvironment.Settings) { s.EntrypointImage = ptr("cr.example/a b") }, false},
		{"an empty image", func(s *executionenvironment.Settings) { s.EntrypointImage = ptr("") }, false},
		{"an image over the limit", func(s *executionenvironment.Settings) {
			s.EntrypointImage = ptr(strings.Repeat("a", executionenvironment.MaxImageLength+1))
		}, false},
		{"a ServiceAccount of upper case", func(s *executionenvironment.Settings) { s.KernelServiceAccount = ptr("Kernel") }, false},
		{"a PVC prefix starting with a hyphen", func(s *executionenvironment.Settings) { s.VolumePVCPrefix = ptr("-vol") }, false},
		{"a PVC prefix of upper case", func(s *executionenvironment.Settings) { s.VolumePVCPrefix = ptr("Vol") }, false},
		{"a cluster domain with an underscore", func(s *executionenvironment.Settings) { s.ClusterDomain = ptr("a_b.local") }, false},
		{"too many device attributes", func(s *executionenvironment.Settings) {
			s.GPUDeviceAttributes = map[string]string{}
			for i := range executionenvironment.MaxDeviceEntries + 1 {
				s.GPUDeviceAttributes[strings.Repeat("a", i+1)] = "v"
			}
		}, false},
	} {
		var s executionenvironment.Settings
		c.mutate(&s)
		in := executionenvironment.CreateInput{Name: "local", Kind: executionenvironment.KindFake, Settings: s}
		err := in.Validate()
		if c.valid && err != nil {
			t.Errorf("%s: Validate = %v, want nil", c.name, err)
		}
		if !c.valid && err == nil {
			t.Errorf("%s: Validate = nil, want an error", c.name)
		}
	}
}

func TestUpdateChecksTheValuesItSetsAndNotTheOnesItClears(t *testing.T) {
	cleared := executionenvironment.UpdateInput{SettingsUpdate: executionenvironment.SettingsUpdate{
		GPUDriver: patch.Null[string](), GPUDeviceClasses: patch.Null[map[string]string](),
	}}
	if err := cleared.Validate(); err != nil || cleared.IsEmpty() {
		t.Fatalf("a clear = %v, empty %v, want valid and not empty", err, cleared.IsEmpty())
	}
	for name, u := range map[string]executionenvironment.SettingsUpdate{
		"a driver":        {GPUDriver: patch.Set("Bad Driver")},
		"a slot":          {GPUDeviceClasses: patch.Set(map[string]string{"other": "gpu"})},
		"an image":        {EntrypointImage: patch.Set("a b")},
		"a capacity name": {GPUMemoryCapacity: patch.Set("a/b/c")},
	} {
		in := executionenvironment.UpdateInput{SettingsUpdate: u}
		err := in.Validate()
		if err == nil {
			t.Errorf("%s: Validate = nil, want an error", name)
		} else if !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: Validate = %v, want an invalid input", name, err)
		}
	}
	on := true
	if in := (executionenvironment.UpdateInput{SettingsUpdate: executionenvironment.SettingsUpdate{DisablePodGroups: &on}}); in.IsEmpty() || in.Validate() != nil {
		t.Fatal("disable_pod_groups set is not an update")
	}
	if !(executionenvironment.UpdateInput{}).IsEmpty() {
		t.Fatal("an input that sets nothing is not empty")
	}
}

func TestStringMapRoundTrip(t *testing.T) {
	if m, err := executionenvironment.DecodeStringMap(nil); m != nil || err != nil {
		t.Fatalf("NULL = %v, %v, want nil", m, err)
	}
	raw, err := executionenvironment.EncodeStringMap(map[string]string{"a": "b"})
	if err != nil || string(raw) != `{"a":"b"}` {
		t.Fatalf("encode = %s, %v", raw, err)
	}
	if m, err := executionenvironment.DecodeStringMap(raw); err != nil || m["a"] != "b" {
		t.Fatalf("decode = %v, %v", m, err)
	}
	for _, bad := range []string{`[]`, `{"a":1}`, `"x"`} {
		if _, err := executionenvironment.ParseStringMap(errcode.Create, "f", []byte(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}
