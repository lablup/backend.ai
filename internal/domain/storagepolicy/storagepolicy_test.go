package storagepolicy_test

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
)

func TestCreateInputValidate(t *testing.T) {
	neg := -1
	big := storagepolicy.MaxVfolderCountValue + 1
	cases := []struct {
		name string
		in   storagepolicy.CreateInput
		ok   bool
	}{
		{"name only", storagepolicy.CreateInput{Name: "p"}, true},
		{"empty name", storagepolicy.CreateInput{}, false},
		{"negative count", storagepolicy.CreateInput{Name: "p", MaxVfolderCount: &neg}, false},
		{"count over the column", storagepolicy.CreateInput{Name: "p", MaxVfolderCount: &big}, false},
		{"permission twice", storagepolicy.CreateInput{Name: "p", Permissions: []storagepolicy.Permission{storagepolicy.PermissionCreateVFolder, storagepolicy.PermissionCreateVFolder}}, false},
		{"unknown permission", storagepolicy.CreateInput{Name: "p", Permissions: []storagepolicy.Permission{"x"}}, false},
	}
	for _, c := range cases {
		err := c.in.Validate()
		if c.ok && err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if !c.ok && !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want InvalidInput", c.name, err)
		}
	}
}

func TestUpdateInputValidate(t *testing.T) {
	if err := (storagepolicy.UpdateInput{MaxVfolderCount: patch.Null[int]()}).Validate(); err != nil {
		t.Fatalf("a cleared limit = %v", err)
	}
	if err := (storagepolicy.UpdateInput{MaxQuotaScopeSize: patch.Set(int64(-1))}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a negative size = %v, want InvalidInput", err)
	}
}
