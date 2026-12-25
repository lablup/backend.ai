package executionenvironment_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
)

func TestTheNodeLabelKeyIsAKeyAlone(t *testing.T) {
	for key, want := range map[string]bool{
		"pool": true, "backend.ai/node-pool": true, "a/B_c.d": true,
		"": false, "pool=gpu": false, "/pool": false, "backend.ai/": false, "a/b/c": false, "-pool": false,
		"Backend.ai/pool": false, strings.Repeat("a", 64): false,
	} {
		if got := executionenvironment.IsNodeLabelKey(key); got != want {
			t.Errorf("IsNodeLabelKey(%q) = %v, want %v", key, got, want)
		}
	}
}

func TestAKindWithNodeLabelsHasTheDefaultKey(t *testing.T) {
	named := "pool"
	for want, key := range map[string]*string{executionenvironment.DefaultNodeLabelKey: nil, "pool": &named} {
		if got, ok := executionenvironment.KindKubernetes.LabelKey(key); !ok || got != want {
			t.Errorf("LabelKey = %q, %v, want %q", got, ok, want)
		}
	}
	if _, ok := executionenvironment.KindFake.LabelKey(&named); ok {
		t.Error("the fake kind has a node label key")
	}
}
