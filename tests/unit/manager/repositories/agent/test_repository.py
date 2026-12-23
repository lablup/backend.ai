"""
Tests for AgentRepository functionality.
Tests the repository layer with real database operations.
"""

from __future__ import annotations

from collections.abc import AsyncGenerator, Mapping
from dataclasses import dataclass
from datetime import datetime
from decimal import Decimal
from typing import Any
from unittest.mock import AsyncMock, MagicMock
from uuid import UUID, uuid4

import pytest
import sqlalchemy as sa
from dateutil.tz import tzutc
from sqlalchemy.ext.asyncio import AsyncSession as SASession

from ai.backend.common.auth import PublicKey
from ai.backend.common.clients.valkey_client.valkey_image.client import ValkeyImageClient
from ai.backend.common.clients.valkey_client.valkey_live.client import ValkeyLiveClient
from ai.backend.common.clients.valkey_client.valkey_stat.client import ValkeyStatClient
from ai.backend.common.data.agent.types import AgentInfo
from ai.backend.common.data.endpoint.types import EndpointLifecycle
from ai.backend.common.data.entity.agent import AgentEntityType, AgentUUID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.resource_group import ResourceGroupEntityType, ResourceGroupID
from ai.backend.common.data.entity.resource_slot import ResourceSlotName
from ai.backend.common.types import (
    AgentId,
    ClusterMode,
    DeviceName,
    ResourceSlot,
    ResourceSlotEntry,
    SessionId,
    SessionResult,
    SessionTypes,
    SlotTypes,
    ValkeyTarget,
)
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.data.agent.types import AgentHeartbeatUpsert, AgentStatus
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.session.types import SessionStatus
from ai.backend.manager.errors.agent import (
    AgentAlreadyExited,
    AgentHasConflictingSessions,
    AgentNotFound,
)
from ai.backend.manager.errors.resource import ResourceGroupNotFound, UnresolvableResourceGroup
from ai.backend.manager.errors.resource_slot import ResourceSlotTypeNotFound
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.agent.updaters import AgentExitStatusUpdater
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.deployment_auto_scaling_policy.row import (
    DeploymentAutoScalingPolicyRow,
)
from ai.backend.manager.models.deployment_designated_agent.row import DeploymentDesignatedAgentRow
from ai.backend.manager.models.deployment_policy.row import DeploymentPolicyRow
from ai.backend.manager.models.deployment_revision.row import DeploymentRevisionRow
from ai.backend.manager.models.deployment_revision_preset.row import DeploymentRevisionPresetRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.endpoint.row import EndpointRow
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.replica_group.row import ReplicaGroupRow
from ai.backend.manager.models.resource_group.row import ResourceGroupRow
from ai.backend.manager.models.resource_group.types import ResourceGroupOpts
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_preset.row import ResourcePresetRow
from ai.backend.manager.models.resource_slot.row import AgentResourceRow, ResourceSlotTypeRow
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.runtime_variant.row import RuntimeVariantRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.session_designated_agent.row import SessionDesignatedAgentRow
from ai.backend.manager.models.user.row import UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder.row import VFolderRow
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.entity_membership_cap import EntityMembershipCapRow
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.manager.repositories.agent.db_source.db_source import AgentDBSource
from ai.backend.manager.repositories.agent.repository import AgentRepository
from ai.backend.manager.repositories.ops.v2.share.provider import ShareOpsProvider
from ai.backend.manager.types import OptionalState
from ai.backend.testutils.db import with_tables
from ai.backend.testutils.virtual_entity import VirtualEntitySeeder


async def _agent_uuid(db_sess: SASession, agent_id: str) -> AgentUUID:
    """The agent's entity id, which the slot row records beside its name."""
    return (await db_sess.scalars(sa.select(AgentRow.uuid).where(AgentRow.id == agent_id))).one()


async def _owning_resource_groups(db: ExtendedAsyncSAEngine, agent_id: str) -> set[UUID]:
    """The resource groups that both own and govern the agent in the graph."""
    agent_node = VirtualEntityRow.__table__.alias("agent_node")
    group_node = VirtualEntityRow.__table__.alias("group_node")
    membership = EntityMembershipRow.__table__
    binding = ScopeBindingRow.__table__
    async with db.begin_readonly_session() as db_sess:
        rows = await db_sess.scalars(
            sa
            .select(group_node.c.entity_id)
            .select_from(
                AgentRow.__table__
                .join(
                    agent_node,
                    sa.and_(
                        agent_node.c.entity_type == AgentEntityType(),
                        agent_node.c.entity_id == AgentRow.uuid,
                    ),
                )
                .join(membership, membership.c.member_entity_id == agent_node.c.id)
                .join(
                    group_node,
                    sa.and_(
                        group_node.c.id == membership.c.virtual_entity_id,
                        group_node.c.entity_type == ResourceGroupEntityType(),
                    ),
                )
                .join(
                    binding,
                    sa.and_(
                        binding.c.virtual_entity_id == agent_node.c.id,
                        binding.c.scope_entity_id == group_node.c.id,
                    ),
                )
            )
            .where(AgentRow.id == agent_id)
        )
        return set(rows.all())


@dataclass
class ResourceGroupFixtureData:
    """Data from scaling_group fixture"""

    name: str
    id: ResourceGroupID


@dataclass
class AgentFixtureData:
    """Data from agent fixtures (alive_agent, lost_agent)"""

    agent_id: AgentId
    resource_group: str


