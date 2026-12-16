package registrynamespace

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ProjectRelation is one project and one container registry namespace, the two ends of a
// relation, and whether the namespace is the default one of the project. A project has at most
// one default.
type ProjectRelation struct {
	ProjectID   entity.ProjectID
	NamespaceID entity.ContainerRegistryNamespaceID
	IsDefault   bool
}

// ProjectType is the entity type of the project, the first end of the relation.
func ProjectType() entity.Type { return entity.ProjectKind{}.Type() }

// Ends are the two entities the permission is asked of for a pair: the project and the namespace.
func (r ProjectRelation) Ends() [2]entity.RuntimeID {
	return [2]entity.RuntimeID{r.ProjectID.Runtime(), r.NamespaceID.Runtime()}
}

// ProjectPair is the pair that names a relation, with no value.
func (r ProjectRelation) ProjectPair() ProjectRelation {
	return ProjectRelation{ProjectID: r.ProjectID, NamespaceID: r.NamespaceID}
}

// ValidateProjectRelations checks the pairs of a partial bulk link or unlink: at least one, at
// most MaxBulkItems, each pair once whatever its default. code is the operation of the error.
func ValidateProjectRelations(code errcode.Operation, items []ProjectRelation) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(ProjectType(), code, errcode.InvalidInput).WithMsg(msg)
	}
	if len(items) == 0 {
		return invalid("at least one relation is needed")
	}
	if len(items) > MaxBulkItems {
		return invalid(fmt.Sprintf("%d relations, over the limit %d", len(items), MaxBulkItems))
	}
	seen := make(map[ProjectRelation]struct{}, len(items))
	for _, item := range items {
		pair := item.ProjectPair()
		if _, ok := seen[pair]; ok {
			return invalid(fmt.Sprintf("project %s and container registry namespace %s are named twice", item.ProjectID, item.NamespaceID))
		}
		seen[pair] = struct{}{}
	}
	return nil
}

// CheckProjectLinkable returns a conflict for a project whose purge is requested or under way.
func CheckProjectLinkable(code errcode.Operation, state lifecycle.State, desired lifecycle.DesiredState) error {
	if desired == lifecycle.DesiredPurged || state == lifecycle.StatePurging {
		return errcode.NewEntity(ProjectType(), code, errcode.Conflict).WithMsg("the purge of the project is requested or under way")
	}
	return nil
}

// CheckNamespaceLinkable returns a conflict for a namespace whose purge is requested or under way.
func CheckNamespaceLinkable(code errcode.Operation, state lifecycle.State, desired lifecycle.DesiredState) error {
	if desired == lifecycle.DesiredPurged || state == lifecycle.StatePurging {
		return errcode.NewEntity(ProjectType(), code, errcode.Conflict).WithMsg("the purge of the container registry namespace is requested or under way")
	}
	return nil
}

// DefaultTaken is the conflict of a request that makes a namespace the default of a project
// that has another default.
func DefaultTaken(code errcode.Operation) error {
	return errcode.NewEntity(ProjectType(), code, errcode.Conflict).WithMsg("the project has another default container registry namespace")
}

// RelatedAlready is the conflict of a link of a pair that is related.
func RelatedAlready(code errcode.Operation) error {
	return errcode.NewEntity(ProjectType(), code, errcode.Conflict).WithMsg("the container registry namespace is related to the project already")
}

// NotRelated is the miss of a pair that is not related.
func NotRelated(code errcode.Operation) error {
	return errcode.NewEntity(ProjectType(), code, errcode.NotFound).WithMsg("the container registry namespace is not related to the project")
}

// ProjectNotFound is the miss of a project that does not exist.
func ProjectNotFound(code errcode.Operation, id entity.ProjectID) error {
	return errcode.NewEntity(ProjectType(), code, errcode.NotFound).WithMsg(fmt.Sprintf("project %s does not exist", id))
}

