package namespacestore

import (
	"context"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// imageChildCond is the condition of a matching mode on the images. A mode with no condition
// is invalid.
func imageChildCond(f registrynamespace.ImageFilter) search.Cond {
	if f.IsEmpty() {
		return search.Invalid("some, every and none of a relation filter need at least one condition")
	}
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ImagesID, *f.EntityID))
	}
	if f.NamespaceID != nil {
		cs = append(cs, uuidCond(schema.ImagesNamespaceID, *f.NamespaceID))
	}
	for _, m := range []struct {
		col schema.Col[string]
		f   *query.StringFilter
	}{
		{schema.ImagesName, f.Name}, {schema.ImagesRegistry, f.RegistryHost},
		{schema.ImagesImage, f.Image}, {schema.ImagesArchitecture, f.Architecture}, {schema.ImagesConfigDigest, f.ConfigDigest},
	} {
		if m.f != nil {
			cs = append(cs, search.Match(m.col, *m.f))
		}
	}
	// project, tag and accelerators may be NULL: a not operator matches those rows too.
	for _, m := range []struct {
		col schema.Col[string]
		f   *query.StringFilter
	}{
		{schema.ImagesProject, f.Project}, {schema.ImagesTag, f.Tag}, {schema.ImagesAccelerators, f.Accelerators},
	} {
		if m.f != nil {
			cs = append(cs, search.MatchNullable(m.col, *m.f))
		}
	}
	if f.IsLocal != nil {
		cs = append(cs, search.Eq(schema.ImagesIsLocal, *f.IsLocal))
	}
	if f.Customized != nil {
		cs = append(cs, search.Eq(schema.ImagesCustomized, *f.Customized))
	}
	if f.CreatorID != nil {
		cs = append(cs, nullableUUIDCond(schema.ImagesCreatorID, *f.CreatorID))
	}
	if f.Type != nil {
		cs = append(cs, enumCond(schema.ImagesType, upperTypes(f.Type), false))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.ImagesDesiredState, f.DesiredState, true))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ImagesState, f.State, false))
	}
	if f.LastUsedAt != nil {
		cs = append(cs, search.Time(schema.ImagesLastUsedAt, *f.LastUsedAt))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ImagesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ImagesUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

// upperTypes returns the type filter with the values upper-cased, as the column stores them.
func upperTypes(f *query.EnumFilter[registrynamespace.ImageType]) *query.EnumFilter[registrynamespace.ImageType] {
	up := func(v registrynamespace.ImageType) registrynamespace.ImageType {
		return registrynamespace.ImageType(strings.ToUpper(string(v)))
	}
	one := func(v *registrynamespace.ImageType) *registrynamespace.ImageType {
		if v == nil {
			return nil
		}
		u := up(*v)
		return &u
	}
	many := func(vs []registrynamespace.ImageType) []registrynamespace.ImageType {
		if vs == nil {
			return nil
		}
		out := make([]registrynamespace.ImageType, len(vs))
		for i, v := range vs {
			out[i] = up(v)
		}
		return out
	}
	return &query.EnumFilter[registrynamespace.ImageType]{Equals: one(f.Equals), NotEquals: one(f.NotEquals), In: many(f.In), NotIn: many(f.NotIn)}
}

// nullableUUIDCond is uuidCond for a column that may be NULL: a not operator matches the NULL
// rows too.
func nullableUUIDCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, entity.NewID[K](*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(col, search.Eq(col, entity.NewID[K](*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(col, search.Or(uuidConds(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

// imageReady limits the images of a filter that names no state to the ready ones, and leaves
// out the ones personal does.
func imageReady(f registrynamespace.ImageFilter, personal search.Cond) search.Cond {
	if f.State != nil {
		return personal
	}
	return search.And(search.Eq(schema.ImagesState, string(lifecycle.StateReady)), personal)
}

// personalCond leaves out the customized images the acting user did not create: a committed
// image stays personally owned. A superadmin and a monitor count them all. Keep it the same
// as personalCond of the image store.
func personalCond(ctx context.Context) search.Cond {
	u, ok := requestctx.ActingUser(ctx)
	if !ok || u.Role == rbac.Superadmin || u.Role == rbac.Monitor {
		return search.Cond{}
	}
	return search.Or(search.Eq(schema.ImagesCustomized, false), search.Eq(schema.ImagesCreatorID, u.ID))
}

// imageRelationCond turns the condition of a namespace search on its images into a condition on
// the namespace: some is an Exists, none its negation, every the negation of an Exists of the
// images that do not match, so a namespace with no image satisfies it, and exists tells whether
// there is an image at all. personal is the condition every counted image meets.
func imageRelationCond(r registrynamespace.ImageRelationFilter, personal search.Cond) search.Cond {
	join := schema.ImagesNamespaceID
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, search.And(imageChildCond(*r.Some), imageReady(*r.Some, personal))))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, search.And(imageChildCond(*r.None), imageReady(*r.None, personal)))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.And(search.Not(imageChildCond(*r.Every)), imageReady(*r.Every, personal)))))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.And(search.Eq(schema.ImagesState, string(lifecycle.StateReady)), personal))
		if !*r.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}

// projectChildCond is the condition of a matching mode on the project relations. A mode with
// no condition is invalid; the nested And, Or and Not of the filter are not read.
func projectChildCond(f registrynamespace.ProjectFilter) search.Cond {
	if f.IsEmpty() {
		return search.Invalid("some, every and none of a relation filter need at least one condition")
	}
	f.And, f.Or, f.Not = nil, nil, nil
	return projectFilterCond(f)
}

// projectRelationCond turns the condition of a namespace search on the projects that have it
// into a condition on the namespace, the way imageRelationCond does for the images.
func projectRelationCond(r registrynamespace.ProjectRelationFilter) search.Cond {
	join := schema.ProjectContainerRegistryRelationsNamespaceID
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, projectChildCond(*r.Some)))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, projectChildCond(*r.None))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.Not(projectChildCond(*r.Every)))))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.And())
		if !*r.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}
