package imagesrest

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/api/imageapi"
	"github.com/lablup/backend.ai/internal/api/rest/images/gen"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// baseFilter converts the fields of the entity.
func baseFilter(f gen.ImageFilter) (image.Filter, error) {
	out := image.Filter{
		EntityID: uuidFilter(f.Id), NamespaceID: uuidFilter(f.NamespaceId), CreatorID: uuidFilter(f.CreatorId),
		IsLocal: f.IsLocal, Customized: f.Customized,
		LastUsedAt: timeFilter(f.LastUsedAt), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	var err error
	for _, m := range []struct {
		dst **query.StringFilter
		src *gen.StringFilter
	}{
		{&out.Name, f.Name}, {&out.RegistryHost, f.RegistryHost}, {&out.Project, f.Project}, {&out.Image, f.Image},
		{&out.Tag, f.Tag}, {&out.Architecture, f.Architecture}, {&out.ConfigDigest, f.ConfigDigest},
		{&out.Accelerators, f.Accelerators},
	} {
		if *m.dst, err = stringFilter(m.src); err != nil {
			return out, err
		}
	}
	if s := f.Type; s != nil {
		if out.Type, err = enumFilter[gen.ImageType, image.Type](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	if s := f.State; s != nil {
		if out.State, err = enumFilter[gen.ImageState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	if s := f.DesiredState; s != nil {
		if out.DesiredState, err = enumFilter[gen.ImageDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	return out, nil
}

// topFilter converts the fields and the relation conditions both top-level filters share.
func topFilter(f gen.ImageFilter, aliases *gen.ImageAliasRelationFilter, labels *gen.EntityLabelRelationFilter) (image.Filter, error) {
	out, err := baseFilter(f)
	if err != nil {
		return out, err
	}
	if out.Aliases, err = aliasRelation(aliases); err != nil {
		return out, err
	}
	out.Labels, err = labelRelation(labels)
	return out, err
}

func adminFilter(f gen.AdminImageFilter) (image.Filter, error) {
	out, err := topFilter(gen.ImageFilter{
		Accelerators: f.Accelerators, Architecture: f.Architecture, ConfigDigest: f.ConfigDigest, CreatedAt: f.CreatedAt,
		CreatorId: f.CreatorId, Customized: f.Customized, DesiredState: f.DesiredState, Id: f.Id, Image: f.Image,
		IsLocal: f.IsLocal, LastUsedAt: f.LastUsedAt, Name: f.Name, NamespaceId: f.NamespaceId, Project: f.Project,
		RegistryHost: f.RegistryHost, State: f.State, Tag: f.Tag, Type: f.Type, UpdatedAt: f.UpdatedAt,
	}, f.Aliases, f.Labels)
	if err != nil {
		return out, err
	}
	for _, m := range []struct {
		dst *[]image.Filter
		src *[]gen.AdminImageFilter
	}{{&out.And, f.AND}, {&out.Or, f.OR}, {&out.Not, f.NOT}} {
		if m.src == nil {
			continue
		}
		list := make([]image.Filter, len(*m.src))
		for i, n := range *m.src {
			if list[i], err = adminFilter(n); err != nil {
				return out, err
			}
		}
		*m.dst = list
	}
	return out, nil
}

func scopedFilter(f gen.ScopedImageFilter) (image.Filter, error) {
	out, err := topFilter(gen.ImageFilter{
		Accelerators: f.Accelerators, Architecture: f.Architecture, ConfigDigest: f.ConfigDigest, CreatedAt: f.CreatedAt,
		CreatorId: f.CreatorId, Customized: f.Customized, DesiredState: f.DesiredState, Id: f.Id, Image: f.Image,
		IsLocal: f.IsLocal, LastUsedAt: f.LastUsedAt, Name: f.Name, NamespaceId: f.NamespaceId, Project: f.Project,
		RegistryHost: f.RegistryHost, State: f.State, Tag: f.Tag, Type: f.Type, UpdatedAt: f.UpdatedAt,
	}, f.Aliases, f.Labels)
	if err != nil {
		return out, err
	}
	for _, m := range []struct {
		dst *[]image.Filter
		src *[]gen.ScopedImageFilter
	}{{&out.And, f.AND}, {&out.Or, f.OR}, {&out.Not, f.NOT}} {
		if m.src == nil {
			continue
		}
		list := make([]image.Filter, len(*m.src))
		for i, n := range *m.src {
			if list[i], err = scopedFilter(n); err != nil {
				return out, err
			}
		}
		*m.dst = list
	}
	return out, nil
}

// publicFilter converts the filter of the public search: the fields of the entity.
func publicFilter(f gen.ImageFilter) (image.Filter, error) { return baseFilter(f) }

func aliasFilter(f *gen.ImageAliasFilter) (image.AliasFilter, error) {
	alias, err := stringFilter(f.Alias)
	if err != nil {
		return image.AliasFilter{}, err
	}
	return image.AliasFilter{FieldID: uuidFilter(f.Id), Alias: alias}, nil
}

func aliasRelation(f *gen.ImageAliasRelationFilter) (*image.AliasRelationFilter, error) {
	if f == nil {
		return nil, nil
	}
	out := &image.AliasRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **image.AliasFilter
		src *gen.ImageAliasFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c, err := aliasFilter(m.src)
		if err != nil {
			return nil, err
		}
		*m.dst = &c
	}
	return out, nil
}

func labelFilter(f *gen.EntityLabelFilter) (*query.EntityLabelFilter, error) {
	if f == nil {
		return nil, nil
	}
	out := &query.EntityLabelFilter{
		EntityID: uuidFilter(f.EntityId), FieldID: uuidFilter(f.Id),
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	var err error
	if out.Key, err = stringFilter(f.Key); err != nil {
		return nil, err
	}
	if out.Value, err = stringFilter(f.Value); err != nil {
		return nil, err
	}
	out.EntityType, err = stringFilter(f.EntityType)
	return out, err
}

func labelRelation(f *gen.EntityLabelRelationFilter) (*query.EntityLabelRelationFilter, error) {
	if f == nil {
		return nil, nil
	}
	out := &query.EntityLabelRelationFilter{Exists: f.Exists}
	var err error
	if out.Some, err = labelFilter(f.Some); err != nil {
		return nil, err
	}
	if out.Every, err = labelFilter(f.Every); err != nil {
		return nil, err
	}
	out.None, err = labelFilter(f.None)
	return out, err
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
			return nil, imageapi.InvalidFilter(fmt.Sprintf("%q is not a value of the enum", string(*v)))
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
		return nil, imageapi.InvalidFilter(imageapi.UnsupportedStringOperators)
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
	}, nil
}
