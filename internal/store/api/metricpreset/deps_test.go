package metricpresetstore_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	metricpresetstore "github.com/lablup/backend.ai/internal/store/api/metricpreset"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

type depsQueries struct{ metricpresetstore.QueryChecker }

func TestNewRequiresTheValuesOfTheEnv(t *testing.T) {
	full := metricpresetstore.Deps{
		Pipeline: pipeline.Env{
			Pools:     db.NewPools(nil, nil, nil, ""),
			Gate:      rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
			Audit:     clientipmaskingstoretest.Recorder(t),
			Positions: writepos.New(),
		},
		Graph:   graph.New(),
		Queries: depsQueries{},
	}
	for name, drop := range map[string]func(*pipeline.Env){
		"Pools":     func(e *pipeline.Env) { e.Pools = nil },
		"Gate":      func(e *pipeline.Env) { e.Gate = nil },
		"Audit":     func(e *pipeline.Env) { e.Audit = nil },
		"Positions": func(e *pipeline.Env) { e.Positions = nil },
	} {
		d := full
		drop(&d.Pipeline)
		if _, err := metricpresetstore.New(d); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("no %s: New = %v, want the error that it is required", name, err)
		}
	}
	if _, err := metricpresetstore.New(full); err != nil {
		t.Errorf("complete deps: New: %v", err)
	}
}
