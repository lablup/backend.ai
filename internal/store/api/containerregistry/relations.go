package registrystore

import (
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// namespaceChildCond is the condition of a matching mode on the namespaces. A mode with no
// condition is invalid.
func namespaceChildCond(f containerregistry.NamespaceFilter) search.Cond {
	if f.IsEmpty() {
		return search.Invalid("some, every and none of a relation filter need at least one condition")
	}
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ContainerRegistryNamespacesID, *f.EntityID))
	}
	if f.RegistryID != nil {
		cs = append(cs, uuidCond(schema.ContainerRegistryNamespacesRegistryID, *f.RegistryID))
	}
	if f.Namespace != nil {
		cs = append(cs, search.Match(schema.ContainerRegistryNamespacesNamespace, *f.Namespace))
	}
	if f.HasWebhookSecret != nil {
		has := search.Not(search.IsNull(schema.ContainerRegistryNamespacesWebhookSecretHash))
		if !*f.HasWebhookSecret {
			has = search.IsNull(schema.ContainerRegistryNamespacesWebhookSecretHash)
		}
		cs = append(cs, has)
	}
	if f.IsGlobal != nil {
		cs = append(cs, search.Eq(schema.ContainerRegistryNamespacesIsGlobal, *f.IsGlobal))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ContainerRegistryNamespacesState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.ContainerRegistryNamespacesDesiredState, f.DesiredState, true))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ContainerRegistryNamespacesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ContainerRegistryNamespacesUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

// namespaceReady limits the namespaces of a filter that names no state to the ready ones.
func namespaceReady(f containerregistry.NamespaceFilter) search.Cond {
	if f.State != nil {
		return search.Cond{}
	}
	return search.Eq(schema.ContainerRegistryNamespacesState, string(lifecycle.StateReady))
}

// namespaceRelationCond turns the condition of a server search on its namespaces into a
// condition on the server: some is an Exists, none its negation, every the negation of an
// Exists of the namespaces that do not match, so a server with no namespace satisfies it, and
// exists tells whether there is a namespace at all.
func namespaceRelationCond(r containerregistry.NamespaceRelationFilter) search.Cond {
	join := schema.ContainerRegistryNamespacesRegistryID
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, search.And(namespaceChildCond(*r.Some), namespaceReady(*r.Some))))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, search.And(namespaceChildCond(*r.None), namespaceReady(*r.None)))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.And(search.Not(namespaceChildCond(*r.Every)), namespaceReady(*r.Every)))))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.Eq(schema.ContainerRegistryNamespacesState, string(lifecycle.StateReady)))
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
