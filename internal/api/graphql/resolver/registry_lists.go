package resolver

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// registryListKey is one `Domain.containerRegistries` field: the parent and the arguments of
// the field. Fields with the same arguments share a batch; fields with other arguments have
// another Args and are read on their own.
type registryListKey struct {
	Domain uuid.UUID
	// Args is the text that names the arguments (registryArgs.name).
	Args string
}

// registryArgs are the arguments of a `Domain.containerRegistries` field and what the
// request selects from its page.
type registryArgs struct {
	Filter domain.RegistryFilter
	Page   query.Page
	Skip   query.Skip
}

// registryArgsName is the text that tells two argument sets apart: the arguments as the
// client sent them and the selection.
func registryArgsName(filter *gen.DomainContainerRegistryFilter, limit, offset *int, skip query.Skip) (string, error) {
	b, err := json.Marshal(struct {
		Filter *gen.DomainContainerRegistryFilter
		Limit  *int
		Offset *int
		Skip   query.Skip
	}{filter, limit, offset, skip})
	return string(b), err
}

type registryListLoader struct {
	*dataloadgen.Loader[registryListKey, *gen.DomainContainerRegistryPage]
	// args holds the registryArgs of each name the request used, for the batch function.
	mu   sync.Mutex
	args map[string]registryArgs
}

// newRegistryListLoader returns the loader of `Domain.containerRegistries`. Its batch
// function groups the keys by their arguments and reads each group with one list of the
// relations of all its parents, one page for each parent.
func newRegistryListLoader(r *Resolver, opts ...dataloadgen.Option) *registryListLoader {
	l := &registryListLoader{args: map[string]registryArgs{}}
	l.Loader = dataloadgen.NewLoader(func(ctx context.Context, keys []registryListKey) ([]*gen.DomainContainerRegistryPage, []error) {
		return r.registryLists(ctx, l, keys)
	}, opts...)
	return l
}

// registryLists is the batch function of the loader.
func (r *Resolver) registryLists(ctx context.Context, l *registryListLoader, keys []registryListKey) ([]*gen.DomainContainerRegistryPage, []error) {
	out := make([]*gen.DomainContainerRegistryPage, len(keys))
	errs := make([]error, len(keys))
	groups := map[string][]int{}
	var order []string
	for i, k := range keys {
		if _, ok := groups[k.Args]; !ok {
			order = append(order, k.Args)
		}
		groups[k.Args] = append(groups[k.Args], i)
	}
	for _, name := range order {
		idx := groups[name]
		args := l.argsOf(name)
		in := domain.RegistryListInput{Filter: args.Filter, Page: args.Page, Skip: args.Skip}
		for _, i := range idx {
			in.Domains = append(in.Domains, domainID(keys[i].Domain))
		}
		res, err := r.DomainRegistries.List(ctx, in)
		if err != nil {
			for _, i := range idx {
				errs[i] = err
			}
			continue
		}
		pages := make(map[entity.DomainID]*gen.DomainContainerRegistryPage, len(res.Successes))
		for _, list := range res.Successes {
			pages[list.DomainID] = registryPage(list.Page)
		}
		failed := make(map[entity.DomainID]error, len(res.Failed))
		for _, f := range res.Failed {
			failed[f.ID] = f.Err
		}
		for _, i := range idx {
			id := domainID(keys[i].Domain)
			if err, ok := failed[id]; ok {
				errs[i] = err
				continue
			}
			out[i] = pages[id]
		}
	}
	return out, errs
}

func (l *registryListLoader) argsOf(name string) registryArgs {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.args[name]
}

func (l *registryListLoader) remember(name string, args registryArgs) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.args[name] = args
}

// page returns the page of the relations under the domain, through the loader of the request.
func (l *registryListLoader) page(ctx context.Context, parent uuid.UUID, filter *gen.DomainContainerRegistryFilter, limit, offset *int, skip query.Skip) (*gen.DomainContainerRegistryPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	name, err := registryArgsName(filter, limit, offset, skip)
	if err != nil {
		return nil, err
	}
	args := registryArgs{Page: page, Skip: skip}
	if filter != nil {
		args.Filter = registryFilter(*filter)
	}
	l.remember(name, args)
	return l.Load(ctx, registryListKey{Domain: parent, Args: name})
}

func registryPage(res query.Result[domain.RegistryRelation]) *gen.DomainContainerRegistryPage {
	out := &gen.DomainContainerRegistryPage{Items: make([]*gen.DomainContainerRegistry, 0, len(res.Items)), TotalCount: res.Total}
	for _, rel := range res.Items {
		out.Items = append(out.Items, registryNode(rel))
	}
	return out
}

// registryFilter converts the filter of the relations under a domain.
func registryFilter(f gen.DomainContainerRegistryFilter) domain.RegistryFilter {
	return domain.RegistryFilter{DomainID: uuidFilter(f.DomainID), RegistryID: uuidFilter(f.ContainerRegistryID)}
}

// globalRegistryFilter converts the filter of the search of every relation.
func globalRegistryFilter(f gen.AdminDomainContainerRegistryFilter) domain.RegistryFilter {
	out := registryFilter(gen.DomainContainerRegistryFilter{DomainID: f.DomainID, ContainerRegistryID: f.ContainerRegistryID})
	out.And, out.Or, out.Not = nestedRegistryFilters(f.And), nestedRegistryFilters(f.Or), nestedRegistryFilters(f.Not)
	return out
}

// nestedRegistryFilters converts the list of a nested filter; a nil list is nil.
func nestedRegistryFilters(list []*gen.AdminDomainContainerRegistryFilter) []domain.RegistryFilter {
	if list == nil {
		return nil
	}
	out := make([]domain.RegistryFilter, len(list))
	for i, f := range list {
		out[i] = globalRegistryFilter(*f)
	}
	return out
}

// registryRelationFilter converts the condition of a domain search on the relations under
// the domain.
func registryRelationFilter(f *gen.DomainContainerRegistryRelationFilter) *domain.RegistryRelationFilter {
	if f == nil {
		return nil
	}
	conv := func(in *gen.DomainContainerRegistryFilter) *domain.RegistryFilter {
		if in == nil {
			return nil
		}
		out := registryFilter(*in)
		return &out
	}
	return &domain.RegistryRelationFilter{Some: conv(f.Some), Every: conv(f.Every), None: conv(f.None), Exists: f.Exists}
}

func uuidFilter(u *gen.UUIDFilter) *query.UUIDFilter {
	if u == nil {
		return nil
	}
	return &query.UUIDFilter{Equals: u.Equals, In: u.In, NotEquals: u.NotEquals, NotIn: u.NotIn}
}
