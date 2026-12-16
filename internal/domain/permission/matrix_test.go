package permission_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func TestMetricTypesAllowReadOnly(t *testing.T) {
	for _, typ := range []string{permission.SessionMetric, permission.AgentMetric} {
		for _, b := range permission.Bits() {
			if got, want := permission.Allowed(typ, b), b == rbac.PermissionRead; got != want {
				t.Errorf("Allowed(%s, %d) = %v, want %v", typ, b, got, want)
			}
		}
	}
}

func TestEveryOperationOfAnEntityTypeIsAllowed(t *testing.T) {
	types := permission.EntityTypes()
	if len(types) == 0 || !slices.IsSorted(types) {
		t.Fatalf("entity types = %v", types)
	}
	for _, b := range permission.Bits() {
		if !permission.Allowed(types[0], b) {
			t.Errorf("Allowed(%s, %d) = false", types[0], b)
		}
	}
	if permission.Allowed("no-such-type", rbac.PermissionRead) || permission.Known("no-such-type") {
		t.Error("an unknown entity type is allowed")
	}
}

func TestValidateItemRefusesWhatTheMatrixDoesNot(t *testing.T) {
	if err := permission.ValidateItem(errcode.Create, permission.Item{EntityType: permission.SessionMetric, Bit: rbac.PermissionUpdate}); err == nil {
		t.Error("UPDATE of a metric type passed")
	}
	if err := permission.ValidateItem(errcode.Create, permission.Item{EntityType: permission.SessionMetric, Bit: rbac.PermissionRead}); err != nil {
		t.Errorf("READ of a metric type: %v", err)
	}
}
