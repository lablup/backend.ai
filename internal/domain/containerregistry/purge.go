package containerregistry

import "github.com/lablup/backend.ai/internal/domain/entity"

// PurgeResult is what the purge of a batch of container registries found. Purged are the rows it
// deleted and WithChildren those it left because a namespace still names them. A row in
// neither moved before the purge.
type PurgeResult struct {
	Purged       []entity.ContainerRegistryID
	WithChildren []entity.ContainerRegistryID
}
