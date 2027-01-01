"""Deployment service for managing model deployments."""

import logging
from collections import defaultdict
from datetime import UTC, datetime
from uuid import UUID

from ai.backend.common.contexts.user import current_user
from ai.backend.common.data.endpoint.types import EndpointLifecycle
from ai.backend.common.data.entity.agent import AgentUUID
from ai.backend.common.data.entity.deployment import DeploymentEntityType, DeploymentID
from ai.backend.common.data.entity.deployment_token import DeploymentTokenID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.resource_group import ResourceGroupName
from ai.backend.common.data.entity.types import FieldIdentifier
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.filter_specs import UUIDInMatchSpec
from ai.backend.common.data.model_deployment.types import (
    DeploymentStrategy,
    ModelDeploymentStatus,
)
from ai.backend.common.dto.appproxy_coordinator.v2.endpoint.request import (
    MintEndpointTokenRequest,
    RevokeEndpointTokensRequest,
)
from ai.backend.common.exception import BackendAIError
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.actions.types import ActionOperationType
from ai.backend.manager.actions.v2.bulk.result import PartialBulkEntityResult, PartialBulkResult
from ai.backend.manager.actions.v2.ops.result import (
    BatchOpsResult,
    BulkFieldOpsResult,
    ScopedBatchOpsResult,
)
from ai.backend.manager.clients.appproxy.client import AppProxyClientPool
from ai.backend.manager.data.deployment.creator import (
    ModelRevisionCreator,
    VFolderMountsCreator,
)
from ai.backend.manager.data.deployment.scale_modifier import ModelDeploymentAutoScalingRuleModifier
from ai.backend.manager.data.deployment.types import (
    DeploymentInfo,
    ExecutionSpec,
    LegacyDeploymentData,
    ModelDeploymentAccessTokenData,
    ModelDeploymentAutoScalingRuleData,
    ModelDeploymentData,
    ModelDeploymentMetadataInfo,
    ModelRevisionData,
    MountInfo,
    ReplicaStateData,
    ResourceSpec,
    RevisionRefreshResult,
)
from ai.backend.manager.errors.api import InvalidAPIParameters
from ai.backend.manager.errors.deployment import DesignatedAgentOutsideResourceGroup
from ai.backend.manager.errors.service import (
    AutoScalingRuleNotFound,
    EndpointTokenNotFound,
    RoutingNotFound,
)
from ai.backend.manager.errors.user import UserNotFound
from ai.backend.manager.models.agent.searchable_fields import AgentSearchableFields
from ai.backend.manager.models.agent.searchers import AgentSearcher
from ai.backend.manager.models.endpoint.creators import EndpointTokenCreator
from ai.backend.manager.models.endpoint.searchable_fields import DeploymentSearchableFields
from ai.backend.manager.models.endpoint.searchers import DeploymentIDSearcher
from ai.backend.manager.models.specs.pagination import NoPagination
from ai.backend.manager.repositories.agent.repository import AgentRepository
from ai.backend.manager.repositories.deployment.repository import DeploymentRepository
from ai.backend.manager.repositories.deployment_revision_preset.repository import (
    DeploymentPresetRepository,
)
from ai.backend.manager.repositories.runtime_variant_preset.repository import (
    RuntimeVariantPresetRepository,
)
from ai.backend.manager.services.deployment.actions.access_token.bulk_delete_access_tokens import (
    BulkDeleteAccessTokensAction,
)
from ai.backend.manager.services.deployment.actions.access_token.create_access_token import (
    CreateAccessTokenAction,
    CreateAccessTokenActionResult,
)
from ai.backend.manager.services.deployment.actions.access_token.delete_access_token import (
    DeleteAccessTokenAction,
    DeleteAccessTokenActionResult,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.bulk_delete_auto_scaling_rules import (
    BulkDeleteAutoScalingRulesAction,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.create_auto_scaling_rule import (
    CreateAutoScalingRuleAction,
    CreateAutoScalingRuleActionResult,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.delete_auto_scaling_rule import (
    DeleteAutoScalingRuleAction,
    DeleteAutoScalingRuleActionResult,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.get_auto_scaling_rule import (
    GetAutoScalingRuleAction,
    GetAutoScalingRuleActionResult,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.partial_bulk_purge_auto_scaling_rules import (
    PartialBulkPurgeAutoScalingRulesAction,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.partial_bulk_update_auto_scaling_rules import (
    PartialBulkUpdateAutoScalingRulesAction,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.update_auto_scaling_rule import (
    UpdateAutoScalingRuleAction,
    UpdateAutoScalingRuleActionResult,
)
from ai.backend.manager.services.deployment.actions.create_deployment import (
    CreateDeploymentAction,
    CreateDeploymentActionResult,
)
from ai.backend.manager.services.deployment.actions.create_legacy_deployment import (
    CreateLegacyDeploymentAction,
    CreateLegacyDeploymentActionResult,
)
from ai.backend.manager.services.deployment.actions.deployment_policy.get_deployment_policy import (
    GetDeploymentPolicyAction,
    GetDeploymentPolicyActionResult,
)
from ai.backend.manager.services.deployment.actions.deployment_policy.upsert_deployment_policy import (
    UpsertDeploymentPolicyAction,
    UpsertDeploymentPolicyActionResult,
)
from ai.backend.manager.services.deployment.actions.destroy_deployment import (
    DestroyDeploymentAction,
    DestroyDeploymentActionResult,
)
from ai.backend.manager.services.deployment.actions.estimate_memory import (
    EstimateDeploymentMemoryAction,
    EstimateDeploymentMemoryActionResult,
)
from ai.backend.manager.services.deployment.actions.get_deployment_by_id import (
    GetDeploymentByIdAction,
    GetDeploymentByIdActionResult,
)
from ai.backend.manager.services.deployment.actions.get_legacy_deployment_by_id import (
    GetLegacyDeploymentByIdAction,
    GetLegacyDeploymentByIdActionResult,
)
from ai.backend.manager.services.deployment.actions.model_revision.add_model_revision import (
    AddModelRevisionAction,
    AddModelRevisionActionResult,
)
from ai.backend.manager.services.deployment.actions.model_revision.search_revision_resource_slots import (
    SearchRevisionResourceSlotsAction,
    SearchRevisionResourceSlotsActionResult,
)
from ai.backend.manager.services.deployment.actions.refresh_deployment_revisions import (
    GlobalRefreshDeploymentRevisionsAction,
    GlobalRefreshDeploymentRevisionsActionResult,
)
from ai.backend.manager.services.deployment.actions.replace_deployment_options import (
    ReplaceDeploymentOptionsAction,
    ReplaceDeploymentOptionsActionResult,
)
from ai.backend.manager.services.deployment.actions.revision_operations.activate_revision import (
    ActivateRevisionAction,
    ActivateRevisionActionResult,
)
from ai.backend.manager.services.deployment.actions.route.update_route_traffic_status import (
    UpdateRouteTrafficStatusAction,
    UpdateRouteTrafficStatusActionResult,
)
from ai.backend.manager.services.deployment.actions.scoped_search import (
    ScopedSearchDeploymentsAction,
)
from ai.backend.manager.services.deployment.actions.search_deployments import (
    GlobalSearchDeploymentsAction,
)
from ai.backend.manager.services.deployment.actions.search_legacy_deployments import (
    GlobalSearchLegacyDeploymentsAction,
    GlobalSearchLegacyDeploymentsActionResult,
)
from ai.backend.manager.services.deployment.actions.sync_replicas import (
    SyncReplicaAction,
    SyncReplicaActionResult,
)
from ai.backend.manager.services.deployment.actions.update_deployment import (
    UpdateDeploymentAction,
    UpdateDeploymentActionResult,
)
from ai.backend.manager.services.deployment.memory_estimate.estimator import (
    DeploymentMemoryEstimator,
)
from ai.backend.manager.sokovan.deployment.deployment_controller import DeploymentController
from ai.backend.manager.sokovan.deployment.types import DeploymentLifecycleType

log = StructuredLogger(logging.getLogger(__name__))


def _deployment_desired_replica_count(info: DeploymentInfo) -> int:
    desired_count = info.replica.desired_replica_count
    if desired_count is None:
        desired_count = info.replica.replica_count
    return desired_count


def _convert_deployment_info_to_data(info: DeploymentInfo) -> ModelDeploymentData:
    """Convert DeploymentInfo to the modern (v2 / GraphQL) ModelDeploymentData.

    Uses the revision *ids* only. Note: some fields default as DeploymentInfo lacks
    the data.
    """
    return ModelDeploymentData(
        id=info.id,
        metadata=ModelDeploymentMetadataInfo(
            name=info.metadata.name,
            status=ModelDeploymentStatus.from_lifecycle(info.state.lifecycle),
            tags=[info.metadata.tag] if info.metadata.tag else [],
            project_id=info.metadata.project,
            domain_name=info.metadata.domain,
            resource_group_name=info.metadata.resource_group,
            created_at=info.metadata.created_at or datetime.now(UTC),
            updated_at=info.metadata.created_at or datetime.now(UTC),
        ),
        network_access=info.network,
        revision_history_ids=[info.current_revision_id]
        if info.current_revision_id is not None
        else [],
        current_revision_id=info.current_revision_id,
        deploying_revision_id=info.deploying_revision_id,
        scaling_rule_ids=[],  # Not available in DeploymentInfo
        replica_state=ReplicaStateData(
            replica_count=info.replica.replica_count,
            desired_replica_count=_deployment_desired_replica_count(info),
            replica_ids=[],  # Not available in DeploymentInfo
        ),
        default_deployment_strategy=DeploymentStrategy.ROLLING,
        created_user_id=info.metadata.created_user,
        options=info.options,
        scaling_state=info.state.scaling_state,
        policy=info.policy,
        sub_step=info.sub_step,
        primary_replica_group_id=info.primary_replica_group_id,
    )


def _convert_deployment_info_to_legacy_data(info: DeploymentInfo) -> LegacyDeploymentData:
    """Convert DeploymentInfo to the legacy (REST v1) LegacyDeploymentData.

    Built independently from the same ``DeploymentInfo`` — never derived from
    ``ModelDeploymentData``. Carries the full current ``revision`` that the
    legacy ``DeploymentDTO`` embeds, so it requires a full (legacy) read.
    """
    return LegacyDeploymentData(
        id=info.id,
        metadata=ModelDeploymentMetadataInfo(
            name=info.metadata.name,
            status=ModelDeploymentStatus.from_lifecycle(info.state.lifecycle),
            tags=[info.metadata.tag] if info.metadata.tag else [],
            project_id=info.metadata.project,
            domain_name=info.metadata.domain,
            resource_group_name=info.metadata.resource_group,
            created_at=info.metadata.created_at or datetime.now(UTC),
            updated_at=info.metadata.created_at or datetime.now(UTC),
        ),
        network_access=info.network,
        revision=info.current_revision,
        replica_state=ReplicaStateData(
            replica_count=info.replica.replica_count,
            desired_replica_count=_deployment_desired_replica_count(info),
            replica_ids=[],  # Not available in DeploymentInfo
        ),
        default_deployment_strategy=DeploymentStrategy.ROLLING,
        created_user_id=info.metadata.created_user,
        policy=info.policy,
        sub_step=info.sub_step,
    )


def _ensure_replica_bounds(min_replicas: int | None, max_replicas: int | None) -> None:
    if min_replicas is not None and max_replicas is not None and min_replicas > max_replicas:
        raise InvalidAPIParameters(
            f"min_replicas ({min_replicas}) must not be greater than max_replicas ({max_replicas})."
        )


def _build_creator_from_revision_data(data: ModelRevisionData) -> ModelRevisionCreator:
    """Rebuild a ``ModelRevisionCreator`` from a persisted revision.

    ``model_definition`` is cleared so ``add_revision`` re-resolves it via
    the merge chain. Mount identity (``extra_mounts``, ``vfolder_subpath``)
    is copied verbatim — refreshing must not silently drop them.
    """
    if data.model_mount_config.vfolder_id is None:
        raise InvalidAPIParameters(
            f"Revision {data.id} has no model vfolder; cannot rebuild creator"
        )
    return ModelRevisionCreator(
        image_id=data.image_id,
        resource_spec=ResourceSpec(
            cluster_mode=data.cluster_config.mode,
            cluster_size=data.cluster_config.size,
            resource_slots=dict(data.resource_config.resource_slot),
            resource_opts=dict(data.resource_config.resource_opts) or None,
        ),
        mounts=VFolderMountsCreator(
            model_vfolder_id=data.model_mount_config.vfolder_id,
            model_definition_path=data.model_mount_config.definition_path or None,
            model_mount_destination=data.model_mount_config.mount_destination or "/models",
            extra_mounts=[
                MountInfo(
                    vfolder_id=m.vfolder_id,
                    mount_destination=m.mount_destination,
                    mount_perm=m.mount_perm,
                    subpath=m.subpath,
                )
                for m in data.model_mount_config.extra_mounts
            ],
            # Preserve the existing revision's resolved model mount permission
            # on refresh so the rebuilt revision keeps it.
            model_mount_perm=data.model_mount_config.model_mount_perm,
            vfolder_subpath=data.model_mount_config.subpath,
        ),
        execution=ExecutionSpec(
            startup_command=data.execution.startup_command,
            bootstrap_script=data.execution.bootstrap_script,
            environ=(
                {k: str(v) for k, v in data.model_runtime_config.environ.items()}
                if data.model_runtime_config.environ
                else None
            ),
            runtime_variant_id=data.model_runtime_config.runtime_variant_id,
            callback_url=data.execution.callback_url,
            inference_runtime_config=data.model_runtime_config.inference_runtime_config,
        ),
        model_definition=None,
        revision_preset_id=data.revision_preset.preset_id,
        runtime_variant_preset_values=data.model_runtime_config.runtime_variant_preset_values,
    )


class DeploymentService:
    """Service for managing deployments."""

    _deployment_controller: DeploymentController
    _deployment_repository: DeploymentRepository
    _agent_repository: AgentRepository
    _appproxy_client_pool: AppProxyClientPool
    _deployment_revision_preset_repository: DeploymentPresetRepository | None
    _runtime_variant_preset_repository: RuntimeVariantPresetRepository | None
    _memory_estimator: DeploymentMemoryEstimator | None

    def __init__(
        self,
        deployment_controller: DeploymentController,
        deployment_repository: DeploymentRepository,
        agent_repository: AgentRepository,
        appproxy_client_pool: AppProxyClientPool,
        deployment_revision_preset_repository: DeploymentPresetRepository | None = None,
        runtime_variant_preset_repository: RuntimeVariantPresetRepository | None = None,
        memory_estimator: DeploymentMemoryEstimator | None = None,
    ) -> None:
        """Initialize deployment service with controller and repository."""
        self._deployment_controller = deployment_controller
        self._deployment_repository = deployment_repository
        self._agent_repository = agent_repository
        self._appproxy_client_pool = appproxy_client_pool
        self._deployment_revision_preset_repository = deployment_revision_preset_repository
        self._runtime_variant_preset_repository = runtime_variant_preset_repository
        if memory_estimator is None and runtime_variant_preset_repository is not None:
            memory_estimator = DeploymentMemoryEstimator(
                deployment_repository, runtime_variant_preset_repository
            )
        self._memory_estimator = memory_estimator

    # ========== Deployment CRUD ==========

    async def estimate_memory(
        self, action: EstimateDeploymentMemoryAction
    ) -> EstimateDeploymentMemoryActionResult:
        """Estimate the memory a deployment revision needs, with the checks of creation."""
        if self._memory_estimator is None:
            raise InvalidAPIParameters("The memory estimate is not available.")
        if action.designated_agents:
            await self._ensure_agents_in_resource_group(
                ResourceGroupName(action.resource_group_name),
                action.designated_agents,
                ActionOperationType.CREATE,
            )
        estimate = await self._memory_estimator.estimate(
            requester_id=action.requester_id,
            resource_group_name=action.resource_group_name,
            designated_agent_ids=list(action.designated_agents),
            revision=action.revision,
        )
        return EstimateDeploymentMemoryActionResult(estimate=estimate)

    async def create_deployment(
        self, action: CreateDeploymentAction
    ) -> CreateDeploymentActionResult:
        """Create a new deployment.

        Args:
            action: Create deployment action containing the creator specification

        Returns:
            CreateDeploymentActionResult: Result containing the created deployment data
        """
        log.trace("deployment creation requested", deployment_name=action.creator.metadata.name)
        designated_agents = action.creator.designated_agents
        if designated_agents:
            await self._ensure_agents_in_resource_group(
                ResourceGroupName(action.creator.metadata.resource_group),
                designated_agents,
                ActionOperationType.CREATE,
            )
        deployment_info = await self._deployment_controller.create_deployment(action.creator)
        if designated_agents:
            await self._deployment_repository.set_designated_agents(
                DeploymentID(deployment_info.id), set(designated_agents)
            )
        if action.creator.model_revision is not None:
            await self._deployment_controller.add_deployment_revision(
                deployment_id=DeploymentID(deployment_info.id),
                revision=action.creator.model_revision,
                requester_id=action.creator.metadata.created_user,
                auto_activate=action.auto_activate,
            )
        updated_deployment_info = await self._deployment_repository.get_endpoint_info(
            deployment_info.id
        )
        return CreateDeploymentActionResult(
            data=_convert_deployment_info_to_data(updated_deployment_info)
        )

    async def create_legacy_deployment(
        self, action: CreateLegacyDeploymentAction
    ) -> CreateLegacyDeploymentActionResult:
        """Create a new legacy deployment(Model Serving).

        Args:
            action: Create legacy deployment action containing the creator specification

        Returns:
            CreateLegacyDeploymentActionResult: Result containing the created deployment info
        """
        log.trace("deployment creation requested", deployment_name=action.draft.name)
        creator, revision = await self._deployment_controller.build_creator_from_legacy_draft(
            action.draft
        )
        deployment_info = await self._deployment_controller.create_deployment(creator)
        await self._deployment_controller.add_deployment_revision(
            deployment_id=DeploymentID(deployment_info.id),
            revision=revision,
            requester_id=creator.metadata.created_user,
            auto_activate=True,
        )
        # Legacy (REST v1) create re-reads through the *legacy* getter so the
        # response carries the eagerly-loaded current/deploying revision data.
        # The modern ``get_endpoint_info`` returns revision *ids* only, which
        # makes the REST v1 handler raise ``RuntimeVariantNotFound`` while
        # shaping the response even though the deployment was created.
        deployment_info = await self._deployment_repository.get_legacy_endpoint_info(
            deployment_info.id
        )
        return CreateLegacyDeploymentActionResult(data=deployment_info)

    async def update_deployment(
        self, action: UpdateDeploymentAction
    ) -> UpdateDeploymentActionResult:
        """Update an existing deployment.

        Args:
            action: Update deployment action containing the updater

        Returns:
            UpdateDeploymentActionResult: Result containing the updated deployment data
        """
        log.trace("deployment update requested", deployment_id=action.updater.deployment_id)
        designated_agents = action.updater.designated_agents.optional_value()
        if designated_agents:
            current = await self._deployment_repository.get_endpoint_info(action.deployment_id)
            await self._ensure_agents_in_resource_group(
                ResourceGroupName(current.metadata.resource_group),
                designated_agents,
                ActionOperationType.UPDATE,
            )
        deployment_info = await self._deployment_controller.update_deployment(
            action.updater.deployment_id, action.updater
        )
        if designated_agents is not None:
            await self._deployment_repository.set_designated_agents(
                action.deployment_id, set(designated_agents)
            )
        return UpdateDeploymentActionResult(data=_convert_deployment_info_to_data(deployment_info))

    async def _ensure_agents_in_resource_group(
        self,
        resource_group_name: ResourceGroupName,
        agent_uuids: frozenset[AgentUUID],
        operation: ActionOperationType,
    ) -> None:
        """Refuse agents that do not belong to the deployment's resource group."""
        agents = await self._agent_repository.search_agents_in_resource_group(
            resource_group_name,
            AgentSearcher(
                pagination=NoPagination(),
                conditions=[
                    AgentSearchableFields.own.uuid.filter.in_(
                        UUIDInMatchSpec(values=list(agent_uuids), negated=False)
                    ),
                ],
            ),
        )
        if outside := agent_uuids - {agent.uuid for agent in agents}:
            raise DesignatedAgentOutsideResourceGroup(
                f"Agents {sorted(str(u) for u in outside)} are not in resource group {resource_group_name}",
                entity_type=DeploymentEntityType(),
                operation=operation,
            )

    async def replace_deployment_options(
        self, action: ReplaceDeploymentOptionsAction
    ) -> ReplaceDeploymentOptionsActionResult:
        """Replace the ``options`` surface of a deployment in full.

        The repository returns the persisted :class:`DeploymentOptions`
        without re-materialising the surrounding deployment node.
        """
        log.trace("deployment options replace requested", deployment_id=action.deployment_id)
        options = await self._deployment_repository.replace_deployment_options(
            action.deployment_id, action.handler_options, action.agent_selection_policy
        )
        return ReplaceDeploymentOptionsActionResult(options=options)

    async def destroy_deployment(
        self, action: DestroyDeploymentAction
    ) -> DestroyDeploymentActionResult:
        """Destroy an existing deployment.

        Args:
            action: Destroy deployment action containing the endpoint ID

        Returns:
            DestroyDeploymentActionResult: Result indicating success or failure

        Raises:
            EndpointNotFound: If the endpoint does not exist
        """
        log.trace("deployment destroy requested", deployment_id=action.deployment_id)
        # Validate endpoint exists before attempting destruction
        await self._deployment_repository.get_endpoint_info(action.deployment_id)
        success = await self._deployment_controller.destroy_deployment(action.deployment_id)
        await self._deployment_controller.mark_lifecycle_needed(DeploymentLifecycleType.DESTROYING)
        deployment_info = await self._deployment_repository.get_endpoint_info(action.deployment_id)
        return DestroyDeploymentActionResult(
            success=success, data=_convert_deployment_info_to_data(deployment_info)
        )

    async def global_search_deployments(
        self, action: GlobalSearchDeploymentsAction
    ) -> BatchOpsResult[ModelDeploymentData]:
        """Page through every deployment, each with its policy."""
        result = await self._deployment_repository.global_search_deployments(action.searcher)
        return BatchOpsResult[ModelDeploymentData](
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def scoped_search_deployments(
        self, action: ScopedSearchDeploymentsAction
    ) -> ScopedBatchOpsResult[ModelDeploymentData]:
        """Page through the deployments the named scopes reach, each with its policy."""
        result = await self._deployment_repository.scoped_search_deployments(action.searcher)
        return ScopedBatchOpsResult[ModelDeploymentData](
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def search_legacy_deployments(
        self, action: GlobalSearchLegacyDeploymentsAction
    ) -> GlobalSearchLegacyDeploymentsActionResult:
        """Legacy (REST v1) search — full revision per item. DO NOT USE in new
        code; v2 uses :meth:`search_deployments`.
        """
        result = await self._deployment_repository.search_legacy_endpoints(action.searcher)
        deployments = [_convert_deployment_info_to_legacy_data(info) for info in result.items]
        return GlobalSearchLegacyDeploymentsActionResult(
            data=deployments,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def get_deployment_by_id(
        self, action: GetDeploymentByIdAction
    ) -> GetDeploymentByIdActionResult:
        """Get a deployment by ID.

        Args:
            action: Action containing the deployment ID

        Returns:
            GetDeploymentByIdActionResult: Result containing the deployment data

        Raises:
            EndpointNotFound: If the deployment does not exist
        """
        deployment_info = await self._deployment_repository.get_endpoint_info(action.deployment_id)
        return GetDeploymentByIdActionResult(data=_convert_deployment_info_to_data(deployment_info))

    async def get_legacy_deployment_by_id(
        self, action: GetLegacyDeploymentByIdAction
    ) -> GetLegacyDeploymentByIdActionResult:
        """Legacy (REST v1) get-by-id — full revision. DO NOT USE in new code;
        v2 uses :meth:`get_deployment_by_id`.
        """
        deployment_info = await self._deployment_repository.get_legacy_endpoint_info(
            action.deployment_id
        )
        return GetLegacyDeploymentByIdActionResult(
            data=_convert_deployment_info_to_legacy_data(deployment_info)
        )

    async def get_deployment_policy(
        self, action: GetDeploymentPolicyAction
    ) -> GetDeploymentPolicyActionResult:
        """Get the deployment policy for an endpoint.

        Args:
            action: Action containing the endpoint ID

        Returns:
            GetDeploymentPolicyActionResult: Result containing the policy data

        Raises:
            DeploymentPolicyNotFound: If the policy does not exist
        """
        data = await self._deployment_repository.get_deployment_policy(action.deployment_id)
        return GetDeploymentPolicyActionResult(data=data)

    async def upsert_deployment_policy(
        self, action: UpsertDeploymentPolicyAction
    ) -> UpsertDeploymentPolicyActionResult:
        """Create or update a deployment policy using ON CONFLICT."""
        result = await self._deployment_repository.upsert_deployment_policy(
            action.deployment_id, action.upserter
        )
        return UpsertDeploymentPolicyActionResult(data=result.data, created=result.created)

    # ========== Revision Operations ==========

    async def add_model_revision(
        self, action: AddModelRevisionAction
    ) -> AddModelRevisionActionResult:
        """Add a new model revision to an existing deployment.

        Delegates to ``DeploymentController.add_deployment_revision()`` which
        owns the full pipeline (preset → base → config/yaml → request merge →
        RBAC-checked revision create → history pruning), and optionally
        activates the new revision based on ``action.auto_activate``.
        """
        requester = current_user()
        if requester is None:
            raise UserNotFound("User not found in context")
        revision_data = await self._deployment_controller.add_deployment_revision(
            deployment_id=DeploymentID(action.deployment_id),
            revision=action.adder,
            requester_id=requester.user_id,
            auto_activate=action.auto_activate,
        )
        return AddModelRevisionActionResult(revision=revision_data)

    async def activate_revision(
        self, action: ActivateRevisionAction
    ) -> ActivateRevisionActionResult:
        """Activate a specific revision by initiating the deployment strategy.

        Delegates to DeploymentController.activate_revision() which validates
        state, sets deploying_revision atomically, and triggers the DEPLOYING
        lifecycle for strategy execution.
        """
        result = await self._deployment_controller.activate_revision(
            action.deployment_id, action.revision_id
        )
        return ActivateRevisionActionResult(
            deployment=_convert_deployment_info_to_data(result.deployment_info),
            previous_revision_id=result.previous_revision_id,
            activated_revision_id=result.activated_revision_id,
            deployment_policy=result.deployment_policy,
        )

    async def global_refresh_revisions(
        self, action: GlobalRefreshDeploymentRevisionsAction
    ) -> GlobalRefreshDeploymentRevisionsActionResult:
        """Refresh revisions for all active deployments.

        For each active deployment, rebuilds a ``ModelRevisionCreator`` from the
        current revision and delegates to
        ``DeploymentController.add_deployment_revision(auto_activate=True)``
        (which re-resolves preset / deployment-config / model_definition and
        activates the new revision). Each deployment is processed independently
        so a single failure does not abort the rest (partial success by design).
        """
        # Bulk scan + independent per-deployment orchestration: multiple repo
        # and controller calls are required by design to preserve partial
        # success semantics. Each inner call owns its own transaction boundary.
        active_searcher = DeploymentIDSearcher(
            pagination=NoPagination(),
            conditions=[
                DeploymentSearchableFields.own.lifecycle_stage.filter.in_(
                    EndpointLifecycle.active_states()
                ),
            ],
        )
        deployment_ids = await self._deployment_repository.search_deployment_ids(
            searcher=active_searcher,
        )
        results: list[RevisionRefreshResult] = []
        succeeded = 0
        failed = 0
        for deployment_id in deployment_ids:
            try:
                data = await self._deployment_repository.get_current_revision(deployment_id)
                creator = _build_creator_from_revision_data(data)
                endpoint_info = await self._deployment_repository.get_endpoint_info(deployment_id)
                new_revision = await self._deployment_controller.add_deployment_revision(
                    deployment_id=deployment_id,
                    revision=creator,
                    requester_id=endpoint_info.metadata.created_user,
                    auto_activate=True,
                )
                results.append(
                    RevisionRefreshResult(
                        deployment_id=deployment_id,
                        new_revision_id=new_revision.id,
                        success=True,
                        failure_reason=None,
                    )
                )
                succeeded += 1
            except Exception as exc:
                if isinstance(exc, BackendAIError) and exc.is_client_error():
                    log.trace(
                        "deployment revision refresh rejected: {}", exc, deployment_id=deployment_id
                    )
                else:
                    log.exception("deployment revision refresh failed", deployment_id=deployment_id)
                results.append(
                    RevisionRefreshResult(
                        deployment_id=deployment_id,
                        new_revision_id=None,
                        success=False,
                        failure_reason=f"{type(exc).__name__}: {exc}",
                    )
                )
                failed += 1
        log.trace(
            "deployment revisions refreshed",
            deployment_count=len(deployment_ids),
            succeeded_count=succeeded,
            failed_count=failed,
        )
        return GlobalRefreshDeploymentRevisionsActionResult(results=results)

    # ========== Route Operations ==========

    async def sync_replicas(self, action: SyncReplicaAction) -> SyncReplicaActionResult:
        """Sync replicas for a deployment.

        This triggers a lifecycle check to reconcile the actual replica count
        with the desired replica count based on the current revision.

        Args:
            action: Action containing the deployment ID

        Returns:
            SyncReplicaActionResult: Result indicating success
        """
        # Trigger lifecycle check to sync replicas
        await self._deployment_controller.mark_lifecycle_needed(
            DeploymentLifecycleType.CHECK_REPLICA
        )

        log.trace("replica sync triggered", deployment_id=action.deployment_id)

        return SyncReplicaActionResult(success=True)

    async def search_revision_resource_slots(
        self, action: SearchRevisionResourceSlotsAction
    ) -> SearchRevisionResourceSlotsActionResult:
        """Search resource slots allocated to a deployment revision."""
        (
            items,
            total_count,
            has_next_page,
            has_previous_page,
        ) = await self._deployment_repository.search_revision_resource_slots(action.searcher)
        return SearchRevisionResourceSlotsActionResult(
            items=items,
            total_count=total_count,
            has_next_page=has_next_page,
            has_previous_page=has_previous_page,
        )

    async def update_route_traffic_status(
        self, action: UpdateRouteTrafficStatusAction
    ) -> UpdateRouteTrafficStatusActionResult:
        """Update route traffic status.

        Args:
            action: Action containing route ID and new traffic status

        Returns:
            UpdateRouteTrafficStatusActionResult: Result containing updated route

        Raises:
            RouteNotFound: If the route does not exist
        """
        route = await self._deployment_controller.update_route_traffic_status(
            route_id=action.route_id,
            traffic_status=action.traffic_status,
        )
        if route is None:
            raise RoutingNotFound
        return UpdateRouteTrafficStatusActionResult(route=route)

    # ========== Auto-scaling Rules ==========

    async def create_auto_scaling_rule(
        self, action: CreateAutoScalingRuleAction
    ) -> CreateAutoScalingRuleActionResult:
        """Create a new auto-scaling rule for a deployment.

        Args:
            action: Action containing the rule creator specification

        Returns:
            CreateAutoScalingRuleActionResult: Result containing the created rule data
        """
        data = await self._deployment_repository.create_model_deployment_autoscaling_rule(
            action.creator
        )
        return CreateAutoScalingRuleActionResult(data=data)

    async def get_auto_scaling_rule(
        self, action: GetAutoScalingRuleAction
    ) -> GetAutoScalingRuleActionResult:
        """Get an auto-scaling rule by ID.

        Args:
            action: Action containing the rule ID

        Returns:
            GetAutoScalingRuleActionResult: Result containing the rule data
        """
        data = await self._deployment_repository.get_model_deployment_autoscaling_rule(
            action.auto_scaling_rule_id
        )
        return GetAutoScalingRuleActionResult(data=data)

    async def update_auto_scaling_rule(
        self, action: UpdateAutoScalingRuleAction
    ) -> UpdateAutoScalingRuleActionResult:
        """Update an existing auto-scaling rule.

        Args:
            action: Action containing the rule ID and modifier

        Returns:
            UpdateAutoScalingRuleActionResult: Result containing the updated rule data
        """
        await self._ensure_updated_replica_bounds(action.auto_scaling_rule_id, action.modifier)
        data = await self._deployment_repository.update_model_deployment_autoscaling_rule(
            action.auto_scaling_rule_id,
            action.modifier,
        )
        return UpdateAutoScalingRuleActionResult(data=data)

    async def _ensure_updated_replica_bounds(
        self, rule_id: UUID, modifier: ModelDeploymentAutoScalingRuleModifier
    ) -> None:
        """Compare the replica bounds an update leaves, filling an unchanged one from the
        stored rule."""
        min_replicas = modifier.min_replicas
        max_replicas = modifier.max_replicas
        if min_replicas.is_nop() and max_replicas.is_nop():
            return
        current = await self._deployment_repository.get_model_deployment_autoscaling_rule(rule_id)
        _ensure_replica_bounds(
            current.min_replicas if min_replicas.is_nop() else min_replicas.optional_value(),
            current.max_replicas if max_replicas.is_nop() else max_replicas.optional_value(),
        )

    async def delete_auto_scaling_rule(
        self, action: DeleteAutoScalingRuleAction
    ) -> DeleteAutoScalingRuleActionResult:
        """Delete an auto-scaling rule.

        Args:
            action: Action containing the rule ID to delete

        Returns:
            DeleteAutoScalingRuleActionResult: Result indicating success
        """
        success = await self._deployment_repository.delete_autoscaling_rule(
            action.auto_scaling_rule_id
        )
        return DeleteAutoScalingRuleActionResult(success=success)

    async def bulk_delete_auto_scaling_rules(
        self, action: BulkDeleteAutoScalingRulesAction
    ) -> PartialBulkResult[list[UUID]]:
        """Bulk delete auto-scaling rules, answering with the rules deleted per deployment."""
        deleted = set(
            await self._deployment_repository.bulk_delete_autoscaling_rules(
                list(action.rule_deployments)
            )
        )
        by_deployment: dict[DeploymentID, list[UUID]] = {
            deployment_id: [] for deployment_id in action.rule_deployments.values()
        }
        for rule_id, deployment_id in action.rule_deployments.items():
            if rule_id in deleted:
                by_deployment[deployment_id].append(rule_id)
        return PartialBulkResult(
            items=[
                PartialBulkEntityResult[list[UUID]].succeeded(deployment_id, rule_ids)
                for deployment_id, rule_ids in by_deployment.items()
            ]
        )

    async def partial_bulk_update_auto_scaling_rules(
        self, action: PartialBulkUpdateAutoScalingRulesAction
    ) -> BulkFieldOpsResult[ModelDeploymentAutoScalingRuleData]:
        """Update each named rule in its own transaction, answering for every one."""
        successes: dict[FieldIdentifier, ModelDeploymentAutoScalingRuleData] = {}
        errors: dict[FieldIdentifier, Exception] = {}
        for rule_id, modifier in action.modifiers.items():
            try:
                await self._ensure_updated_replica_bounds(rule_id, modifier)
                successes[
                    rule_id
                ] = await self._deployment_repository.update_model_deployment_autoscaling_rule(
                    rule_id, modifier
                )
            except BackendAIError as e:
                errors[rule_id] = e
        return BulkFieldOpsResult(successes=successes, errors=errors)

    async def partial_bulk_purge_auto_scaling_rules(
        self, action: PartialBulkPurgeAutoScalingRulesAction
    ) -> BulkFieldOpsResult[ModelDeploymentAutoScalingRuleData]:
        """Delete the named rules, answering for every one with the rule as it stood."""
        found: dict[FieldIdentifier, ModelDeploymentAutoScalingRuleData] = {}
        errors: dict[FieldIdentifier, Exception] = {}
        for rule_id in action.rule_ids:
            try:
                found[
                    rule_id
                ] = await self._deployment_repository.get_model_deployment_autoscaling_rule(rule_id)
            except BackendAIError as e:
                errors[rule_id] = e
        deleted = set(await self._deployment_repository.bulk_delete_autoscaling_rules(list(found)))
        successes: dict[FieldIdentifier, ModelDeploymentAutoScalingRuleData] = {}
        for found_id, data in found.items():
            if found_id in deleted:
                successes[found_id] = data
            else:
                errors[found_id] = AutoScalingRuleNotFound(f"Autoscaling rule {found_id} not found")
        return BulkFieldOpsResult(successes=successes, errors=errors)

    # ========== Access Token ==========

    async def _mint_endpoint_jwt(
        self,
        *,
        deployment_id: UUID,
        resource_group: str,
        user_uuid: UUID,
        expires_at: datetime,
    ) -> str:
        """Ask the deployment's app-proxy coordinator to mint an inference JWT.

        Resolves the coordinator behind the deployment's scaling group and
        delegates to :class:`AppProxyClient`. Raises
        :class:`InvalidAPIParameters` when the scaling group has no proxy
        target configured — an opaque local fallback would not pass the
        worker's HS256 check, so refusing here is the only safe option.
        """
        proxy_targets = await self._deployment_repository.fetch_resource_group_proxy_targets({
            resource_group
        })
        proxy_target = proxy_targets.get(resource_group)
        if proxy_target is None:
            raise InvalidAPIParameters(
                f"No app-proxy target configured for scaling group {resource_group!r}; "
                "cannot issue a deployment access token."
            )

        client = self._appproxy_client_pool.load_client(proxy_target.addr, proxy_target.api_token)
        response = await client.mint_endpoint_token(
            endpoint_id=deployment_id,
            body=MintEndpointTokenRequest(user_uuid=user_uuid, exp=expires_at),
        )
        return response.token

    async def create_access_token(
        self, action: CreateAccessTokenAction
    ) -> CreateAccessTokenActionResult:
        """Create a new access token for a model deployment.

        The token returned to the caller is a JWT issued by the app-proxy
        coordinator (signed with the coordinator's ``jwt_secret``). The
        inference frontend in the worker validates this JWT against the
        circuit id, so a randomly generated opaque token would always be
        rejected with 401.

        Args:
            action: CreateAccessTokenAction containing the creator spec.

        Returns:
            CreateAccessTokenActionResult with the created token data.
        """
        # Get endpoint info to retrieve domain, project, session_owner, resource_group
        endpoint_info = await self._deployment_repository.get_endpoint_info(action.deployment_id)

        expires_at = action.creator.expires_at
        jwt_token = await self._mint_endpoint_jwt(
            deployment_id=action.deployment_id,
            resource_group=endpoint_info.metadata.resource_group,
            user_uuid=endpoint_info.metadata.session_owner,
            expires_at=expires_at,
        )

        data = await self._deployment_repository.create_access_token(
            action.deployment_id,
            EndpointTokenCreator(
                domain=endpoint_info.metadata.domain,
                project_id=ProjectID(endpoint_info.metadata.project),
                session_owner_id=UserID(endpoint_info.metadata.session_owner),
                expires_at=expires_at,
                token=jwt_token,
            ),
        )
        return CreateAccessTokenActionResult(data=data)

    async def delete_access_token(
        self, action: DeleteAccessTokenAction
    ) -> DeleteAccessTokenActionResult:
        """Delete an access token."""
        await self._revoke_access_tokens([action.access_token_id])
        success = await self._deployment_repository.delete_access_token(action.access_token_id)
        return DeleteAccessTokenActionResult(success=success)

    async def _revoke_access_tokens(self, token_ids: list[UUID]) -> None:
        """Make the app-proxy worker reject the tokens before their rows are deleted.

        A resource group without a proxy target has no worker accepting the tokens, so it is skipped.
        """
        targets = await self._deployment_repository.get_access_token_revocation_targets(token_ids)
        if not targets:
            return
        tokens_by_resource_group: defaultdict[str, list[str]] = defaultdict(list)
        for target in targets:
            tokens_by_resource_group[target.resource_group].append(target.token)
        proxy_targets = await self._deployment_repository.fetch_resource_group_proxy_targets(
            set(tokens_by_resource_group)
        )
        for resource_group, tokens in tokens_by_resource_group.items():
            proxy_target = proxy_targets.get(resource_group)
            if proxy_target is None:
                continue
            client = self._appproxy_client_pool.load_client(
                proxy_target.addr, proxy_target.api_token
            )
            await client.revoke_endpoint_tokens(RevokeEndpointTokensRequest(tokens=tokens))

    async def bulk_delete_access_tokens(
        self, action: BulkDeleteAccessTokensAction
    ) -> BulkFieldOpsResult[ModelDeploymentAccessTokenData]:
        """Bulk delete access tokens."""
        await self._revoke_access_tokens(list(action.access_token_ids))
        deleted = await self._deployment_repository.bulk_delete_access_tokens(
            list(action.access_token_ids)
        )
        successes: dict[FieldIdentifier, ModelDeploymentAccessTokenData] = {
            DeploymentTokenID(token.id): token for token in deleted
        }
        errors: dict[FieldIdentifier, Exception] = {
            token_id: EndpointTokenNotFound(f"Access token {token_id} not found")
            for token_id in action.access_token_ids
            if token_id not in successes
        }
        return BulkFieldOpsResult(successes=successes, errors=errors)

    # ========== Replica Operations ==========

    # ========== Search Operations ==========
