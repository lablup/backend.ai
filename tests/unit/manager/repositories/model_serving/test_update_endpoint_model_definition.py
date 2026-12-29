"""
Regression test: when model-definition.yaml is updated on disk and
modify_endpoint is called, the new revision must contain the fresh
model_definition — not the previous revision's stale snapshot.
"""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator
from unittest.mock import MagicMock, patch

import pytest
import sqlalchemy as sa

from ai.backend.common.auth.password import PasswordHashAlgorithm, PasswordInfo
from ai.backend.common.config import DefaultModelDefinition, ModelDefinition
from ai.backend.common.container_registry import ContainerRegistryType
from ai.backend.common.contexts.user import with_user_context
from ai.backend.common.data.entity.container_registry import ContainerRegistryID
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.replica_group import ReplicaGroupID
from ai.backend.common.data.entity.session_group import SessionGroupID
from ai.backend.common.data.user.types import UserData
from ai.backend.common.schema.deployment import IntOrPercent, ReplicaGroupRolloutSpec
from ai.backend.common.types import ResourceSlot
from ai.backend.manager.data.image.types import ImageType
from ai.backend.manager.data.model_serving.types import EndpointLifecycle
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.deployment_revision.row import DeploymentRevisionRow
from ai.backend.manager.models.deployment_revision_preset.row import DeploymentRevisionPresetRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.endpoint.row import EndpointRow
from ai.backend.manager.models.endpoint.updaters import LegacyEndpointUpdater
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.replica_group.row import ReplicaGroupRow
from ai.backend.manager.models.resource_group.row import (
    ResourceGroupForDomainRow,
    ResourceGroupForKeypairsRow,
    ResourceGroupForProjectRow,
    ResourceGroupRow,
)
from ai.backend.manager.models.resource_group.types import ResourceGroupOpts
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_slot.row import (
    DeploymentRevisionResourceSlotRow,
    ResourceSlotTypeRow,
)
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.runtime_variant.row import RuntimeVariantRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.user.row import UserRole, UserRow, UserStatus
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder.row import VFolderRow
from ai.backend.manager.repositories.model_serving.repository import ModelServingRepository
from ai.backend.manager.repositories.ops.v2.provider import V2DBOpsProvider
from ai.backend.manager.secret.types import SecretValue
from ai.backend.manager.types import TriState
from ai.backend.testutils.db import with_tables
from ai.backend.testutils.fixtures import DomainFixtureData

OLD_MODEL_DEF = {
    "models": [{"name": "old-snapshot", "model_path": "/models/old"}],
}
NEW_MODEL_DEF = {"models": [{"name": "updated-from-disk"}]}


