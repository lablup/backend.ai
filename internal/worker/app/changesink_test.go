package app

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/network"
)

type touches struct {
	ids   []entity.RuntimeID
	types []entity.Type
}

func (r *touches) Touch(ids ...entity.RuntimeID) { r.ids = append(r.ids, ids...) }
func (r *touches) TouchType(t entity.Type)       { r.types = append(r.types, t) }

func TestTheChangesOfKernelsAndNetworksReachTheReconciler(t *testing.T) {
	t.Parallel()
	kernel := entity.KernelKind{}.FieldType()
	want := []entity.RuntimeID{{Type: kernel, UUID: uuid.Must(uuid.NewV7())}, {Type: network.Type(), UUID: uuid.Must(uuid.NewV7())}}
	var got touches
	s := changeSink{w: &got}
	for _, target := range want {
		s.Changed(executionenvironment.Change{Target: target})
	}
	if !slices.Equal(got.ids, want) {
		t.Errorf("touched %v, want %v", got.ids, want)
	}
	s.Resynced(entity.ExecutionEnvironmentID{})
	if len(got.types) != 2 || !slices.Contains(got.types, kernel) || !slices.Contains(got.types, network.Type()) {
		t.Errorf("touched the types %v, want the kernels and the networks", got.types)
	}
}
