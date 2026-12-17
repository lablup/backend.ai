package resourcepoliciesrest

import (
	"strings"

	"github.com/lablup/backend.ai/internal/api/resourcepolicyapi"
	"github.com/lablup/backend.ai/internal/api/rest/resourcepolicies/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
)

// relationFilters converts the filters on the users, projects and domains that use a policy
// onto out.
func relationFilters(out *resourcepolicy.Filter, users *gen.UserRelationFilter, projects *gen.ProjectRelationFilter, domains *gen.DomainRelationFilter) error {
	var err error
	if users != nil {
		out.Users = &query.Relation[resourcepolicy.UserFilter]{Exists: users.Exists}
		if out.Users.Some, err = relationMode(users.Some, userFilter); err != nil {
			return err
		}
		if out.Users.Every, err = relationMode(users.Every, userFilter); err != nil {
			return err
		}
		if out.Users.None, err = relationMode(users.None, userFilter); err != nil {
			return err
		}
	}
	if projects != nil {
		out.Projects = &query.Relation[resourcepolicy.ProjectFilter]{Exists: projects.Exists}
		if out.Projects.Some, err = relationMode(projects.Some, projectFilter); err != nil {
			return err
		}
		if out.Projects.Every, err = relationMode(projects.Every, projectFilter); err != nil {
			return err
		}
		if out.Projects.None, err = relationMode(projects.None, projectFilter); err != nil {
			return err
		}
	}
	if domains != nil {
		out.Domains = &query.Relation[resourcepolicy.DomainFilter]{Exists: domains.Exists}
		if out.Domains.Some, err = relationMode(domains.Some, domainFilter); err != nil {
			return err
		}
		if out.Domains.Every, err = relationMode(domains.Every, domainFilter); err != nil {
			return err
		}
		if out.Domains.None, err = relationMode(domains.None, domainFilter); err != nil {
			return err
		}
	}
	return nil
}

// relationMode converts the filter of one mode of a relation filter; a nil filter is nil.
func relationMode[G, D any](f *G, conv func(G) (D, error)) (*D, error) {
	if f == nil {
		return nil, nil
	}
	out, err := conv(*f)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// userFilter converts the filter of the users of a policy. The container account and the TOTP
// state have no counterpart in user.Filter, so a request that sets one is rejected.
func userFilter(f gen.UserFilter) (resourcepolicy.UserFilter, error) {
	if f.ContainerUid != nil || f.ContainerMainGid != nil || f.TotpActivated != nil || f.TotpActivatedAt != nil || f.NeedPasswordChange != nil {
		return resourcepolicy.UserFilter{}, resourcepolicyapi.InvalidFilter("the filters on the container account, the TOTP state and needPasswordChange of a user are not supported")
	}
	var out resourcepolicy.UserFilter
	var err error
	out.Username, out.Email = restfilter.String((*restfilter.StringInput)(f.Username)), restfilter.String((*restfilter.StringInput)(f.Email))
	out.FullName, out.Description = restfilter.String((*restfilter.StringInput)(f.FullName)), restfilter.String((*restfilter.StringInput)(f.Description))
	out.IntegrationName = restfilter.String((*restfilter.StringInput)(f.IntegrationName))
	out.EntityID, out.DomainID = restfilter.UUID((*restfilter.UUIDInput)(f.Id)), restfilter.UUID((*restfilter.UUIDInput)(f.DomainId))
	out.ResourcePolicyID, out.StoragePolicyID = restfilter.UUID((*restfilter.UUIDInput)(f.ResourcePolicyId)), restfilter.UUID((*restfilter.UUIDInput)(f.StoragePolicyId))
	out.StorageProfileID, out.SessionProfileID = restfilter.UUID((*restfilter.UUIDInput)(f.StorageProfileId)), restfilter.UUID((*restfilter.UUIDInput)(f.SessionProfileId))
	out.IsActive, out.EmailVerified = f.IsActive, f.EmailVerified
	if out.Role, err = restfilter.EnumFilter[gen.UserRole, resourcepolicy.UserRole](resourcepolicyapi.InvalidFilter, (*restfilter.EnumInput[gen.UserRole])(f.Role)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.UserState, lifecycle.State](resourcepolicyapi.InvalidFilter, (*restfilter.EnumInput[gen.UserState])(f.State)); err != nil {
		return out, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.UserDesiredState, lifecycle.DesiredState](resourcepolicyapi.InvalidFilter, (*restfilter.EnumInput[gen.UserDesiredState])(f.DesiredState)); err != nil {
		return out, err
	}
	out.CreatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt))
	out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	return out, nil
}