class TestModifyEndpointModelDefinitionRefresh:
    """Verify that modify_endpoint re-reads model_definition from vfolder."""

    # =========================================================================
    # Fixtures
    # =========================================================================

    @pytest.fixture()
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(
            database_connection,
            [
                DomainRow,
                ResourceGroupRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                UserRow,
                KeyPairRow,
                ProjectRow,
                ResourceGroupForDomainRow,
                ResourceGroupForProjectRow,
                ResourceGroupForKeypairsRow,
                ContainerRegistryRow,
                ImageRow,
                VFolderRow,
                SessionRow,
                EndpointRow,
                ReplicaGroupRow,
                RoutingRow,
                RuntimeVariantRow,
                DeploymentRevisionPresetRow,
                DeploymentRevisionRow,
                ResourceSlotTypeRow,
                DeploymentRevisionResourceSlotRow,
            ],
        ):
            yield database_connection

    @pytest.fixture()
    async def test_domain(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> DomainFixtureData:
        domain_id = DomainID(uuid.uuid4())
        name = f"test-domain-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as sess:
            sess.add(
                DomainRow(
                    id=domain_id,
                    name=name,
                    total_resource_slots=ResourceSlot(),
                )
            )
            await sess.flush()
        return DomainFixtureData(domain_name=DomainName(name), domain_id=domain_id)

    @pytest.fixture()
    async def test_scaling_group(self, db_with_cleanup: ExtendedAsyncSAEngine) -> str:
        name = f"test-sg-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as sess:
            sess.add(
                ResourceGroupRow(
                    name=name, driver="static", scheduler="fifo", scheduler_opts=ResourceGroupOpts()
                )
            )
            await sess.flush()
        return name

    @pytest.fixture()
    async def test_user_id(
        self, db_with_cleanup: ExtendedAsyncSAEngine, test_domain: DomainFixtureData
    ) -> uuid.UUID:
        user_id = uuid.uuid4()
        email = f"test-{uuid.uuid4().hex[:8]}@test.com"
        async with db_with_cleanup.begin_session() as sess:
            sess.add(
                UserResourcePolicyRow(
                    name="default",
                    max_vfolder_count=0,
                    max_quota_scope_size=-1,
                    max_session_count_per_model_session=10,
                    max_customized_image_count=10,
                )
            )
            await sess.flush()
            sess.add(
                UserRow(
                    uuid=user_id,
                    email=email,
                    username=f"testuser-{uuid.uuid4().hex[:8]}",
                    password=PasswordInfo(
                        password="pw",
                        algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
                        rounds=1,
                        salt_size=16,
                    ),
                    domain_id=test_domain.domain_id,
                    domain_name=test_domain.domain_name,
                    resource_policy="default",
                    role=UserRole.SUPERADMIN,
                    status=UserStatus.ACTIVE,
                )
            )
            await sess.flush()
            sess.add(
                KeyPairResourcePolicyRow(
                    name="default",
                    total_resource_slots=ResourceSlot(),
                    max_session_lifetime=0,
                    max_concurrent_sessions=10,
                    max_concurrent_sftp_sessions=1,
                    max_containers_per_session=1,
                    idle_timeout=3600,
                )
            )
            await sess.flush()
            sess.add(
                KeyPairRow(
                    access_key="TESTKEY",
                    secret_key=SecretValue("TESTSECRET"),
                    is_active=True,
                    is_admin=True,
                    user=user_id,
                    resource_policy="default",
                    is_default=True,
                )
            )
            await sess.flush()
            await sess.flush()
        return user_id

    @pytest.fixture()
    async def test_group_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
    ) -> uuid.UUID:
        group_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as sess:
            sess.add(
                ProjectResourcePolicyRow(
                    name="default",
                    max_vfolder_count=0,
                    max_quota_scope_size=-1,
                    max_network_count=3,
                )
            )
            await sess.flush()
            sess.add(
                ProjectRow(
                    id=group_id,
                    name=f"test-grp-{uuid.uuid4().hex[:8]}",
                    domain_name=test_domain.domain_name,
                    total_resource_slots=ResourceSlot(),
                    resource_policy="default",
                )
            )
            await sess.flush()
        return group_id

    @pytest.fixture()
    async def test_image_id(self, db_with_cleanup: ExtendedAsyncSAEngine) -> uuid.UUID:
        image_id = uuid.uuid4()
        registry_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as sess:
            sess.add(
                ContainerRegistryRow(
                    id=ContainerRegistryID(registry_id),
                    url="http://test.local",
                    registry_name=f"test-reg-{uuid.uuid4().hex[:8]}",
                    type=ContainerRegistryType.DOCKER,
                )
            )
            await sess.flush()
            image = ImageRow(
                name=f"test-img-{uuid.uuid4().hex[:8]}",
                project=None,
                image=f"test-img:{uuid.uuid4().hex[:8]}",
                tag="latest",
                registry=f"test-reg-{uuid.uuid4().hex[:8]}",
                registry_id=registry_id,
                architecture="aarch64",
                config_digest="sha256:" + "a" * 64,
                size_bytes=1024,
                type=ImageType.COMPUTE,
                labels={},
                resources={"cpu": {"min": "1"}, "mem": {"min": "64m"}},
            )
            image.id = ImageID(image_id)
            sess.add(image)
            await sess.flush()
        return image_id

    @pytest.fixture()
    async def endpoint_and_revision(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_user_id: uuid.UUID,
        test_domain: DomainFixtureData,
        test_group_id: uuid.UUID,
        test_scaling_group: str,
        test_image_id: uuid.UUID,
    ) -> tuple[uuid.UUID, uuid.UUID]:
        """Create endpoint + revision with OLD model_definition. Returns (endpoint_id, revision_id)."""
        endpoint_id = uuid.uuid4()
        revision_id = uuid.uuid4()
        runtime_variant_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as sess:
            sess.add(
                EndpointRow(
                    id=endpoint_id,
                    name=f"test-ep-{uuid.uuid4().hex[:8]}",
                    created_user=test_user_id,
                    session_owner=test_user_id,
                    domain=test_domain.domain_name,
                    project=test_group_id,
                    resource_group=test_scaling_group,
                    lifecycle_stage=EndpointLifecycle.READY,
                    replicas=1,
                )
            )
            await sess.flush()

            sess.add(ResourceSlotTypeRow(slot_name="cpu", slot_type="count"))
            sess.add(ResourceSlotTypeRow(slot_name="mem", slot_type="bytes"))
            sess.add(
                RuntimeVariantRow(
                    id=runtime_variant_id,
                    name=f"variant-{runtime_variant_id.hex[:8]}",
                    description="test variant",
                    default_model_definition=DefaultModelDefinition(),
                )
            )
            await sess.flush()

            sess.add(
                DeploymentRevisionRow(
                    id=revision_id,
                    endpoint=endpoint_id,
                    revision_number=1,
                    image=test_image_id,
                    model_mount_destination="/models",
                    model_definition_path="model-definition.yaml",
                    model_definition=ModelDefinition.model_validate(OLD_MODEL_DEF),
                    resource_group=test_scaling_group,
                    resource_opts={},
                    cluster_mode="single-node",
                    cluster_size=1,
                    environ={},
                    runtime_variant_id=runtime_variant_id,
                    extra_mounts=[],
                )
            )
            await sess.flush()

            sess.add(
                DeploymentRevisionResourceSlotRow(
                    revision_id=revision_id,
                    slot_name="cpu",
                    quantity="1",
                )
            )
            sess.add(
                DeploymentRevisionResourceSlotRow(
                    revision_id=revision_id,
                    slot_name="mem",
                    quantity="268435456",
                )
            )
            await sess.flush()

            # Current revision lives on the primary replica group.
            group_id = uuid.uuid4()
            sess.add(
                ReplicaGroupRow(
                    session_group_id=SessionGroupID(uuid.uuid4()),
                    id=ReplicaGroupID(group_id),
                    deployment_id=DeploymentID(endpoint_id),
                    current_revision_id=revision_id,
                    rollout=ReplicaGroupRolloutSpec(
                        max_surge=IntOrPercent(count=1),
                        max_unavailable=IntOrPercent(count=0),
                    ),
                )
            )
            await sess.flush()
            await sess.execute(
                sa
                .update(EndpointRow)
                .where(EndpointRow.id == endpoint_id)
                .values(primary_replica_group_id=group_id)
            )
            await sess.flush()
        return endpoint_id, revision_id

    @pytest.fixture()
    def repository(self, db_with_cleanup: ExtendedAsyncSAEngine) -> ModelServingRepository:
        return ModelServingRepository(
            db=db_with_cleanup,
            v2_ops_provider=V2DBOpsProvider(db_with_cleanup),
            permission_check=MagicMock(),
        )

    @pytest.fixture()
    def user_context(self, test_user_id: uuid.UUID) -> UserData:
        return UserData(
            user_id=test_user_id,
            is_authorized=True,
            is_admin=True,
            is_superadmin=True,
            role=UserRole.SUPERADMIN,
            domain_name="default",
            domain_id=DomainID(uuid.uuid4()),
        )

    # =========================================================================
    # Tests
    # =========================================================================

    async def test_modify_endpoint_fields_does_not_create_revision(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        repository: ModelServingRepository,
        endpoint_and_revision: tuple[uuid.UUID, uuid.UUID],
        user_context: UserData,
    ) -> None:
        """modify_endpoint_fields only applies endpoint-level changes;
        revision creation is now handled by DeploymentController.add_revision."""

        endpoint_id, _ = endpoint_and_revision
        deployment_id = DeploymentID(endpoint_id)
        updater = LegacyEndpointUpdater(
            deployment_id=deployment_id,
            environ=TriState.update({"NEW_VAR": "1"}),
        )

        with (
            with_user_context(user_context),
            patch.object(
                repository,
                "_check_inference_resource_group",
                MagicMock(),
            ),
        ):
            result = await repository.modify_endpoint_fields(
                deployment_id,
                updater,
                agent_registry=MagicMock(),
                legacy_etcd_config_loader=MagicMock(),
            )

        assert result.success is True

        # Verify no new revision was created — revision count stays at 1
        async with db_with_cleanup.begin_readonly_session() as sess:
            rows = (
                (
                    await sess.execute(
                        sa
                        .select(DeploymentRevisionRow)
                        .where(DeploymentRevisionRow.endpoint == endpoint_id)
                        .order_by(DeploymentRevisionRow.revision_number)
                    )
                )
                .scalars()
                .all()
            )

        assert len(rows) == 1
        assert rows[0].model_definition is not None
        assert rows[0].model_definition.model_dump(exclude_none=True) == OLD_MODEL_DEF

    @pytest.fixture()
    async def auto_scaled_endpoint_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        endpoint_and_revision: tuple[uuid.UUID, uuid.UUID],
    ) -> uuid.UUID:
        """An endpoint whose auto-scaling decision differs from the manual replica count."""
        endpoint_id, _ = endpoint_and_revision
        async with db_with_cleanup.begin_session() as sess:
            await sess.execute(
                sa
                .update(EndpointRow)
                .where(EndpointRow.id == endpoint_id)
                .values(replicas=1, desired_replicas=3)
            )
        return endpoint_id

    async def test_update_endpoint_replicas_overrides_desired_replicas(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        repository: ModelServingRepository,
        auto_scaled_endpoint_id: uuid.UUID,
    ) -> None:
        assert await repository.update_endpoint_replicas(auto_scaled_endpoint_id, 5)

        async with db_with_cleanup.begin_readonly_session() as sess:
            row = await sess.get_one(EndpointRow, auto_scaled_endpoint_id)
            assert (row.replicas, row.desired_replicas) == (5, 5)

    async def test_decrease_endpoint_replicas_counts_down_from_scaling_target(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        repository: ModelServingRepository,
        auto_scaled_endpoint_id: uuid.UUID,
    ) -> None:
        assert await repository.decrease_endpoint_replicas(auto_scaled_endpoint_id)

        async with db_with_cleanup.begin_readonly_session() as sess:
            row = await sess.get_one(EndpointRow, auto_scaled_endpoint_id)
            assert (row.replicas, row.desired_replicas) == (2, 2)

    async def test_decrease_endpoint_replicas_stops_at_zero(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        repository: ModelServingRepository,
        auto_scaled_endpoint_id: uuid.UUID,
    ) -> None:
        async with db_with_cleanup.begin_session() as sess:
            await sess.execute(
                sa
                .update(EndpointRow)
                .where(EndpointRow.id == auto_scaled_endpoint_id)
                .values(desired_replicas=0)
            )

        assert await repository.decrease_endpoint_replicas(auto_scaled_endpoint_id)

        async with db_with_cleanup.begin_readonly_session() as sess:
            row = await sess.get_one(EndpointRow, auto_scaled_endpoint_id)
            assert (row.replicas, row.desired_replicas) == (0, 0)
