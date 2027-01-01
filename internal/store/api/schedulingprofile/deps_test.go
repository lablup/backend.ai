package schedulingprofilestore_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	schedulingprofilestore "github.com/lablup/backend.ai/internal/store/api/schedulingprofile"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type depsWake struct{ standard.Waker }

type depsLists struct {
	schedulingprofilestore.ExtensionLists
}

func TestNewRequiresTheValuesOfTheEnv(t *testing.T) {
	full := schedulingprofilestore.Deps{
		Pipeline: pipeline.Env{
			Pools:     db.NewPools(nil, nil, nil, ""),
			Gate:      rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
			Audit:     clientipmaskingstoretest.Recorder(t),
			Positions: writepos.New(),
		},
		Graph:   graph.New(),
		History: history.New(),
		Wakeup:  depsWake{},
		Kinds: schedulingprofile.Kinds{
			Schedulers:     &entityext.Registry[schedulingprofile.KindSpec]{},
			AgentSelectors: &entityext.Registry[schedulingprofile.KindSpec]{},
		},
		Lists: depsLists{},
	}
	for name, drop := range map[string]func(*pipeline.Env){
		"Pools":     func(e *pipeline.Env) { e.Pools = nil },
		"Gate":      func(e *pipeline.Env) { e.Gate = nil },
		"Audit":     func(e *pipeline.Env) { e.Audit = nil },
		"Positions": func(e *pipeline.Env) { e.Positions = nil },
	} {
		d := full
		drop(&d.Pipeline)
		if _, err := schedulingprofilestore.New(d); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("no %s: New = %v, want the error that it is required", name, err)
		}
	}
	if _, err := schedulingprofilestore.New(full); err != nil {
		t.Errorf("complete deps: New: %v", err)
	}
}