// projectFilter converts the filter of the projects of a policy.
func projectFilter(f gen.ProjectFilter) (resourcepolicy.ProjectFilter, error) {
	var out resourcepolicy.ProjectFilter
	var err error
	out.Name, out.Description = restfilter.String((*restfilter.StringInput)(f.Name)), restfilter.String((*restfilter.StringInput)(f.Description))
	out.IntegrationName = restfilter.String((*restfilter.StringInput)(f.IntegrationName))
	out.EntityID, out.DomainID = restfilter.UUID((*restfilter.UUIDInput)(f.Id)), restfilter.UUID((*restfilter.UUIDInput)(f.DomainId))
	out.CreatorID = restfilter.UUID((*restfilter.UUIDInput)(f.CreatorId))
	out.ResourcePolicyID, out.StoragePolicyID = restfilter.UUID((*restfilter.UUIDInput)(f.ResourcePolicyId)), restfilter.UUID((*restfilter.UUIDInput)(f.StoragePolicyId))
	out.StorageProfileID, out.SessionProfileID = restfilter.UUID((*restfilter.UUIDInput)(f.StorageProfileId)), restfilter.UUID((*restfilter.UUIDInput)(f.SessionProfileId))
	if out.Type, err = restfilter.EnumFilter[gen.ProjectType, resourcepolicy.ProjectKind](resourcepolicyapi.InvalidFilter, (*restfilter.EnumInput[gen.ProjectType])(f.Type)); err != nil {
		return out, err
	}
	kindNames(out.Type)
	if out.State, err = restfilter.EnumFilter[gen.ProjectState, lifecycle.State](resourcepolicyapi.InvalidFilter, (*restfilter.EnumInput[gen.ProjectState])(f.State)); err != nil {
		return out, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.ProjectDesiredState, lifecycle.DesiredState](resourcepolicyapi.InvalidFilter, (*restfilter.EnumInput[gen.ProjectDesiredState])(f.DesiredState)); err != nil {
		return out, err
	}
	out.CreatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt))
	out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	return out, nil
}

// kindNames changes the model_store of the enum to the model-store of resourcepolicy.ProjectKind.
func kindNames(f *query.EnumFilter[resourcepolicy.ProjectKind]) {
	if f == nil {
		return
	}
	fix := func(k resourcepolicy.ProjectKind) resourcepolicy.ProjectKind {
		return resourcepolicy.ProjectKind(strings.ReplaceAll(string(k), "_", "-"))
	}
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

// domainFilter converts the filter of the domains of a policy.
func domainFilter(f gen.DomainFilter) (resourcepolicy.DomainFilter, error) {
	var out resourcepolicy.DomainFilter
	var err error
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.Description = restfilter.String((*restfilter.StringInput)(f.Description))
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	if out.State, err = restfilter.EnumFilter[gen.DomainState, lifecycle.State](resourcepolicyapi.InvalidFilter, (*restfilter.EnumInput[gen.DomainState])(f.State)); err != nil {
		return out, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.DomainDesiredState, lifecycle.DesiredState](resourcepolicyapi.InvalidFilter, (*restfilter.EnumInput[gen.DomainDesiredState])(f.DesiredState)); err != nil {
		return out, err
	}
	out.CreatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt))
	out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	return out, nil
}
