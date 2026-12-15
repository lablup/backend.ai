package user

import "github.com/lablup/backend.ai/internal/domain/entity"

// PurgeResult is what the purge of a batch of users found. Purged are the users it deleted
// and WithChildren those it left because a child still names them. A user in neither moved
// before the purge.
type PurgeResult struct {
	Purged       []entity.UserID
	WithChildren []entity.UserID
}
