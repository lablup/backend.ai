package fairshare

import "github.com/lablup/backend.ai/internal/domain/entity"

// ScopedSearchInput is the input of a scoped search: the resource groups to read the fair
// shares of, and the search.
type ScopedSearchInput struct {
	ResourceGroups []entity.ResourceGroupID
	SearchInput
}
