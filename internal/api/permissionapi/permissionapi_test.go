package permissionapi_test

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/api/permissionapi"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
)

func TestEveryBitHasANameThatParsesBack(t *testing.T) {
	for _, b := range permission.Bits() {
		name, err := permissionapi.BitName(b)
		if got, ok := permissionapi.ParseBit(name); err != nil || !ok || got != b {
			t.Errorf("bit %d: name %q, %v parses to %d, %t", b, name, err, got, ok)
		}
	}
}

// 32 is the removed USE, which a database that applied the old 0119 may still hold.
func TestAStoredBitThatIsNoOperationIsNotNamed(t *testing.T) {
	name, err := permissionapi.BitName(32)
	if name != "" || !errors.Is(err, errcode.Internal) {
		t.Fatalf("BitName(32) = %q, %v; want an internal error", name, err)
	}
	if _, ok := permissionapi.ParseBit("use"); ok {
		t.Fatal("ParseBit(use) is accepted")
	}
}