class TestAgentRepositoryDB:
    """Test cases for AgentRepository with real database"""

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
                VirtualEntityRow,
                EntityMembershipRow,
                EntityMembershipCapRow,
                ScopeBindingRow,
            ],
        ):
            # Seed default resource slot types (FK target for agent_resources)
            async with database_connection.begin_session() as db_sess:
                for slot_name, slot_type in [
                    ("cpu", "count"),
                    ("mem", "bytes"),
                    ("cuda.shares", "count"),
                    ("rocm.device", "count"),
                ]:
                    db_sess.add(
                        ResourceSlotTypeRow(slot_name=slot_name, slot_type=slot_type, rank=0)
                    )
            yield database_connection

    @pytest.fixture
    def sample_agent_info(self, resource_group: ResourceGroupFixtureData) -> AgentInfo:
        """Create sample agent info for testing"""
        return AgentInfo(
            ip="192.168.1.100",
            version="24.12.0",
            scaling_group=resource_group.name,
            available_resource_slots=[
                ResourceSlotEntry(resource_type=ResourceSlotName("cpu"), quantity="8"),
                ResourceSlotEntry(resource_type=ResourceSlotName("mem"), quantity="32768"),
            ],
            slot_key_and_units={
                ResourceSlotName("cpu"): SlotTypes.COUNT,
                ResourceSlotName("mem"): SlotTypes.BYTES,
            },
            compute_plugins={
                DeviceName("cpu"): {"brand": "Intel", "model": "Core i7"},
            },
            addr="tcp://192.168.1.100:6001",
            public_key=PublicKey(b"test-public-key"),
            public_host="192.168.1.100",
            region="us-west-1",
            architecture="x86_64",
            auto_terminate_abusing_kernel=False,
        )

    @pytest.fixture
    def sample_agent_info_with_new_slots(
        self, resource_group: ResourceGroupFixtureData
    ) -> AgentInfo:
        """Create sample agent info with additional slot types for testing resource slot updates"""
        return AgentInfo(
            ip="192.168.1.101",
            version="24.12.0",
            scaling_group=resource_group.name,
            available_resource_slots=[
                ResourceSlotEntry(resource_type=ResourceSlotName("cpu"), quantity="8"),
                ResourceSlotEntry(resource_type=ResourceSlotName("mem"), quantity="32768"),
                ResourceSlotEntry(resource_type=ResourceSlotName("cuda.shares"), quantity="4"),
                ResourceSlotEntry(resource_type=ResourceSlotName("rocm.device"), quantity="2"),
            ],
            slot_key_and_units={
                ResourceSlotName("cpu"): SlotTypes.COUNT,
                ResourceSlotName("mem"): SlotTypes.BYTES,
                ResourceSlotName("cuda.shares"): SlotTypes.COUNT,
                ResourceSlotName("rocm.device"): SlotTypes.COUNT,
            },
            compute_plugins={DeviceName("cpu"): {}},
            addr="tcp://192.168.1.101:6001",
            public_key=PublicKey(b"test-public-key-2"),
            public_host="192.168.1.101",
            region="us-east-1",
            architecture="x86_64",
            auto_terminate_abusing_kernel=False,
        )

    @pytest.fixture
    def mock_valkey_image(self) -> MagicMock:
        """Mock ValkeyImageClient"""
        return MagicMock(spec=ValkeyImageClient)

    @pytest.fixture
    def mock_valkey_live(self) -> MagicMock:
        """Mock ValkeyLiveClient"""
        mock = MagicMock(spec=ValkeyLiveClient)
        mock.update_agent_last_seen = AsyncMock()
        return mock

    @pytest.fixture
    def mock_valkey_stat(self) -> MagicMock:
        """Mock ValkeyStatClient"""
        return MagicMock(spec=ValkeyStatClient)

    @pytest.fixture
    def mock_config_provider(self) -> MagicMock:
        """Mock config provider for legacy etcd operations"""
        mock = MagicMock(spec=ManagerConfigProvider)
        mock.legacy_etcd_config_loader = AsyncMock()
        mock.legacy_etcd_config_loader.update_resource_slots = AsyncMock()
        return mock

    @pytest.fixture
    def agent_repository(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        mock_valkey_image: MagicMock,
        mock_valkey_live: MagicMock,
        mock_valkey_stat: MagicMock,
        mock_config_provider: MagicMock,
    ) -> AgentRepository:
        """Create AgentRepository with real DB and mock Redis clients"""
        return AgentRepository(
            db=db_with_cleanup,
            valkey_image=mock_valkey_image,
            valkey_live=mock_valkey_live,
            valkey_stat=mock_valkey_stat,
            config_provider=mock_config_provider,
            v2_ops_provider=ShareOpsProvider(db_with_cleanup),
        )

    @pytest.fixture
    async def resource_group(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ResourceGroupFixtureData]:
        """Create default scaling group in database"""
        name = str(uuid4())
        resource_group_id = ResourceGroupID(uuid4())
        async with db_with_cleanup.begin_session() as db_sess:
            resource_group = ResourceGroupRow(
                id=resource_group_id,
                name=name,
                description="Test scaling group",
                is_active=True,
                is_public=True,
                driver="static",
                driver_opts={},
                scheduler="fifo",
                scheduler_opts=ResourceGroupOpts(),
                use_host_network=False,
            )
            db_sess.add(resource_group)
            await VirtualEntitySeeder().provision(
                db_sess, ResourceGroupEntityType(), resource_group_id
            )
        yield ResourceGroupFixtureData(name=name, id=resource_group_id)

    @pytest.fixture
    async def alive_agent(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        resource_group: ResourceGroupFixtureData,
    ) -> AsyncGenerator[AgentFixtureData]:
        """Create an alive agent in database"""
        agent_id = AgentId(str(uuid4()))
        async with db_with_cleanup.begin_session() as db_sess:
            agent = AgentRow(
                id=agent_id,
                status=AgentStatus.ALIVE,
                status_changed=datetime.now(tzutc()),
                region="us-west-1",
                scaling_group=resource_group.name,
                resource_group_id=resource_group.id,
                addr="tcp://192.168.1.100:6001",
                first_contact=datetime.now(tzutc()),
                lost_at=None,
                public_host="192.168.1.100",
                public_key=PublicKey(b"test-public-key"),
                version="24.12.0",
                architecture="x86_64",
                compute_plugins={},
                schedulable=True,
                auto_terminate_abusing_kernel=False,
            )
            db_sess.add(agent)
        yield AgentFixtureData(agent_id=agent_id, resource_group=resource_group.name)

    @pytest.fixture
    async def lost_agent(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        resource_group: ResourceGroupFixtureData,
    ) -> AsyncGenerator[AgentFixtureData]:
        """Create a lost agent in database"""
        agent_id = AgentId(str(uuid4()))
        async with db_with_cleanup.begin_session() as db_sess:
            agent = AgentRow(
                id=agent_id,
                status=AgentStatus.LOST,
                status_changed=datetime.now(tzutc()),
                region="us-west-1",
                scaling_group=resource_group.name,
                resource_group_id=resource_group.id,
                addr="tcp://192.168.1.100:6001",
                first_contact=datetime.now(tzutc()),
                lost_at=datetime.now(tzutc()),
                public_host="192.168.1.100",
                public_key=PublicKey(b"test-public-key"),
                version="24.12.0",
                architecture="x86_64",
                compute_plugins={},
                schedulable=True,
                auto_terminate_abusing_kernel=False,
            )
            db_sess.add(agent)
        yield AgentFixtureData(agent_id=agent_id, resource_group=resource_group.name)

    # ==================== mark_agent_exit tests ====================

    async def test_mark_agent_exit_records_the_exit_of_a_live_agent(
        self,
        agent_repository: AgentRepository,
        alive_agent: AgentFixtureData,
    ) -> None:
        agent_uuid = await agent_repository.lookup_uuid(alive_agent.agent_id)
        assert agent_uuid is not None
        now = datetime.now(tzutc())

        written = await agent_repository.mark_agent_exit(
            AgentExitStatusUpdater(
                agent_uuid=agent_uuid,
                status=AgentStatus.LOST,
                status_changed=now,
                lost_at=OptionalState.update(now),
            )
        )

        assert written == alive_agent.agent_id
        data = await agent_repository.get_by_id(alive_agent.agent_id)
        assert data.status == AgentStatus.LOST
        assert data.lost_at is not None

    async def test_mark_agent_exit_leaves_an_already_terminal_agent_alone(
        self,
        agent_repository: AgentRepository,
        lost_agent: AgentFixtureData,
    ) -> None:
        agent_uuid = await agent_repository.lookup_uuid(lost_agent.agent_id)
        assert agent_uuid is not None
        before = await agent_repository.get_by_id(lost_agent.agent_id)

        with pytest.raises(AgentAlreadyExited):
            await agent_repository.mark_agent_exit(
                AgentExitStatusUpdater(
                    agent_uuid=agent_uuid,
                    status=AgentStatus.TERMINATED,
                    status_changed=datetime.now(tzutc()),
                    lost_at=OptionalState.update(datetime.now(tzutc())),
                )
            )

        after = await agent_repository.get_by_id(lost_agent.agent_id)
        assert after.status == AgentStatus.LOST
        assert after.lost_at == before.lost_at

    async def test_lookup_uuid_answers_none_for_an_unknown_agent(
        self,
        agent_repository: AgentRepository,
    ) -> None:
        assert await agent_repository.lookup_uuid(AgentId(str(uuid4()))) is None

    # ==================== get_by_id tests ====================

    async def test_get_by_id_existing_agent(
        self,
        agent_repository: AgentRepository,
        alive_agent: AgentFixtureData,
    ) -> None:
        """Test getting an existing agent by ID"""
        result = await agent_repository.get_by_id(alive_agent.agent_id)

        assert result.id == alive_agent.agent_id
        assert result.status == AgentStatus.ALIVE
        assert result.resource_group == alive_agent.resource_group

    async def test_get_by_id_nonexistent_agent(
        self,
        agent_repository: AgentRepository,
    ) -> None:
        """Test getting a non-existent agent raises AgentNotFound"""
        with pytest.raises(AgentNotFound):
            await agent_repository.get_by_id(AgentId("nonexistent-agent"))

    # ==================== sync_agent_heartbeat tests ====================

    async def test_sync_agent_heartbeat_new_agent(
        self,
        agent_repository: AgentRepository,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
        resource_group: ResourceGroupFixtureData,
    ) -> None:
        """Test sync_agent_heartbeat creates a new agent"""
        agent_id = AgentId("agent-new")
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=agent_id,
            agent_info=sample_agent_info,
            heartbeat_received=datetime.now(tzutc()),
        )

        result = await agent_repository.sync_agent_heartbeat(agent_id, upsert_data)

        assert result.was_revived is False
        assert result.need_resource_slot_update is True
        agent = await agent_repository.get_by_id(agent_id)
        assert agent.id == agent_id
        assert agent.status == AgentStatus.ALIVE
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            resource_group_id = await db_sess.scalar(
                sa.select(AgentRow.resource_group_id).where(AgentRow.id == agent_id)
            )
        assert resource_group_id == resource_group.id

    async def test_sync_agent_heartbeat_existing_agent_alive(
        self,
        agent_repository: AgentRepository,
        alive_agent: AgentFixtureData,
        sample_agent_info: AgentInfo,
    ) -> None:
        """Test sync_agent_heartbeat updates an existing alive agent"""
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=alive_agent.agent_id,
            agent_info=sample_agent_info,
            heartbeat_received=datetime.now(tzutc()),
        )

        result = await agent_repository.sync_agent_heartbeat(alive_agent.agent_id, upsert_data)

        assert result.was_revived is False

    async def test_sync_agent_heartbeat_revived_agent(
        self,
        agent_repository: AgentRepository,
        lost_agent: AgentFixtureData,
        sample_agent_info: AgentInfo,
    ) -> None:
        """Test sync_agent_heartbeat revives a previously lost agent"""
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=lost_agent.agent_id,
            agent_info=sample_agent_info,
            heartbeat_received=datetime.now(tzutc()),
        )

        result = await agent_repository.sync_agent_heartbeat(lost_agent.agent_id, upsert_data)

        assert result.was_revived is True
        agent = await agent_repository.get_by_id(lost_agent.agent_id)
        assert agent.status == AgentStatus.ALIVE

    async def test_sync_agent_heartbeat_scaling_group_change_is_ignored(
        self,
        agent_repository: AgentRepository,
        alive_agent: AgentFixtureData,
        resource_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """The DB is authoritative: a heartbeat reporting a different scaling group must not
        change the agent's group columns."""
        new_sgroup_name = str(uuid4())
        new_sgroup_id = ResourceGroupID(uuid4())
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ResourceGroupRow(
                    id=new_sgroup_id,
                    name=new_sgroup_name,
                    description="Second scaling group",
                    is_active=True,
                    is_public=True,
                    driver="static",
                    driver_opts={},
                    scheduler="fifo",
                    scheduler_opts=ResourceGroupOpts(),
                    use_host_network=False,
                )
            )
        moved_agent_info = sample_agent_info.model_copy(update={"scaling_group": new_sgroup_name})
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=alive_agent.agent_id,
            agent_info=moved_agent_info,
            heartbeat_received=datetime.now(tzutc()),
        )

        await agent_repository.sync_agent_heartbeat(alive_agent.agent_id, upsert_data)

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            row = (
                await db_sess.execute(
                    sa.select(AgentRow.scaling_group, AgentRow.resource_group_id).where(
                        AgentRow.id == alive_agent.agent_id
                    )
                )
            ).one()
        assert row.scaling_group == resource_group.name
        assert row.resource_group_id == resource_group.id

    async def test_sync_agent_heartbeat_unresolvable_group_no_default(
        self,
        agent_repository: AgentRepository,
    ) -> None:
        """A new agent whose reported group does not exist and with no default group configured
        fails registration with UnresolvableResourceGroup."""
        agent_id = AgentId("agent-no-sgroup")
        agent_info_with_nonexistent_sg = AgentInfo(
            ip="192.168.1.100",
            version="24.12.0",
            scaling_group="nonexistent-scaling-group",
            available_resource_slots=[
                ResourceSlotEntry(resource_type=ResourceSlotName("cpu"), quantity="8"),
                ResourceSlotEntry(resource_type=ResourceSlotName("mem"), quantity="32768"),
            ],
            slot_key_and_units={
                ResourceSlotName("cpu"): SlotTypes.COUNT,
                ResourceSlotName("mem"): SlotTypes.BYTES,
            },
            compute_plugins={DeviceName("cpu"): {}},
            addr="tcp://192.168.1.100:6001",
            public_key=PublicKey(b"test-public-key"),
            public_host="192.168.1.100",
            region="us-west-1",
            architecture="x86_64",
            auto_terminate_abusing_kernel=False,
        )
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=agent_id,
            agent_info=agent_info_with_nonexistent_sg,
            heartbeat_received=datetime.now(tzutc()),
        )

        with pytest.raises(UnresolvableResourceGroup):
            await agent_repository.sync_agent_heartbeat(agent_id, upsert_data)

    async def test_sync_agent_heartbeat_with_new_resource_slots(
        self,
        agent_repository: AgentRepository,
        sample_agent_info_with_new_slots: AgentInfo,
        mock_config_provider: MagicMock,
    ) -> None:
        """Test sync_agent_heartbeat updates resource slots when new slot types are added"""
        agent_id = AgentId("agent-new-slots")
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=agent_id,
            agent_info=sample_agent_info_with_new_slots,
            heartbeat_received=datetime.now(tzutc()),
        )

        result = await agent_repository.sync_agent_heartbeat(agent_id, upsert_data)

        assert result.need_resource_slot_update is True
        mock_config_provider.legacy_etcd_config_loader.update_resource_slots.assert_called_once()

    async def test_sync_agent_heartbeat_unregistered_slot_type_names_the_slot(
        self,
        agent_repository: AgentRepository,
        sample_agent_info: AgentInfo,
    ) -> None:
        agent_id = AgentId("agent-unregistered-slot")
        agent_info = sample_agent_info.model_copy(
            update={
                "available_resource_slots": [
                    *sample_agent_info.available_resource_slots,
                    ResourceSlotEntry(
                        resource_type=ResourceSlotName("tt-n300.device"), quantity="0"
                    ),
                ],
                "slot_key_and_units": {
                    **sample_agent_info.slot_key_and_units,
                    ResourceSlotName("tt-n300.device"): SlotTypes.COUNT,
                },
            }
        )
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=agent_id,
            agent_info=agent_info,
            heartbeat_received=datetime.now(tzutc()),
        )

        with pytest.raises(ResourceSlotTypeNotFound, match=r"'tt-n300\.device'"):
            await agent_repository.sync_agent_heartbeat(agent_id, upsert_data)

    # ==================== upsert_agent_with_state tests ====================

    @pytest.fixture
    def agent_db_source(self, db_with_cleanup: ExtendedAsyncSAEngine) -> AgentDBSource:
        """AgentDBSource backed by the real test database."""
        return AgentDBSource(db_with_cleanup, ShareOpsProvider(db_with_cleanup))

    @pytest.fixture
    async def default_scaling_group(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ResourceGroupFixtureData]:
        """Create a scaling group marked as the default (is_default=True)."""
        name = str(uuid4())
        resource_group_id = ResourceGroupID(uuid4())
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ResourceGroupRow(
                    id=resource_group_id,
                    name=name,
                    description="Default scaling group",
                    is_active=True,
                    is_public=True,
                    is_default=True,
                    driver="static",
                    driver_opts={},
                    scheduler="fifo",
                    scheduler_opts=ResourceGroupOpts(),
                    use_host_network=False,
                )
            )
            await VirtualEntitySeeder().provision(
                db_sess, ResourceGroupEntityType(), resource_group_id
            )
        yield ResourceGroupFixtureData(name=name, id=resource_group_id)

    async def test_upsert_new_agent_inserts_with_resolved_group(
        self,
        agent_db_source: AgentDBSource,
        resource_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """A new agent (no existing row) is inserted with the resolved resource group."""
        agent_id = AgentId("upsert-new-resolvable")
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=agent_id,
            agent_info=sample_agent_info,
            heartbeat_received=datetime.now(tzutc()),
        )

        result = await agent_db_source.upsert_agent_with_state(upsert_data)

        assert result.was_revived is False
        assert result.need_resource_slot_update is True
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            row = (
                await db_sess.execute(
                    sa.select(
                        AgentRow.status, AgentRow.scaling_group, AgentRow.resource_group_id
                    ).where(AgentRow.id == agent_id)
                )
            ).one()
        assert row.status == AgentStatus.ALIVE
        assert row.scaling_group == resource_group.name
        assert row.resource_group_id == resource_group.id

    async def test_upsert_new_agent_is_created_in_its_resource_group(
        self,
        agent_db_source: AgentDBSource,
        resource_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """A new agent is put in the graph, owned and governed by the group it joined."""
        agent_id = AgentId("upsert-new-in-graph")
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=agent_id,
            agent_info=sample_agent_info,
            heartbeat_received=datetime.now(tzutc()),
        )

        await agent_db_source.upsert_agent_with_state(upsert_data)

        assert await _owning_resource_groups(db_with_cleanup, agent_id) == {resource_group.id}

    async def test_upsert_new_agent_prefers_named_group_over_default(
        self,
        agent_db_source: AgentDBSource,
        resource_group: ResourceGroupFixtureData,
        default_scaling_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """With a default group present, a resolvable reported name still wins over the default."""
        agent_id = AgentId("upsert-new-named-over-default")
        # sample_agent_info reports resource_group.name, which exists and is not the default.
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=agent_id,
            agent_info=sample_agent_info,
            heartbeat_received=datetime.now(tzutc()),
        )

        await agent_db_source.upsert_agent_with_state(upsert_data)

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            row = (
                await db_sess.execute(
                    sa.select(AgentRow.scaling_group, AgentRow.resource_group_id).where(
                        AgentRow.id == agent_id
                    )
                )
            ).one()
        assert row.scaling_group == resource_group.name
        assert row.resource_group_id == resource_group.id
        assert row.resource_group_id != default_scaling_group.id

    async def test_upsert_new_agent_unresolvable_name_falls_back_to_default(
        self,
        agent_db_source: AgentDBSource,
        default_scaling_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """A new agent reporting an unknown group is registered into the default group."""
        agent_id = AgentId("upsert-new-fallback")
        info = sample_agent_info.model_copy(update={"scaling_group": f"ghost-{uuid4()}"})
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=agent_id,
            agent_info=info,
            heartbeat_received=datetime.now(tzutc()),
        )

        await agent_db_source.upsert_agent_with_state(upsert_data)

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            row = (
                await db_sess.execute(
                    sa.select(AgentRow.scaling_group, AgentRow.resource_group_id).where(
                        AgentRow.id == agent_id
                    )
                )
            ).one()
        assert row.scaling_group == default_scaling_group.name
        assert row.resource_group_id == default_scaling_group.id

    async def test_upsert_new_agent_empty_name_uses_default(
        self,
        agent_db_source: AgentDBSource,
        default_scaling_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """A new agent reporting no group name (empty) is registered into the default group."""
        agent_id = AgentId("upsert-new-empty")
        info = sample_agent_info.model_copy(update={"scaling_group": ""})
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=agent_id,
            agent_info=info,
            heartbeat_received=datetime.now(tzutc()),
        )

        await agent_db_source.upsert_agent_with_state(upsert_data)

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            resource_group_id = await db_sess.scalar(
                sa.select(AgentRow.resource_group_id).where(AgentRow.id == agent_id)
            )
        assert resource_group_id == default_scaling_group.id

    async def test_upsert_new_agent_null_name_uses_default(
        self,
        agent_db_source: AgentDBSource,
        default_scaling_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """A new agent reporting no group name (null) is registered into the default group."""
        agent_id = AgentId("upsert-new-null")
        info = sample_agent_info.model_copy(update={"scaling_group": None})
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=agent_id,
            agent_info=info,
            heartbeat_received=datetime.now(tzutc()),
        )

        await agent_db_source.upsert_agent_with_state(upsert_data)

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            resource_group_id = await db_sess.scalar(
                sa.select(AgentRow.resource_group_id).where(AgentRow.id == agent_id)
            )
        assert resource_group_id == default_scaling_group.id

    async def test_upsert_new_agent_null_name_no_default_raises(
        self,
        agent_db_source: AgentDBSource,
        resource_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """Registration fails when no group name is configured and no default group exists."""
        agent_id = AgentId("upsert-new-null-noresolve")
        info = sample_agent_info.model_copy(update={"scaling_group": None})
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=agent_id,
            agent_info=info,
            heartbeat_received=datetime.now(tzutc()),
        )

        with pytest.raises(UnresolvableResourceGroup):
            await agent_db_source.upsert_agent_with_state(upsert_data)

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            exists = await db_sess.scalar(sa.select(AgentRow.id).where(AgentRow.id == agent_id))
        assert exists is None

    async def test_upsert_new_agent_unresolvable_name_no_default_raises(
        self,
        agent_db_source: AgentDBSource,
        resource_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """Registration fails when the reported group is unknown and no default group exists."""
        agent_id = AgentId("upsert-new-noresolve")
        info = sample_agent_info.model_copy(update={"scaling_group": f"ghost-{uuid4()}"})
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=agent_id,
            agent_info=info,
            heartbeat_received=datetime.now(tzutc()),
        )

        with pytest.raises(UnresolvableResourceGroup):
            await agent_db_source.upsert_agent_with_state(upsert_data)

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            exists = await db_sess.scalar(sa.select(AgentRow.id).where(AgentRow.id == agent_id))
        assert exists is None

    async def test_upsert_existing_agent_keeps_group_on_different_report(
        self,
        agent_db_source: AgentDBSource,
        alive_agent: AgentFixtureData,
        resource_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """An existing agent reporting a different (resolvable) group keeps its DB group."""
        other_name = str(uuid4())
        other_id = ResourceGroupID(uuid4())
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ResourceGroupRow(
                    id=other_id,
                    name=other_name,
                    description="Another scaling group",
                    is_active=True,
                    is_public=True,
                    driver="static",
                    driver_opts={},
                    scheduler="fifo",
                    scheduler_opts=ResourceGroupOpts(),
                    use_host_network=False,
                )
            )
        info = sample_agent_info.model_copy(update={"scaling_group": other_name})
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=alive_agent.agent_id,
            agent_info=info,
            heartbeat_received=datetime.now(tzutc()),
        )

        result = await agent_db_source.upsert_agent_with_state(upsert_data)

        assert result.was_revived is False
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            row = (
                await db_sess.execute(
                    sa.select(AgentRow.scaling_group, AgentRow.resource_group_id).where(
                        AgentRow.id == alive_agent.agent_id
                    )
                )
            ).one()
        assert row.scaling_group == resource_group.name
        assert row.resource_group_id == resource_group.id

    async def test_upsert_revived_agent_keeps_group(
        self,
        agent_db_source: AgentDBSource,
        lost_agent: AgentFixtureData,
        resource_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """A redeploy hits the UPDATE path: the lost agent is revived and its group is unchanged."""
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=lost_agent.agent_id,
            agent_info=sample_agent_info,
            heartbeat_received=datetime.now(tzutc()),
        )

        result = await agent_db_source.upsert_agent_with_state(upsert_data)

        assert result.was_revived is True
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            row = (
                await db_sess.execute(
                    sa.select(
                        AgentRow.status, AgentRow.scaling_group, AgentRow.resource_group_id
                    ).where(AgentRow.id == lost_agent.agent_id)
                )
            ).one()
        assert row.status == AgentStatus.ALIVE
        assert row.scaling_group == resource_group.name
        assert row.resource_group_id == resource_group.id

    async def test_upsert_existing_agent_unresolvable_report_keeps_group(
        self,
        agent_db_source: AgentDBSource,
        alive_agent: AgentFixtureData,
        resource_group: ResourceGroupFixtureData,
        default_scaling_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """An existing agent reporting an unknown group is not moved to the default group."""
        info = sample_agent_info.model_copy(update={"scaling_group": f"ghost-{uuid4()}"})
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=alive_agent.agent_id,
            agent_info=info,
            heartbeat_received=datetime.now(tzutc()),
        )

        await agent_db_source.upsert_agent_with_state(upsert_data)

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            row = (
                await db_sess.execute(
                    sa.select(AgentRow.scaling_group, AgentRow.resource_group_id).where(
                        AgentRow.id == alive_agent.agent_id
                    )
                )
            ).one()
        assert row.scaling_group == resource_group.name
        assert row.resource_group_id == resource_group.id

    async def test_upsert_existing_agent_unresolvable_report_no_default_still_updates(
        self,
        agent_db_source: AgentDBSource,
        alive_agent: AgentFixtureData,
        resource_group: ResourceGroupFixtureData,
        sample_agent_info: AgentInfo,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """An existing agent reporting an unknown group with no default group must not fail its
        heartbeat: status/resources still update and the group is left unchanged."""
        new_addr = "tcp://10.0.0.9:6001"
        info = sample_agent_info.model_copy(
            update={"scaling_group": f"ghost-{uuid4()}", "addr": new_addr}
        )
        upsert_data = AgentHeartbeatUpsert.from_agent_info(
            agent_id=alive_agent.agent_id,
            agent_info=info,
            heartbeat_received=datetime.now(tzutc()),
        )

        result = await agent_db_source.upsert_agent_with_state(upsert_data)

        assert result.was_revived is False
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            row = (
                await db_sess.execute(
                    sa.select(
                        AgentRow.status,
                        AgentRow.addr,
                        AgentRow.scaling_group,
                        AgentRow.resource_group_id,
                    ).where(AgentRow.id == alive_agent.agent_id)
                )
            ).one()
        assert row.status == AgentStatus.ALIVE
        assert row.addr == new_addr  # the heartbeat update actually ran
        assert row.scaling_group == resource_group.name  # group unchanged
        assert row.resource_group_id == resource_group.id


class TestAgentRepositoryCache:
    """Test cases for AgentRepository cache operations with real Redis"""

    @pytest.fixture
    async def valkey_image_client(
        self,
        redis_container: tuple[str, tuple[str, int]],
    ) -> AsyncGenerator[ValkeyImageClient]:
        """Create ValkeyImageClient with real Redis container"""
        _, redis_addr = redis_container

        valkey_target = ValkeyTarget(
            addr=f"{redis_addr[0]}:{redis_addr[1]}",
        )

        client = await ValkeyImageClient.create(
            valkey_target=valkey_target,
            db_id=1,
            human_readable_name="test-valkey-image",
        )

        try:
            yield client
        finally:
            await client.close()

    @pytest.fixture
    async def valkey_live_client(
        self,
        redis_container: tuple[str, tuple[str, int]],
    ) -> AsyncGenerator[ValkeyLiveClient]:
        """Create ValkeyLiveClient with real Redis container"""
        _, redis_addr = redis_container

        valkey_target = ValkeyTarget(
            addr=f"{redis_addr[0]}:{redis_addr[1]}",
        )

        client = await ValkeyLiveClient.create(
            valkey_target=valkey_target,
            db_id=2,
            human_readable_name="test-valkey-live",
        )

        try:
            yield client
        finally:
            await client.close()

    @pytest.fixture
    async def valkey_stat_client(
        self,
        redis_container: tuple[str, tuple[str, int]],
    ) -> AsyncGenerator[ValkeyStatClient]:
        """Create ValkeyStatClient with real Redis container"""
        _, redis_addr = redis_container

        valkey_target = ValkeyTarget(
            addr=f"{redis_addr[0]}:{redis_addr[1]}",
        )

        client = await ValkeyStatClient.create(
            valkey_target=valkey_target,
            db_id=3,
            human_readable_name="test-valkey-stat",
        )

        try:
            yield client
        finally:
            await client.close()

    @pytest.fixture
    def mock_config_provider(self) -> MagicMock:
        """Mock config provider for legacy etcd operations"""
        mock = MagicMock(spec=ManagerConfigProvider)
        mock.legacy_etcd_config_loader = AsyncMock()
        mock.legacy_etcd_config_loader.update_resource_slots = AsyncMock()
        return mock

    @pytest.fixture
    def mock_database_engine(self) -> MagicMock:
        """Mock database engine - not needed for cache-only tests"""
        return MagicMock(spec=ExtendedAsyncSAEngine)

    @pytest.fixture
    async def agent_repository(
        self,
        mock_database_engine: MagicMock,
        valkey_image_client: ValkeyImageClient,
        valkey_live_client: ValkeyLiveClient,
        valkey_stat_client: ValkeyStatClient,
        mock_config_provider: MagicMock,
    ) -> AsyncGenerator[AgentRepository]:
        """Create AgentRepository with real Redis clients and mock database"""
        repo = AgentRepository(
            db=mock_database_engine,
            valkey_image=valkey_image_client,
            valkey_live=valkey_live_client,
            valkey_stat=valkey_stat_client,
            config_provider=mock_config_provider,
            v2_ops_provider=ShareOpsProvider(mock_database_engine),
        )
        yield repo

    async def test_update_gpu_alloc_map(
        self,
        agent_repository: AgentRepository,
        valkey_stat_client: ValkeyStatClient,
    ) -> None:
        """Test GPU allocation map update is stored in cache"""
        agent_id = AgentId("agent-001")
        alloc_map: Mapping[str, Any] = {
            "GPU-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee": "0.50",
            "GPU-11111111-2222-3333-4444-555555555555": "1.00",
        }

        await agent_repository.update_gpu_alloc_map(agent_id, alloc_map)

        stored_map = await valkey_stat_client.get_gpu_allocation_map(str(agent_id))
        assert stored_map is not None
        assert stored_map == {
            "GPU-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee": Decimal("0.50"),
            "GPU-11111111-2222-3333-4444-555555555555": Decimal("1.00"),
        }


class TestAgentDBSourceKernelFiltering:
    """Test kernel filtering with with_loader_criteria at db_source level"""

    @pytest.fixture
    async def db_with_tables(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        """Database connection with tables for kernel filtering tests"""
        async with with_tables(
            database_connection,
            [
                DomainRow,
                ResourceGroupRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                RoleRow,
                UserRoleRow,
                UserRow,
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
                VirtualEntityRow,
                EntityMembershipRow,
                EntityMembershipCapRow,
                ScopeBindingRow,
                DeploymentDesignatedAgentRow,
                SessionDesignatedAgentRow,
            ],
        ):
            # Seed default resource slot types
            async with database_connection.begin_session() as db_sess:
                db_sess.add(ResourceSlotTypeRow(slot_name="cpu", slot_type="count", rank=0))
            yield database_connection

    @pytest.fixture
    def test_domain_id(self) -> DomainID:
        return DomainID(uuid4())

    @pytest.fixture
    def test_scaling_group_id(self) -> ResourceGroupID:
        return ResourceGroupID(uuid4())

    @pytest.fixture
    async def test_domain(
        self,
        db_with_tables: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
    ) -> AsyncGenerator[str]:
        """Create default domain"""
        domain_name = str(uuid4())
        async with db_with_tables.begin_session() as db_sess:
            domain = DomainRow(
                id=test_domain_id,
                name=domain_name,
                description="Test domain",
                is_active=True,
                total_resource_slots=ResourceSlot({}),
            )
            db_sess.add(domain)
        yield domain_name

    @pytest.fixture
    async def test_resource_policy(
        self,
        db_with_tables: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        """Create default project resource policy"""
        policy_name = str(uuid4())
        async with db_with_tables.begin_session() as db_sess:
            policy = ProjectResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=-1,
                max_network_count=10,
            )
            db_sess.add(policy)
        yield policy_name

    @pytest.fixture
    async def test_group(
        self,
        db_with_tables: ExtendedAsyncSAEngine,
        test_domain: str,
        test_resource_policy: str,
    ) -> AsyncGenerator[tuple[str, str]]:
        """Create default group"""
        group_id = uuid4()
        async with db_with_tables.begin_session() as db_sess:
            group = ProjectRow(
                id=group_id,
                name="default-group",
                domain_name=test_domain,
                total_resource_slots=ResourceSlot({}),
                integration_id=None,
                resource_policy=test_resource_policy,
            )
            db_sess.add(group)
        yield (str(group_id), test_domain)

    @pytest.fixture
    async def test_user(
        self,
        db_with_tables: ExtendedAsyncSAEngine,
        test_domain: str,
        test_domain_id: DomainID,
    ) -> AsyncGenerator[UUID]:
        """Create a user to own the seeded sessions and kernels"""
        policy_name = str(uuid4())
        user_uuid = uuid4()
        async with db_with_tables.begin_session() as db_sess:
            db_sess.add(
                UserResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=0,
                    max_quota_scope_size=-1,
                    max_session_count_per_model_session=10,
                    max_customized_image_count=10,
                )
            )
            await db_sess.flush()
            db_sess.add(
                UserRow(
                    uuid=user_uuid,
                    username=f"testuser-{user_uuid.hex[:8]}",
                    email=f"{user_uuid.hex[:8]}@example.com",
                    domain_name=test_domain,
                    domain_id=test_domain_id,
                    resource_policy=policy_name,
                )
            )
        yield user_uuid

    @pytest.fixture
    async def resource_group(
        self,
        db_with_tables: ExtendedAsyncSAEngine,
        test_scaling_group_id: ResourceGroupID,
    ) -> AsyncGenerator[str]:
        """Create default scaling group"""
        name = str(uuid4())
        async with db_with_tables.begin_session() as db_sess:
            resource_group = ResourceGroupRow(
                id=test_scaling_group_id,
                name=name,
                description="Test scaling group",
                is_active=True,
                is_public=True,
                driver="static",
                driver_opts={},
                scheduler="fifo",
                scheduler_opts=ResourceGroupOpts(),
                use_host_network=False,
            )
            db_sess.add(resource_group)
        yield name

    @pytest.fixture
    async def db_source(
        self,
        db_with_tables: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[AgentDBSource]:
        """Create AgentDBSource for testing"""
        db_source = AgentDBSource(db_with_tables, ShareOpsProvider(db_with_tables))
        yield db_source

    # ==================== update_resource_group tests ====================

    async def _seed_agent(
        self,
        db: ExtendedAsyncSAEngine,
        agent_id: AgentId,
        resource_group_name: str,
        resource_group_id: ResourceGroupID,
    ) -> AgentUUID:
        agent_uuid = AgentUUID(uuid4())
        async with db.begin_session() as db_sess:
            db_sess.add(
                AgentRow(
                    uuid=agent_uuid,
                    id=agent_id,
                    status=AgentStatus.ALIVE,
                    status_changed=datetime.now(tzutc()),
                    region="us-west-1",
                    scaling_group=resource_group_name,
                    resource_group_id=resource_group_id,
                    addr="tcp://192.168.1.100:6001",
                    first_contact=datetime.now(tzutc()),
                    lost_at=None,
                    public_host="192.168.1.100",
                    public_key=PublicKey(b"test-public-key"),
                    version="24.12.0",
                    architecture="x86_64",
                    compute_plugins={},
                    schedulable=True,
                    auto_terminate_abusing_kernel=False,
                )
            )
            await VirtualEntitySeeder().create_in(
                db_sess,
                AgentEntityType(),
                agent_uuid,
                [(ResourceGroupEntityType(), resource_group_id)],
            )
        return agent_uuid

    async def _seed_target_group(self, db: ExtendedAsyncSAEngine) -> tuple[str, ResourceGroupID]:
        name = str(uuid4())
        group_id = ResourceGroupID(uuid4())
        async with db.begin_session() as db_sess:
            db_sess.add(
                ResourceGroupRow(
                    id=group_id,
                    name=name,
                    description="Target scaling group",
                    is_active=True,
                    is_public=True,
                    driver="static",
                    driver_opts={},
                    scheduler="fifo",
                    scheduler_opts=ResourceGroupOpts(),
                    use_host_network=False,
                )
            )
            await VirtualEntitySeeder().provision(db_sess, ResourceGroupEntityType(), group_id)
        return name, group_id

    async def _seed_running_kernel(
        self,
        db: ExtendedAsyncSAEngine,
        agent_id: AgentId,
        resource_group_name: str,
        resource_group_id: ResourceGroupID,
        domain_id: DomainID,
        domain_name: str,
        group_id: UUID,
        user_uuid: UUID,
    ) -> SessionId:
        session_id = SessionId(uuid4())
        async with db.begin_session() as db_sess:
            db_sess.add(
                SessionRow(
                    id=session_id,
                    name=f"test-session-{uuid4().hex[:8]}",
                    session_type=SessionTypes.INTERACTIVE,
                    domain_id=domain_id,
                    domain_name=domain_name,
                    group_id=group_id,
                    user_uuid=user_uuid,
                    resource_group_id=resource_group_id,
                    scaling_group_name=resource_group_name,
                    status=SessionStatus.RUNNING,
                    status_info="test",
                    cluster_mode=ClusterMode.SINGLE_NODE,
                    created_at=datetime.now(tzutc()),
                    images=["python:3.11"],
                    vfolder_mounts=[],
                    environ={},
                    result=SessionResult.UNDEFINED,
                )
            )
            await db_sess.flush()
            db_sess.add(
                KernelRow(
                    id=uuid4(),
                    session_id=session_id,
                    agent=agent_id,
                    agent_addr="192.168.1.100:6001",
                    scaling_group=resource_group_name,
                    resource_group_id=resource_group_id,
                    cluster_idx=0,
                    cluster_role="main",
                    cluster_hostname=f"main-{uuid4().hex[:6]}",
                    image="python:3.11",
                    architecture="x86_64",
                    registry="docker.io",
                    container_id=f"container-{uuid4().hex[:8]}",
                    status=KernelStatus.RUNNING,
                    domain_name=domain_name,
                    group_id=group_id,
                    user_uuid=user_uuid,
                    access_key="AKTEST" + uuid4().hex[:12],
                    environ={},
                    mounts=[],
                    vfolder_mounts=[],
                    preopen_ports=[],
                    repl_in_port=2001,
                    repl_out_port=2002,
                    stdin_port=2003,
                    stdout_port=2004,
                )
            )
        return session_id

    async def _agent_group(
        self, db: ExtendedAsyncSAEngine, agent_id: AgentId
    ) -> tuple[str, ResourceGroupID]:
        async with db.begin_readonly_session() as db_sess:
            row = (
                await db_sess.execute(
                    sa.select(AgentRow.scaling_group, AgentRow.resource_group_id).where(
                        AgentRow.id == agent_id
                    )
                )
            ).one()
        return row.scaling_group, row.resource_group_id

    async def test_update_resource_group_no_active_kernels_commits(
        self,
        db_source: AgentDBSource,
        db_with_tables: ExtendedAsyncSAEngine,
        resource_group: str,
        test_scaling_group_id: ResourceGroupID,
    ) -> None:
        agent_id = AgentId(str(uuid4()))
        await self._seed_agent(db_with_tables, agent_id, resource_group, test_scaling_group_id)
        target_name, target_id = await self._seed_target_group(db_with_tables)

        # When there are no active kernels, the group is committed and nothing is returned
        result = await db_source.update_resource_group(agent_id, target_id, force=False)

        assert result == []
        # Both the id and the name columns are updated to the target group
        assert await self._agent_group(db_with_tables, agent_id) == (target_name, target_id)
        # The graph moves with it: only the target group owns and governs the agent
        assert await _owning_resource_groups(db_with_tables, agent_id) == {target_id}

    async def test_update_resource_group_active_kernel_gates_on_force(
        self,
        db_source: AgentDBSource,
        db_with_tables: ExtendedAsyncSAEngine,
        resource_group: str,
        test_scaling_group_id: ResourceGroupID,
        test_domain: str,
        test_domain_id: DomainID,
        test_group: tuple[str, str],
        test_user: UUID,
    ) -> None:
        group_id_str, domain_name = test_group
        agent_id = AgentId(str(uuid4()))
        await self._seed_agent(db_with_tables, agent_id, resource_group, test_scaling_group_id)
        target_name, target_id = await self._seed_target_group(db_with_tables)
        session_id = await self._seed_running_kernel(
            db_with_tables,
            agent_id,
            resource_group,
            test_scaling_group_id,
            test_domain_id,
            domain_name,
            UUID(group_id_str),
            test_user,
        )

        # force unset: rejected, agent group left unchanged
        with pytest.raises(AgentHasConflictingSessions):
            await db_source.update_resource_group(agent_id, target_id, force=False)
        assert await self._agent_group(db_with_tables, agent_id) == (
            resource_group,
            test_scaling_group_id,
        )

        # force set: the kernel is returned and the group is committed
        result = await db_source.update_resource_group(agent_id, target_id, force=True)
        assert [kernel.session.session_id for kernel in result] == [str(session_id)]
        assert await self._agent_group(db_with_tables, agent_id) == (target_name, target_id)

    @pytest.mark.parametrize("force", [False, True])
    async def test_update_resource_group_to_the_current_group_ignores_active_kernels(
        self,
        db_source: AgentDBSource,
        db_with_tables: ExtendedAsyncSAEngine,
        resource_group: str,
        test_scaling_group_id: ResourceGroupID,
        test_domain_id: DomainID,
        test_group: tuple[str, str],
        test_user: UUID,
        force: bool,
    ) -> None:
        group_id_str, domain_name = test_group
        agent_id = AgentId(str(uuid4()))
        await self._seed_agent(db_with_tables, agent_id, resource_group, test_scaling_group_id)
        await self._seed_running_kernel(
            db_with_tables,
            agent_id,
            resource_group,
            test_scaling_group_id,
            test_domain_id,
            domain_name,
            UUID(group_id_str),
            test_user,
        )

        result = await db_source.update_resource_group(agent_id, test_scaling_group_id, force=force)

        # The caller terminates the sessions of the returned kernels
        assert result == []
        assert await self._agent_group(db_with_tables, agent_id) == (
            resource_group,
            test_scaling_group_id,
        )

    async def _seed_designating_session(
        self,
        db: ExtendedAsyncSAEngine,
        agent_uuid: AgentUUID,
        resource_group_name: str,
        resource_group_id: ResourceGroupID,
        domain_id: DomainID,
        domain_name: str,
        group_id: UUID,
        user_uuid: UUID,
        status: SessionStatus = SessionStatus.PENDING,
    ) -> SessionId:
        """A session of the resource group designating the agent."""
        session_id = SessionId(uuid4())
        async with db.begin_session() as db_sess:
            db_sess.add(
                SessionRow(
                    id=session_id,
                    name=f"test-session-{uuid4().hex[:8]}",
                    session_type=SessionTypes.INTERACTIVE,
                    domain_id=domain_id,
                    domain_name=domain_name,
                    group_id=group_id,
                    user_uuid=user_uuid,
                    resource_group_id=resource_group_id,
                    scaling_group_name=resource_group_name,
                    status=status,
                    status_info="test",
                    cluster_mode=ClusterMode.SINGLE_NODE,
                    created_at=datetime.now(tzutc()),
                    images=["python:3.11"],
                    vfolder_mounts=[],
                    environ={},
                    result=SessionResult.UNDEFINED,
                )
            )
            await db_sess.flush()
            db_sess.add(SessionDesignatedAgentRow(session_id=session_id, agent_uuid=agent_uuid))
        return session_id

    async def _seed_designating_deployment(
        self,
        db: ExtendedAsyncSAEngine,
        agent_uuid: AgentUUID,
        resource_group_name: str,
        domain_name: str,
        group_id: UUID,
        user_uuid: UUID,
        lifecycle_stage: EndpointLifecycle = EndpointLifecycle.CREATED,
    ) -> UUID:
        """A deployment of the resource group designating the agent."""
        deployment_id = uuid4()
        async with db.begin_session() as db_sess:
            db_sess.add(
                EndpointRow(
                    id=deployment_id,
                    name=f"ep-{deployment_id.hex[:8]}",
                    created_user=user_uuid,
                    session_owner=user_uuid,
                    domain=domain_name,
                    project=group_id,
                    resource_group=resource_group_name,
                    lifecycle_stage=lifecycle_stage,
                    replicas=1,
                )
            )
            await db_sess.flush()
            db_sess.add(
                DeploymentDesignatedAgentRow(endpoint_id=deployment_id, agent_uuid=agent_uuid)
            )
        return deployment_id

    async def _deployment_designators(
        self, db: ExtendedAsyncSAEngine, agent_uuid: AgentUUID
    ) -> set[UUID]:
        """The deployments designating the agent."""
        async with db.begin_readonly_session() as db_sess:
            return set(
                await db_sess.scalars(
                    sa.select(DeploymentDesignatedAgentRow.endpoint_id).where(
                        DeploymentDesignatedAgentRow.agent_uuid == agent_uuid
                    )
                )
            )

    async def _session_designators(
        self, db: ExtendedAsyncSAEngine, agent_uuid: AgentUUID
    ) -> set[UUID]:
        """The sessions designating the agent."""
        async with db.begin_readonly_session() as db_sess:
            return set(
                await db_sess.scalars(
                    sa.select(SessionDesignatedAgentRow.session_id).where(
                        SessionDesignatedAgentRow.agent_uuid == agent_uuid
                    )
                )
            )

    @pytest.mark.parametrize(
        ("session_status", "lifecycle_stage"),
        [
            (SessionStatus.PENDING, EndpointLifecycle.CREATED),
            (SessionStatus.RUNNING, EndpointLifecycle.DESTROYING),
        ],
        ids=["pending-session-created-deployment", "running-session-destroying-deployment"],
    )
    async def test_update_resource_group_unterminated_designations_gate_on_force(
        self,
        db_source: AgentDBSource,
        db_with_tables: ExtendedAsyncSAEngine,
        resource_group: str,
        test_scaling_group_id: ResourceGroupID,
        test_domain_id: DomainID,
        test_group: tuple[str, str],
        test_user: UUID,
        session_status: SessionStatus,
        lifecycle_stage: EndpointLifecycle,
    ) -> None:
        group_id_str, domain_name = test_group
        agent_id = AgentId(str(uuid4()))
        agent_uuid = await self._seed_agent(
            db_with_tables, agent_id, resource_group, test_scaling_group_id
        )
        target_name, target_id = await self._seed_target_group(db_with_tables)
        deployment_id = await self._seed_designating_deployment(
            db_with_tables,
            agent_uuid,
            resource_group,
            domain_name,
            UUID(group_id_str),
            test_user,
            lifecycle_stage=lifecycle_stage,
        )
        session_id = await self._seed_designating_session(
            db_with_tables,
            agent_uuid,
            resource_group,
            test_scaling_group_id,
            test_domain_id,
            domain_name,
            UUID(group_id_str),
            test_user,
            status=session_status,
        )

        with pytest.raises(AgentHasConflictingSessions) as exc_info:
            await db_source.update_resource_group(agent_id, target_id, force=False)
        assert exc_info.value.allocated_session_count == 0
        assert exc_info.value.designating_session_count == 1
        assert exc_info.value.designating_deployment_count == 1
        assert await self._agent_group(db_with_tables, agent_id) == (
            resource_group,
            test_scaling_group_id,
        )
        assert await self._deployment_designators(db_with_tables, agent_uuid) == {deployment_id}
        assert await self._session_designators(db_with_tables, agent_uuid) == {session_id}

        await db_source.update_resource_group(agent_id, target_id, force=True)

        assert await self._agent_group(db_with_tables, agent_id) == (target_name, target_id)
        assert await self._deployment_designators(db_with_tables, agent_uuid) == set()
        assert await self._session_designators(db_with_tables, agent_uuid) == set()

    async def test_update_resource_group_keeps_designations_of_terminated_sessions_and_deployments(
        self,
        db_source: AgentDBSource,
        db_with_tables: ExtendedAsyncSAEngine,
        resource_group: str,
        test_scaling_group_id: ResourceGroupID,
        test_domain_id: DomainID,
        test_group: tuple[str, str],
        test_user: UUID,
    ) -> None:
        group_id_str, domain_name = test_group
        agent_id = AgentId(str(uuid4()))
        agent_uuid = await self._seed_agent(
            db_with_tables, agent_id, resource_group, test_scaling_group_id
        )
        target_name, target_id = await self._seed_target_group(db_with_tables)
        deployment_id = await self._seed_designating_deployment(
            db_with_tables,
            agent_uuid,
            resource_group,
            domain_name,
            UUID(group_id_str),
            test_user,
            lifecycle_stage=EndpointLifecycle.DESTROYED,
        )
        session_ids = {
            await self._seed_designating_session(
                db_with_tables,
                agent_uuid,
                resource_group,
                test_scaling_group_id,
                test_domain_id,
                domain_name,
                UUID(group_id_str),
                test_user,
                status=status,
            )
            for status in SessionStatus.terminal_statuses()
        }

        await db_source.update_resource_group(agent_id, target_id, force=False)

        assert await self._agent_group(db_with_tables, agent_id) == (target_name, target_id)
        assert await self._deployment_designators(db_with_tables, agent_uuid) == {deployment_id}
        assert await self._session_designators(db_with_tables, agent_uuid) == session_ids

    async def test_update_resource_group_keeps_designations_in_the_target_group(
        self,
        db_source: AgentDBSource,
        db_with_tables: ExtendedAsyncSAEngine,
        resource_group: str,
        test_scaling_group_id: ResourceGroupID,
        test_domain_id: DomainID,
        test_group: tuple[str, str],
        test_user: UUID,
    ) -> None:
        group_id_str, domain_name = test_group
        agent_id = AgentId(str(uuid4()))
        agent_uuid = await self._seed_agent(
            db_with_tables, agent_id, resource_group, test_scaling_group_id
        )
        target_name, target_id = await self._seed_target_group(db_with_tables)
        deployment_id = await self._seed_designating_deployment(
            db_with_tables, agent_uuid, target_name, domain_name, UUID(group_id_str), test_user
        )
        session_id = await self._seed_designating_session(
            db_with_tables,
            agent_uuid,
            target_name,
            target_id,
            test_domain_id,
            domain_name,
            UUID(group_id_str),
            test_user,
        )

        await db_source.update_resource_group(agent_id, target_id, force=False)

        assert await self._deployment_designators(db_with_tables, agent_uuid) == {deployment_id}
        assert await self._session_designators(db_with_tables, agent_uuid) == {session_id}

    async def test_update_resource_group_nonexistent_agent_raises(
        self,
        db_source: AgentDBSource,
        db_with_tables: ExtendedAsyncSAEngine,
    ) -> None:
        _, target_id = await self._seed_target_group(db_with_tables)

        with pytest.raises(AgentNotFound):
            await db_source.update_resource_group(AgentId(str(uuid4())), target_id, force=False)

    async def test_update_resource_group_nonexistent_group_raises(
        self,
        db_source: AgentDBSource,
        db_with_tables: ExtendedAsyncSAEngine,
        resource_group: str,
        test_scaling_group_id: ResourceGroupID,
    ) -> None:
        agent_id = AgentId(str(uuid4()))
        await self._seed_agent(db_with_tables, agent_id, resource_group, test_scaling_group_id)

        # An unknown resource group id is rejected before touching the agent
        with pytest.raises(ResourceGroupNotFound):
            await db_source.update_resource_group(agent_id, ResourceGroupID(uuid4()), force=False)
        assert await self._agent_group(db_with_tables, agent_id) == (
            resource_group,
            test_scaling_group_id,
        )
