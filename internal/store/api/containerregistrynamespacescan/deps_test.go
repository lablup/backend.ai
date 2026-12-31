package scanstore_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	scanstore "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespacescan"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type depsWake struct{}

func (depsWake) Notify(entity.Type) {}

func TestNewRequiresTheValuesOfTheEnv(t *testing.T) {
	full := scanstore.Deps{
		Pipeline: pipeline.Env{
			Pools:     db.NewPools(nil, nil, nil, ""),
			Gate:      rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
			Audit:     clientipmaskingstoretest.Recorder(t),
			Positions: writepos.New(),
		},
		History: history.New(),
		Wakeup:  depsWake{},
	}
	for name, drop := range map[string]func(*pipeline.Env){
		"Pools":     func(e *pipeline.Env) { e.Pools = nil },
		"Gate":      func(e *pipeline.Env) { e.Gate = nil },
		"Audit":     func(e *pipeline.Env) { e.Audit = nil },
		"Positions": func(e *pipeline.Env) { e.Positions = nil },
	} {
		d := full
		drop(&d.Pipeline)
		if _, err := scanstore.New(d); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("no %s: New = %v, want the error that it is required", name, err)
		}
	}
	if _, err := scanstore.New(full); err != nil {
		t.Errorf("complete deps: New: %v", err)
	}
}
