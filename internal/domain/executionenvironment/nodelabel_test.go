package executionenvironment_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
)

func TestNodeLabelReadsThePoolLabelAsTheWorkerDoes(t *testing.T) {
	key, value := executionenvironment.DefaultNodeLabelKey, executionenvironment.DefaultNodeLabelValue
	for label, want := range map[string]executionenvironment.NodeLabel{
		"": {key, value}, "pool=gpu": {"pool", "gpu"}, "pool": {"pool", value}, "=gpu": {key, "gpu"}, "a=b=c": {"a", "b=c"},
	} {
		got, ok := executionenvironment.KindKubernetes.NodeLabel(&label)
		if !ok || got != want {
			t.Errorf("NodeLabel(%q) = %+v, %v, want %+v", label, got, ok, want)
		}
	}
	if _, ok := executionenvironment.KindFake.NodeLabel(nil); ok {
		t.Error("the fake kind has a node label")
	}
}
