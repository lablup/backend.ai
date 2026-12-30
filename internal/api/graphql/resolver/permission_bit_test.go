package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/permission"
)

// A bit with no case of its own would be answered as READ.
func TestEveryPermissionBitConvertsBothWays(t *testing.T) {
	for _, b := range permission.Bits() {
		name := permissionBitName(int(b))
		if !name.IsValid() || permissionBit(name) != int(b) {
			t.Errorf("bit %d is named %s", b, name)
		}
	}
}
