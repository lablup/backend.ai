"""
Integration tests for check_presets method.

Tests verify that occupied slots are calculated from actual kernel states
(RUNNING, TERMINATING) instead of cached AgentRow.occupied_slots.

Addresses BA-3054: Wrong parse of inference metrics.
"""

import uuid
from collections.abc import AsyncGenerator
from datetime import datetime, timedelta
from decimal import Decimal
from unittest.mock import AsyncMock, MagicMock

import pytest
import sqlalchemy as sa
from dateutil.tz import tzutc
from sqlalchemy.ext.asyncio import AsyncSession as SASession

from ai.backend.common.auth.password import PasswordHashAlgorithm, PasswordInfo
from ai.backend.common.data.entity.agent import AgentUUID
from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.data.user.types import UserRole
from ai.backend.common.types import (
    AccessKey,
    AgentId,
    AgentSelectionStrategy,
    ClusterMode,
    ResourceSlot,
    SessionId,
    SessionResult,
    SessionTypes,
    SlotName,
    SlotQuantity,
    SlotTypes,
)
from ai.backend.manager.data.agent.types import AgentStatus
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.session.types import SessionStatus
from ai.backend.manager.errors.resource import ProjectNotFound
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.deployment_auto_scaling_policy.row import (
    DeploymentAutoScalingPolicyRow,
)
from ai.backend.manager.models.deployment_policy.row import DeploymentPolicyRow
from ai.backend.manager.models.deployment_revision.row import DeploymentRevisionRow
from ai.backend.manager.models.deployment_revision_preset.row import DeploymentRevisionPresetRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.endpoint.row import EndpointRow
from ai.backend.manager.models.entity_label.row import EntityLabelRow
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.replica_group.row import ReplicaGroupRow
from ai.backend.manager.models.resource_group.row import (
    ResourceGroupRow,
    sgroups_for_domains,
    sgroups_for_groups,
    sgroups_for_keypairs,
)
from ai.backend.manager.models.resource_group.types import ResourceGroupOpts
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_preset.row import ResourcePresetRow
from ai.backend.manager.models.resource_slot.row import (
    AgentResourceRow,
    ResourceAllocationRow,
    ResourceSlotTypeRow,
)
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.runtime_variant.row import RuntimeVariantRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.user.row import UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder.row import VFolderRow
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.entity_membership_cap import (
    EntityMembershipCapRow,
)
from ai.backend.manager.models.virtual_entity.entity_membership_field import (
    EntityMembershipFieldRow,
)
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.manager.repositories.ops.v2.share.provider import ShareOpsProvider
from ai.backend.manager.repositories.resource_preset.repository import (
    ResourcePresetRepository,
)
from ai.backend.manager.repositories.resource_preset.types import (
    CheckPresetsResult,
)
from ai.backend.manager.secret.types import SecretValue
from ai.backend.testutils.db import with_tables
from ai.backend.testutils.fixtures import DomainFixtureData
from ai.backend.testutils.virtual_entity import VirtualEntitySeeder


async def _agent_uuid(db_sess: SASession, agent_id: str) -> AgentUUID:
    """The agent's entity id, which the slot row records beside its name."""
    return (await db_sess.scalars(sa.select(AgentRow.uuid).where(AgentRow.id == agent_id))).one()


def _qty(slots: list[SlotQuantity], name: str) -> Decimal:
    """Find a SlotQuantity by slot_name and return its quantity."""
    return next(
        (sq.quantity for sq in slots if sq.slot_name == name),
        Decimal("0"),
    )


