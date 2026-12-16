package kernelgroup_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/kernelgroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func TestSearchOperationAsksTheReadOfTheSession(t *testing.T) {
	for _, action := range []string{kernelgroup.ActionSearchEnvirons, kernelgroup.ActionSearchResourceSlots, kernelgroup.ActionSearchVFolderMounts} {
		op := kernelgroup.SearchOperation(action)
		if op.EntityType != (entity.SessionKind{}).Type() || op.Permission != rbac.PermissionRead || op.ActionName != action {
			t.Errorf("SearchOperation(%q) = %+v", action, op)
		}
	}
}
