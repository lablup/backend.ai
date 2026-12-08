package domainapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the domain the API calls.
type Ops interface {
	Create(ctx context.Context, in domain.CreateInput) (domain.Domain, error)
	Get(ctx context.Context, id entity.DomainID) (domain.Domain, error)
	// BulkGet reads each domain of ids; a domain that is missing or unreadable is in Failed.
	BulkGet(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error)
	AdminSearch(ctx context.Context, in domain.SearchInput) (query.Result[domain.Domain], error)
	// AdminAggregate computes the values of the domains in total and for each group (a superadmin or a monitor).
	AdminAggregate(ctx context.Context, in domain.AggregateInput) (query.AggregateResult, error)
	Update(ctx context.Context, id entity.DomainID, in domain.UpdateInput) (domain.Domain, error)
	SoftDelete(ctx context.Context, id entity.DomainID) (domain.Domain, error)
	Restore(ctx context.Context, id entity.DomainID) (domain.Domain, error)
	Purge(ctx context.Context, id entity.DomainID) (domain.Domain, error)
	PartialBulkUpdate(ctx context.Context, items []domain.UpdateItem) (query.Partial[entity.DomainID, domain.Domain], error)
	PartialBulkSoftDelete(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error)
	PartialBulkRestore(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error)
	PartialBulkPurge(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error)
	// LinkRegistry relates one domain and one container registry; a pair related already is a conflict.
	LinkRegistry(ctx context.Context, item domain.RegistryRelation) (domain.RegistryRelation, error)
	// UnlinkRegistry unrelates one domain and one container registry; a pair that is not related is not found.
	UnlinkRegistry(ctx context.Context, item domain.RegistryRelation) (domain.RegistryRelation, error)
	// BulkGetRegistries reads the relation of each pair; a pair that is not related or unreadable is in Failed.
	BulkGetRegistries(ctx context.Context, items []domain.RegistryRelation) (query.Partial[domain.RegistryRelation, domain.RegistryRelation], error)
	PartialBulkLinkRegistries(ctx context.Context, items []domain.RegistryRelation) (query.Partial[domain.RegistryRelation, domain.RegistryRelation], error)
	PartialBulkUnlinkRegistries(ctx context.Context, items []domain.RegistryRelation) (query.Partial[domain.RegistryRelation, domain.RegistryRelation], error)
	// AdminSearchRegistries searches the relations of every domain (a superadmin or a monitor).
	AdminSearchRegistries(ctx context.Context, in domain.RegistrySearchInput) (query.Result[domain.RegistryRelation], error)
	// ListRegistries reads one page of the relations under each domain of the input in one read;
	// a domain the caller may not read is in Failed.
	ListRegistries(ctx context.Context, in domain.RegistryListInput) (query.Partial[entity.DomainID, domain.RegistryList], error)
}

// UnsupportedStringOperators is the message of a string filter that sets a list operator
// (in, not_in and the case-insensitive ones): query.StringFilter has none.
const UnsupportedStringOperators = "the list operators of a string filter (in, notIn, iIn, iNotIn) are not supported"

// UnsupportedIncludeEmpty is the message of an enum group that sets includeEmpty: the aggregate
// does not return the enum values with no rows yet.
const UnsupportedIncludeEmpty = "includeEmpty of a group is not supported"

// InvalidName is the error of a name that entity.ParseDomainName rejects.
func InvalidName(op errcode.Operation, err error) error {
	return errcode.NewEntity(domain.Type(), op, errcode.InvalidInput).WithMsg(err.Error()).Wrap(err)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(domain.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(domain.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}
