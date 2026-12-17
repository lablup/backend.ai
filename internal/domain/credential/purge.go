package credential

import "github.com/lablup/backend.ai/internal/domain/entity"

// PurgeResult is what the purge of a batch of credentials found. Purged are the rows it
// deleted and WithChildren those it left because an artifact registry, an artifact storage or an execution environment still names them. A row in
// neither moved before the purge.
type PurgeResult struct {
	Purged       []entity.CredentialID
	WithChildren []entity.CredentialID
}
