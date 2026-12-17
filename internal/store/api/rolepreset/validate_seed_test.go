package rolepresetstore_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	rolepresetstore "github.com/lablup/backend.ai/internal/store/api/rolepreset"
)

func TestValidateSeed(t *testing.T) {
	read := rolepreset.PermissionItem{EntityType: "agent", Bit: 1}
	in := rolepreset.CreateInput{Name: "p", ScopeType: "domain"}
	in.Permissions = []rolepreset.PermissionItem{read, read}
	if err := rolepresetstore.ValidateSeed(in); err == nil {
		t.Error("a pair named twice is accepted")
	}
	in.Permissions = []rolepreset.PermissionItem{{EntityType: "scope_admin", Bit: 1}}
	if err := rolepresetstore.ValidateSeed(in); err == nil {
		t.Error("a type outside the matrix is accepted")
	}
	in.Permissions = nil
	for _, typ := range slices.DeleteFunc(permission.EntityTypes(), func(t string) bool { return t == permission.KernelGroup })[:30] {
		for _, bit := range permission.Bits() {
			in.Permissions = append(in.Permissions, rolepreset.PermissionItem{EntityType: typ, Bit: bit})
		}
	}
	if err := rolepresetstore.ValidateSeed(in); err != nil {
		t.Errorf("more pairs than one request takes: %v", err)
	}
}
