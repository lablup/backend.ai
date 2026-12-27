package deployment

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of the rows of a deployment the gate decides and the audit record names. A
// revision, an access token, an auto scaling rule, a replica group and a replica are fields of
// their deployment: a read of them is a READ of the deployment, a write an UPDATE of it, and
// the purge of a token or a rule a HARD_DELETE of it.

// CreateOperation is the create of a deployment in a project.
func CreateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "create_deployment", errcode.Create)}
}

// ScopedSearchOperation is the search of the deployments of scopes.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "search_deployments", errcode.Search)}
}

// OwnedOperation is op decided on the model deployments instead: a list of deployments holds
// the ones a model deployment owns for the READ of model deployments (BEP-1104).
func OwnedOperation(op rbac.ScopeOp) rbac.ScopeOp {
	op.EntityType = modeldeployment.Kind{}.Type()
	return op
}

// AggregateOperation is the aggregate of the whole table.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_deployments", errcode.Search)}
}

// ScopedAggregateOperation is the aggregate of the deployments of scopes.
func ScopedAggregateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "aggregate_deployments", errcode.Search)}
}

// ActivateRevisionOperation is the change of the target revision of a deployment.
func ActivateRevisionOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "activate_deployment_revision", errcode.Update)}
}

// AddRevisionOperation is the add of a revision to a deployment.
func AddRevisionOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "add_deployment_revision", errcode.Update)}
}

// GetRevisionOperation is the get of one revision by id: a read of its deployment.
func GetRevisionOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_deployment_revision", errcode.Read)}
}

// SearchRevisionsOperation is the search of the revisions of one deployment.
func SearchRevisionsOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_deployment_revisions", errcode.Search)}
}

// AdminSearchRevisionsOperation is the search of the revisions of the whole table.
func AdminSearchRevisionsOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_deployment_revisions", errcode.Search)}
}

// GetGroupOperation is the get of one replica group by id.
func GetGroupOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_replica_group", errcode.Read)}
}

// SearchGroupsOperation is the search of the replica groups of one deployment.
func SearchGroupsOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_replica_groups", errcode.Search)}
}

// UpdateGroupOperation is the change of the traffic weight of a replica group.
func UpdateGroupOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_replica_group", errcode.Update)}
}

// GetReplicaOperation is the get of one replica by id.
func GetReplicaOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_replica", errcode.Read)}
}

// SearchReplicasOperation is the search of the replicas of one deployment or one group.
func SearchReplicasOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_replicas", errcode.Search)}
}

// AdminSearchReplicasOperation is the search of the replicas of the whole table.
func AdminSearchReplicasOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_replicas", errcode.Search)}
}

// CreateTokenOperation is the create of an access token.
func CreateTokenOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "create_deployment_access_token", errcode.Create)}
}

// SearchTokensOperation is the search of the access tokens of one deployment.
func SearchTokensOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_deployment_access_tokens", errcode.Search)}
}

// PurgeTokenOperation is the purge of access tokens.
func PurgeTokenOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_deployment_access_token", errcode.Purge)}
}

// PartialBulkPurgeTokenOperation is the partial bulk purge of access tokens.
func PartialBulkPurgeTokenOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_deployment_access_tokens", errcode.Purge)}
}

// CreateRuleOperation is the create of an auto scaling rule.
func CreateRuleOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "create_deployment_auto_scaling_rule", errcode.Create)}
}

// SearchRulesOperation is the search of the auto scaling rules of one deployment.
func SearchRulesOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_deployment_auto_scaling_rules", errcode.Search)}
}

// UpdateRuleOperation is the update of an auto scaling rule.
func UpdateRuleOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_deployment_auto_scaling_rule", errcode.Update)}
}

// PartialBulkUpdateRuleOperation is the partial bulk update of auto scaling rules.
func PartialBulkUpdateRuleOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_deployment_auto_scaling_rules", errcode.Update)}
}

// PurgeRuleOperation is the purge of an auto scaling rule.
func PurgeRuleOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_deployment_auto_scaling_rule", errcode.Purge)}
}

// PartialBulkPurgeRuleOperation is the partial bulk purge of auto scaling rules.
func PartialBulkPurgeRuleOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_deployment_auto_scaling_rules", errcode.Purge)}
}

// LinkAgentOperation is the link of an agent to a deployment: an UPDATE of the deployment and a
// READ of the agent.
func LinkAgentOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "link_deployment_agent", errcode.Update)}
}

// UnlinkAgentOperation is the unlink of an agent from a deployment.
func UnlinkAgentOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "unlink_deployment_agent", errcode.Update)}
}

// SearchAgentsOperation is the search of the agents of one deployment.
func SearchAgentsOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_deployment_agents", errcode.Search)}
}

// The reads of the entities a request refers to: the image of a revision, the folders it
// mounts, the recipe it starts from and the agents a deployment links. The gate decides them next to the main operation.

// ReadImageOperation is the READ of the image of a revision.
func ReadImageOperation(op errcode.Operation) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{EntityType: entity.ImageKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "read_image_of_deployment_revision", CodeOperation: op}}
}

// ReadVFolderOperation is the READ of a folder a revision mounts.
func ReadVFolderOperation(op errcode.Operation) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{EntityType: entity.VFolderKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "read_vfolder_of_deployment_revision", CodeOperation: op}}
}

// ReadRecipeOperation is the READ of the recipe a create or a revision starts from.
func ReadRecipeOperation(op errcode.Operation) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{EntityType: recipeentity.Kind{}.Type(), Permission: rbac.PermissionRead, ActionName: "read_recipe_of_deployment_revision", CodeOperation: op}}
}

// ReadAgentOperation is the READ of an agent a deployment links.
func ReadAgentOperation(op errcode.Operation) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{EntityType: entity.AgentKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "read_agent_of_deployment", CodeOperation: op}}
}

// The partial bulk gets of the rows of a deployment, which the node loaders of the GraphQL
// API read: a READ of the deployment of each row.

// BulkGetRevisionOperation is the partial bulk get of revisions.
func BulkGetRevisionOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "partial_bulk_get_deployment_revisions", errcode.Read)}
}

// ListSessionsOperation is the list of the sessions under a deployment: a READ of the
// deployment and of each session.
func ListSessionsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_deployment_sessions", errcode.Search)}
}

// BulkGetAgentOperation is the partial bulk get of the links of agents.
func BulkGetAgentOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "partial_bulk_get_deployment_agents", errcode.Read)}
}

// BulkGetGroupOperation is the partial bulk get of replica groups.
func BulkGetGroupOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "partial_bulk_get_replica_groups", errcode.Read)}
}

// BulkGetReplicaOperation is the partial bulk get of replicas.
func BulkGetReplicaOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "partial_bulk_get_replicas", errcode.Read)}
}

// BulkGetTokenOperation is the partial bulk get of access tokens.
func BulkGetTokenOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "partial_bulk_get_deployment_access_tokens", errcode.Read)}
}

// BulkGetRuleOperation is the partial bulk get of auto scaling rules.
func BulkGetRuleOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "partial_bulk_get_deployment_auto_scaling_rules", errcode.Read)}
}
