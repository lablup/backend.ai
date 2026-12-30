package resolver

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func TestEveryPermissionBitConvertsBothWays(t *testing.T) {
	for _, b := range permission.Bits() {
		name, err := permissionBitName(int(b))
		if err != nil || !name.IsValid() || permissionBit(name) != int(b) {
			t.Errorf("bit %d is named %q, %v", b, name, err)
		}
	}
}

// 32 is the removed USE, which a database that applied the old 0119 may still hold.
func TestAStoredBitThatIsNoOperationIsAnError(t *testing.T) {
	if _, err := permissionNode(permission.Permission{Bit: 32}); !errors.Is(err, errcode.Internal) {
		t.Errorf("permission of 32: %v, want an internal error", err)
	}
	// A cap of 32 alone would otherwise be an empty list, which means every operation.
	for _, c := range []rbac.Permission{32, rbac.PermissionRead | 32} {
		if _, err := entityShareNode(entityshare.EntityShare{Cap: &c}); !errors.Is(err, errcode.Internal) {
			t.Errorf("share with the cap %d: %v, want an internal error", c, err)
		}
	}
}
