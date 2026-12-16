package fairshare

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxScopes is the number of resource groups a scoped search names at most.
const MaxScopes = 100

// ScopedSearchInput is the input of a scoped search: the resource groups to read the fair
// shares of, and the search.
type ScopedSearchInput struct {
	ResourceGroups []entity.ResourceGroupID
	SearchInput
}

// ValidateScopes checks that a scoped search of the fair shares of the field type t names 1 to
// MaxScopes resource groups, each once.
func ValidateScopes(t entity.Type, scopes []entity.ResourceGroupID) error {
	if len(scopes) == 0 || len(scopes) > MaxScopes {
		return errcode.NewEntity(t, errcode.Search, errcode.InvalidInput).WithMsg("a scoped search names 1 to 100 resource groups")
	}
	seen := make(map[entity.ResourceGroupID]struct{}, len(scopes))
	for _, s := range scopes {
		if _, dup := seen[s]; dup {
			return errcode.NewEntity(t, errcode.Search, errcode.InvalidInput).WithMsg("a resource group is named twice")
		}
		seen[s] = struct{}{}
	}
	return nil
}
