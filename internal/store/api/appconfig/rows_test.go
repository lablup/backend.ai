package appconfigstore

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

func TestFragmentRowsFillTheNameOfADefinition(t *testing.T) {
	var _ standard.Filler[appconfig.Fragment] = fragmentRows{}
}
