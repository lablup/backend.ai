package permission

import (
	"slices"
	"sort"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The permission types that only carry the bit READ and are not entity types.
const (
	SessionMetric = "session_metric"
	AgentMetric   = "agent_metric"
)

// entityTypes are the entity types a permission may name, with every operation.
func entityTypes() []entity.Type {
	return []entity.Type{
		"agent", "app_config_allow_list", "app_config_definition", "app_config_fragment", "artifact_registry",
		"artifact_storage", "artifact", "audit_log", "auto_generated_file", "client_ip_masking_policy",
		"container_registry_namespace", "container_registry", "credential", "deployment_preset", "deployment",
		"domain", "entity_label", "entity_share", "error_log", "idle_checker", "image", "kernel_group",
		"login_client_type", "metric_preset_category", "metric_preset", "model_card", "network",
		"notification_channel", "notification_rule", "project", "resource_group", "resource_policy",
		"resource_preset", "resource_slot_type", "retention_policy", "role_preset", "role",
		"runtime_variant_preset", "runtime_variant", "scheduling_profile", "session_group", "session_profile",
		"session_template", "session", "storage_backend", "storage_group", "storage_namespace", "storage_policy",
		"storage_profile", "storage_volume", "system_session_environ", "user", "vfolder_auto_mount", "vfolder",
	}
}

// Bits are the five operations a permission can give, in the order of the bits.
func Bits() []rbac.Permission {
	return []rbac.Permission{
		rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionCreate,
		rbac.PermissionSoftDelete, rbac.PermissionHardDelete,
	}
}

// EntityTypes returns the entity types a label or a share may name, sorted.
func EntityTypes() []string {
	types := entityTypes()
	out := make([]string, len(types))
	for i, t := range types {
		out[i] = string(t)
	}
	sort.Strings(out)
	return out
}

// PermissionTypes returns the types a permission may name: the entity types and the two metric
// types, sorted.
func PermissionTypes() []string {
	out := append(EntityTypes(), SessionMetric, AgentMetric)
	sort.Strings(out)
	return out
}

// Allowed reports whether the matrix has the pair of an entity type and an operation: an
// entity type has every operation, and a metric type has READ.
func Allowed(entityType string, bit rbac.Permission) bool {
	switch entityType {
	case SessionMetric, AgentMetric:
		return bit == rbac.PermissionRead
	}
	return slices.Contains(entityTypes(), entity.Type(entityType)) && slices.Contains(Bits(), bit)
}

// Known reports whether a permission may name the entity type.
func Known(entityType string) bool { return slices.Contains(PermissionTypes(), entityType) }

// ScopeTypes are the types of the scope a role is owned by.
func ScopeTypes() []entity.Type {
	return []entity.Type{entity.DomainKind{}.Type(), entity.ProjectKind{}.Type(), entity.UserKind{}.Type()}
}
