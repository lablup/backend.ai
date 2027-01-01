package globalsettingsstore_test

import (
	"strings"
	"testing"

	globalsettingsstore "github.com/lablup/backend.ai/internal/store/api/globalsettings"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func TestNewRequiresTheValuesOfTheEnv(t *testing.T) {
	if _, err := globalsettingsstore.New(globalsettingsstore.Deps{}); err == nil || !strings.Contains(err.Error(), "Pools is required") {
		t.Errorf("no Pools: New = %v, want the error that it is required", err)
	}
	full := globalsettingsstore.Deps{Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, "")}}
	if _, err := globalsettingsstore.New(full); err != nil {
		t.Errorf("complete deps: New: %v", err)
	}
}
