package domainapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
)

// Ops are the operations of the domain the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[domain.CreateInput, domain.Domain]
	capability.Getter[entity.DomainID, domain.Domain]
	capability.Updater[entity.DomainID, domain.UpdateInput, domain.UpdateItem, domain.Domain]
	capability.SoftDeleter[entity.DomainID, domain.Domain]
	capability.Purger[entity.DomainID, domain.Domain]
	capability.GlobalOffsetSearcher[domain.SearchInput, domain.Domain]
	capability.GlobalAggregator[domain.AggregateInput]
}

// RegistryOps are the operations of the relation of domains and container registries the
// API calls. A link of a pair related already is a conflict, and an unlink or a read of a
// pair that is not related is not found.
type RegistryOps interface {
	capability.Linker[domain.RegistryRelation]
	capability.GlobalOffsetSearcher[domain.RegistrySearchInput, domain.RegistryRelation]
	// List reads one page of the relations under each domain of the input in one read; a
	// domain the caller may not read is in Failed.
	List(ctx context.Context, in domain.RegistryListInput) (query.Partial[entity.DomainID, domain.RegistryList], error)
}

// Stores are the stores the API of the domain calls.
type Stores struct {
	Domains    Ops
	Registries RegistryOps
	// Storage reads the storage group assignments of the REST response. The GraphQL resolver
	// reads them through its own storage group Ops, so it leaves this nil.
	Storage StorageAssignments
}

// StorageAssignments reads the storage group assignments of each domain, for the field of the
// response that lists them.
type StorageAssignments interface {
	DomainAssignmentLists(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, storagegroup.DomainAssignmentList], error)
}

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
