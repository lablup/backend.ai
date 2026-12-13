"""
Mock-based unit tests for DeploymentService.

Tests verify service layer business logic using mocked repositories.
"""

from __future__ import annotations

import uuid
from collections.abc import Callable, Iterator
from datetime import UTC, datetime
from typing import cast, override
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.config import ModelDefinitionDraft
from ai.backend.common.contexts.user import with_user_context
from ai.backend.common.data.endpoint.types import EndpointLifecycle, ScalingState
from ai.backend.common.data.entity.auto_scaling_rule import AutoScalingRuleID
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.replica import ReplicaID
from ai.backend.common.data.entity.replica_group import ReplicaGroupID
from ai.backend.common.data.entity.runtime_variant import RuntimeVariantID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.data.model_deployment.types import DeploymentStrategy
from ai.backend.common.data.user.types import UserData, UserRole
from ai.backend.common.dto.appproxy_coordinator.v2.endpoint.response import (
    MintEndpointTokenResponse,
)
from ai.backend.common.schema.deployment import BlueGreenSpec, IntOrPercent, RollingUpdateSpec
from ai.backend.common.types import (
    AutoScalingMetricSource,
    ClusterMode,
    MountPermission,
    ResourceSlot,
)
from ai.backend.manager.clients.appproxy.client import AppProxyClient, AppProxyClientPool
from ai.backend.manager.data.deployment.access_token import ModelDeploymentAccessTokenCreator
from ai.backend.manager.data.deployment.creator import (
    ModelRevisionCreator,
    VFolderMountsCreator,
)
from ai.backend.manager.data.deployment.scale_modifier import ModelDeploymentAutoScalingRuleModifier
from ai.backend.manager.data.deployment.types import (
    ClusterConfigData,
    DeploymentInfo,
    DeploymentInfoSearchResult,
    DeploymentMetadata,
    DeploymentNetworkData,
    DeploymentOptions,
    DeploymentPolicyData,
    DeploymentPolicyUpsertResult,
    DeploymentState,
    ExecutionData,
    ExecutionSpec,
    ModelDeploymentAutoScalingRuleData,
    ModelMountConfigData,
    ModelRevisionData,
    ModelRuntimeConfigData,
    PresetAttributionData,
    ReplicaData,
    ResourceConfigData,
    ResourceSpec,
)
from ai.backend.manager.data.resource.types import ResourceGroupProxyTarget
from ai.backend.manager.errors.api import InvalidAPIParameters
from ai.backend.manager.models.deployment_policy.upserters import DeploymentPolicyUpserter
from ai.backend.manager.models.endpoint.creators import EndpointTokenCreator
from ai.backend.manager.models.endpoint.searchers import DeploymentInfoSearcher
from ai.backend.manager.models.specs.pagination import NoPagination, OffsetPagination
from ai.backend.manager.repositories.agent.repository import AgentRepository
from ai.backend.manager.repositories.base.querier import BatchQuerier
from ai.backend.manager.repositories.deployment.repository import DeploymentRepository
from ai.backend.manager.services.deployment.actions.access_token.create_access_token import (
    CreateAccessTokenAction,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.partial_bulk_update_auto_scaling_rules import (
    PartialBulkUpdateAutoScalingRulesAction,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.update_auto_scaling_rule import (
    UpdateAutoScalingRuleAction,
)
from ai.backend.manager.services.deployment.actions.deployment_policy.upsert_deployment_policy import (
    UpsertDeploymentPolicyAction,
)
from ai.backend.manager.services.deployment.actions.get_deployment_by_id import (
    GetDeploymentByIdAction,
)
from ai.backend.manager.services.deployment.actions.get_legacy_deployment_by_id import (
    GetLegacyDeploymentByIdAction,
)
from ai.backend.manager.services.deployment.actions.model_revision.add_model_revision import (
    AddModelRevisionAction,
)
from ai.backend.manager.services.deployment.actions.search_legacy_deployments import (
    GlobalSearchLegacyDeploymentsAction,
)
from ai.backend.manager.services.deployment.service import (
    DeploymentService,
    _convert_deployment_info_to_data,
    _convert_deployment_info_to_legacy_data,
)
from ai.backend.manager.sokovan.deployment.deployment_controller import DeploymentController
from ai.backend.manager.types import OptionalState, TriState


class DeploymentServiceBaseFixtures:
    """Base class containing shared fixtures for deployment service tests."""

    @pytest.fixture
    def mock_deployment_repository(self) -> MagicMock:
        """Mock DeploymentRepository for testing."""
        return MagicMock(spec=DeploymentRepository)

    @pytest.fixture
    def mock_agent_repository(self) -> MagicMock:
        return MagicMock(spec=AgentRepository)

    @pytest.fixture
    def mock_deployment_controller(self) -> MagicMock:
        """Mock DeploymentController for testing."""
        return MagicMock(spec=DeploymentController)

    @pytest.fixture
    def mock_appproxy_client_pool(self) -> MagicMock:
        """Mock AppProxyClientPool for testing."""
        return MagicMock(spec=AppProxyClientPool)

    @pytest.fixture
    def deployment_service(
        self,
        mock_deployment_controller: MagicMock,
        mock_deployment_repository: MagicMock,
        mock_agent_repository: MagicMock,
        mock_appproxy_client_pool: MagicMock,
    ) -> DeploymentService:
        """Create DeploymentService with mock dependencies."""
        return DeploymentService(
            deployment_controller=mock_deployment_controller,
            deployment_repository=mock_deployment_repository,
            agent_repository=mock_agent_repository,
            appproxy_client_pool=mock_appproxy_client_pool,
        )

    @pytest.fixture
    def deployment_policy_data(self) -> DeploymentPolicyData:
        """Sample deployment policy data for testing."""
        return DeploymentPolicyData(
            id=uuid.uuid4(),
            endpoint=uuid.uuid4(),
            strategy=DeploymentStrategy.ROLLING,
            strategy_spec=RollingUpdateSpec(
                max_surge=IntOrPercent(count=1),
                max_unavailable=IntOrPercent(count=0),
            ),
            created_at=datetime(2024, 1, 1, 0, 0, 0, tzinfo=UTC),
            updated_at=datetime(2024, 1, 1, 0, 0, 0, tzinfo=UTC),
        )

    @pytest.fixture
    def endpoint_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def policy_id(self) -> uuid.UUID:
        return uuid.uuid4()


class TestUpsertDeploymentPolicy(DeploymentServiceBaseFixtures):
    """Tests for DeploymentService.upsert_deployment_policy"""

    @pytest.fixture
    def rolling_upserter(self) -> DeploymentPolicyUpserter:
        return DeploymentPolicyUpserter(
            strategy=DeploymentStrategy.ROLLING,
            strategy_spec=RollingUpdateSpec(
                max_surge=IntOrPercent(count=2),
                max_unavailable=IntOrPercent(count=1),
            ),
        )

    @pytest.fixture
    def blue_green_upserter(self) -> DeploymentPolicyUpserter:
        return DeploymentPolicyUpserter(
            strategy=DeploymentStrategy.BLUE_GREEN,
            strategy_spec=BlueGreenSpec(auto_promote=True, promote_delay_seconds=30),
        )

    @pytest.fixture
    def blue_green_policy_data(self) -> DeploymentPolicyData:
        return DeploymentPolicyData(
            id=uuid.uuid4(),
            endpoint=uuid.uuid4(),
            strategy=DeploymentStrategy.BLUE_GREEN,
            strategy_spec=BlueGreenSpec(auto_promote=True, promote_delay_seconds=30),
            created_at=datetime(2024, 1, 1, 0, 0, 0, tzinfo=UTC),
            updated_at=datetime(2024, 1, 1, 0, 0, 0, tzinfo=UTC),
        )

    async def test_upsert_deployment_policy_insert(
        self,
        deployment_service: DeploymentService,
        mock_deployment_repository: MagicMock,
        deployment_policy_data: DeploymentPolicyData,
        endpoint_id: uuid.UUID,
        rolling_upserter: DeploymentPolicyUpserter,
    ) -> None:
        """Upsert should create a new policy when none exists (created=True)."""
        mock_deployment_repository.upsert_deployment_policy = AsyncMock(
            return_value=DeploymentPolicyUpsertResult(data=deployment_policy_data, created=True)
        )

        action = UpsertDeploymentPolicyAction(
            deployment_id=DeploymentID(endpoint_id), upserter=rolling_upserter
        )

        result = await deployment_service.upsert_deployment_policy(action)

        assert result.created is True
        assert result.data == deployment_policy_data
        mock_deployment_repository.upsert_deployment_policy.assert_called_once()
        call_args = mock_deployment_repository.upsert_deployment_policy.call_args[0]
        assert call_args[0] == endpoint_id
        assert call_args[1].strategy == DeploymentStrategy.ROLLING

    async def test_upsert_deployment_policy_update(
        self,
        deployment_service: DeploymentService,
        mock_deployment_repository: MagicMock,
        endpoint_id: uuid.UUID,
        blue_green_upserter: DeploymentPolicyUpserter,
        blue_green_policy_data: DeploymentPolicyData,
    ) -> None:
        """Upsert should update an existing policy (created=False)."""
        mock_deployment_repository.upsert_deployment_policy = AsyncMock(
            return_value=DeploymentPolicyUpsertResult(data=blue_green_policy_data, created=False)
        )

        action = UpsertDeploymentPolicyAction(
            deployment_id=DeploymentID(endpoint_id),
            upserter=blue_green_upserter,
        )

        result = await deployment_service.upsert_deployment_policy(action)

        assert result.created is False
        assert result.data == blue_green_policy_data
        assert result.data.strategy == DeploymentStrategy.BLUE_GREEN


class TestSearchDeploymentPolicies(DeploymentServiceBaseFixtures):
    """Tests for DeploymentService.search_deployment_policies"""

    @pytest.fixture
    def default_querier(self) -> BatchQuerier:
        return BatchQuerier(
            pagination=OffsetPagination(limit=10, offset=0),
            conditions=[],
            orders=[],
        )

    @pytest.fixture
    def paginated_querier(self) -> BatchQuerier:
        return BatchQuerier(
            pagination=OffsetPagination(limit=10, offset=10),
            conditions=[],
            orders=[],
        )


class ModelRevisionFixtures(DeploymentServiceBaseFixtures):
    """Fixtures for model revision tests."""

    @pytest.fixture(autouse=True)
    def _setup_default_repository_mocks(
        self,
        mock_deployment_repository: MagicMock,
        deployment_info: DeploymentInfo,
        revision_data: ModelRevisionData,
    ) -> None:
        """Set up default mock responses for repository methods used in add_model_revision."""
        mock_deployment_repository.get_endpoint_info = AsyncMock(return_value=deployment_info)
        mock_deployment_repository.create_revision_with_next_number = AsyncMock(
            return_value=revision_data
        )

    @pytest.fixture
    def deployment_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def image_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def model_vfolder_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def deployment_info(self, deployment_id: uuid.UUID) -> DeploymentInfo:
        return DeploymentInfo(
            primary_replica_group_id=ReplicaGroupID(uuid.uuid4()),
            id=DeploymentID(deployment_id),
            metadata=DeploymentMetadata(
                name="test-deployment",
                domain="default",
                project=uuid.uuid4(),
                resource_group="default",
                created_user=uuid.uuid4(),
                session_owner=uuid.uuid4(),
                created_at=datetime(2024, 1, 1, tzinfo=UTC),
                revision_history_limit=10,
            ),
            state=DeploymentState(
                lifecycle=EndpointLifecycle.READY,
                scaling_state=ScalingState.STABLE,
                retry_count=0,
            ),
            replica=ReplicaData(replica_count=1, desired_replica_count=None),
            network=DeploymentNetworkData(
                open_to_public=False, access_token_ids=None, url=None, preferred_domain_name=None
            ),
            options=DeploymentOptions(),
        )

    @pytest.fixture
    def revision_creator(
        self, image_id: uuid.UUID, model_vfolder_id: uuid.UUID
    ) -> ModelRevisionCreator:
        return ModelRevisionCreator(
            image_id=ImageID(image_id),
            resource_spec=ResourceSpec(
                cluster_mode=ClusterMode.SINGLE_NODE,
                cluster_size=1,
                resource_slots={"cpu": "4", "mem": "8g"},
                resource_opts={"shmem": "1g"},
            ),
            mounts=VFolderMountsCreator(
                model_vfolder_id=VFolderUUID(model_vfolder_id),
                model_definition_path="model-definition.yaml",
                model_mount_destination="/models",
                extra_mounts=[],
                model_mount_perm=None,
            ),
            execution=ExecutionSpec(
                startup_command="python serve.py",
                bootstrap_script="pip install -r requirements.txt",
                environ={"CUDA_VISIBLE_DEVICES": "0"},
                runtime_variant_id=RuntimeVariantID(uuid.uuid4()),
                callback_url=None,
            ),
            model_definition=ModelDefinitionDraft(),
        )

    @pytest.fixture
    def revision_data(self, image_id: uuid.UUID, model_vfolder_id: uuid.UUID) -> ModelRevisionData:
        return ModelRevisionData(
            id=DeploymentRevisionID(uuid.uuid4()),
            deployment_id=DeploymentID(uuid.uuid4()),
            revision_number=1,
            cluster_config=ClusterConfigData(
                mode=ClusterMode.SINGLE_NODE,
                size=1,
            ),
            resource_config=ResourceConfigData(
                resource_group_name="default",
                resource_slot=ResourceSlot({"cpu": "4", "mem": "8g"}),
            ),
            model_runtime_config=ModelRuntimeConfigData(
                runtime_variant_id=RuntimeVariantID(uuid.uuid4()),
            ),
            model_mount_config=ModelMountConfigData(
                vfolder_id=VFolderUUID(model_vfolder_id),
                mount_destination="/models",
                definition_path="model-definition.yaml",
                extra_mounts=[],
                model_mount_perm=MountPermission.READ_ONLY,
            ),
            image_id=ImageID(image_id),
            execution=ExecutionData(
                startup_command=None,
                bootstrap_script=None,
                callback_url=None,
            ),
            revision_preset=PresetAttributionData(preset_id=None, values=[]),
            created_at=datetime(2024, 1, 1, tzinfo=UTC),
        )

    @pytest.fixture
    def revision_creator_with_none_environ(
        self, image_id: uuid.UUID, model_vfolder_id: uuid.UUID
    ) -> ModelRevisionCreator:
        """Creator with None environ and resource_opts for edge case testing."""
        return ModelRevisionCreator(
            image_id=ImageID(image_id),
            resource_spec=ResourceSpec(
                cluster_mode=ClusterMode.SINGLE_NODE,
                cluster_size=1,
                resource_slots={"cpu": "2"},
                resource_opts=None,
            ),
            mounts=VFolderMountsCreator(
                model_vfolder_id=VFolderUUID(model_vfolder_id),
                model_definition_path=None,
                model_mount_destination="/models",
                extra_mounts=[],
                model_mount_perm=None,
            ),
            execution=ExecutionSpec(
                runtime_variant_id=RuntimeVariantID(uuid.uuid4()),
                environ=None,
            ),
            model_definition=ModelDefinitionDraft(),
        )


class TestAddModelRevision(ModelRevisionFixtures):
    """Tests for DeploymentService.add_model_revision — now delegates to controller."""

    @pytest.fixture
    def requester(self) -> UserData:
        return UserData(
            user_id=uuid.uuid4(),
            is_authorized=True,
            is_admin=False,
            is_superadmin=False,
            role=UserRole.USER,
            domain_name="default",
            domain_id=DomainID(uuid.uuid4()),
        )

    @pytest.fixture(autouse=True)
    def set_user_context(self, requester: UserData) -> Iterator[None]:
        with with_user_context(requester):
            yield

    async def test_add_model_revision_delegates_to_controller(
        self,
        deployment_service: DeploymentService,
        mock_deployment_controller: MagicMock,
        deployment_id: uuid.UUID,
        requester: UserData,
        revision_creator: ModelRevisionCreator,
        revision_data: ModelRevisionData,
    ) -> None:
        """add_model_revision delegates to the controller with the current user as requester.

        The service resolves the requesting user from the request context and
        forwards it as ``requester_id``; the controller owns the projection onto
        ``RevisionDraft`` + ``MountMetadata`` + ``preset_id`` and the optional
        activation step.
        """
        mock_deployment_controller.add_deployment_revision = AsyncMock(return_value=revision_data)

        action = AddModelRevisionAction(
            deployment_id=DeploymentID(deployment_id),
            adder=revision_creator,
            auto_activate=False,
        )
        result = await deployment_service.add_model_revision(action)

        assert result.revision == revision_data
        mock_deployment_controller.add_deployment_revision.assert_awaited_once_with(
            deployment_id=deployment_id,
            revision=revision_creator,
            requester_id=requester.user_id,
            auto_activate=False,
        )


class TestCreateAccessToken(DeploymentServiceBaseFixtures):
    """Regression tests for DeploymentService.create_access_token (BA-5881).

    The previous implementation persisted ``secrets.token_urlsafe(32)`` as the
    deployment access token, which app-proxy worker rejects with 401 because
    it expects a coordinator-signed JWT. These tests pin the new contract:
    the service must call the app-proxy coordinator to mint a JWT, persist it
    via the CreatorSpec, and return it to the caller.
    """

    @pytest.fixture
    def deployment_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def session_owner_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def project_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def deployment_info(
        self,
        deployment_id: uuid.UUID,
        session_owner_id: uuid.UUID,
        project_id: uuid.UUID,
    ) -> DeploymentInfo:
        return DeploymentInfo(
            primary_replica_group_id=ReplicaGroupID(uuid.uuid4()),
            id=DeploymentID(deployment_id),
            metadata=DeploymentMetadata(
                name="ba5881-test",
                domain="default",
                project=project_id,
                resource_group="default",
                created_user=uuid.uuid4(),
                session_owner=session_owner_id,
                created_at=datetime(2024, 1, 1, tzinfo=UTC),
                revision_history_limit=10,
            ),
            state=DeploymentState(
                lifecycle=EndpointLifecycle.READY,
                scaling_state=ScalingState.STABLE,
                retry_count=0,
            ),
            replica=ReplicaData(replica_count=1, desired_replica_count=None),
            network=DeploymentNetworkData(
                open_to_public=False, access_token_ids=None, url=None, preferred_domain_name=None
            ),
            options=DeploymentOptions(),
        )

    @pytest.fixture
    def sample_proxy_target(self) -> ResourceGroupProxyTarget:
        return ResourceGroupProxyTarget(
            addr="http://app-proxy.local:10200",
            api_token="proxy-api-token",
        )

    @pytest.fixture
    def sample_coordinator_jwt(self) -> str:
        # The exact bytes are irrelevant; the test only cares that this string
        # round-trips from the (mocked) coordinator into the persisted token.
        return "eyJhbGciOiJIUzI1NiJ9.coordinator-signed-payload.signature"

    @pytest.fixture
    def sample_token_row(
        self,
        deployment_id: uuid.UUID,
        sample_coordinator_jwt: str,
    ) -> MagicMock:
        row = MagicMock()
        row.id = uuid.uuid4()
        row.token = sample_coordinator_jwt
        row.endpoint = DeploymentID(deployment_id)
        row.expires_at = None
        row.created_at = datetime(2024, 1, 1, tzinfo=UTC)
        return row

    @pytest.fixture
    def configure_repository(
        self,
        mock_deployment_repository: MagicMock,
        deployment_info: DeploymentInfo,
        sample_proxy_target: ResourceGroupProxyTarget,
        sample_token_row: MagicMock,
    ) -> MagicMock:
        mock_deployment_repository.get_endpoint_info = AsyncMock(return_value=deployment_info)
        mock_deployment_repository.fetch_resource_group_proxy_targets = AsyncMock(
            return_value={deployment_info.metadata.resource_group: sample_proxy_target}
        )
        mock_deployment_repository.create_access_token = AsyncMock(return_value=sample_token_row)
        return mock_deployment_repository

    @pytest.fixture
    @override
    def mock_appproxy_client_pool(self, sample_coordinator_jwt: str) -> MagicMock:
        client = MagicMock(spec=AppProxyClient)
        client.mint_endpoint_token = AsyncMock(
            return_value=MintEndpointTokenResponse(token=sample_coordinator_jwt)
        )
        pool = MagicMock(spec=AppProxyClientPool)
        pool.load_client = MagicMock(return_value=client)
        return pool

    @pytest.fixture
    @override
    def deployment_service(
        self,
        mock_deployment_controller: MagicMock,
        mock_deployment_repository: MagicMock,
        mock_agent_repository: MagicMock,
        mock_appproxy_client_pool: MagicMock,
    ) -> DeploymentService:
        return DeploymentService(
            deployment_controller=mock_deployment_controller,
            deployment_repository=mock_deployment_repository,
            agent_repository=mock_agent_repository,
            appproxy_client_pool=mock_appproxy_client_pool,
        )

    async def test_persists_coordinator_jwt_instead_of_random(
        self,
        deployment_service: DeploymentService,
        configure_repository: MagicMock,
        deployment_id: uuid.UUID,
        sample_coordinator_jwt: str,
    ) -> None:
        """Regression: BA-5881. The token persisted via the CreatorSpec must
        be the JWT returned by the app-proxy coordinator, not a locally
        generated random string. If this fails, ``./bai deployment access-token
        create`` is producing tokens that app-proxy worker rejects with 401.
        """
        action = CreateAccessTokenAction(
            deployment_id=DeploymentID(deployment_id),
            creator=ModelDeploymentAccessTokenCreator(
                model_deployment_id=DeploymentID(deployment_id),
                expires_at=datetime(2099, 1, 1, tzinfo=UTC),
            ),
        )
        result = await deployment_service.create_access_token(action)

        assert result.data.token == sample_coordinator_jwt

        repo_call = configure_repository.create_access_token.await_args
        assert repo_call is not None
        creator = cast(EndpointTokenCreator, repo_call.args[1])
        assert creator.token == sample_coordinator_jwt


class TestConvertDeploymentInfoToData:
    """Regression test for ``_convert_deployment_info_to_data`` (BA-5963)."""

    @pytest.fixture
    def make_revision_data(self) -> Callable[[int], ModelRevisionData]:
        def make(revision_number: int) -> ModelRevisionData:
            return ModelRevisionData(
                id=DeploymentRevisionID(uuid.uuid4()),
                deployment_id=DeploymentID(uuid.uuid4()),
                revision_number=revision_number,
                cluster_config=ClusterConfigData(
                    mode=ClusterMode.SINGLE_NODE,
                    size=1,
                ),
                resource_config=ResourceConfigData(
                    resource_group_name="default",
                    resource_slot=ResourceSlot({"cpu": "1"}),
                ),
                model_runtime_config=ModelRuntimeConfigData(
                    runtime_variant_id=RuntimeVariantID(uuid.uuid4()),
                ),
                model_mount_config=ModelMountConfigData(
                    vfolder_id=VFolderUUID(uuid.uuid4()),
                    mount_destination="/models",
                    definition_path="model-definition.yaml",
                    extra_mounts=[],
                    model_mount_perm=MountPermission.READ_ONLY,
                ),
                created_at=datetime(2024, 1, 1, tzinfo=UTC),
                image_id=ImageID(uuid.uuid4()),
                execution=ExecutionData(
                    startup_command=None,
                    bootstrap_script=None,
                    callback_url=None,
                ),
                revision_preset=PresetAttributionData(preset_id=None, values=[]),
            )

        return make

    def test_current_revision_resolved_by_id_match_not_list_order(
        self,
        make_revision_data: Callable[[int], ModelRevisionData],
    ) -> None:
        """Pin: revision lookup must use explicit ``current_revision_id``, not list[0]."""
        deploying_data = make_revision_data(1)
        current_data = make_revision_data(2)

        deployment_info = DeploymentInfo(
            primary_replica_group_id=ReplicaGroupID(uuid.uuid4()),
            id=DeploymentID(uuid.uuid4()),
            metadata=DeploymentMetadata(
                name="ba5963-test",
                domain="default",
                project=uuid.uuid4(),
                resource_group="default",
                created_user=uuid.uuid4(),
                session_owner=uuid.uuid4(),
                created_at=datetime(2024, 1, 1, tzinfo=UTC),
                revision_history_limit=10,
            ),
            state=DeploymentState(
                lifecycle=EndpointLifecycle.DEPLOYING,
                scaling_state=ScalingState.STABLE,
                retry_count=0,
            ),
            replica=ReplicaData(replica_count=1, desired_replica_count=None),
            network=DeploymentNetworkData(
                open_to_public=False, access_token_ids=None, url=None, preferred_domain_name=None
            ),
            options=DeploymentOptions(),
            current_revision_id=current_data.id,
            deploying_revision_id=deploying_data.id,
            current_revision=current_data,
            deploying_revision=deploying_data,
        )

        deployment_data = _convert_deployment_info_to_data(deployment_info)

        assert deployment_data.current_revision_id == current_data.id
        assert deployment_data.deploying_revision_id == deploying_data.id
        assert deployment_data.current_revision_id != deployment_data.deploying_revision_id

        # The full current revision now lives on the legacy (REST v1) projection.
        legacy_data = _convert_deployment_info_to_legacy_data(deployment_info)
        assert legacy_data.revision is not None
        assert legacy_data.revision.id == current_data.id

    def test_read_returns_the_deployment_replica_ids(self) -> None:
        """Both projections carry the replica ids the repository read filled in."""
        replica_ids = [uuid.uuid4() for _ in range(3)]
        deployment_info = _make_deployment_info(replica_ids=replica_ids)

        deployment_data = _convert_deployment_info_to_data(deployment_info)
        legacy_data = _convert_deployment_info_to_legacy_data(deployment_info)

        assert deployment_data.replica_state.replica_ids == replica_ids
        assert legacy_data.replica_state.replica_ids == replica_ids

    def test_read_falls_back_to_bare_ids_when_unfilled(self) -> None:
        """A write-path result that left the replica ids unset reads as bare ``[]``."""
        deployment_info = _make_deployment_info(replica_ids=None)

        deployment_data = _convert_deployment_info_to_data(deployment_info)
        legacy_data = _convert_deployment_info_to_legacy_data(deployment_info)

        assert deployment_data.replica_state.replica_ids == []
        assert legacy_data.replica_state.replica_ids == []


class TestDeploymentReplicaIdReads(DeploymentServiceBaseFixtures):
    """The deployment reads answer the replica ids the repository read filled in.

    Regression: the reads returned a bare ``replica_ids=[]`` because the converters
    had no source for them (BEP-1013 replicaManagement.replicas).
    """

    @pytest.fixture
    def replica_ids(self) -> list[ReplicaID]:
        return [ReplicaID(uuid.uuid4()) for _ in range(3)]

    @pytest.fixture
    def deployment_id(self) -> DeploymentID:
        return DeploymentID(uuid.uuid4())

    @pytest.fixture
    def deployment_info(
        self, deployment_id: uuid.UUID, replica_ids: list[uuid.UUID]
    ) -> DeploymentInfo:
        return _make_deployment_info(
            deployment_id=deployment_id, replica_ids=replica_ids
        )

    async def test_get_returns_the_deployment_replica_ids(
        self,
        deployment_service: DeploymentService,
        mock_deployment_repository: MagicMock,
        deployment_id: uuid.UUID,
        deployment_info: DeploymentInfo,
        replica_ids: list[uuid.UUID],
    ) -> None:
        mock_deployment_repository.get_endpoint_info = AsyncMock(return_value=deployment_info)

        result = await deployment_service.get_deployment_by_id(
            GetDeploymentByIdAction(deployment_id=DeploymentID(deployment_id))
        )

        assert result.data.replica_state.replica_ids == replica_ids

    async def test_legacy_get_returns_the_deployment_replica_ids(
        self,
        deployment_service: DeploymentService,
        mock_deployment_repository: MagicMock,
        deployment_id: uuid.UUID,
        deployment_info: DeploymentInfo,
        replica_ids: list[uuid.UUID],
    ) -> None:
        mock_deployment_repository.get_legacy_endpoint_info = AsyncMock(
            return_value=deployment_info
        )

        result = await deployment_service.get_legacy_deployment_by_id(
            GetLegacyDeploymentByIdAction(deployment_id=DeploymentID(deployment_id))
        )

        assert result.data.replica_state.replica_ids == replica_ids

    async def test_legacy_search_returns_the_deployment_replica_ids(
        self,
        deployment_service: DeploymentService,
        mock_deployment_repository: MagicMock,
        deployment_info: DeploymentInfo,
        replica_ids: list[uuid.UUID],
    ) -> None:
        mock_deployment_repository.search_legacy_endpoints = AsyncMock(
            return_value=DeploymentInfoSearchResult(
                items=[deployment_info],
                total_count=1,
                has_next_page=False,
                has_previous_page=False,
            )
        )

        result = await deployment_service.search_legacy_deployments(
            GlobalSearchLegacyDeploymentsAction(searcher=DeploymentInfoSearcher(NoPagination()))
        )

        (data,) = result.data
        assert data.replica_state.replica_ids == replica_ids


class TestUpdateAutoScalingRuleReplicaBounds(DeploymentServiceBaseFixtures):
    @pytest.fixture
    def rule_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def repository_with_rule(
        self, mock_deployment_repository: MagicMock, rule_id: uuid.UUID, endpoint_id: uuid.UUID
    ) -> MagicMock:
        """The stored rule allows 1 to 3 replicas."""
        mock_deployment_repository.get_model_deployment_autoscaling_rule = AsyncMock(
            return_value=ModelDeploymentAutoScalingRuleData(
                id=rule_id,
                model_deployment_id=endpoint_id,
                metric_source=AutoScalingMetricSource.KERNEL,
                metric_name="cpu_util",
                min_threshold=None,
                max_threshold=None,
                step_size=1,
                time_window=60,
                min_replicas=1,
                max_replicas=3,
                created_at=datetime.now(UTC),
                last_triggered_at=None,
            )
        )
        mock_deployment_repository.update_model_deployment_autoscaling_rule = AsyncMock()
        return mock_deployment_repository

    @pytest.mark.parametrize(
        "modifier",
        [
            ModelDeploymentAutoScalingRuleModifier(
                min_replicas=TriState.update(5), max_replicas=TriState.update(4)
            ),
            ModelDeploymentAutoScalingRuleModifier(min_replicas=TriState.update(4)),
            ModelDeploymentAutoScalingRuleModifier(max_replicas=TriState.update(0)),
        ],
        ids=["both-given", "min-above-stored-max", "max-below-stored-min"],
    )
    async def test_min_greater_than_max_after_the_update_is_rejected(
        self,
        deployment_service: DeploymentService,
        endpoint_id: uuid.UUID,
        repository_with_rule: MagicMock,
        rule_id: uuid.UUID,
        modifier: ModelDeploymentAutoScalingRuleModifier,
    ) -> None:
        with pytest.raises(InvalidAPIParameters):
            await deployment_service.update_auto_scaling_rule(
                UpdateAutoScalingRuleAction(
                    deployment_id=DeploymentID(endpoint_id),
                    auto_scaling_rule_id=rule_id,
                    modifier=modifier,
                )
            )

        repository_with_rule.update_model_deployment_autoscaling_rule.assert_not_called()

    @pytest.mark.parametrize(
        "modifier",
        [
            ModelDeploymentAutoScalingRuleModifier(min_replicas=TriState.update(3)),
            ModelDeploymentAutoScalingRuleModifier(
                min_replicas=TriState.update(5), max_replicas=TriState.nullify()
            ),
            ModelDeploymentAutoScalingRuleModifier(step_size=OptionalState.update(2)),
        ],
        ids=["min-equal-to-stored-max", "max-cleared", "replicas-untouched"],
    )
    async def test_valid_bounds_after_the_update_are_saved(
        self,
        deployment_service: DeploymentService,
        endpoint_id: uuid.UUID,
        repository_with_rule: MagicMock,
        rule_id: uuid.UUID,
        modifier: ModelDeploymentAutoScalingRuleModifier,
    ) -> None:
        await deployment_service.update_auto_scaling_rule(
            UpdateAutoScalingRuleAction(
                deployment_id=DeploymentID(endpoint_id),
                auto_scaling_rule_id=rule_id,
                modifier=modifier,
            )
        )

        repository_with_rule.update_model_deployment_autoscaling_rule.assert_awaited_once()

    async def test_bulk_update_refuses_only_the_rule_whose_bounds_cross(
        self,
        deployment_service: DeploymentService,
        repository_with_rule: MagicMock,
    ) -> None:
        crossing = AutoScalingRuleID(uuid.uuid4())
        valid = AutoScalingRuleID(uuid.uuid4())
        valid_modifier = ModelDeploymentAutoScalingRuleModifier(min_replicas=TriState.update(3))

        result = await deployment_service.partial_bulk_update_auto_scaling_rules(
            PartialBulkUpdateAutoScalingRulesAction(
                modifiers={
                    crossing: ModelDeploymentAutoScalingRuleModifier(
                        min_replicas=TriState.update(4)
                    ),
                    valid: valid_modifier,
                }
            )
        )

        assert isinstance(result.errors[crossing], InvalidAPIParameters)
        assert set(result.successes) == {valid}
        repository_with_rule.update_model_deployment_autoscaling_rule.assert_awaited_once_with(
            valid, valid_modifier
        )


def _make_deployment_info(
    *,
    deployment_id: uuid.UUID | None = None,
    replica_ids: list[uuid.UUID] | None = None,
) -> DeploymentInfo:
    """A deployment the repository read has filled with ``replica_ids``."""
    return DeploymentInfo(
        primary_replica_group_id=ReplicaGroupID(uuid.uuid4()),
        id=DeploymentID(deployment_id or uuid.uuid4()),
        metadata=DeploymentMetadata(
            name="replica-ids-test",
            domain="default",
            project=uuid.uuid4(),
            resource_group="default",
            created_user=uuid.uuid4(),
            session_owner=uuid.uuid4(),
            created_at=datetime(2024, 1, 1, tzinfo=UTC),
            revision_history_limit=10,
        ),
        state=DeploymentState(
            lifecycle=EndpointLifecycle.READY,
            scaling_state=ScalingState.STABLE,
            retry_count=0,
        ),
        replica=ReplicaData(replica_count=len(replica_ids or []), desired_replica_count=None),
        network=DeploymentNetworkData(
            open_to_public=False, access_token_ids=None, url=None, preferred_domain_name=None
        ),
        options=DeploymentOptions(),
        replica_ids=replica_ids,
    )
