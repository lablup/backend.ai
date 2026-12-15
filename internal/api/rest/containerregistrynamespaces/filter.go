package containerregistrynamespacesrest

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespaces/gen"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// globalFilter converts the filter of the search. The images, projects and labels conditions
// are not supported and are rejected rather than ignored.
func globalFilter(f gen.AdminContainerRegistryNamespaceFilter) (registrynamespace.Filter, error) {
	if f.Images != nil || f.Projects != nil || f.Labels != nil {
		return registrynamespace.Filter{}, registryapi.NamespaceInvalidFilter("images, projects and labels of a filter are not supported")
	}
	var out registrynamespace.Filter
	var err error
	if out.Namespace, err = stringFilter(f.Namespace); err != nil {
		return out, err
	}
	out.EntityID, out.RegistryID = uuidFilter(f.Id), uuidFilter(f.RegistryId)
	out.HasWebhookSecret, out.IsGlobal = f.HasWebhookSecret, f.IsGlobal
	if s := f.State; s != nil {
		if out.State, err = enumFilter[gen.ContainerRegistryNamespaceState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	if s := f.DesiredState; s != nil {
		if out.DesiredState, err = enumFilter[gen.ContainerRegistryNamespaceDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	if out.And, err = nested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return out, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return out, err
	}
	return out, nil
}

// nested converts the list of a nested filter; a nil list is nil.
func nested(list *[]gen.AdminContainerRegistryNamespaceFilter) ([]registrynamespace.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]registrynamespace.Filter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// validEnum is a generated enum type: the request validation does not check its values.
type validEnum interface {
	~string
	Valid() bool
}

// enumFilter converts the operators of a generated enum filter to the filter of the domain
// type D. A value that is not a member of the enum is invalid input.
func enumFilter[G validEnum, D ~string](equals, notEquals *G, in, notIn *[]G) (*query.EnumFilter[D], error) {
	out := &query.EnumFilter[D]{}
	one := func(v *G) (*D, error) {
		if v == nil {
			return nil, nil
		}
		if !(*v).Valid() {
			return nil, registryapi.NamespaceInvalidFilter(fmt.Sprintf("%q is not a value of the enum", string(*v)))
		}
		c := D(*v)
		return &c, nil
	}
	many := func(vs *[]G) ([]D, error) {
		if vs == nil {
			return nil, nil
		}
		list := make([]D, len(*vs))
		for i, v := range *vs {
			c, err := one(&v)
			if err != nil {
				return nil, err
			}
			list[i] = *c
		}
		return list, nil
	}
	var err error
	if out.Equals, err = one(equals); err != nil {
		return nil, err
	}
	if out.NotEquals, err = one(notEquals); err != nil {
		return nil, err
	}
	if out.In, err = many(in); err != nil {
		return nil, err
	}
	if out.NotIn, err = many(notIn); err != nil {
		return nil, err
	}
	return out, nil
}

func uuidFilter(f *gen.UUIDFilter) *query.UUIDFilter {
	if f == nil {
		return nil
	}
	out := &query.UUIDFilter{Equals: f.Equals, NotEquals: f.NotEquals}
	if f.In != nil {
		out.In = *f.In
	}
	if f.NotIn != nil {
		out.NotIn = *f.NotIn
	}
	return out
}

func timeFilter(f *gen.DateTimeFilter) *query.TimeFilter {
	if f == nil {
		return nil
	}
	return &query.TimeFilter{Before: f.Before, After: f.After, Equals: f.Equals, NotEquals: f.NotEquals}
}

// stringFilter converts a string filter. The list operators have no counterpart in
// query.StringFilter, so a request that sets one is rejected rather than ignored.
func stringFilter(f *gen.StringFilter) (*query.StringFilter, error) {
	if f == nil {
		return nil, nil
	}
	if f.In != nil || f.NotIn != nil || f.IIn != nil || f.INotIn != nil {
		return nil, registryapi.NamespaceInvalidFilter(registryapi.UnsupportedStringOperators)
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
	}, nil
}
