package project

import "github.com/lablup/backend.ai/internal/domain/entity"

// PurgeResult is what the purge of a batch of projects found. Purged are the projects it deleted
// and WithChildren those it left because a child still names them. A project in neither moved
// before the purge.
type PurgeResult struct {
	Purged       []entity.ProjectID
	WithChildren []entity.ProjectID
}