// NamespaceNotFound is the miss of a namespace that does not exist.
func NamespaceNotFound(code errcode.Operation, id entity.ContainerRegistryNamespaceID) error {
	return errcode.NewEntity(ProjectType(), code, errcode.NotFound).WithMsg(fmt.Sprintf("container registry namespace %s does not exist", id))
}

// ProjectFilter is the filter of the relations of projects and namespaces. The conditions that
// are set apply together, and And, Or and Not nest filters. The lists under a project or a
// namespace set no And, Or or Not.
type ProjectFilter struct {
	ProjectID   *query.UUIDFilter
	NamespaceID *query.UUIDFilter
	IsDefault   *bool

	And []ProjectFilter
	Or  []ProjectFilter
	Not []ProjectFilter
}

// ProjectSearchInput is the input of the search of the relations of every project.
type ProjectSearchInput struct {
	Filter ProjectFilter
	Page   query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in ProjectSearchInput) OffsetPage() query.Page { return in.Page }

// ProjectListInput is the input of the list of the relations under several projects. Each
// project has its own page: Filter, Page and Skip apply to each of them.
type ProjectListInput struct {
	Projects []entity.ProjectID
	Filter   ProjectFilter
	Page     query.Page
	Skip     query.Skip
}

// ProjectList is the page of the relations under one project.
type ProjectList struct {
	ProjectID entity.ProjectID
	Page      query.Result[ProjectRelation]
}

// NamespaceProjectListInput is the input of the list of the relations under several namespaces.
type NamespaceProjectListInput struct {
	Namespaces []entity.ContainerRegistryNamespaceID
	Filter     ProjectFilter
	Page       query.Page
	Skip       query.Skip
}

// NamespaceProjectList is the page of the relations under one namespace.
type NamespaceProjectList struct {
	NamespaceID entity.ContainerRegistryNamespaceID
	Page        query.Result[ProjectRelation]
}

func projectOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: ProjectType(), Permission: p, ActionName: action, CodeOperation: code}
}

// LinkProjectOperation is the link of one project and one namespace. The permission is asked
// of both ends.
func LinkProjectOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: projectOperation(rbac.PermissionCreate, "link_project_container_registry", errcode.Create)}
}

// UnlinkProjectOperation is the unlink of one project and one namespace, a purge of the
// relation row. It is the permission of a soft delete.
func UnlinkProjectOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: projectOperation(rbac.PermissionSoftDelete, "unlink_project_container_registry", errcode.Purge)}
}

// UpdateProjectOperation is the change of the default of one relation. The permission is asked
// of both ends.
func UpdateProjectOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: projectOperation(rbac.PermissionUpdate, "update_project_container_registry", errcode.Update)}
}

// BulkGetProjectsOperation is the read of the relations of several pairs, which the `node` of
// a relation asks.
func BulkGetProjectsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: projectOperation(rbac.PermissionRead, "bulk_get_project_container_registries", errcode.Read)}
}

// PartialBulkLinkProjectsOperation is the partial bulk link of projects and namespaces.
func PartialBulkLinkProjectsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: projectOperation(rbac.PermissionCreate, "partial_bulk_link_project_container_registries", errcode.Create)}
}

// PartialBulkUnlinkProjectsOperation is the partial bulk unlink of projects and namespaces.
func PartialBulkUnlinkProjectsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: projectOperation(rbac.PermissionSoftDelete, "partial_bulk_unlink_project_container_registries", errcode.Purge)}
}

// SearchProjectsOperation is the global search of the relations of projects and namespaces.
func SearchProjectsOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: projectOperation(rbac.PermissionRead, "search_project_container_registries", errcode.Search)}
}

// ListProjectRegistriesOperation is the list of the relations under several projects. The
// permission is asked of each project and of the namespace of each relation.
func ListProjectRegistriesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: projectOperation(rbac.PermissionRead, "list_project_container_registries", errcode.Search)}
}

// ListNamespaceProjectsOperation is the list of the relations under several namespaces. The
// permission is asked of each namespace and of the project of each relation.
func ListNamespaceProjectsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_container_registry_namespace_projects", errcode.Search)}
}
