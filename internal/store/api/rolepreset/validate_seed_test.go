package rolepresetstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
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
	in.Permissions = []rolepreset.PermissionItem{{EntityType: "no-such-type", Bit: 1}}
	if err := rolepresetstore.ValidateSeed(in); err == nil {
		t.Error("a type outside the matrix is accepted")
	}
	in.Permissions = []rolepreset.PermissionItem{{EntityType: permission.ScopeAdmin, Bit: rbac.PermissionUpdate}}
	if err := rolepresetstore.ValidateSeed(in); err != nil {
		t.Errorf("scope_admin in a domain preset: %v", err)
	}
	in.ScopeType = "user"
	if err := rolepresetstore.ValidateSeed(in); err == nil {
		t.Error("scope_admin in a user preset is accepted")
	}
	in.ScopeType = "domain"
	in.Permissions = nil
	for _, typ := range permission.EntityTypes()[:30] {
		for _, bit := range permission.BitsOf(typ) {
			in.Permissions = append(in.Permissions, rolepreset.PermissionItem{EntityType: typ, Bit: bit})
		}
	}
	if err := rolepresetstore.ValidateSeed(in); err != nil {
		t.Errorf("more pairs than one request takes: %v", err)
	}
}
