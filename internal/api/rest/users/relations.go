package usersrest

import (
	"strings"

	"github.com/lablup/backend.ai/internal/api/rest/users/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/userapi"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// modes are the operators of a generated relation filter on the filter I.
type modes[I any] struct {
	Every  *I
	Exists *bool
	None   *I
	Some   *I
}

// relationOf converts a relation filter: conv converts the filter of one mode.
func relationOf[I, O any](m modes[I], conv func(I) (O, error)) (*query.Relation[O], error) {
	out := &query.Relation[O]{Exists: m.Exists}
	for _, e := range []struct {
		in  *I
		out **O
	}{{m.Some, &out.Some}, {m.Every, &out.Every}, {m.None, &out.None}} {
		if e.in == nil {
			continue
		}
		c, err := conv(*e.in)
		if err != nil {
			return nil, err
		}
		*e.out = &c
	}
	return out, nil
}

// relationFilters sets the filters on the relations of a user on out.
func relationFilters(out *user.Filter, f gen.AdminUserFilter) error {
	var err error
	if r := f.Domain; r != nil {
		if out.Domain, err = relationOf(modes[gen.DomainFilter](*r), domainFilter); err != nil {
			return err
		}
	}
	if r := f.Projects; r != nil {
		if out.Projects, err = relationOf(modes[gen.ProjectFilter](*r), projectFilter); err != nil {
			return err
		}
	}
	if r := f.Roles; r != nil {
		if out.Roles, err = relationOf(modes[gen.RoleUserFilter](*r), func(v gen.RoleUserFilter) (user.RoleFilter, error) {
			return user.RoleFilter{
				RoleID: restfilter.UUID((*restfilter.UUIDInput)(v.RoleId)), UserID: restfilter.UUID((*restfilter.UUIDInput)(v.UserId)),
				GrantedBy: restfilter.UUID((*restfilter.UUIDInput)(v.GrantedBy)), GrantedAt: restfilter.DateTime((*restfilter.DateTimeInput)(v.GrantedAt)),
			}, nil
		}); err != nil {
			return err
		}
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	return nil
}

// domainFilter converts the filter of the domain of a user.
func domainFilter(v gen.DomainFilter) (user.DomainFilter, error) {
	out := user.DomainFilter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(v.Id)), Name: restfilter.String((*restfilter.StringInput)(v.Name)),
		Description: restfilter.String((*restfilter.StringInput)(v.Description)),
		CreatedAt:   restfilter.DateTime((*restfilter.DateTimeInput)(v.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(v.UpdatedAt)),
	}
	var err error
	if out.State, err = restfilter.EnumFilter[gen.DomainState, lifecycle.State](userapi.InvalidFilter, (*restfilter.EnumInput[gen.DomainState])(v.State)); err != nil {
		return out, err
	}
	out.DesiredState, err = restfilter.EnumFilter[gen.DomainDesiredState, lifecycle.DesiredState](userapi.InvalidFilter, (*restfilter.EnumInput[gen.DomainDesiredState])(v.DesiredState))
	return out, err
}

// projectFilter converts the filter of a project of a user. The type is the string of the
// project type, with a dash where the enum value has an underscore.
func projectFilter(v gen.ProjectFilter) (user.ProjectFilter, error) {
	out := user.ProjectFilter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(v.Id)), Name: restfilter.String((*restfilter.StringInput)(v.Name)),
		Description: restfilter.String((*restfilter.StringInput)(v.Description)), IntegrationName: restfilter.String((*restfilter.StringInput)(v.IntegrationName)),
		DomainID:         restfilter.UUID((*restfilter.UUIDInput)(v.DomainId)),
		ResourcePolicyID: restfilter.UUID((*restfilter.UUIDInput)(v.ResourcePolicyId)), StoragePolicyID: restfilter.UUID((*restfilter.UUIDInput)(v.StoragePolicyId)),
		StorageProfileID: restfilter.UUID((*restfilter.UUIDInput)(v.StorageProfileId)), SessionProfileID: restfilter.UUID((*restfilter.UUIDInput)(v.SessionProfileId)),
		CreatorID: restfilter.UUID((*restfilter.UUIDInput)(v.CreatorId)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(v.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(v.UpdatedAt)),
	}
	var err error
	if out.Type, err = restfilter.EnumFilter[gen.ProjectType, string](userapi.InvalidFilter, (*restfilter.EnumInput[gen.ProjectType])(v.Type)); err != nil {
		return out, err
	}
	dashKinds(out.Type)
	if out.State, err = restfilter.EnumFilter[gen.ProjectState, lifecycle.State](userapi.InvalidFilter, (*restfilter.EnumInput[gen.ProjectState])(v.State)); err != nil {
		return out, err
	}
	out.DesiredState, err = restfilter.EnumFilter[gen.ProjectDesiredState, lifecycle.DesiredState](userapi.InvalidFilter, (*restfilter.EnumInput[gen.ProjectDesiredState])(v.DesiredState))
	return out, err
}

// dashKinds changes the model_store of the enum to the model-store of the project type.
func dashKinds(f *query.EnumFilter[string]) {
	if f == nil {
		return
	}
	fix := func(k string) string { return strings.ReplaceAll(k, "_", "-") }
	if f.Equals != nil {
		v := fix(*f.Equals)
		f.Equals = &v
	}
	if f.NotEquals != nil {
		v := fix(*f.NotEquals)
		f.NotEquals = &v
	}
	for i := range f.In {
		f.In[i] = fix(f.In[i])
	}
	for i := range f.NotIn {
		f.NotIn[i] = fix(f.NotIn[i])
	}
}

func labelRelationInput(f gen.EntityLabelRelationFilter) *restfilter.LabelRelationInput {
	label := func(l *gen.EntityLabelFilter) *restfilter.LabelInput {
		if l == nil {
			return nil
		}
		return &restfilter.LabelInput{
			CreatedAt: (*restfilter.DateTimeInput)(l.CreatedAt), EntityID: (*restfilter.UUIDInput)(l.EntityId), EntityType: (*restfilter.StringInput)(l.EntityType),
			ID: (*restfilter.UUIDInput)(l.Id), Key: (*restfilter.StringInput)(l.Key), UpdatedAt: (*restfilter.DateTimeInput)(l.UpdatedAt), Value: (*restfilter.StringInput)(l.Value),
		}
	}
	return &restfilter.LabelRelationInput{Every: label(f.Every), Exists: f.Exists, None: label(f.None), Some: label(f.Some)}
}
