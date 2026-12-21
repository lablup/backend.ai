package permission

import (
	"slices"
	"sort"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The permission types that carry only the bit READ and are neither entity kinds nor fields.
const (
	SessionMetric = "session_metric"
	AgentMetric   = "agent_metric"
)

// entityTypes are the entity kinds declared in the entity package that a label or a share may
// name: every kind but `storage_backend_type`. A field kind is not in the list.
func entityTypes() []entity.Type {
	return []entity.Type{
		"agent", "app_config_allow_list", "app_config_definition", "app_config_fragment", "artifact_registry",
		"artifact_storage", "artifact", "auth_provider", "auto_generated_file", "client_ip_masking_policy",
		"container_registry_namespace", "container_registry", "credential", "deployment_preset", "deployment",
		"domain", "entity_share", "execution_environment", "idle_checker", "image",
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

// EntityTypes returns the entity kinds a label or a share may name, sorted.
func EntityTypes() []string {
	types := entityTypes()
	out := make([]string, len(types))
	for i, t := range types {
		out[i] = string(t)
	}
	sort.Strings(out)
	return out
}

// danglingFields are the field kinds whose rows outlive their target. A permission may name them
// and gives READ only. A field with an owner has no permission type: the bits of its owner decide.
func danglingFields() []entity.DanglingFieldKind {
	return []entity.DanglingFieldKind{entity.AuditLogKind{}, entity.TransitionHistoryKind{}}
}

// PermissionTypes returns the types a permission may name, sorted: the entity types, the
// dangling fields and the two metric types.
func PermissionTypes() []string {
	out := EntityTypes()
	for _, f := range danglingFields() {
		out = append(out, string(f.FieldType()))
	}
	out = append(out, SessionMetric, AgentMetric)
	sort.Strings(out)
	return out
}

// Allowed reports whether the matrix has the pair of a permission type and an operation: a
// metric type and a dangling field have READ and an entity type has every operation.
func Allowed(permissionType string, bit rbac.Permission) bool {
	if readOnly(permissionType) {
		return bit == rbac.PermissionRead
	}
	return slices.Contains(PermissionTypes(), permissionType) && slices.Contains(Bits(), bit)
}

func readOnly(permissionType string) bool {
	if permissionType == SessionMetric || permissionType == AgentMetric {
		return true
	}
	return slices.ContainsFunc(danglingFields(), func(f entity.DanglingFieldKind) bool {
		return string(f.FieldType()) == permissionType
	})
}

// Known reports whether a permission may name the type.
func Known(permissionType string) bool { return slices.Contains(PermissionTypes(), permissionType) }

// ScopeTypes are the types of the scope a role is owned by.
func ScopeTypes() []entity.Type {
	return []entity.Type{entity.DomainKind{}.Type(), entity.ProjectKind{}.Type(), entity.UserKind{}.Type()}
}
