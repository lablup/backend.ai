// Package fairshareapi is what the REST and GraphQL sides of the fair share share: the
// operations they call, one interface for the fair share of a domain, a project and a user.
package fairshareapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ScopedSearchInput is the input of a scoped search: the resource groups to read the fair
// shares of, and the search.
type ScopedSearchInput struct {
	ResourceGroups []entity.ResourceGroupID
	fairshare.SearchInput
}

// DomainOps are the operations of the domain fair share the API calls. The store methods
// document the permission and the failures of each.
type DomainOps interface {
	// GlobalSearch reads the rows of every resource group, after the global read.
	GlobalSearch(ctx context.Context, in fairshare.SearchInput) (query.Result[fairshare.DomainShare], error)
	// ScopedSearch reads the fair shares of every domain in the resource groups, with the
	// defaults for a domain with no row, after the READ of each resource group.
	ScopedSearch(ctx context.Context, in ScopedSearchInput) (query.Result[fairshare.DomainShare], error)
	// BulkGet reads fair shares by key under the READ of the resource group of each; a key
	// with no row is the default fair share.
	BulkGet(ctx context.Context, keys []fairshare.DomainKey) (query.Partial[fairshare.DomainKey, fairshare.DomainShare], error)
	// Upsert sets the weight of a domain, under the UPDATE of the resource group.
	Upsert(ctx context.Context, in fairshare.UpsertDomainWeight) (fairshare.DomainShare, error)
	// AtomicBulkUpsert sets the weights of several domains in one transaction: all or none.
	AtomicBulkUpsert(ctx context.Context, in fairshare.BulkUpsertDomainWeights) ([]fairshare.DomainShare, error)
}

// ProjectOps are the operations of the project fair share, as DomainOps.
type ProjectOps interface {
	GlobalSearch(ctx context.Context, in fairshare.SearchInput) (query.Result[fairshare.ProjectShare], error)
	ScopedSearch(ctx context.Context, in ScopedSearchInput) (query.Result[fairshare.ProjectShare], error)
	BulkGet(ctx context.Context, keys []fairshare.ProjectKey) (query.Partial[fairshare.ProjectKey, fairshare.ProjectShare], error)
	Upsert(ctx context.Context, in fairshare.UpsertProjectWeight) (fairshare.ProjectShare, error)
	AtomicBulkUpsert(ctx context.Context, in fairshare.BulkUpsertProjectWeights) ([]fairshare.ProjectShare, error)
}

// UserOps are the operations of the user fair share, as DomainOps. The fair share of a user
// is a user in a project; an upsert of a user who is not a member of the project is invalid
// input.
type UserOps interface {
	GlobalSearch(ctx context.Context, in fairshare.SearchInput) (query.Result[fairshare.UserShare], error)
	ScopedSearch(ctx context.Context, in ScopedSearchInput) (query.Result[fairshare.UserShare], error)
	BulkGet(ctx context.Context, keys []fairshare.UserKey) (query.Partial[fairshare.UserKey, fairshare.UserShare], error)
	Upsert(ctx context.Context, in fairshare.UpsertUserWeight) (fairshare.UserShare, error)
	AtomicBulkUpsert(ctx context.Context, in fairshare.BulkUpsertUserWeights) ([]fairshare.UserShare, error)
}
