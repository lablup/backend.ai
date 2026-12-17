package projectsrest

import (
	"github.com/lablup/backend.ai/internal/api/projectapi"
	"github.com/lablup/backend.ai/internal/api/rest/projects/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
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

// relationFilters sets the filters on the relations of a project on out.
func relationFilters(out *project.Filter, f gen.AdminProjectFilter) error {
	var err error
	if r := f.Domain; r != nil {
		if out.Domain, err = relationOf(modes[gen.DomainFilter](*r), domainFilter); err != nil {
			return err
		}
	}
	if r := f.Users; r != nil {
		if out.Users, err = relationOf(modes[gen.UserFilter](*r), userFilter); err != nil {
			return err
		}
	}
	if r := f.ContainerRegistries; r != nil {
		if out.ContainerRegistries, err = relationOf(modes[gen.ProjectContainerRegistryFilter](*r), func(v gen.ProjectContainerRegistryFilter) (project.RegistryFilter, error) {
			return project.RegistryFilter{
				ProjectID: restfilter.UUID((*restfilter.UUIDInput)(v.ProjectId)), NamespaceID: restfilter.UUID((*restfilter.UUIDInput)(v.NamespaceId)),
				IsDefault: v.IsDefault,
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

// domainFilter converts the filter of the domain of a project.
func domainFilter(v gen.DomainFilter) (project.DomainFilter, error) {
	out := project.DomainFilter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(v.Id)), Name: restfilter.String((*restfilter.StringInput)(v.Name)),
		Description: restfilter.String((*restfilter.StringInput)(v.Description)),
		CreatedAt:   restfilter.DateTime((*restfilter.DateTimeInput)(v.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(v.UpdatedAt)),
	}
	var err error
	if out.State, err = restfilter.EnumFilter[gen.DomainState, lifecycle.State](projectapi.InvalidFilter, (*restfilter.EnumInput[gen.DomainState])(v.State)); err != nil {
		return out, err
	}
	out.DesiredState, err = restfilter.EnumFilter[gen.DomainDesiredState, lifecycle.DesiredState](projectapi.InvalidFilter, (*restfilter.EnumInput[gen.DomainDesiredState])(v.DesiredState))
	return out, err
}

// userFilter converts the filter of a user of a project.
func userFilter(v gen.UserFilter) (project.UserFilter, error) {
	out := project.UserFilter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(v.Id)), Username: restfilter.String((*restfilter.StringInput)(v.Username)),
		Email: restfilter.String((*restfilter.StringInput)(v.Email)), FullName: restfilter.String((*restfilter.StringInput)(v.FullName)),
		Description: restfilter.String((*restfilter.StringInput)(v.Description)), IntegrationName: restfilter.String((*restfilter.StringInput)(v.IntegrationName)),
		DomainID:         restfilter.UUID((*restfilter.UUIDInput)(v.DomainId)),
		ResourcePolicyID: restfilter.UUID((*restfilter.UUIDInput)(v.ResourcePolicyId)), StoragePolicyID: restfilter.UUID((*restfilter.UUIDInput)(v.StoragePolicyId)),
		StorageProfileID: restfilter.UUID((*restfilter.UUIDInput)(v.StorageProfileId)), SessionProfileID: restfilter.UUID((*restfilter.UUIDInput)(v.SessionProfileId)),
		IsActive: v.IsActive, EmailVerified: v.EmailVerified, NeedPasswordChange: v.NeedPasswordChange, TOTPActivated: v.TotpActivated,
		TOTPActivatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(v.TotpActivatedAt)),
		ContainerUID:    restfilter.Int((*restfilter.IntInput)(v.ContainerUid)), ContainerMainGid: restfilter.Int((*restfilter.IntInput)(v.ContainerMainGid)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(v.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(v.UpdatedAt)),
	}
	var err error
	if out.Role, err = restfilter.EnumFilter[gen.UserRole, string](projectapi.InvalidFilter, (*restfilter.EnumInput[gen.UserRole])(v.Role)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.UserState, lifecycle.State](projectapi.InvalidFilter, (*restfilter.EnumInput[gen.UserState])(v.State)); err != nil {
		return out, err
	}
	out.DesiredState, err = restfilter.EnumFilter[gen.UserDesiredState, lifecycle.DesiredState](projectapi.InvalidFilter, (*restfilter.EnumInput[gen.UserDesiredState])(v.DesiredState))
	return out, err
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
