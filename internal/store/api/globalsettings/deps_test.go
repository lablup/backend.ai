package globalsettingsstore_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	globalsettingsstore "github.com/lablup/backend.ai/internal/store/api/globalsettings"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func TestNewRequiresTheValuesOfTheEnv(t *testing.T) {
	full := pipeline.Env{
		Pools:     db.NewPools(nil, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
		Audit:     clientipmaskingstoretest.Recorder(t),
		Positions: writepos.New(),
	}
	for name, drop := range map[string]func(*pipeline.Env){
		"Pools":     func(e *pipeline.Env) { e.Pools = nil },
		"Gate":      func(e *pipeline.Env) { e.Gate = nil },
		"Audit":     func(e *pipeline.Env) { e.Audit = nil },
		"Positions": func(e *pipeline.Env) { e.Positions = nil },
	} {
		env := full
		drop(&env)
		if _, err := globalsettingsstore.New(globalsettingsstore.Deps{Pipeline: env}); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("no %s: New = %v, want the error that it is required", name, err)
		}
	}
	if _, err := globalsettingsstore.New(globalsettingsstore.Deps{Pipeline: full}); err != nil {
		t.Errorf("complete deps: New: %v", err)
	}
}
