package image_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func TestCheckServicePorts(t *testing.T) {
	cases := []struct {
		name  string
		value string
		ok    bool
	}{
		{"one port", "jupyter:http:8080", true},
		{"two services", "jupyter:http:8080,vnc:vnc:5900", true},
		{"a list of ports", "multi:tcp:[8081,8082]", true},
		{"pty is skipped", "ttyd:pty:7681", true},
		{"empty", "", true},
		{"unknown protocol", "a:udp:8080", false},
		{"reserved port", "a:tcp:2200", false},
		{"low port", "a:tcp:80", false},
		{"high port", "a:tcp:65535", false},
		{"duplicate port", "a:tcp:8080,b:http:8080", false},
		{"missing port", "a:tcp", false},
		{"trailing comma", "a:tcp:8080,", true},
		{"unicode name", "서비스:http:8080", true},
		{"unclosed list", "a:tcp:[8080", false},
		{"signed port", "a:tcp:+8080", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := image.CheckServicePorts(c.value)
			if (err == nil) != c.ok {
				t.Fatalf("CheckServicePorts(%q) = %v, want ok=%v", c.value, err, c.ok)
			}
		})
	}
}

func TestAccelerators(t *testing.T) {
	scanned := []image.Label{{Key: image.LabelAccelerators, Value: "cuda,rocm"}}
	none := "  "
	cases := []struct {
		name      string
		labels    []image.Label
		overrides []image.LabelOverride
		want      []string
	}{
		{"scanned label", scanned, nil, []string{"cuda", "rocm"}},
		{"no label", nil, nil, []string{}},
		{"override wins", scanned, []image.LabelOverride{{Key: image.LabelAccelerators, Value: new("tpu")}}, []string{"tpu"}},
		{"null override leaves none", scanned, []image.LabelOverride{{Key: image.LabelAccelerators}}, []string{}},
		{"blank override leaves none", scanned, []image.LabelOverride{{Key: image.LabelAccelerators, Value: &none}}, []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := image.Accelerators(c.labels, c.overrides); !slices.Equal(got, c.want) {
				t.Fatalf("Accelerators = %v, want %v", got, c.want)
			}
		})
	}
}

func TestUpdateInputValidate(t *testing.T) {
	long := strings.Repeat("a", image.MaxLabelValueLength+1)
	limit := func(slot string, min, max *string) patch.Value[[]image.ResourceLimit] {
		return patch.Set([]image.ResourceLimit{{SlotName: slot, Min: min, Max: max}})
	}
	override := func(key string, value *string) patch.Value[[]image.LabelOverride] {
		return patch.Set([]image.LabelOverride{{Key: key, Value: value}})
	}
	cases := []struct {
		name string
		in   image.UpdateInput
		ok   bool
	}{
		{"empty", image.UpdateInput{}, true},
		{"type", image.UpdateInput{Type: patch.Set(image.TypeService)}, true},
		{"unknown type", image.UpdateInput{Type: patch.Set(image.Type("x"))}, false},
		{"service ports label", image.UpdateInput{LabelOverrides: override(image.LabelServicePorts, new("a:http:8080"))}, true},
		{"bad service ports label", image.UpdateInput{LabelOverrides: override(image.LabelServicePorts, new("a:http:80"))}, false},
		{"null label value", image.UpdateInput{LabelOverrides: override("k", nil)}, true},
		{"long label value", image.UpdateInput{LabelOverrides: override("k", &long)}, false},
		{"empty label key", image.UpdateInput{LabelOverrides: override("", new("v"))}, false},
		{"duplicate label", image.UpdateInput{LabelOverrides: patch.Set([]image.LabelOverride{{Key: "k"}, {Key: "k"}})}, false},
		{"limit with a min", image.UpdateInput{ResourceLimits: limit("cpu", new("1"), nil)}, true},
		{"limit with both", image.UpdateInput{ResourceLimits: limit("cpu", new("1.5"), new("2"))}, true},
		{"limit with none", image.UpdateInput{ResourceLimits: limit("cpu", nil, nil)}, false},
		{"min above max", image.UpdateInput{ResourceLimits: limit("cpu", new("3"), new("2"))}, false},
		{"not a number", image.UpdateInput{ResourceLimits: limit("cpu", new("abc"), nil)}, false},
		{"negative", image.UpdateInput{ResourceLimits: limit("cpu", new("-1"), nil)}, false},
		{"too many decimals", image.UpdateInput{ResourceLimits: limit("cpu", new("0.1234567"), nil)}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.in.Validate()
			if (err == nil) != c.ok {
				t.Fatalf("Validate = %v, want ok=%v", err, c.ok)
			}
			if err != nil && !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("err = %v, want InvalidInput", err)
			}
		})
	}
}

