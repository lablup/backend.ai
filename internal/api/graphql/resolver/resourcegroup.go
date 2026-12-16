package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// resourceGroupResolvers is the part of the Resolver the ResourceGroup resolvers read: its Ops
// fields and, in addNodeLoaders, its node loaders.
type resourceGroupResolvers struct {
	// ResourceGroups runs the operations of the resource group.
	ResourceGroups resourcegroupapi.Ops
	// ResourceGroupDomains, ResourceGroupProjects, ResourceGroupUsers and
	// ResourceGroupStorageVolumes run the operations of the relations of a resource group.
	ResourceGroupDomains        resourcegroupapi.RelationOps[entity.DomainKind]
	ResourceGroupProjects       resourcegroupapi.RelationOps[entity.ProjectKind]
	ResourceGroupUsers          resourcegroupapi.RelationOps[entity.UserKind]
	ResourceGroupStorageVolumes resourcegroupapi.StorageVolumeOps
	// DomainAssignments, ProjectAssignments and UserAssignments replace the resource policy and
	// session profile assignments of a scope.
	DomainAssignments  resourcegroupapi.AssignmentOps[entity.DomainKind]
	ProjectAssignments resourcegroupapi.AssignmentOps[entity.ProjectKind]
	UserAssignments    resourcegroupapi.AssignmentOps[entity.UserKind]
}

// UseResourceGroups sets the operations of the resource group, its relations and its
// assignments.
func (r *Resolver) UseResourceGroups(s resourcegroupapi.Stores) {
	r.ResourceGroups = s.ResourceGroups
	r.ResourceGroupDomains = s.Domains
	r.ResourceGroupProjects = s.Projects
	r.ResourceGroupUsers = s.Users
	r.ResourceGroupStorageVolumes = s.StorageVolumes
	r.DomainAssignments = s.DomainAssignments
	r.ProjectAssignments = s.ProjectAssignments
	r.UserAssignments = s.UserAssignments
}

func (*resourceGroupResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[resourceGroupTypeName] = dataloadgen.NewLoader(r.resourceGroupNodes, opts...)
	nodes[domainResourceGroupTypeName] = dataloadgen.NewLoader(r.domainResourceGroupNodes, opts...)
	nodes[projectResourceGroupTypeName] = dataloadgen.NewLoader(r.projectResourceGroupNodes, opts...)
	nodes[userResourceGroupTypeName] = dataloadgen.NewLoader(r.userResourceGroupNodes, opts...)
	nodes[resourceGroupStorageVolumeTypeName] = dataloadgen.NewLoader(r.resourceGroupStorageVolumeNodes, opts...)
}
