package ruletest_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest/ruletest"
	"github.com/lablup/backend.ai/internal/domain/gpufit"
)

func TestIsModel(t *testing.T) {
	model := uuid.Must(uuid.NewV7())
	tests := []struct {
		name  string
		group gpufit.Group
		model uuid.UUID
		want  bool
	}{
		{name: "same model", group: gpufit.Group{Model: gpufit.ModelID(model)}, model: model, want: true},
		{name: "another model", group: gpufit.Group{Model: gpufit.ModelID(uuid.Must(uuid.NewV7()))}, model: model},
		{name: "group with no model", group: gpufit.Group{}, model: model},
		{name: "nil id and a group with a model", group: gpufit.Group{Model: gpufit.ModelID(model)}, model: uuid.Nil},
		{name: "nil id and a group with no model", group: gpufit.Group{}, model: uuid.Nil, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ruletest.IsModel(tt.group, tt.model); got != tt.want {
				t.Fatalf("IsModel = %v, want %v", got, tt.want)
			}
		})
	}
}
