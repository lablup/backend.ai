package chatconnectionstore_test

import (
	"strings"
	"testing"

	chatconnectionstore "github.com/lablup/backend.ai/internal/store/api/chatconnection"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

func TestNewRequiresTheValuesOfTheEnv(t *testing.T) {
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	full := chatconnectionstore.Deps{
		Pipeline: pipeline.Env{
			Pools:     db.NewPools(nil, nil, nil, ""),
			Gate:      rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
			Audit:     clientipmaskingstoretest.Recorder(t),
			Positions: writepos.New(),
		},
		Secrets: secrets,
	}
	for name, drop := range map[string]func(*pipeline.Env){
		"Pools":     func(e *pipeline.Env) { e.Pools = nil },
		"Gate":      func(e *pipeline.Env) { e.Gate = nil },
		"Audit":     func(e *pipeline.Env) { e.Audit = nil },
		"Positions": func(e *pipeline.Env) { e.Positions = nil },
	} {
		d := full
		drop(&d.Pipeline)
		if _, err := chatconnectionstore.New(d); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("no %s: New = %v, want the error that it is required", name, err)
		}
	}
	noSecrets := full
	noSecrets.Secrets = nil
	if _, err := chatconnectionstore.New(noSecrets); err == nil || !strings.Contains(err.Error(), "Secrets is required") {
		t.Errorf("no Secrets: New = %v, want the error that it is required", err)
	}
	if _, err := chatconnectionstore.New(full); err != nil {
		t.Errorf("complete deps: %v", err)
	}
}