func TestScanReferenceIsTheRepositoryAndTheTag(t *testing.T) {
	tag, empty, project := "3.12", "", "lablup"
	cases := []struct {
		name string
		in   image.Image
		want string
		ok   bool
	}{
		{"namespace is cut off", image.Image{Image: "lablup/python", Project: &project, Tag: &tag}, "python:3.12", true},
		{"nested repository", image.Image{Image: "lablup/team/python", Project: &project, Tag: &tag}, "team/python:3.12", true},
		{"no project keeps the path", image.Image{Image: "python", Tag: &tag}, "python:3.12", true},
		{"no tag", image.Image{Image: "lablup/python", Project: &project}, "", false},
		{"empty tag", image.Image{Image: "lablup/python", Project: &project, Tag: &empty}, "", false},
	}
	for _, c := range cases {
		got, err := c.in.ScanReference()
		if c.ok && (err != nil || got != c.want) {
			t.Errorf("%s: ScanReference = %q, %v; want %q", c.name, got, err, c.want)
		}
		if !c.ok && !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: ScanReference error = %v, want InvalidInput", c.name, err)
		}
	}
}

func TestServicePortsLeaveOutWrongEntries(t *testing.T) {
	for _, c := range []struct {
		name, value string
		want        []image.ServicePort
	}{
		{"empty", "", []image.ServicePort{}},
		{"first port of a list", "a:http:[8000,8001],b:vnc:5901", []image.ServicePort{{Name: "a", Protocol: "http", Port: 8000}, {Name: "b", Protocol: "vnc", Port: 5901}}},
		{"pty, protocol and range", "p:pty:3000,f:ftp:4000,low:tcp:80,res:tcp:2200,b:tcp:5000", []image.ServicePort{{Name: "b", Protocol: "tcp", Port: 5000}}},
		{"format", "bad,x y:http:1,open:http:[8000,8001,b:tcp:5000,:http:6000", []image.ServicePort{{Name: "b", Protocol: "tcp", Port: 5000}}},
		{"format in brackets", "a:http:[8000,9000:http:7777,1000],b:tcp:5000", []image.ServicePort{{Name: "b", Protocol: "tcp", Port: 5000}}},
		{"open bracket before a list", "a:http:[8000,b:tcp:[5000,5001],c:tcp:6000", []image.ServicePort{{Name: "b", Protocol: "tcp", Port: 5000}, {Name: "c", Protocol: "tcp", Port: 6000}}},
		{"long name", strings.Repeat("n", 256) + ":http:8000,b:tcp:8000", []image.ServicePort{{Name: "b", Protocol: "tcp", Port: 8000}}},
		{"used port", "a:http:8000,b:http:[9000,8000],c:http:9000", []image.ServicePort{{Name: "a", Protocol: "http", Port: 8000}, {Name: "c", Protocol: "http", Port: 9000}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := image.ServicePorts(c.value); !slices.Equal(got, c.want) {
				t.Errorf("ServicePorts(%q) = %+v, want %+v", c.value, got, c.want)
			}
		})
	}
}
