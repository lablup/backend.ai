package storagebackendstore_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	storagebackendstore "github.com/lablup/backend.ai/internal/store/api/storagebackend"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func TestNewRequiresTheValuesOfTheEnv(t *testing.T) {
	full := storagebackendstore.Deps{
		Pipeline: pipeline.Env{
			Pools:     db.NewPools(nil, nil, nil, ""),
			Gate:      rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
			Audit:     clientipmaskingstoretest.Recorder(t),
			Positions: writepos.New(),
		},
	}
	for name, drop := range map[string]func(*pipeline.Env){
		"Pools":     func(e *pipeline.Env) { e.Pools = nil },
		"Gate":      func(e *pipeline.Env) { e.Gate = nil },
		"Audit":     func(e *pipeline.Env) { e.Audit = nil },
		"Positions": func(e *pipeline.Env) { e.Positions = nil },
	} {
		d := full
		drop(&d.Pipeline)
		if _, err := storagebackendstore.New(d); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("no %s: New = %v, want the error that it is required", name, err)
		}
	}
	if _, err := storagebackendstore.New(full); err != nil {
		t.Errorf("complete deps: %v", err)
	}
}
