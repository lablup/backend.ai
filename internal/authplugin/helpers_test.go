package authplugin_test

import (
	"encoding/json"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entityext"
)

func mustSettings(t *testing.T, raw json.RawMessage) entityext.Settings {
	t.Helper()
	s, err := entityext.NewSettings(raw)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
