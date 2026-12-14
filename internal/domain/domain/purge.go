package domain

import "github.com/lablup/backend.ai/internal/domain/entity"

// PurgeResult is what the purge of a batch of domains found. Purged are the domains it
// deleted and WithChildren those it left because a project, a user, a vfolder or a network
// still names them. A domain in neither moved before the purge.
type PurgeResult struct {
	Purged       []entity.DomainID
	WithChildren []entity.DomainID
}
