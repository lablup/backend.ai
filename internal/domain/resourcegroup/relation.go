package resourcegroup

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ScopeKind is the kind of an entity that may use a resource group: a domain, a project or a
// user.
type ScopeKind interface {
	entity.Kind
	entity.DomainKind | entity.ProjectKind | entity.UserKind
}

// Relation is one scope (a domain, a project or a user) and one resource group, the two ends
// of a relation that lets the scope use the resource group.
type Relation[K ScopeKind] struct {
	ScopeID         entity.ID[K]
	ResourceGroupID entity.ResourceGroupID
}

// The relations of a resource group with a domain, a project and a user.
type (
	// DomainRelation is a relation of a resource group and a domain.
	DomainRelation = Relation[entity.DomainKind]
	// ProjectRelation is a relation of a resource group and a project.
	ProjectRelation = Relation[entity.ProjectKind]
	// UserRelation is a relation of a resource group and a user.
	UserRelation = Relation[entity.UserKind]
)

// Ends are the two entities the permission is asked of for a pair: the scope and the resource
// group.
func (r Relation[K]) Ends() [2]entity.RuntimeID {
	return [2]entity.RuntimeID{r.ScopeID.Runtime(), r.ResourceGroupID.Runtime()}
}

// ScopeType is the entity type of the scope of the relations of kind K.
func ScopeType[K ScopeKind]() entity.Type {
	var k K
	return k.Type()
}

// ValidateRelations checks the pairs of a partial bulk link or unlink: at least one, at most
// MaxBulkItems, each pair once. code is the operation of the error.
func ValidateRelations[K ScopeKind](code errcode.Operation, items []Relation[K]) error {
	switch {
	case len(items) == 0:
		return invalid(code, "at least one relation is needed")
	case len(items) > MaxBulkItems:
		return invalid(code, fmt.Sprintf("%d relations, over the limit %d", len(items), MaxBulkItems))
	}
	seen := make(map[Relation[K]]struct{}, len(items))
	for _, item := range items {
		if _, ok := seen[item]; ok {
			return invalid(code, fmt.Sprintf("%s %s and resource group %s are named twice", ScopeType[K](), item.ScopeID, item.ResourceGroupID))
		}
		seen[item] = struct{}{}
	}
	return nil
}

// RelationFilter is the filter of the relations of a scope kind and resource groups. The
// conditions that are set apply together, and And, Or and Not nest filters. The list under a
// resource group sets no And, Or or Not.
type RelationFilter[K ScopeKind] struct {
	ScopeID         *query.UUIDFilter
	ResourceGroupID *query.UUIDFilter

	And []RelationFilter[K]
	Or  []RelationFilter[K]
	Not []RelationFilter[K]
}

// RelationSearchInput is the input of the search of the relations of every resource group.
type RelationSearchInput[K ScopeKind] struct {
	Filter RelationFilter[K]
	Page   query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in RelationSearchInput[K]) OffsetPage() query.Page { return in.Page }

// RelationListInput is the input of the list of the relations under several resource groups.
// Each resource group has its own page: Filter, Page and Skip apply to each of them.
type RelationListInput[K ScopeKind] struct {
	ResourceGroups []entity.ResourceGroupID
	Filter         RelationFilter[K]
	Page           query.Page
	Skip           query.Skip
}

// RelationList is the page of the relations under one resource group.
type RelationList[K ScopeKind] struct {
	ResourceGroupID entity.ResourceGroupID
	Page            query.Result[Relation[K]]
}

func relationOperation[K ScopeKind](p rbac.Permission, verb, plural string, code errcode.Operation) rbac.Operation {
	name := string(ScopeType[K]())
	if plural != "" {
		return operation(p, verb+"_"+name+"_"+plural, code)
	}
	return operation(p, verb+"_"+name+"_resource_group", code)
}

// LinkOperation is the link of one scope and one resource group. The permission is asked of
// both ends.
func LinkOperation[K ScopeKind]() rbac.RelationOp {
	return rbac.RelationOp{Operation: relationOperation[K](rbac.PermissionCreate, "link", "", errcode.Create)}
}

// UnlinkOperation is the unlink of one scope and one resource group, a purge of the relation
// row. The permission is asked of both ends, and it is the permission of a soft delete.
func UnlinkOperation[K ScopeKind]() rbac.RelationOp {
	return rbac.RelationOp{Operation: relationOperation[K](rbac.PermissionSoftDelete, "unlink", "", errcode.Purge)}
}

// BulkGetRelationsOperation is the read of the relations of several pairs, which the `node` of
// a relation asks. The permission is asked of both ends of each pair.
func BulkGetRelationsOperation[K ScopeKind]() rbac.BulkOp {
	return rbac.BulkOp{Operation: relationOperation[K](rbac.PermissionRead, "bulk_get", "resource_groups", errcode.Read)}
}

// PartialBulkLinkOperation is the partial bulk link. The permission is asked of the scope and
// of the resource group of each pair.
func PartialBulkLinkOperation[K ScopeKind]() rbac.BulkOp {
	return rbac.BulkOp{Operation: relationOperation[K](rbac.PermissionCreate, "partial_bulk_link", "resource_groups", errcode.Create)}
}

// PartialBulkUnlinkOperation is the partial bulk unlink, a purge of the relation rows. The
// permission is asked of the scope and of the resource group of each pair, and it is the
// permission of a soft delete.
func PartialBulkUnlinkOperation[K ScopeKind]() rbac.BulkOp {
	return rbac.BulkOp{Operation: relationOperation[K](rbac.PermissionSoftDelete, "partial_bulk_unlink", "resource_groups", errcode.Purge)}
}

// SearchRelationsOperation is the global search of the relations.
func SearchRelationsOperation[K ScopeKind]() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: relationOperation[K](rbac.PermissionRead, "search", "resource_groups", errcode.Search)}
}

// ListRelationsOperation is the list of the relations under several resource groups. The
// permission is asked of each resource group and of the scope of each relation.
func ListRelationsOperation[K ScopeKind]() rbac.BulkOp {
	return rbac.BulkOp{Operation: relationOperation[K](rbac.PermissionRead, "list", "resource_groups", errcode.Search)}
}

// NotRelated is the miss of a pair that is not related.
func NotRelated(code errcode.Operation, scope entity.Type) error {
	return errcode.NewEntity(Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("the resource group is not related to the %s", scope))
}

// RelatedAlready is the conflict of a link of a pair that is related.
func RelatedAlready(code errcode.Operation, scope entity.Type) error {
	return errcode.NewEntity(Type(), code, errcode.Conflict).WithMsg(fmt.Sprintf("the resource group is related to the %s already", scope))
}
