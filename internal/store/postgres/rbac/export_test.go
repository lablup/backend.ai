package rbacstore

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Partition exposes partition to the tests.
func Partition(ids []entity.RuntimeID, allowed map[entity.RuntimeID]struct{}) rbac.BulkDecision {
	return partition(ids, allowed)
}
