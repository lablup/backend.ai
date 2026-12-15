package resolver

import (
	"errors"

	"github.com/lablup/backend.ai/internal/api/appconfigapi"
	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/errorlogapi"
	"github.com/lablup/backend.ai/internal/api/historyapi"
)

// Resolver is the root GraphQL resolver. A moved entity adds its Ops fields and node loaders
// to its part (<entity>.go, embedded through entityResolvers), and its resolver file
// (<entity>.resolvers.go) reads them; New does not change. A field of a part is named after
// the plural of the entity (`Domains`, `Agents`), so two parts do not share a name. `node` and `nodes` resolve the
// entities that have a node. Build it with New.
type Resolver struct {
	entityResolvers

	// Domains runs the operations of the domain.
	Domains domainapi.Ops
	// DomainRegistries runs the operations of the relation of domains and container registries.
	DomainRegistries domainapi.RegistryOps
	// AppConfig runs the operations of the app config entities. The app sets it after New.
	AppConfig appconfigapi.Stores
	// ErrorLogs runs the operations of the error log. The app sets it after New.
	ErrorLogs errorlogapi.Ops
	// History runs the two searches of the transition history.
	History historyapi.Ops
	// Options are the settings of the resolver; the zero value is the default.
	Options Options
}

// New returns the Resolver. Every Ops is required: a resolver and `node` call it.
func New(domains domainapi.Stores, history historyapi.Ops) (*Resolver, error) {
	switch {
	case domains.Domains == nil:
		return nil, errors.New("resolver: the domain Ops is required")
	case domains.Registries == nil:
		return nil, errors.New("resolver: the domain registry Ops is required")
	case history == nil:
		return nil, errors.New("resolver: the history Ops is required")
	}
	return &Resolver{Domains: domains.Domains, DomainRegistries: domains.Registries, History: history}, nil
}
