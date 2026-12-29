package permissionapi_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/permissionapi"
	"github.com/lablup/backend.ai/internal/domain/permission"
)

// A bit with no name of its own would be answered as `read`.
func TestEveryBitHasANameThatParsesBack(t *testing.T) {
	for _, b := range permission.Bits() {
		if got, ok := permissionapi.ParseBit(permissionapi.BitName(b)); !ok || got != b {
			t.Errorf("bit %d: name %q parses to %d, %t", b, permissionapi.BitName(b), got, ok)
		}
	}
}
