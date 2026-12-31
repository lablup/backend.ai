package runtimevariantstore_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	runtimevariantstore "github.com/lablup/backend.ai/internal/store/api/runtimevariant"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func TestNewRequiresTheValuesOfTheEnv(t *testing.T) {
	full := runtimevariantstore.Deps{
		Pipeline: pipeline.Env{
			Pools:     db.NewPools(nil, nil, nil, ""),
			Gate:      rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
			Audit:     clientipmaskingstoretest.Recorder(t),
			Positions: writepos.New(),
		},
		Graph: graph.New(),
	}
	for name, drop := range map[string]func(*pipeline.Env){
		"Pools":     func(e *pipeline.Env) { e.Pools = nil },
		"Gate":      func(e *pipeline.Env) { e.Gate = nil },
		"Audit":     func(e *pipeline.Env) { e.Audit = nil },
		"Positions": func(e *pipeline.Env) { e.Positions = nil },
	} {
		d := full
		drop(&d.Pipeline)
		if _, err := runtimevariantstore.New(d); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("no %s: New = %v, want the error that it is required", name, err)
		}
		if _, err := runtimevariantstore.NewPreset(d); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("no %s: NewPreset = %v, want the error that it is required", name, err)
		}
	}
	if _, err := runtimevariantstore.New(full); err != nil {
		t.Errorf("complete deps: New: %v", err)
	}
	if _, err := runtimevariantstore.NewPreset(full); err != nil {
		t.Errorf("complete deps: NewPreset: %v", err)
	}
}