class TestCheckPresetsOccupiedSlots:
    """
    Integration tests for check_presets verifying occupied slot calculation
    from actual kernel statuses (RUNNING, TERMINATING) instead of cached values.
    """

    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        """Database connection with tables created. TRUNCATE CASCADE handles cleanup."""
        async with with_tables(
            database_connection,
            [
                # FK dependency order: parents before children
                DomainRow,
                ResourceGroupRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                RoleRow,
                UserRoleRow,
                UserRow,
                KeyPairRow,
                ProjectRow,
                ContainerRegistryRow,
                ImageRow,
                VFolderRow,
                EndpointRow,
                DeploymentPolicyRow,
                DeploymentAutoScalingPolicyRow,
                RuntimeVariantRow,
                DeploymentRevisionPresetRow,
                DeploymentRevisionRow,
                SessionRow,
                AgentRow,
                KernelRow,
                ReplicaGroupRow,
                RoutingRow,
                ResourcePresetRow,
                ResourceSlotTypeRow,
                AgentResourceRow,
                ResourceAllocationRow,
                sgroups_for_domains,  # association table
                sgroups_for_keypairs,  # association table
                sgroups_for_groups,  # association table
                VirtualEntityRow,
                ScopeBindingRow,
                EntityLabelRow,
                EntityMembershipRow,
                EntityMembershipCapRow,
                EntityMembershipFieldRow,
            ],
        ):
            # Seed default resource slot types (FK target for normalized tables)
            async with database_connection.begin_session() as db_sess:
                for slot_name, slot_type in [("cpu", "count"), ("mem", "bytes")]:
                    db_sess.add(
                        ResourceSlotTypeRow(slot_name=slot_name, slot_type=slot_type, rank=0)
                    )
            yield database_connection

    @pytest.fixture
    def test_domain_id(self) -> DomainID:
        return DomainID(uuid.uuid4())

    @pytest.fixture
    def test_scaling_group_id(self) -> ResourceGroupID:
        return ResourceGroupID(uuid.uuid4())

    @pytest.fixture
    async def test_domain(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
    ) -> AsyncGenerator[DomainFixtureData]:
        """Create test domain and return domain name"""
        domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            domain = DomainRow(
                id=test_domain_id,
                name=domain_name,
                total_resource_slots=ResourceSlot({
                    "cpu": Decimal("1000"),
                    "mem": Decimal("1048576"),
                }),
            )
            db_sess.add(domain)
            await db_sess.flush()

        try:
            yield DomainFixtureData(domain_name=DomainName(domain_name), domain_id=test_domain_id)
        finally:
            # Cleanup handled by db_with_cleanup
            pass

    @pytest.fixture
    async def test_scaling_group_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_domain_id: DomainID,
        test_scaling_group_id: ResourceGroupID,
    ) -> AsyncGenerator[str]:
        """Create test scaling group and return scaling group name"""
        sg_name = f"test-sgroup-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            sg = ResourceGroupRow(
                id=test_scaling_group_id,
                name=sg_name,
                driver="test-driver",
                scheduler="fifo",
                scheduler_opts=ResourceGroupOpts(
                    allowed_session_types=[SessionTypes.INTERACTIVE, SessionTypes.BATCH],
                    pending_timeout=timedelta(seconds=300),
                    agent_selection_strategy=AgentSelectionStrategy.ROUNDROBIN,
                ),
                driver_opts={},
                use_host_network=False,
                is_active=True,
            )
            db_sess.add(sg)
            await db_sess.flush()

            # Associate scaling group with domain
            await db_sess.execute(
                sa.insert(sgroups_for_domains).values(
                    resource_group_id=test_scaling_group_id,
                    domain_id=test_domain_id,
                )
            )
            await db_sess.flush()

        try:
            yield sg_name
        finally:
            # Cleanup handled by db_with_cleanup
            pass

    @pytest.fixture
    async def test_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        """Create test resource policies and return policy name"""
        policy_name = f"test-policy-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            user_policy = UserResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=-1,
                max_session_count_per_model_session=10,
                max_customized_image_count=10,
            )
            project_policy = ProjectResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=-1,
                max_network_count=10,
            )
            kp_policy = KeyPairResourcePolicyRow(
                name=policy_name,
                total_resource_slots=ResourceSlot({
                    "cpu": Decimal("100"),
                    "mem": Decimal("102400"),
                }),
                max_concurrent_sessions=10,
                max_concurrent_sftp_sessions=2,
                max_pending_session_count=5,
                max_pending_session_resource_slots=ResourceSlot({
                    "cpu": Decimal("50"),
                    "mem": Decimal("51200"),
                }),
                max_containers_per_session=10,
                idle_timeout=3600,
            )
            db_sess.add(user_policy)
            db_sess.add(project_policy)
            db_sess.add(kp_policy)
            await db_sess.flush()

        try:
            yield policy_name
        finally:
            # Cleanup handled by db_with_cleanup
            pass

    @pytest.fixture
    async def test_group_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_resource_policy_name: str,
        test_user_uuid: uuid.UUID,
    ) -> AsyncGenerator[uuid.UUID]:
        """Create test group and return group ID"""
        group_id = uuid.uuid4()

        async with db_with_cleanup.begin_session() as db_sess:
            group = ProjectRow(
                id=group_id,
                name=f"test-group-{group_id.hex[:8]}",
                domain_name=test_domain.domain_name,
                total_resource_slots=ResourceSlot({
                    "cpu": Decimal("500"),
                    "mem": Decimal("524288"),
                }),
                resource_policy=test_resource_policy_name,
            )
            db_sess.add(group)
            await db_sess.flush()

            await VirtualEntitySeeder().enroll_user_in_project(db_sess, group_id, test_user_uuid)
            await db_sess.flush()

        try:
            yield group_id
        finally:
            # Cleanup handled by db_with_cleanup
            pass

    @pytest.fixture
    async def test_group_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_group_id: uuid.UUID,
    ) -> AsyncGenerator[str]:
        """Get group name from group ID"""
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            group_result = await db_sess.execute(
                sa.select(ProjectRow.name).where(ProjectRow.id == test_group_id)
            )
            group_name = group_result.scalar_one()

        try:
            yield group_name
        finally:
            pass

    @pytest.fixture
    async def test_user_uuid(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_resource_policy_name: str,
    ) -> AsyncGenerator[uuid.UUID]:
        """Create test user and return user UUID"""
        user_uuid = uuid.uuid4()

        password_info = PasswordInfo(
            password="dummy",
            algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
            rounds=600_000,
            salt_size=32,
        )

        async with db_with_cleanup.begin_session() as db_sess:
            user = UserRow(
                uuid=user_uuid,
                username=f"testuser-{user_uuid.hex[:8]}",
                email=f"test-{user_uuid.hex[:8]}@example.com",
                password=password_info,
                domain_name=test_domain.domain_name,
                role=UserRole.USER,
                resource_policy=test_resource_policy_name,
                domain_id=test_domain.domain_id,
            )
            db_sess.add(user)
            await db_sess.flush()

        try:
            yield user_uuid
        finally:
            # Cleanup handled by db_with_cleanup
            pass

    @pytest.fixture
    async def test_keypair_access_key(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_user_uuid: uuid.UUID,
        test_resource_policy_name: str,
    ) -> AsyncGenerator[AccessKey]:
        """Create test keypair and return access key"""
        access_key = AccessKey(f"test-ak-{uuid.uuid4().hex[:8]}")

        async with db_with_cleanup.begin_session() as db_sess:
            # Get user email for user_id field
            keypair = KeyPairRow(
                access_key=access_key,
                secret_key=SecretValue("test-secret"),
                user=test_user_uuid,  # user is UUID (required NOT NULL)
                is_active=True,
                resource_policy=test_resource_policy_name,
            )
            db_sess.add(keypair)
            await db_sess.flush()

        try:
            yield access_key
        finally:
            # Cleanup handled by db_with_cleanup
            pass

    async def _create_agent(
        self,
        db: ExtendedAsyncSAEngine,
        resource_group_name: str,
        addr: str,
        *,
        status: AgentStatus = AgentStatus.ALIVE,
        available_slots: ResourceSlot | None = None,
        occupied_slots: ResourceSlot | None = None,
        schedulable: bool = True,
    ) -> AgentId:
        """Helper method to create an agent with specified status and resources."""
        agent_id = AgentId(f"agent-{status.name.lower()}-{uuid.uuid4().hex[:8]}")
        _available = available_slots or ResourceSlot({
            "cpu": Decimal("16"),
            "mem": Decimal("32768"),
        })
        _occupied = occupied_slots or ResourceSlot({
            "cpu": Decimal("0"),
            "mem": Decimal("0"),
        })
        async with db.begin_session() as db_sess:
            resource_group_id = await db_sess.scalar(
                sa.select(ResourceGroupRow.id).where(ResourceGroupRow.name == resource_group_name)
            )
            agent = AgentRow(
                id=agent_id,
                status=status,
                status_changed=datetime.now(tzutc()),
                region="test-region",
                scaling_group=resource_group_name,
                resource_group_id=resource_group_id,
                schedulable=schedulable,
                addr=addr,
                version="v25.03.0",
                architecture="x86_64",
            )
            db_sess.add(agent)
            await db_sess.flush()
            # Seed normalized agent_resources rows
            for slot_name, capacity in _available.items():
                db_sess.add(
                    AgentResourceRow(
                        agent_id=agent_id,
                        agent_uuid=await _agent_uuid(db_sess, agent_id),
                        slot_name=slot_name,
                        capacity=Decimal(str(capacity)),
                        used=Decimal(str(_occupied.get(slot_name, 0))),
                    )
                )
            await db_sess.flush()
        return agent_id

    @pytest.fixture
    async def test_agent_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_scaling_group_name: str,
    ) -> AgentId:
        """Create test ALIVE agent and return agent ID"""
        return await self._create_agent(
            db_with_cleanup,
            test_scaling_group_name,
            "10.0.0.1:2001",
        )

    @pytest.fixture
    async def alive_and_non_alive_agents(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_scaling_group_name: str,
    ) -> list[AgentId]:
        """Given: ALIVE and non-ALIVE agents exist in the scaling group."""
        non_alive_slots = ResourceSlot({"cpu": Decimal("100"), "mem": Decimal("204800")})

        agent_ids: list[AgentId] = []

        # Create ALIVE agents (should be counted): 2 x 16 CPU, 32GB
        agent_ids.append(
            await self._create_agent(db_with_cleanup, test_scaling_group_name, "10.0.0.1:2001")
        )
        agent_ids.append(
            await self._create_agent(db_with_cleanup, test_scaling_group_name, "10.0.0.2:2001")
        )

        # Create non-ALIVE agents (should be excluded): 3 x 100 CPU, 200GB
        agent_ids.append(
            await self._create_agent(
                db_with_cleanup,
                test_scaling_group_name,
                "10.0.0.3:2001",
                status=AgentStatus.LOST,
                available_slots=non_alive_slots,
            )
        )
        agent_ids.append(
            await self._create_agent(
                db_with_cleanup,
                test_scaling_group_name,
                "10.0.0.4:2001",
                status=AgentStatus.TERMINATED,
                available_slots=non_alive_slots,
            )
        )
        agent_ids.append(
            await self._create_agent(
                db_with_cleanup,
                test_scaling_group_name,
                "10.0.0.5:2001",
                status=AgentStatus.RESTARTING,
                available_slots=non_alive_slots,
            )
        )

        return agent_ids

    @pytest.fixture
    def mock_config_provider(self) -> MagicMock:
        """Create mocked ManagerConfigProvider for repository"""
        mock = MagicMock()
        # Mock legacy etcd config loader
        mock.legacy_etcd_config_loader.get_resource_slots = AsyncMock(
            return_value={
                SlotName("cpu"): SlotTypes("count"),
                SlotName("mem"): SlotTypes("bytes"),
                SlotName("cuda.device"): SlotTypes("count"),
            }
        )
        mock.legacy_etcd_config_loader.get_raw = AsyncMock(
            return_value="true"  # group_resource_visibility
        )
        return mock

    @pytest.fixture
    async def repository(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        mock_config_provider: MagicMock,
    ) -> AsyncGenerator[ResourcePresetRepository]:
        """Create ResourcePresetRepository instance"""
        repo = ResourcePresetRepository(
            db=db_with_cleanup,
            config_provider=mock_config_provider,
            v2_ops_provider=ShareOpsProvider(db_with_cleanup),
        )
        yield repo

    async def test_running_kernels_count_towards_occupied_slots(
        self,
        repository: ResourcePresetRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_resource_policy_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_keypair_access_key: AccessKey,
        test_agent_id: AgentId,
    ) -> None:
        """
        Test that RUNNING kernels contribute to occupied slots.
        Expected: available_slots - RUNNING kernel's occupied_slots
        """
        async with db_with_cleanup.begin_session() as db_sess:
            # Create session and kernel with RUNNING status
            session_id = SessionId(uuid.uuid4())
            session = SessionRow(
                id=session_id,
                name=f"test-session-{session_id.hex[:8]}",
                session_type=SessionTypes.INTERACTIVE,
                cluster_mode=ClusterMode.SINGLE_NODE,
                cluster_size=1,
                status=SessionStatus.RUNNING,
                status_data={},
                created_at=datetime.now(tzutc()),
                domain_id=test_domain_id,
                domain_name=test_domain.domain_name,
                group_id=test_group_id,
                user_uuid=test_user_uuid,
                access_key=test_keypair_access_key,
                resource_group_id=test_scaling_group_id,
                scaling_group_name=test_scaling_group_name,
                result=SessionResult.UNDEFINED,
                agent_ids=[],
                target_sgroup_names=[],
                images=[],
                vfolder_mounts=[],
            )

            kernel = KernelRow(
                id=uuid.uuid4(),
                session_id=session.id,
                agent=test_agent_id,
                scaling_group=test_scaling_group_name,
                resource_group_id=test_scaling_group_id,
                domain_name=test_domain.domain_name,
                group_id=test_group_id,
                user_uuid=test_user_uuid,
                access_key=test_keypair_access_key,
                image="test-image:latest",
                status=KernelStatus.RUNNING,
                status_changed=datetime.now(tzutc()),
                status_data={},
                cluster_role="main",
                cluster_idx=1,
                cluster_hostname="main",
                vfolder_mounts=[],
                repl_in_port=0,
                repl_out_port=0,
                stdin_port=0,
                stdout_port=0,
            )

            kernel_slots = ResourceSlot({"cpu": Decimal("4"), "mem": Decimal("8192")})
            db_sess.add(session)
            db_sess.add(kernel)
            await db_sess.flush()
            # Seed normalized resource_allocations for this kernel
            for slot_name, value in kernel_slots.items():
                db_sess.add(
                    ResourceAllocationRow(
                        kernel_id=kernel.id,
                        slot_name=slot_name,
                        requested=Decimal(str(value)),
                        used=Decimal(str(value)),
                    )
                )
            # Update AgentResourceRow.used to match kernel occupied slots
            for slot_name, value in kernel_slots.items():
                await db_sess.execute(
                    sa.update(AgentResourceRow)
                    .where(
                        (AgentResourceRow.agent_id == test_agent_id)
                        & (AgentResourceRow.slot_name == slot_name)
                    )
                    .values(used=Decimal(str(value)))
                )
            await db_sess.flush()

        # Test: Repository.check_presets should calculate from kernel
        # Get group name for the API call
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            group_result = await db_sess.execute(
                sa.select(ProjectRow.name).where(ProjectRow.id == test_group_id)
            )
            group_name = group_result.scalar_one()

        result: CheckPresetsResult = await repository.check_presets(
            user_id=test_user_uuid,
            group_name=group_name,
            domain_name=test_domain.domain_name,
            resource_group=test_scaling_group_name,
        )

        # Verify: available (16 CPU, 32GB) - occupied (4 CPU, 8GB) = remaining (12 CPU, 24GB)
        sg_data = result.resource_groups[test_scaling_group_name]
        assert _qty(sg_data.remaining, "cpu") == Decimal("12")
        assert _qty(sg_data.remaining, "mem") == Decimal("24576")
        assert _qty(sg_data.using, "cpu") == Decimal("4")
        assert _qty(sg_data.using, "mem") == Decimal("8192")

    async def test_terminating_kernels_count_towards_occupied_slots(
        self,
        repository: ResourcePresetRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_resource_policy_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_keypair_access_key: AccessKey,
        test_agent_id: AgentId,
    ) -> None:
        """
        Test that TERMINATING kernels also contribute to occupied slots.
        """
        async with db_with_cleanup.begin_session() as db_sess:
            # Create session and kernel with TERMINATING status
            session_id = SessionId(uuid.uuid4())
            session = SessionRow(
                id=session_id,
                name=f"test-session-{session_id.hex[:8]}",
                session_type=SessionTypes.INTERACTIVE,
                cluster_mode=ClusterMode.SINGLE_NODE,
                cluster_size=1,
                status=SessionStatus.TERMINATING,
                status_data={},
                created_at=datetime.now(tzutc()),
                domain_id=test_domain_id,
                domain_name=test_domain.domain_name,
                group_id=test_group_id,
                user_uuid=test_user_uuid,
                access_key=test_keypair_access_key,
                resource_group_id=test_scaling_group_id,
                scaling_group_name=test_scaling_group_name,
                result=SessionResult.UNDEFINED,
                agent_ids=[],
                target_sgroup_names=[],
                images=["test-image:latest"],
                vfolder_mounts=[],
            )

            kernel = KernelRow(
                id=uuid.uuid4(),
                session_id=session.id,
                agent=test_agent_id,
                scaling_group=test_scaling_group_name,
                resource_group_id=test_scaling_group_id,
                domain_name=test_domain.domain_name,
                group_id=test_group_id,
                user_uuid=test_user_uuid,
                access_key=test_keypair_access_key,
                image="test-image:latest",
                status=KernelStatus.TERMINATING,
                status_changed=datetime.now(tzutc()),
                status_data={},
                cluster_role="main",
                cluster_idx=1,
                cluster_hostname="main",
                vfolder_mounts=[],
                repl_in_port=0,
                repl_out_port=0,
                stdin_port=0,
                stdout_port=0,
            )

            kernel_slots = ResourceSlot({"cpu": Decimal("2"), "mem": Decimal("4096")})
            db_sess.add(session)
            db_sess.add(kernel)
            await db_sess.flush()
            for slot_name, value in kernel_slots.items():
                db_sess.add(
                    ResourceAllocationRow(
                        kernel_id=kernel.id,
                        slot_name=slot_name,
                        requested=Decimal(str(value)),
                        used=Decimal(str(value)),
                    )
                )
            for slot_name, value in kernel_slots.items():
                await db_sess.execute(
                    sa.update(AgentResourceRow)
                    .where(
                        (AgentResourceRow.agent_id == test_agent_id)
                        & (AgentResourceRow.slot_name == slot_name)
                    )
                    .values(used=Decimal(str(value)))
                )
            await db_sess.flush()

        # Test: Repository.check_presets should include TERMINATING kernels
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            group_result = await db_sess.execute(
                sa.select(ProjectRow.name).where(ProjectRow.id == test_group_id)
            )
            group_name = group_result.scalar_one()

        result: CheckPresetsResult = await repository.check_presets(
            user_id=test_user_uuid,
            group_name=group_name,
            domain_name=test_domain.domain_name,
            resource_group=test_scaling_group_name,
        )

        # Verify: available (16 CPU, 32GB) - occupied (2 CPU, 4GB) = remaining (14 CPU, 28GB)
        sg_data = result.resource_groups[test_scaling_group_name]
        assert _qty(sg_data.remaining, "cpu") == Decimal("14")
        assert _qty(sg_data.remaining, "mem") == Decimal("28672")
        assert _qty(sg_data.using, "cpu") == Decimal("2")
        assert _qty(sg_data.using, "mem") == Decimal("4096")

    async def test_pending_kernels_do_not_count_towards_occupied_slots(
        self,
        repository: ResourcePresetRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_resource_policy_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_keypair_access_key: AccessKey,
        test_agent_id: AgentId,
    ) -> None:
        """
        Test that PENDING kernels DO NOT contribute to occupied slots.
        """
        async with db_with_cleanup.begin_session() as db_sess:
            # Create session and kernel with PENDING status
            session_id = SessionId(uuid.uuid4())
            session = SessionRow(
                id=session_id,
                name=f"test-session-{session_id.hex[:8]}",
                session_type=SessionTypes.INTERACTIVE,
                cluster_mode=ClusterMode.SINGLE_NODE,
                cluster_size=1,
                status=SessionStatus.PENDING,
                status_data={},
                created_at=datetime.now(tzutc()),
                domain_id=test_domain_id,
                domain_name=test_domain.domain_name,
                group_id=test_group_id,
                user_uuid=test_user_uuid,
                access_key=test_keypair_access_key,
                resource_group_id=test_scaling_group_id,
                scaling_group_name=test_scaling_group_name,
                result=SessionResult.UNDEFINED,
                agent_ids=[],
                target_sgroup_names=[],
                images=["test-image:latest"],
                vfolder_mounts=[],
            )

            kernel = KernelRow(
                id=uuid.uuid4(),
                session_id=session.id,
                agent=test_agent_id,
                scaling_group=test_scaling_group_name,
                resource_group_id=test_scaling_group_id,
                domain_name=test_domain.domain_name,
                group_id=test_group_id,
                user_uuid=test_user_uuid,
                access_key=test_keypair_access_key,
                image="test-image:latest",
                status=KernelStatus.PENDING,
                status_changed=datetime.now(tzutc()),
                status_data={},
                cluster_role="main",
                cluster_idx=1,
                cluster_hostname="main",
                vfolder_mounts=[],
                repl_in_port=0,
                repl_out_port=0,
                stdin_port=0,
                stdout_port=0,
            )

            kernel_requested = ResourceSlot({"cpu": Decimal("4"), "mem": Decimal("8192")})
            db_sess.add(session)
            db_sess.add(kernel)
            await db_sess.flush()
            # PENDING kernel: allocation exists with requested but no used
            for slot_name, value in kernel_requested.items():
                db_sess.add(
                    ResourceAllocationRow(
                        kernel_id=kernel.id,
                        slot_name=slot_name,
                        requested=Decimal(str(value)),
                        used=None,
                    )
                )
            await db_sess.flush()

        # Test: Repository.check_presets should ignore PENDING kernels
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            group_result = await db_sess.execute(
                sa.select(ProjectRow.name).where(ProjectRow.id == test_group_id)
            )
            group_name = group_result.scalar_one()

        result: CheckPresetsResult = await repository.check_presets(
            user_id=test_user_uuid,
            group_name=group_name,
            domain_name=test_domain.domain_name,
            resource_group=test_scaling_group_name,
        )

        # Verify: available (16 CPU, 32GB) - occupied (0) = remaining (16 CPU, 32GB)
        sg_data = result.resource_groups[test_scaling_group_name]
        assert _qty(sg_data.remaining, "cpu") == Decimal("16")
        assert _qty(sg_data.remaining, "mem") == Decimal("32768")
        assert _qty(sg_data.using, "cpu") == Decimal("0")
        assert _qty(sg_data.using, "mem") == Decimal("0")

    async def test_ignores_cached_occupied_slots_in_agent_row(
        self,
        repository: ResourcePresetRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_resource_policy_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_keypair_access_key: AccessKey,
    ) -> None:
        """
        Test that Repository.check_presets ignores AgentRow.occupied_slots (cached value)
        and calculates from actual kernel states even when cached value is wrong.
        """
        # Create agent with WRONG cached occupied_slots
        agent_id = AgentId(f"agent-wrong-cache-{uuid.uuid4().hex[:8]}")

        async with db_with_cleanup.begin_session() as db_sess:
            agent = AgentRow(
                id=agent_id,
                status=AgentStatus.ALIVE,
                status_changed=datetime.now(tzutc()),
                region="test-region",
                scaling_group=test_scaling_group_name,
                resource_group_id=test_scaling_group_id,
                schedulable=True,
                addr="10.0.0.2:2001",
                version="v25.03.0",
                architecture="x86_64",
            )
            agent_capacity = ResourceSlot({"cpu": Decimal("16"), "mem": Decimal("32768")})
            db_sess.add(agent)
            await db_sess.flush()
            # Seed normalized agent_resources (ACTUAL occupied = 3 CPU, 6144 mem)
            for slot_name, capacity in agent_capacity.items():
                db_sess.add(
                    AgentResourceRow(
                        agent_id=agent_id,
                        agent_uuid=await _agent_uuid(db_sess, agent_id),
                        slot_name=slot_name,
                        capacity=Decimal(str(capacity)),
                        used=Decimal("0"),
                    )
                )
            await db_sess.flush()

            # Create session and RUNNING kernel with ACTUAL occupied slots
            session_id = SessionId(uuid.uuid4())
            session = SessionRow(
                id=session_id,
                name=f"test-session-{session_id.hex[:8]}",
                session_type=SessionTypes.INTERACTIVE,
                cluster_mode=ClusterMode.SINGLE_NODE,
                cluster_size=1,
                status=SessionStatus.RUNNING,
                status_data={},
                created_at=datetime.now(tzutc()),
                domain_id=test_domain_id,
                domain_name=test_domain.domain_name,
                group_id=test_group_id,
                user_uuid=test_user_uuid,
                access_key=test_keypair_access_key,
                resource_group_id=test_scaling_group_id,
                scaling_group_name=test_scaling_group_name,
                result=SessionResult.UNDEFINED,
                agent_ids=[],
                target_sgroup_names=[],
                images=[],
                vfolder_mounts=[],
            )

            kernel = KernelRow(
                id=uuid.uuid4(),
                session_id=session.id,
                agent=agent_id,
                scaling_group=test_scaling_group_name,
                resource_group_id=test_scaling_group_id,
                domain_name=test_domain.domain_name,
                group_id=test_group_id,
                user_uuid=test_user_uuid,
                access_key=test_keypair_access_key,
                image="test-image:latest",
                status=KernelStatus.RUNNING,
                status_changed=datetime.now(tzutc()),
                status_data={},
                cluster_role="main",
                cluster_idx=1,
                cluster_hostname="main",
                vfolder_mounts=[],
                repl_in_port=0,
                repl_out_port=0,
                stdin_port=0,
                stdout_port=0,
            )

            kernel_slots = ResourceSlot({"cpu": Decimal("3"), "mem": Decimal("6144")})
            db_sess.add(session)
            db_sess.add(kernel)
            await db_sess.flush()
            for slot_name, value in kernel_slots.items():
                db_sess.add(
                    ResourceAllocationRow(
                        kernel_id=kernel.id,
                        slot_name=slot_name,
                        requested=Decimal(str(value)),
                        used=Decimal(str(value)),
                    )
                )
            # Update AgentResourceRow.used to match ACTUAL kernel occupied (3 CPU, 6144 mem)
            for slot_name, value in kernel_slots.items():
                await db_sess.execute(
                    sa.update(AgentResourceRow)
                    .where(
                        (AgentResourceRow.agent_id == agent_id)
                        & (AgentResourceRow.slot_name == slot_name)
                    )
                    .values(used=Decimal(str(value)))
                )
            await db_sess.flush()

        # Test: Repository.check_presets should use ACTUAL kernel occupied slots, not cached agent value
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            group_result = await db_sess.execute(
                sa.select(ProjectRow.name).where(ProjectRow.id == test_group_id)
            )
            group_name = group_result.scalar_one()

        result: CheckPresetsResult = await repository.check_presets(
            user_id=test_user_uuid,
            group_name=group_name,
            domain_name=test_domain.domain_name,
            resource_group=test_scaling_group_name,
        )

        # Verify: Should use actual kernel occupied (3 CPU, 6GB) NOT cached (10 CPU, 20GB)
        # available (16 CPU, 32GB) - actual occupied (3 CPU, 6GB) = remaining (13 CPU, 26GB)
        sg_data = result.resource_groups[test_scaling_group_name]
        assert _qty(sg_data.remaining, "cpu") == Decimal("13")
        assert _qty(sg_data.remaining, "mem") == Decimal("26624")
        assert _qty(sg_data.using, "cpu") == Decimal("3")
        assert _qty(sg_data.using, "mem") == Decimal("6144")

    async def test_non_alive_agents_excluded_from_remaining_calculation(
        self,
        repository: ResourcePresetRepository,
        test_domain: DomainFixtureData,
        test_scaling_group_name: str,
        test_group_name: str,
        test_user_uuid: uuid.UUID,
        test_keypair_access_key: AccessKey,
        alive_and_non_alive_agents: list[AgentId],
    ) -> None:
        """
        Test that non-ALIVE agents (LOST, TERMINATED, RESTARTING) are excluded
        from remaining resource calculation. Only ALIVE agents should contribute.
        """
        result: CheckPresetsResult = await repository.check_presets(
            user_id=test_user_uuid,
            group_name=test_group_name,
            domain_name=test_domain.domain_name,
            resource_group=test_scaling_group_name,
        )

        # Verify: Only ALIVE agents (2 x 16 CPU, 2 x 32GB) should be counted
        # Non-ALIVE agents (3 x 100 CPU) should be excluded
        sg_data = result.resource_groups[test_scaling_group_name]
        assert _qty(sg_data.remaining, "cpu") == Decimal("32")
        assert _qty(sg_data.remaining, "mem") == Decimal("65536")

    async def _create_user(
        self,
        db: ExtendedAsyncSAEngine,
        domain: DomainFixtureData,
        resource_policy_name: str,
    ) -> uuid.UUID:
        user_uuid = uuid.uuid4()
        async with db.begin_session() as db_sess:
            db_sess.add(
                UserRow(
                    uuid=user_uuid,
                    username=f"testuser-{user_uuid.hex[:8]}",
                    email=f"test-{user_uuid.hex[:8]}@example.com",
                    password=PasswordInfo(
                        password="dummy",
                        algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
                        rounds=600_000,
                        salt_size=32,
                    ),
                    domain_name=domain.domain_name,
                    role=UserRole.USER,
                    resource_policy=resource_policy_name,
                    domain_id=domain.domain_id,
                )
            )
        return user_uuid

    async def _create_keypair(
        self,
        db: ExtendedAsyncSAEngine,
        user_uuid: uuid.UUID,
        resource_policy_name: str,
        *,
        is_default: bool,
    ) -> AccessKey:
        access_key = AccessKey(f"test-ak-{uuid.uuid4().hex[:8]}")
        async with db.begin_session() as db_sess:
            db_sess.add(
                KeyPairRow(
                    access_key=access_key,
                    secret_key=SecretValue("test-secret"),
                    user=user_uuid,
                    is_active=True,
                    is_default=is_default,
                    resource_policy=resource_policy_name,
                )
            )
        return access_key

    async def _create_keypair_policy(self, db: ExtendedAsyncSAEngine, cpu: Decimal) -> str:
        policy_name = f"test-kp-policy-{uuid.uuid4().hex[:8]}"
        async with db.begin_session() as db_sess:
            db_sess.add(
                KeyPairResourcePolicyRow(
                    name=policy_name,
                    total_resource_slots=ResourceSlot({"cpu": cpu, "mem": Decimal("102400")}),
                    max_concurrent_sessions=10,
                    max_concurrent_sftp_sessions=2,
                    max_pending_session_count=5,
                    max_containers_per_session=10,
                    idle_timeout=3600,
                )
            )
        return policy_name

    async def _create_running_kernel(
        self,
        db: ExtendedAsyncSAEngine,
        *,
        domain: DomainFixtureData,
        resource_group_id: ResourceGroupID,
        resource_group_name: str,
        group_id: uuid.UUID,
        agent_id: AgentId,
        user_uuid: uuid.UUID,
        access_key: AccessKey,
        cpu: Decimal,
        session_type: SessionTypes = SessionTypes.INTERACTIVE,
    ) -> None:
        async with db.begin_session() as db_sess:
            session_id = SessionId(uuid.uuid4())
            db_sess.add(
                SessionRow(
                    id=session_id,
                    name=f"test-session-{session_id.hex[:8]}",
                    session_type=session_type,
                    cluster_mode=ClusterMode.SINGLE_NODE,
                    cluster_size=1,
                    status=SessionStatus.RUNNING,
                    status_data={},
                    created_at=datetime.now(tzutc()),
                    domain_id=domain.domain_id,
                    domain_name=domain.domain_name,
                    group_id=group_id,
                    user_uuid=user_uuid,
                    access_key=access_key,
                    resource_group_id=resource_group_id,
                    scaling_group_name=resource_group_name,
                    result=SessionResult.UNDEFINED,
                    agent_ids=[],
                    target_sgroup_names=[],
                    images=[],
                    vfolder_mounts=[],
                )
            )
            kernel_id = uuid.uuid4()
            db_sess.add(
                KernelRow(
                    id=kernel_id,
                    session_id=session_id,
                    session_type=session_type,
                    agent=agent_id,
                    scaling_group=resource_group_name,
                    resource_group_id=resource_group_id,
                    domain_name=domain.domain_name,
                    group_id=group_id,
                    user_uuid=user_uuid,
                    access_key=access_key,
                    image="test-image:latest",
                    status=KernelStatus.RUNNING,
                    status_changed=datetime.now(tzutc()),
                    status_data={},
                    cluster_role="main",
                    cluster_idx=1,
                    cluster_hostname="main",
                    vfolder_mounts=[],
                    repl_in_port=0,
                    repl_out_port=0,
                    stdin_port=0,
                    stdout_port=0,
                )
            )
            await db_sess.flush()
            db_sess.add(
                ResourceAllocationRow(kernel_id=kernel_id, slot_name="cpu", requested=cpu, used=cpu)
            )

    async def test_keypair_usage_counts_the_users_kernels(
        self,
        repository: ResourcePresetRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_resource_policy_name: str,
        test_group_id: uuid.UUID,
        test_group_name: str,
        test_user_uuid: uuid.UUID,
        test_agent_id: AgentId,
    ) -> None:
        """keypair_using sums every keypair of the user, and skips SYSTEM sessions and other users."""
        default_ak = await self._create_keypair(
            db_with_cleanup, test_user_uuid, test_resource_policy_name, is_default=True
        )
        other_ak = await self._create_keypair(
            db_with_cleanup, test_user_uuid, test_resource_policy_name, is_default=False
        )
        other_user = await self._create_user(
            db_with_cleanup, test_domain, test_resource_policy_name
        )
        other_user_ak = await self._create_keypair(
            db_with_cleanup, other_user, test_resource_policy_name, is_default=True
        )
        for user_uuid, access_key, cpu, session_type in [
            (test_user_uuid, default_ak, Decimal("4"), SessionTypes.INTERACTIVE),
            (test_user_uuid, other_ak, Decimal("2"), SessionTypes.BATCH),
            (test_user_uuid, other_ak, Decimal("1"), SessionTypes.SYSTEM),
            (other_user, other_user_ak, Decimal("8"), SessionTypes.INTERACTIVE),
        ]:
            await self._create_running_kernel(
                db_with_cleanup,
                domain=test_domain,
                resource_group_id=test_scaling_group_id,
                resource_group_name=test_scaling_group_name,
                group_id=test_group_id,
                agent_id=test_agent_id,
                user_uuid=user_uuid,
                access_key=access_key,
                cpu=cpu,
                session_type=session_type,
            )

        result = await repository.check_presets(
            user_id=test_user_uuid,
            group_name=test_group_name,
            domain_name=test_domain.domain_name,
            resource_group=test_scaling_group_name,
        )

        # policy cpu 100 - (4 + 2)
        assert _qty(result.keypair_using, "cpu") == Decimal("6")
        assert _qty(result.keypair_remaining, "cpu") == Decimal("94")

    async def test_keypair_limits_come_from_the_default_keypair_policy(
        self,
        repository: ResourcePresetRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_scaling_group_name: str,
        test_resource_policy_name: str,
        test_group_name: str,
        test_user_uuid: uuid.UUID,
    ) -> None:
        small_policy = await self._create_keypair_policy(db_with_cleanup, Decimal("7"))
        await self._create_keypair(
            db_with_cleanup, test_user_uuid, test_resource_policy_name, is_default=True
        )
        await self._create_keypair(db_with_cleanup, test_user_uuid, small_policy, is_default=False)

        result = await repository.check_presets(
            user_id=test_user_uuid,
            group_name=test_group_name,
            domain_name=test_domain.domain_name,
            resource_group=test_scaling_group_name,
        )

        assert _qty(result.keypair_limits, "cpu") == Decimal("100")

    async def test_keypair_limits_are_unlimited_without_a_default_keypair(
        self,
        repository: ResourcePresetRepository,
        test_domain: DomainFixtureData,
        test_scaling_group_name: str,
        test_group_name: str,
        test_user_uuid: uuid.UUID,
        test_keypair_access_key: AccessKey,
    ) -> None:
        """The scheduler applies no user quota when the user has no default keypair."""
        result = await repository.check_presets(
            user_id=test_user_uuid,
            group_name=test_group_name,
            domain_name=test_domain.domain_name,
            resource_group=test_scaling_group_name,
        )

        assert _qty(result.keypair_limits, "cpu") == Decimal("Infinity")

    @pytest.fixture
    async def foreign_domain(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> DomainFixtureData:
        """A domain other than the project's, where the caller belongs."""
        domain_id = DomainID(uuid.uuid4())
        domain_name = DomainName(f"caller-domain-{uuid.uuid4().hex[:8]}")
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                DomainRow(
                    id=domain_id,
                    name=domain_name,
                    total_resource_slots=ResourceSlot({"cpu": Decimal("1")}),
                )
            )
        return DomainFixtureData(domain_name=domain_name, domain_id=domain_id)

    @pytest.fixture
    async def foreign_user(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        foreign_domain: DomainFixtureData,
        test_resource_policy_name: str,
    ) -> uuid.UUID:
        """A user of the other domain who is not a member of the project."""
        return await self._create_user(db_with_cleanup, foreign_domain, test_resource_policy_name)

    async def test_superadmin_checks_a_project_id_in_another_domain_without_membership(
        self,
        repository: ResourcePresetRepository,
        foreign_domain: DomainFixtureData,
        foreign_user: uuid.UUID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
    ) -> None:
        """Limits and allowed resource groups come from the project and its domain."""
        result = await repository.check_presets(
            user_id=foreign_user,
            group_name=None,
            project_id=ProjectID(test_group_id),
            domain_name=foreign_domain.domain_name,
            resource_group=test_scaling_group_name,
            is_superadmin=True,
        )

        assert _qty(result.group_limits, "cpu") == Decimal("500")
        assert list(result.resource_groups) == [test_scaling_group_name]

    async def test_name_lookup_stays_in_the_callers_domain(
        self,
        repository: ResourcePresetRepository,
        foreign_domain: DomainFixtureData,
        foreign_user: uuid.UUID,
        test_scaling_group_name: str,
        test_group_name: str,
    ) -> None:
        """A project name is not found in another domain, even for a superadmin."""
        with pytest.raises(ProjectNotFound):
            await repository.check_presets(
                user_id=foreign_user,
                group_name=test_group_name,
                domain_name=foreign_domain.domain_name,
                resource_group=test_scaling_group_name,
                is_superadmin=True,
            )

    async def test_name_lookup_result_is_unchanged_for_a_member(
        self,
        repository: ResourcePresetRepository,
        test_domain: DomainFixtureData,
        test_scaling_group_name: str,
        test_group_name: str,
        test_user_uuid: uuid.UUID,
    ) -> None:
        result = await repository.check_presets(
            user_id=test_user_uuid,
            group_name=test_group_name,
            domain_name=test_domain.domain_name,
            resource_group=test_scaling_group_name,
        )

        assert _qty(result.group_limits, "cpu") == Decimal("500")
        assert list(result.resource_groups) == [test_scaling_group_name]

    async def test_user_cannot_check_a_project_id_without_membership(
        self,
        repository: ResourcePresetRepository,
        foreign_domain: DomainFixtureData,
        foreign_user: uuid.UUID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
    ) -> None:
        with pytest.raises(ProjectNotFound):
            await repository.check_presets(
                user_id=foreign_user,
                group_name=None,
                project_id=ProjectID(test_group_id),
                domain_name=foreign_domain.domain_name,
                resource_group=test_scaling_group_name,
            )


