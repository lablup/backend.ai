package containerregistryservice_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/registryclient"
)

// addConfig adds a single-platform image whose config blob has config under `config`, and a
// `container_config` with a command the scan does not take.
func (f *v2Fake) addConfig(image, tag string, config map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	blob, err := json.Marshal(map[string]any{
		"architecture": "amd64", "config": config,
		"container_config": map[string]any{"Cmd": []string{"/bin/sh", "-c", "#(nop)"}},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	d := digestOf(blob)
	f.blobs[image+"@"+d] = blob
	m, err := json.Marshal(map[string]any{"mediaType": mediaManifest, "config": map[string]any{"digest": d, "size": len(blob)}})
	if err != nil {
		f.t.Fatal(err)
	}
	f.manifests[image+"@"+tag] = served{contentType: mediaManifest, body: m}
	f.tag(image, tag)
}

func TestScanPageReadsTheEntrypointAndCmd(t *testing.T) {
	type command struct{ entrypoint, cmd []string }
	shell := []string{"/bin/sh", "-c", "serve $PORT"}
	cases := map[string]struct {
		config map[string]any
		want   command
	}{
		"both":      {map[string]any{"Entrypoint": []string{"/entry"}, "Cmd": shell}, command{[]string{"/entry"}, shell}},
		"neither":   {map[string]any{}, command{[]string{}, []string{}}},
		"null":      {map[string]any{"Entrypoint": nil, "Cmd": nil}, command{[]string{}, []string{}}},
		"one":       {map[string]any{"Cmd": []string{"run"}}, command{[]string{}, []string{"run"}}},
		"no-config": {nil, command{[]string{}, []string{}}},
		"not-list":  {map[string]any{"Entrypoint": "/entry", "Cmd": []any{1}}, command{}},
		"null-item": {map[string]any{"Entrypoint": []any{nil}, "Cmd": []any{"run", nil}}, command{}},
		"bad-utf8":  {map[string]any{"Cmd": json.RawMessage("[\"a\xff\"]")}, command{[]string{}, nil}},
		"replaced":  {map[string]any{"Cmd": []string{"a\ufffd"}}, command{[]string{}, []string{"a\ufffd"}}},
		"nul":       {map[string]any{"Entrypoint": []string{"a\x00b"}, "Cmd": []string{"run"}}, command{nil, []string{"run"}}},
		"too-long":  {map[string]any{"Cmd": []string{strings.Repeat("a", 64<<10)}}, command{[]string{}, nil}},
	}
	f := newV2Fake(t, "")
	for tag, c := range cases {
		f.addConfig("ns/app", tag, c.config)
	}
	page, err := newClient(registryOptions()).ScanPage(t.Context(), registryclient.ScanRequest{Target: f.target("docker", "ns")})
	if err != nil || page.Stop != nil || page.Failed != 0 || len(page.Images) != len(cases) {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
	// An unknown value (nil) and an empty one differ.
	same := func(a, b []string) bool { return (a == nil) == (b == nil) && slices.Equal(a, b) }
	for _, img := range page.Images {
		want := cases[img.Tag].want
		if !same(img.Entrypoint, want.entrypoint) || !same(img.Cmd, want.cmd) {
			t.Errorf("%s: entrypoint = %#v, cmd = %#v, want %#v", img.Tag, img.Entrypoint, img.Cmd, want)
		}
	}
}