class TestCheckPresetsZeroValues:
    """
    Regression tests for BA-5275: check_presets must return zero-valued slots
    (not empty dicts) when no sessions exist.

    Verifies that:
    - scaling_group.using contains known slot types with Decimal(0) when no sessions exist
    - keypair_using (occupied) contains known slot types with Decimal(0) when no sessions exist
    - keypair_remaining is non-empty (contains known slot types) when no sessions exist
    """

    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        """Database connection with tables created. TRUNCATE CASCADE handles cleanup."""
        async with with_tables(
            database_connection,
            [
                # FK dependency order: parents before children
                DomainRow,
                ResourceGroupRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                RoleRow,
                UserRoleRow,
                UserRow,
                KeyPairRow,
                ProjectRow,
                ContainerRegistryRow,
                ImageRow,
                VFolderRow,
                EndpointRow,
                DeploymentPolicyRow,
                DeploymentAutoScalingPolicyRow,
                RuntimeVariantRow,
                DeploymentRevisionPresetRow,
                DeploymentRevisionRow,
                SessionRow,
                AgentRow,
                KernelRow,
                ReplicaGroupRow,
                RoutingRow,
                ResourcePresetRow,
                ResourceSlotTypeRow,
                AgentResourceRow,
                ResourceAllocationRow,
                sgroups_for_domains,  # association table
                sgroups_for_keypairs,  # association table
                sgroups_for_groups,  # association table
                VirtualEntityRow,
                ScopeBindingRow,
                EntityMembershipRow,
                EntityMembershipCapRow,
                EntityMembershipFieldRow,
            ],
        ):
            # Seed default resource slot types (FK target for normalized tables)
            async with database_connection.begin_session() as db_sess:
                for slot_name, slot_type in [("cpu", "count"), ("mem", "bytes")]:
                    db_sess.add(
                        ResourceSlotTypeRow(slot_name=slot_name, slot_type=slot_type, rank=0)
                    )
            yield database_connection

    @pytest.fixture
    def test_domain_id(self) -> DomainID:
        return DomainID(uuid.uuid4())

    @pytest.fixture
    def test_scaling_group_id(self) -> ResourceGroupID:
        return ResourceGroupID(uuid.uuid4())

    @pytest.fixture
    async def test_domain(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
    ) -> AsyncGenerator[DomainFixtureData]:
        """Create test domain and return domain name."""
        domain_name = f"test-domain-zero-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            domain = DomainRow(
                id=test_domain_id,
                name=domain_name,
                total_resource_slots=ResourceSlot({
                    "cpu": Decimal("1000"),
                    "mem": Decimal("1048576"),
                }),
            )
            db_sess.add(domain)
            await db_sess.flush()

        try:
            yield DomainFixtureData(domain_name=DomainName(domain_name), domain_id=test_domain_id)
        finally:
            pass

    @pytest.fixture
    async def test_scaling_group_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_domain_id: DomainID,
        test_scaling_group_id: ResourceGroupID,
    ) -> AsyncGenerator[str]:
        """Create test scaling group and return scaling group name."""
        sg_name = f"test-sgroup-zero-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            sg = ResourceGroupRow(
                id=test_scaling_group_id,
                name=sg_name,
                driver="test-driver",
                scheduler="fifo",
                scheduler_opts=ResourceGroupOpts(
                    allowed_session_types=[SessionTypes.INTERACTIVE, SessionTypes.BATCH],
                    pending_timeout=timedelta(seconds=300),
                    agent_selection_strategy=AgentSelectionStrategy.ROUNDROBIN,
                ),
                driver_opts={},
                use_host_network=False,
                is_active=True,
            )
            db_sess.add(sg)
            await db_sess.flush()

            # Associate scaling group with domain
            await db_sess.execute(
                sa.insert(sgroups_for_domains).values(
                    resource_group_id=test_scaling_group_id,
                    domain_id=test_domain_id,
                )
            )
            await db_sess.flush()

        try:
            yield sg_name
        finally:
            pass

    @pytest.fixture
    async def test_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        """Create test resource policies and return policy name."""
        policy_name = f"test-policy-zero-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            user_policy = UserResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=-1,
                max_session_count_per_model_session=10,
                max_customized_image_count=10,
            )
            project_policy = ProjectResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=-1,
                max_network_count=10,
            )
            kp_policy = KeyPairResourcePolicyRow(
                name=policy_name,
                total_resource_slots=ResourceSlot({
                    "cpu": Decimal("100"),
                    "mem": Decimal("102400"),
                }),
                max_concurrent_sessions=10,
                max_concurrent_sftp_sessions=2,
                max_pending_session_count=5,
                max_pending_session_resource_slots=ResourceSlot({
                    "cpu": Decimal("50"),
                    "mem": Decimal("51200"),
                }),
                max_containers_per_session=10,
                idle_timeout=3600,
            )
            db_sess.add(user_policy)
            db_sess.add(project_policy)
            db_sess.add(kp_policy)
            await db_sess.flush()

        try:
            yield policy_name
        finally:
            pass

    @pytest.fixture
    async def test_user_uuid(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_resource_policy_name: str,
    ) -> AsyncGenerator[uuid.UUID]:
        """Create test user and return user UUID."""
        user_uuid = uuid.uuid4()

        password_info = PasswordInfo(
            password="dummy",
            algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
            rounds=600_000,
            salt_size=32,
        )

        async with db_with_cleanup.begin_session() as db_sess:
            user = UserRow(
                uuid=user_uuid,
                username=f"testuser-zero-{user_uuid.hex[:8]}",
                email=f"test-zero-{user_uuid.hex[:8]}@example.com",
                password=password_info,
                domain_name=test_domain.domain_name,
                role=UserRole.USER,
                resource_policy=test_resource_policy_name,
                domain_id=test_domain.domain_id,
            )
            db_sess.add(user)
            await db_sess.flush()

        try:
            yield user_uuid
        finally:
            pass

    @pytest.fixture
    async def test_group_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_resource_policy_name: str,
        test_user_uuid: uuid.UUID,
    ) -> AsyncGenerator[uuid.UUID]:
        """Create test group and return group ID."""
        group_id = uuid.uuid4()

        async with db_with_cleanup.begin_session() as db_sess:
            group = ProjectRow(
                id=group_id,
                name=f"test-group-zero-{group_id.hex[:8]}",
                domain_name=test_domain.domain_name,
                total_resource_slots=ResourceSlot({
                    "cpu": Decimal("500"),
                    "mem": Decimal("524288"),
                }),
                resource_policy=test_resource_policy_name,
            )
            db_sess.add(group)
            await db_sess.flush()

            await VirtualEntitySeeder().enroll_user_in_project(db_sess, group_id, test_user_uuid)
            await db_sess.flush()

        try:
            yield group_id
        finally:
            pass

    @pytest.fixture
    async def test_keypair_access_key(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_user_uuid: uuid.UUID,
        test_resource_policy_name: str,
    ) -> AsyncGenerator[AccessKey]:
        """Create test keypair and return access key."""
        access_key = AccessKey(f"test-ak-{uuid.uuid4().hex[:8]}")

        async with db_with_cleanup.begin_session() as db_sess:
            # Get user email for user_id field
            keypair = KeyPairRow(
                access_key=access_key,
                secret_key=SecretValue("test-secret"),
                user=test_user_uuid,
                is_active=True,
                is_default=True,
                resource_policy=test_resource_policy_name,
            )
            db_sess.add(keypair)
            await db_sess.flush()

        try:
            yield access_key
        finally:
            pass

    @pytest.fixture
    def mock_config_provider(self) -> MagicMock:
        """Create mocked ManagerConfigProvider for repository."""
        mock = MagicMock()
        mock.legacy_etcd_config_loader.get_resource_slots = AsyncMock(
            return_value={
                SlotName("cpu"): SlotTypes("count"),
                SlotName("mem"): SlotTypes("bytes"),
            }
        )
        mock.legacy_etcd_config_loader.get_raw = AsyncMock(
            return_value="true"  # group_resource_visibility
        )
        return mock

    @pytest.fixture
    async def repository(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        mock_config_provider: MagicMock,
    ) -> AsyncGenerator[ResourcePresetRepository]:
        """Create ResourcePresetRepository instance with real cache."""
        repo = ResourcePresetRepository(
            db=db_with_cleanup,
            config_provider=mock_config_provider,
            v2_ops_provider=ShareOpsProvider(db_with_cleanup),
        )
        yield repo

    async def _create_agent(
        self,
        db: ExtendedAsyncSAEngine,
        resource_group_name: str,
        addr: str,
        *,
        available_slots: ResourceSlot | None = None,
    ) -> AgentId:
        """Helper method to create an ALIVE agent with specified resources."""
        agent_id = AgentId(f"agent-zero-{uuid.uuid4().hex[:8]}")
        _available = available_slots or ResourceSlot({
            "cpu": Decimal("16"),
            "mem": Decimal("32768"),
        })
        _occupied = ResourceSlot({
            "cpu": Decimal("0"),
            "mem": Decimal("0"),
        })
        async with db.begin_session() as db_sess:
            resource_group_id = await db_sess.scalar(
                sa.select(ResourceGroupRow.id).where(ResourceGroupRow.name == resource_group_name)
            )
            agent = AgentRow(
                id=agent_id,
                status=AgentStatus.ALIVE,
                status_changed=datetime.now(tzutc()),
                region="test-region",
                scaling_group=resource_group_name,
                resource_group_id=resource_group_id,
                schedulable=True,
                addr=addr,
                version="v25.03.0",
                architecture="x86_64",
            )
            db_sess.add(agent)
            await db_sess.flush()
            # Seed normalized agent_resources rows (used = 0 since no sessions)
            for slot_name, capacity in _available.items():
                db_sess.add(
                    AgentResourceRow(
                        agent_id=agent_id,
                        agent_uuid=await _agent_uuid(db_sess, agent_id),
                        slot_name=slot_name,
                        capacity=Decimal(str(capacity)),
                        used=Decimal("0"),
                    )
                )
            await db_sess.flush()
        return agent_id

    async def test_returns_zero_slots_when_no_sessions_exist(
        self,
        repository: ResourcePresetRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_scaling_group_name: str,
        test_resource_policy_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_keypair_access_key: AccessKey,
    ) -> None:
        """
        Regression test for BA-5275.

        When a user has no active sessions, check_presets must return zero-valued
        slot dicts (not empty dicts) for:
        - scaling_group.using  (user occupancy per scaling group)
        - keypair_using        (keypair occupancy)

        Previously these returned {} because:
        1. resource_slot_to_quantities dropped zero-valued slots (if v filter)
        2. _get_user_session_occupancy_per_sgroup returned empty lists when no sessions exist
        3. _get_resource_occupancy returned empty list when no sessions match
        """
        # Create an ALIVE agent so scaling group is available (no sessions)
        await self._create_agent(db_with_cleanup, test_scaling_group_name, "10.0.0.10:2001")

        # Get group name for the API call
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            group_result = await db_sess.execute(
                sa.select(ProjectRow.name).where(ProjectRow.id == test_group_id)
            )
            group_name = group_result.scalar_one()

        result: CheckPresetsResult = await repository.check_presets(
            user_id=test_user_uuid,
            group_name=group_name,
            domain_name=test_domain.domain_name,
            resource_group=test_scaling_group_name,
        )

        # Verify: resource_group.using must contain known slot types with zero values,
        # not an empty list/dict -- this was the regression (BA-5275)
        sg_data = result.resource_groups[test_scaling_group_name]
        sg_using_slots = {sq.slot_name for sq in sg_data.using}
        assert "cpu" in sg_using_slots, (
            "scaling_group.using must contain 'cpu' slot even when no sessions exist"
        )
        assert "mem" in sg_using_slots, (
            "scaling_group.using must contain 'mem' slot even when no sessions exist"
        )
        assert _qty(sg_data.using, "cpu") == Decimal("0"), (
            "scaling_group.using['cpu'] must be 0 when no sessions exist"
        )
        assert _qty(sg_data.using, "mem") == Decimal("0"), (
            "scaling_group.using['mem'] must be 0 when no sessions exist"
        )

        # Verify: keypair_using (occupied) must also contain known slot types with zero values
        keypair_using_slots = {sq.slot_name for sq in result.keypair_using}
        assert "cpu" in keypair_using_slots, (
            "keypair_using must contain 'cpu' slot even when no sessions exist"
        )
        assert "mem" in keypair_using_slots, (
            "keypair_using must contain 'mem' slot even when no sessions exist"
        )
        assert _qty(result.keypair_using, "cpu") == Decimal("0"), (
            "keypair_using['cpu'] must be 0 when no sessions exist"
        )
        assert _qty(result.keypair_using, "mem") == Decimal("0"), (
            "keypair_using['mem'] must be 0 when no sessions exist"
        )

        # Verify: keypair_remaining must be non-empty (limits - 0 = limits)
        keypair_remaining_slots = {sq.slot_name for sq in result.keypair_remaining}
        assert "cpu" in keypair_remaining_slots, "keypair_remaining must contain 'cpu' slot"
        assert "mem" in keypair_remaining_slots, "keypair_remaining must contain 'mem' slot"
        assert _qty(result.keypair_remaining, "cpu") == Decimal("100"), (
            "keypair_remaining['cpu'] must equal keypair limit (100) when no sessions exist"
        )
        assert _qty(result.keypair_remaining, "mem") == Decimal("102400"), (
            "keypair_remaining['mem'] must equal keypair limit (102400) when no sessions exist"
        )
