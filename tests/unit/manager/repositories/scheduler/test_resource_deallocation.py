"""
Tests for resource deallocation during force-terminate and bulk-terminate.

Regression tests for BA-5026: Ensure resource_allocations.free_at is set and
agent_resources.used is decremented when sessions/kernels are terminated via:
- _mark_sessions_as_force_terminated() (via mark_sessions_terminating(forced=True)) for
  kernels not on an ALIVE agent; a kernel on an ALIVE agent keeps its hold until
  update_kernel_status_terminated()
- update_kernels_to_terminated()
- update_kernel_status_terminated() (greatest() guard for negative values)
"""

import uuid
from collections.abc import AsyncGenerator
from dataclasses import dataclass
from datetime import datetime, timedelta
from decimal import Decimal

import pytest
import sqlalchemy as sa
from dateutil.tz import tzutc
from sqlalchemy.ext.asyncio import AsyncSession as SASession

from ai.backend.common.data.entity.agent import AgentUUID
from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.data.user.types import UserRole
from ai.backend.common.types import (
    AccessKey,
    ClusterMode,
    DefaultForUnspecified,
    KernelId,
    ResourceSlot,
    SecretKey,
    SessionId,
    SessionResult,
    SessionTypes,
)
from ai.backend.manager.data.agent.types import AgentStatus
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.secret.types import KeyProviderType
from ai.backend.manager.data.session.types import SessionStatus
from ai.backend.manager.data.user.types import UserStatus
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.rbac_models.entity_field import EntityFieldRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.resource_group.row import ResourceGroupRow
from ai.backend.manager.models.resource_group.types import ResourceGroupOpts
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_slot.row import (
    AgentResourceRow,
    ResourceAllocationRow,
    ResourceSlotTypeRow,
)
from ai.backend.manager.models.scheduling_history.row import SessionSchedulingHistoryRow
from ai.backend.manager.models.session.row import SessionDependencyRow, SessionRow
from ai.backend.manager.models.user.row import UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.repositories.ops.v2.reconciler.provider import ReconcileOpsProvider
from ai.backend.manager.repositories.scheduler.db_source.db_source import ScheduleDBSource
from ai.backend.manager.secret.pool import KeyProviderPool
from ai.backend.manager.secret.types import SecretValue
from ai.backend.testutils.db import with_tables
from ai.backend.testutils.fixtures import DomainFixtureData


async def _agent_uuid(db_sess: SASession, agent_id: str) -> AgentUUID:
    """The agent's entity id, which the slot row records beside its name."""
    return (await db_sess.scalars(sa.select(AgentRow.uuid).where(AgentRow.id == agent_id))).one()


@dataclass(frozen=True)
class _KernelHoldOnAgent:
    allocations_freed: bool
    agent_used_by_slot: dict[str, Decimal]


@dataclass(frozen=True)
class _ForceTerminateOnAgentStatusCase:
    agent_status: AgentStatus
    expected_hold: _KernelHoldOnAgent


@dataclass(frozen=True)
class _KernelOnAgentSituation:
    db_source: ScheduleDBSource
    session_id: SessionId
    kernel_id: KernelId
    agent_id: str


class TestForceTerminateResourceDeallocation:
    """Test which kernels force-terminate frees resource_allocations and agent_resources for."""

    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        """Database connection with tables created. TRUNCATE CASCADE handles cleanup."""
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
                KeyPairRow,
                ProjectRow,
                EntityFieldRow,
                AgentRow,
                ContainerRegistryRow,
                ImageRow,
                SessionRow,
                KernelRow,
                ResourceSlotTypeRow,
                ResourceAllocationRow,
                AgentResourceRow,
                SessionDependencyRow,
                SessionSchedulingHistoryRow,
            ],
        ):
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
        domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                DomainRow(
                    id=test_domain_id,
                    name=domain_name,
                    total_resource_slots=ResourceSlot({
                        "cpu": Decimal("1000"),
                        "mem": Decimal("1048576"),
                    }),
                )
            )
            await db_sess.flush()
        yield DomainFixtureData(domain_name=DomainName(domain_name), domain_id=test_domain_id)

    @pytest.fixture
    async def test_scaling_group_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_scaling_group_id: ResourceGroupID,
    ) -> AsyncGenerator[str]:
        sg_name = f"test-sgroup-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ResourceGroupRow(
                    id=test_scaling_group_id,
                    name=sg_name,
                    driver="static",
                    scheduler="fifo",
                    scheduler_opts=ResourceGroupOpts(
                        allowed_session_types=[],
                        pending_timeout=timedelta(hours=1),
                        config={},
                    ),
                    driver_opts={},
                    is_active=True,
                )
            )
            await db_sess.flush()
        yield sg_name

    @pytest.fixture
    async def test_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        policy_name = f"test-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_network_count=10,
                )
            )
            await db_sess.flush()
        yield policy_name

    @pytest.fixture
    async def test_user_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        policy_name = f"test-user-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                UserResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_session_count_per_model_session=10,
                    max_customized_image_count=3,
                )
            )
            await db_sess.flush()
        yield policy_name

    @pytest.fixture
    async def test_keypair_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        policy_name = f"test-keypair-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                KeyPairResourcePolicyRow(
                    name=policy_name,
                    default_for_unspecified=DefaultForUnspecified.LIMITED,
                    total_resource_slots=ResourceSlot({
                        "cpu": Decimal("100"),
                        "mem": Decimal("102400"),
                    }),
                    max_concurrent_sessions=10,
                    max_containers_per_session=1,
                    idle_timeout=600,
                    max_session_lifetime=0,
                    allowed_vfolder_hosts={},
                )
            )
            await db_sess.flush()
        yield policy_name

    @pytest.fixture
    async def test_user_uuid(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user_resource_policy_name: str,
    ) -> AsyncGenerator[uuid.UUID]:
        user_uuid = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                UserRow(
                    uuid=user_uuid,
                    email=f"test-user-{uuid.uuid4().hex[:8]}@test.com",
                    username=f"test-user-{uuid.uuid4().hex[:8]}",
                    role=UserRole.USER,
                    status=UserStatus.ACTIVE,
                    domain_name=test_domain.domain_name,
                    resource_policy=test_user_resource_policy_name,
                    domain_id=test_domain.domain_id,
                )
            )
            await db_sess.flush()
        yield user_uuid

    @pytest.fixture
    async def test_access_key(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_user_uuid: uuid.UUID,
        test_keypair_resource_policy_name: str,
    ) -> AsyncGenerator[AccessKey]:
        access_key = AccessKey(f"AKIA{uuid.uuid4().hex[:16].upper()}")
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                KeyPairRow(
                    access_key=access_key,
                    secret_key=SecretValue(SecretKey(f"SK{uuid.uuid4().hex}")),
                    is_active=True,
                    is_admin=False,
                    resource_policy=test_keypair_resource_policy_name,
                    rate_limit=1000,
                    num_queries=0,
                    user=test_user_uuid,
                )
            )
            await db_sess.flush()
        yield access_key

    @pytest.fixture
    async def test_group_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_resource_policy_name: str,
    ) -> AsyncGenerator[uuid.UUID]:
        group_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectRow(
                    id=group_id,
                    name=f"test-group-{uuid.uuid4().hex[:8]}",
                    description="Test group",
                    is_active=True,
                    domain_name=test_domain.domain_name,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    resource_policy=test_resource_policy_name,
                )
            )
            await db_sess.flush()
        yield group_id

    @pytest.fixture
    async def test_agent_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_scaling_group_name: str,
        test_scaling_group_id: ResourceGroupID,
    ) -> AsyncGenerator[str]:
        agent_id = f"test-agent-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                AgentRow(
                    id=agent_id,
                    status=AgentStatus.ALIVE,
                    region="local",
                    scaling_group=test_scaling_group_name,
                    resource_group_id=test_scaling_group_id,
                    addr="127.0.0.1:6001",
                    version="1.0.0",
                    architecture="x86_64",
                )
            )
            await db_sess.flush()
        yield agent_id

    @pytest.fixture
    async def resource_slot_types(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[None]:
        """Seed resource slot types required by resource_allocations FK."""
        async with db_with_cleanup.begin_session() as db_sess:
            for slot_name, slot_type in [("cpu", "count"), ("mem", "bytes")]:
                db_sess.add(ResourceSlotTypeRow(slot_name=slot_name, slot_type=slot_type))
            await db_sess.flush()
        yield

    @pytest.fixture
    async def running_kernel_on_agent_in_case_status(
        self,
        case: _ForceTerminateOnAgentStatusCase,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_access_key: AccessKey,
        resource_slot_types: None,
    ) -> _KernelOnAgentSituation:
        agent_id = f"test-agent-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                AgentRow(
                    id=agent_id,
                    status=case.agent_status,
                    region="local",
                    scaling_group=test_scaling_group_name,
                    resource_group_id=test_scaling_group_id,
                    addr="127.0.0.1:6001",
                    version="1.0.0",
                    architecture="x86_64",
                )
            )
            await db_sess.flush()
        session_id, kernel_id = await self._create_session_with_kernel_and_resources(
            db_with_cleanup,
            session_status=SessionStatus.RUNNING,
            kernel_status=KernelStatus.RUNNING,
            domain_id=test_domain_id,
            domain_name=test_domain.domain_name,
            resource_group_id=test_scaling_group_id,
            resource_group_name=test_scaling_group_name,
            group_id=test_group_id,
            user_uuid=test_user_uuid,
            access_key=test_access_key,
            agent_id=agent_id,
            cpu_used=Decimal("2"),
            mem_used=Decimal("4096"),
        )
        return _KernelOnAgentSituation(
            db_source=ScheduleDBSource(
                db_with_cleanup,
                ReconcileOpsProvider(db_with_cleanup),
                KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
            ),
            session_id=session_id,
            kernel_id=kernel_id,
            agent_id=agent_id,
        )

    @pytest.fixture
    async def force_terminated_kernel_holding_alive_agent(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_access_key: AccessKey,
        test_agent_id: str,
        resource_slot_types: None,
    ) -> _KernelOnAgentSituation:
        session_id, kernel_id = await self._create_session_with_kernel_and_resources(
            db_with_cleanup,
            session_status=SessionStatus.TERMINATED,
            kernel_status=KernelStatus.TERMINATED,
            domain_id=test_domain_id,
            domain_name=test_domain.domain_name,
            resource_group_id=test_scaling_group_id,
            resource_group_name=test_scaling_group_name,
            group_id=test_group_id,
            user_uuid=test_user_uuid,
            access_key=test_access_key,
            agent_id=test_agent_id,
            cpu_used=Decimal("2"),
            mem_used=Decimal("4096"),
        )
        return _KernelOnAgentSituation(
            db_source=ScheduleDBSource(
                db_with_cleanup,
                ReconcileOpsProvider(db_with_cleanup),
                KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
            ),
            session_id=session_id,
            kernel_id=kernel_id,
            agent_id=test_agent_id,
        )

    async def _read_kernel_hold_on_agent(
        self, db: ExtendedAsyncSAEngine, kernel_id: KernelId, agent_id: str
    ) -> _KernelHoldOnAgent:
        async with db.begin_readonly_session() as db_sess:
            free_ats = (
                (
                    await db_sess.execute(
                        sa.select(ResourceAllocationRow.free_at).where(
                            ResourceAllocationRow.kernel_id == kernel_id
                        )
                    )
                )
                .scalars()
                .all()
            )
            agent_used_rows = (
                await db_sess.execute(
                    sa.select(AgentResourceRow.slot_name, AgentResourceRow.used).where(
                        AgentResourceRow.agent_id == agent_id
                    )
                )
            ).all()
        return _KernelHoldOnAgent(
            allocations_freed=all(free_at is not None for free_at in free_ats),
            agent_used_by_slot={row.slot_name: row.used for row in agent_used_rows},
        )

    async def _create_session_with_kernel_and_resources(
        self,
        db: ExtendedAsyncSAEngine,
        *,
        session_status: SessionStatus,
        kernel_status: KernelStatus,
        domain_id: DomainID,
        domain_name: str,
        resource_group_id: ResourceGroupID,
        resource_group_name: str,
        group_id: uuid.UUID,
        user_uuid: uuid.UUID,
        access_key: AccessKey,
        agent_id: str | None,
        cpu_used: Decimal = Decimal("2"),
        mem_used: Decimal = Decimal("4096"),
    ) -> tuple[SessionId, KernelId]:
        """Create a session with kernel, resource allocations, and agent resources."""
        session_id = SessionId(uuid.uuid4())
        kernel_id = KernelId(uuid.uuid4())

        async with db.begin_session() as db_sess:
            db_sess.add(
                SessionRow(
                    id=session_id,
                    name=f"test-session-{uuid.uuid4().hex[:8]}",
                    session_type=SessionTypes.INTERACTIVE,
                    domain_id=domain_id,
                    domain_name=domain_name,
                    group_id=group_id,
                    user_uuid=user_uuid,
                    resource_group_id=resource_group_id,
                    scaling_group_name=resource_group_name,
                    status=session_status,
                    status_info="test",
                    cluster_mode=ClusterMode.SINGLE_NODE,
                    created_at=datetime.now(tzutc()),
                    images=["python:3.8"],
                    vfolder_mounts=[],
                    environ={},
                    result=SessionResult.UNDEFINED,
                )
            )
            await db_sess.flush()

            db_sess.add(
                KernelRow(
                    id=kernel_id,
                    session_id=session_id,
                    agent=agent_id,
                    agent_addr="127.0.0.1:6001" if agent_id else None,
                    scaling_group=resource_group_name,
                    resource_group_id=resource_group_id,
                    cluster_idx=0,
                    cluster_role="main",
                    cluster_hostname=f"kernel-{uuid.uuid4().hex[:8]}",
                    image="python:3.8",
                    architecture="x86_64",
                    registry="docker.io",
                    container_id=f"container-{uuid.uuid4().hex[:8]}",
                    status=kernel_status,
                    status_changed=datetime.now(tzutc()),
                    domain_name=domain_name,
                    group_id=group_id,
                    user_uuid=user_uuid,
                    access_key=access_key,
                    mounts=[],
                    environ={},
                    vfolder_mounts=[],
                    preopen_ports=[],
                    repl_in_port=2001,
                    repl_out_port=2002,
                    stdin_port=2003,
                    stdout_port=2004,
                )
            )
            await db_sess.flush()

            # Create resource allocations (unfree'd)
            db_sess.add(
                ResourceAllocationRow(
                    kernel_id=kernel_id,
                    slot_name="cpu",
                    requested=cpu_used,
                    used=cpu_used,
                    used_at=datetime.now(tzutc()),
                )
            )
            db_sess.add(
                ResourceAllocationRow(
                    kernel_id=kernel_id,
                    slot_name="mem",
                    requested=mem_used,
                    used=mem_used,
                    used_at=datetime.now(tzutc()),
                )
            )
            await db_sess.flush()

            # Create agent resources if agent exists
            if agent_id:
                for slot_name, capacity, used in [
                    ("cpu", Decimal("10"), cpu_used),
                    ("mem", Decimal("10240"), mem_used),
                ]:
                    # Use INSERT ON CONFLICT to handle multiple kernels on the same agent
                    existing = await db_sess.execute(
                        sa.select(AgentResourceRow).where(
                            AgentResourceRow.agent_id == agent_id,
                            AgentResourceRow.slot_name == slot_name,
                        )
                    )
                    if existing.first() is None:
                        db_sess.add(
                            AgentResourceRow(
                                agent_id=agent_id,
                                agent_uuid=await _agent_uuid(db_sess, agent_id),
                                slot_name=slot_name,
                                capacity=capacity,
                                used=used,
                            )
                        )
                    else:
                        await db_sess.execute(
                            sa.update(AgentResourceRow)
                            .where(
                                AgentResourceRow.agent_id == agent_id,
                                AgentResourceRow.slot_name == slot_name,
                            )
                            .values(used=AgentResourceRow.used + used)
                        )
                await db_sess.flush()

        return session_id, kernel_id

    @pytest.mark.parametrize(
        "case",
        [
            _ForceTerminateOnAgentStatusCase(
                agent_status=AgentStatus.ALIVE,
                expected_hold=_KernelHoldOnAgent(
                    allocations_freed=False,
                    agent_used_by_slot={"cpu": Decimal("2"), "mem": Decimal("4096")},
                ),
            ),
            _ForceTerminateOnAgentStatusCase(
                agent_status=AgentStatus.LOST,
                expected_hold=_KernelHoldOnAgent(
                    allocations_freed=True,
                    agent_used_by_slot={"cpu": Decimal("0"), "mem": Decimal("0")},
                ),
            ),
            _ForceTerminateOnAgentStatusCase(
                agent_status=AgentStatus.RESTARTING,
                expected_hold=_KernelHoldOnAgent(
                    allocations_freed=True,
                    agent_used_by_slot={"cpu": Decimal("0"), "mem": Decimal("0")},
                ),
            ),
            _ForceTerminateOnAgentStatusCase(
                agent_status=AgentStatus.TERMINATED,
                expected_hold=_KernelHoldOnAgent(
                    allocations_freed=True,
                    agent_used_by_slot={"cpu": Decimal("0"), "mem": Decimal("0")},
                ),
            ),
        ],
        ids=lambda case: case.agent_status.name,
    )
    async def test_force_terminate_keeps_hold_only_on_alive_agent(
        self,
        case: _ForceTerminateOnAgentStatusCase,
        db_with_cleanup: ExtendedAsyncSAEngine,
        running_kernel_on_agent_in_case_status: _KernelOnAgentSituation,
    ) -> None:
        """An ALIVE agent still holds the container's resources while it stops it."""
        situation = running_kernel_on_agent_in_case_status

        await situation.db_source.mark_sessions_terminating([situation.session_id], forced=True)

        hold = await self._read_kernel_hold_on_agent(
            db_with_cleanup, situation.kernel_id, situation.agent_id
        )
        assert hold == case.expected_hold

    async def test_agent_report_releases_hold_of_force_terminated_kernel(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        force_terminated_kernel_holding_alive_agent: _KernelOnAgentSituation,
    ) -> None:
        """The agent's termination report releases the hold force-terminate kept."""
        situation = force_terminated_kernel_holding_alive_agent

        await situation.db_source.update_kernel_status_terminated(
            situation.kernel_id, "agent-reported"
        )

        hold = await self._read_kernel_hold_on_agent(
            db_with_cleanup, situation.kernel_id, situation.agent_id
        )
        assert hold == _KernelHoldOnAgent(
            allocations_freed=True,
            agent_used_by_slot={"cpu": Decimal("0"), "mem": Decimal("0")},
        )

    async def test_force_terminate_with_null_agent_still_sets_free_at(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_access_key: AccessKey,
        resource_slot_types: None,
    ) -> None:
        """When agent_id is NULL (offline agent), free_at is still set on allocations."""
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        session_id, kernel_id = await self._create_session_with_kernel_and_resources(
            db_with_cleanup,
            session_status=SessionStatus.RUNNING,
            kernel_status=KernelStatus.RUNNING,
            domain_id=test_domain_id,
            domain_name=test_domain.domain_name,
            resource_group_id=test_scaling_group_id,
            resource_group_name=test_scaling_group_name,
            group_id=test_group_id,
            user_uuid=test_user_uuid,
            access_key=test_access_key,
            agent_id=None,
        )

        result = await db_source.mark_sessions_terminating([session_id], forced=True)
        assert session_id in result.force_terminated_sessions

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            allocs = (
                (
                    await db_sess.execute(
                        sa.select(ResourceAllocationRow).where(
                            ResourceAllocationRow.kernel_id == kernel_id,
                        )
                    )
                )
                .scalars()
                .all()
            )
            assert len(allocs) == 2
            for alloc in allocs:
                assert alloc.free_at is not None, (
                    f"free_at should be set even with NULL agent for slot {alloc.slot_name}"
                )

    async def test_force_terminate_from_terminating_session_marks_terminated(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_access_key: AccessKey,
        test_agent_id: str,
        resource_slot_types: None,
    ) -> None:
        """Forced termination must also apply to sessions already in TERMINATING."""
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        session_id, kernel_id = await self._create_session_with_kernel_and_resources(
            db_with_cleanup,
            session_status=SessionStatus.TERMINATING,
            kernel_status=KernelStatus.TERMINATING,
            domain_id=test_domain_id,
            domain_name=test_domain.domain_name,
            resource_group_id=test_scaling_group_id,
            resource_group_name=test_scaling_group_name,
            group_id=test_group_id,
            user_uuid=test_user_uuid,
            access_key=test_access_key,
            agent_id=test_agent_id,
            cpu_used=Decimal("2"),
            mem_used=Decimal("4096"),
        )

        result = await db_source.mark_sessions_terminating([session_id], forced=True)
        assert session_id in result.force_terminated_sessions

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            session_row = await db_sess.get(SessionRow, session_id)
            kernel_row = await db_sess.get(KernelRow, kernel_id)
            assert session_row is not None
            assert kernel_row is not None
            assert session_row.status == SessionStatus.TERMINATED
            assert kernel_row.status == KernelStatus.TERMINATED


class TestBulkTerminateResourceDeallocation:
    """Test that update_kernels_to_terminated frees resources."""

    @pytest.fixture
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
                RoleRow,
                UserRoleRow,
                UserRow,
                KeyPairRow,
                ProjectRow,
                EntityFieldRow,
                AgentRow,
                ContainerRegistryRow,
                ImageRow,
                SessionRow,
                KernelRow,
                ResourceSlotTypeRow,
                ResourceAllocationRow,
                AgentResourceRow,
                SessionDependencyRow,
                SessionSchedulingHistoryRow,
            ],
        ):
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
        domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                DomainRow(
                    id=test_domain_id,
                    name=domain_name,
                    total_resource_slots=ResourceSlot({
                        "cpu": Decimal("1000"),
                        "mem": Decimal("1048576"),
                    }),
                )
            )
            await db_sess.flush()
        yield DomainFixtureData(domain_name=DomainName(domain_name), domain_id=test_domain_id)

    @pytest.fixture
    async def test_scaling_group_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_scaling_group_id: ResourceGroupID,
    ) -> AsyncGenerator[str]:
        sg_name = f"test-sgroup-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ResourceGroupRow(
                    id=test_scaling_group_id,
                    name=sg_name,
                    driver="static",
                    scheduler="fifo",
                    scheduler_opts=ResourceGroupOpts(
                        allowed_session_types=[],
                        pending_timeout=timedelta(hours=1),
                        config={},
                    ),
                    driver_opts={},
                    is_active=True,
                )
            )
            await db_sess.flush()
        yield sg_name

    @pytest.fixture
    async def test_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        policy_name = f"test-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_network_count=10,
                )
            )
            await db_sess.flush()
        yield policy_name

    @pytest.fixture
    async def test_user_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        policy_name = f"test-user-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                UserResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_session_count_per_model_session=10,
                    max_customized_image_count=3,
                )
            )
            await db_sess.flush()
        yield policy_name

    @pytest.fixture
    async def test_keypair_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        policy_name = f"test-keypair-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                KeyPairResourcePolicyRow(
                    name=policy_name,
                    default_for_unspecified=DefaultForUnspecified.LIMITED,
                    total_resource_slots=ResourceSlot({
                        "cpu": Decimal("100"),
                        "mem": Decimal("102400"),
                    }),
                    max_concurrent_sessions=10,
                    max_containers_per_session=1,
                    idle_timeout=600,
                    max_session_lifetime=0,
                    allowed_vfolder_hosts={},
                )
            )
            await db_sess.flush()
        yield policy_name

    @pytest.fixture
    async def test_user_uuid(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user_resource_policy_name: str,
    ) -> AsyncGenerator[uuid.UUID]:
        user_uuid = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                UserRow(
                    uuid=user_uuid,
                    email=f"test-user-{uuid.uuid4().hex[:8]}@test.com",
                    username=f"test-user-{uuid.uuid4().hex[:8]}",
                    role=UserRole.USER,
                    status=UserStatus.ACTIVE,
                    domain_name=test_domain.domain_name,
                    resource_policy=test_user_resource_policy_name,
                    domain_id=test_domain.domain_id,
                )
            )
            await db_sess.flush()
        yield user_uuid

    @pytest.fixture
    async def test_access_key(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_user_uuid: uuid.UUID,
        test_keypair_resource_policy_name: str,
    ) -> AsyncGenerator[AccessKey]:
        access_key = AccessKey(f"AKIA{uuid.uuid4().hex[:16].upper()}")
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                KeyPairRow(
                    access_key=access_key,
                    secret_key=SecretValue(SecretKey(f"SK{uuid.uuid4().hex}")),
                    is_active=True,
                    is_admin=False,
                    resource_policy=test_keypair_resource_policy_name,
                    rate_limit=1000,
                    num_queries=0,
                    user=test_user_uuid,
                )
            )
            await db_sess.flush()
        yield access_key

    @pytest.fixture
    async def test_group_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_resource_policy_name: str,
    ) -> AsyncGenerator[uuid.UUID]:
        group_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectRow(
                    id=group_id,
                    name=f"test-group-{uuid.uuid4().hex[:8]}",
                    description="Test group",
                    is_active=True,
                    domain_name=test_domain.domain_name,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    resource_policy=test_resource_policy_name,
                )
            )
            await db_sess.flush()
        yield group_id

    @pytest.fixture
    async def test_agent_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_scaling_group_name: str,
        test_scaling_group_id: ResourceGroupID,
    ) -> AsyncGenerator[str]:
        agent_id = f"test-agent-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                AgentRow(
                    id=agent_id,
                    status=AgentStatus.ALIVE,
                    region="local",
                    scaling_group=test_scaling_group_name,
                    resource_group_id=test_scaling_group_id,
                    addr="127.0.0.1:6001",
                    version="1.0.0",
                    architecture="x86_64",
                )
            )
            await db_sess.flush()
        yield agent_id

    @pytest.fixture
    async def resource_slot_types(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[None]:
        async with db_with_cleanup.begin_session() as db_sess:
            for slot_name, slot_type in [("cpu", "count"), ("mem", "bytes")]:
                db_sess.add(ResourceSlotTypeRow(slot_name=slot_name, slot_type=slot_type))
            await db_sess.flush()
        yield

    async def _create_kernel_with_resources(
        self,
        db: ExtendedAsyncSAEngine,
        *,
        kernel_status: KernelStatus,
        domain_id: DomainID,
        domain_name: str,
        resource_group_id: ResourceGroupID,
        resource_group_name: str,
        group_id: uuid.UUID,
        user_uuid: uuid.UUID,
        access_key: AccessKey,
        agent_id: str,
        cpu_used: Decimal = Decimal("2"),
        mem_used: Decimal = Decimal("4096"),
    ) -> tuple[SessionId, KernelId]:
        """Create a session+kernel with resource allocations and agent resources."""
        session_id = SessionId(uuid.uuid4())
        kernel_id = KernelId(uuid.uuid4())

        async with db.begin_session() as db_sess:
            db_sess.add(
                SessionRow(
                    id=session_id,
                    name=f"test-session-{uuid.uuid4().hex[:8]}",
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
                    images=["python:3.8"],
                    vfolder_mounts=[],
                    environ={},
                    result=SessionResult.UNDEFINED,
                )
            )
            await db_sess.flush()

            db_sess.add(
                KernelRow(
                    id=kernel_id,
                    session_id=session_id,
                    agent=agent_id,
                    agent_addr="127.0.0.1:6001",
                    scaling_group=resource_group_name,
                    resource_group_id=resource_group_id,
                    cluster_idx=0,
                    cluster_role="main",
                    cluster_hostname=f"kernel-{uuid.uuid4().hex[:8]}",
                    image="python:3.8",
                    architecture="x86_64",
                    registry="docker.io",
                    container_id=f"container-{uuid.uuid4().hex[:8]}",
                    status=kernel_status,
                    status_changed=datetime.now(tzutc()),
                    domain_name=domain_name,
                    group_id=group_id,
                    user_uuid=user_uuid,
                    access_key=access_key,
                    mounts=[],
                    environ={},
                    vfolder_mounts=[],
                    preopen_ports=[],
                    repl_in_port=2001,
                    repl_out_port=2002,
                    stdin_port=2003,
                    stdout_port=2004,
                )
            )
            await db_sess.flush()

            db_sess.add(
                ResourceAllocationRow(
                    kernel_id=kernel_id,
                    slot_name="cpu",
                    requested=cpu_used,
                    used=cpu_used,
                    used_at=datetime.now(tzutc()),
                )
            )
            db_sess.add(
                ResourceAllocationRow(
                    kernel_id=kernel_id,
                    slot_name="mem",
                    requested=mem_used,
                    used=mem_used,
                    used_at=datetime.now(tzutc()),
                )
            )
            await db_sess.flush()

            for slot_name, capacity, used in [
                ("cpu", Decimal("10"), cpu_used),
                ("mem", Decimal("10240"), mem_used),
            ]:
                existing = await db_sess.execute(
                    sa.select(AgentResourceRow).where(
                        AgentResourceRow.agent_id == agent_id,
                        AgentResourceRow.slot_name == slot_name,
                    )
                )
                if existing.first() is None:
                    db_sess.add(
                        AgentResourceRow(
                            agent_id=agent_id,
                            agent_uuid=await _agent_uuid(db_sess, agent_id),
                            slot_name=slot_name,
                            capacity=capacity,
                            used=used,
                        )
                    )
                else:
                    await db_sess.execute(
                        sa.update(AgentResourceRow)
                        .where(
                            AgentResourceRow.agent_id == agent_id,
                            AgentResourceRow.slot_name == slot_name,
                        )
                        .values(used=AgentResourceRow.used + used)
                    )
            await db_sess.flush()

        return session_id, kernel_id

    async def test_bulk_terminate_frees_resources(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_access_key: AccessKey,
        test_agent_id: str,
        resource_slot_types: None,
    ) -> None:
        """update_kernels_to_terminated sets free_at and decrements agent_resources.used."""
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        _, kernel_id = await self._create_kernel_with_resources(
            db_with_cleanup,
            kernel_status=KernelStatus.RUNNING,
            domain_id=test_domain_id,
            domain_name=test_domain.domain_name,
            resource_group_id=test_scaling_group_id,
            resource_group_name=test_scaling_group_name,
            group_id=test_group_id,
            user_uuid=test_user_uuid,
            access_key=test_access_key,
            agent_id=test_agent_id,
        )

        updated = await db_source.update_kernels_to_terminated([str(kernel_id)], "test-cleanup")
        assert updated == 1

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            allocs = (
                (
                    await db_sess.execute(
                        sa.select(ResourceAllocationRow).where(
                            ResourceAllocationRow.kernel_id == kernel_id,
                        )
                    )
                )
                .scalars()
                .all()
            )
            assert len(allocs) == 2
            for alloc in allocs:
                assert alloc.free_at is not None

            agent_resources = (
                (
                    await db_sess.execute(
                        sa.select(AgentResourceRow).where(
                            AgentResourceRow.agent_id == test_agent_id,
                        )
                    )
                )
                .scalars()
                .all()
            )
            for ar in agent_resources:
                assert ar.used == Decimal("0")


class TestNegativeValueGuard:
    """Test that greatest() guard prevents negative agent_resources.used values."""

    @pytest.fixture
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
                RoleRow,
                UserRoleRow,
                UserRow,
                KeyPairRow,
                ProjectRow,
                EntityFieldRow,
                AgentRow,
                ContainerRegistryRow,
                ImageRow,
                SessionRow,
                KernelRow,
                ResourceSlotTypeRow,
                ResourceAllocationRow,
                AgentResourceRow,
                SessionDependencyRow,
                SessionSchedulingHistoryRow,
            ],
        ):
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
        domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                DomainRow(
                    id=test_domain_id,
                    name=domain_name,
                    total_resource_slots=ResourceSlot({
                        "cpu": Decimal("1000"),
                        "mem": Decimal("1048576"),
                    }),
                )
            )
            await db_sess.flush()
        yield DomainFixtureData(domain_name=DomainName(domain_name), domain_id=test_domain_id)

    @pytest.fixture
    async def test_scaling_group_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_scaling_group_id: ResourceGroupID,
    ) -> AsyncGenerator[str]:
        sg_name = f"test-sgroup-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ResourceGroupRow(
                    id=test_scaling_group_id,
                    name=sg_name,
                    driver="static",
                    scheduler="fifo",
                    scheduler_opts=ResourceGroupOpts(
                        allowed_session_types=[],
                        pending_timeout=timedelta(hours=1),
                        config={},
                    ),
                    driver_opts={},
                    is_active=True,
                )
            )
            await db_sess.flush()
        yield sg_name

    @pytest.fixture
    async def test_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        policy_name = f"test-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_network_count=10,
                )
            )
            await db_sess.flush()
        yield policy_name

    @pytest.fixture
    async def test_user_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        policy_name = f"test-user-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                UserResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_session_count_per_model_session=10,
                    max_customized_image_count=3,
                )
            )
            await db_sess.flush()
        yield policy_name

    @pytest.fixture
    async def test_keypair_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        policy_name = f"test-keypair-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                KeyPairResourcePolicyRow(
                    name=policy_name,
                    default_for_unspecified=DefaultForUnspecified.LIMITED,
                    total_resource_slots=ResourceSlot({
                        "cpu": Decimal("100"),
                        "mem": Decimal("102400"),
                    }),
                    max_concurrent_sessions=10,
                    max_containers_per_session=1,
                    idle_timeout=600,
                    max_session_lifetime=0,
                    allowed_vfolder_hosts={},
                )
            )
            await db_sess.flush()
        yield policy_name

    @pytest.fixture
    async def test_user_uuid(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user_resource_policy_name: str,
    ) -> AsyncGenerator[uuid.UUID]:
        user_uuid = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                UserRow(
                    uuid=user_uuid,
                    email=f"test-user-{uuid.uuid4().hex[:8]}@test.com",
                    username=f"test-user-{uuid.uuid4().hex[:8]}",
                    role=UserRole.USER,
                    status=UserStatus.ACTIVE,
                    domain_name=test_domain.domain_name,
                    resource_policy=test_user_resource_policy_name,
                    domain_id=test_domain.domain_id,
                )
            )
            await db_sess.flush()
        yield user_uuid

    @pytest.fixture
    async def test_access_key(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_user_uuid: uuid.UUID,
        test_keypair_resource_policy_name: str,
    ) -> AsyncGenerator[AccessKey]:
        access_key = AccessKey(f"AKIA{uuid.uuid4().hex[:16].upper()}")
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                KeyPairRow(
                    access_key=access_key,
                    secret_key=SecretValue(SecretKey(f"SK{uuid.uuid4().hex}")),
                    is_active=True,
                    is_admin=False,
                    resource_policy=test_keypair_resource_policy_name,
                    rate_limit=1000,
                    num_queries=0,
                    user=test_user_uuid,
                )
            )
            await db_sess.flush()
        yield access_key

    @pytest.fixture
    async def test_group_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_resource_policy_name: str,
    ) -> AsyncGenerator[uuid.UUID]:
        group_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectRow(
                    id=group_id,
                    name=f"test-group-{uuid.uuid4().hex[:8]}",
                    description="Test group",
                    is_active=True,
                    domain_name=test_domain.domain_name,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    resource_policy=test_resource_policy_name,
                )
            )
            await db_sess.flush()
        yield group_id

    @pytest.fixture
    async def test_agent_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_scaling_group_name: str,
        test_scaling_group_id: ResourceGroupID,
    ) -> AsyncGenerator[str]:
        agent_id = f"test-agent-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                AgentRow(
                    id=agent_id,
                    status=AgentStatus.ALIVE,
                    region="local",
                    scaling_group=test_scaling_group_name,
                    resource_group_id=test_scaling_group_id,
                    addr="127.0.0.1:6001",
                    version="1.0.0",
                    architecture="x86_64",
                )
            )
            await db_sess.flush()
        yield agent_id

    @pytest.fixture
    async def resource_slot_types(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[None]:
        async with db_with_cleanup.begin_session() as db_sess:
            for slot_name, slot_type in [("cpu", "count"), ("mem", "bytes")]:
                db_sess.add(ResourceSlotTypeRow(slot_name=slot_name, slot_type=slot_type))
            await db_sess.flush()
        yield

    async def test_double_terminate_does_not_go_negative(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_access_key: AccessKey,
        test_agent_id: str,
        resource_slot_types: None,
    ) -> None:
        """Calling update_kernel_status_terminated twice doesn't produce negative used values."""
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )
        session_id = SessionId(uuid.uuid4())
        kernel_id = KernelId(uuid.uuid4())
        cpu_used = Decimal("2")
        mem_used = Decimal("4096")

        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                SessionRow(
                    id=session_id,
                    name=f"test-session-{uuid.uuid4().hex[:8]}",
                    session_type=SessionTypes.INTERACTIVE,
                    domain_id=test_domain_id,
                    domain_name=test_domain.domain_name,
                    group_id=test_group_id,
                    user_uuid=test_user_uuid,
                    resource_group_id=test_scaling_group_id,
                    scaling_group_name=test_scaling_group_name,
                    status=SessionStatus.RUNNING,
                    status_info="test",
                    cluster_mode=ClusterMode.SINGLE_NODE,
                    created_at=datetime.now(tzutc()),
                    images=["python:3.8"],
                    vfolder_mounts=[],
                    environ={},
                    result=SessionResult.UNDEFINED,
                )
            )
            await db_sess.flush()

            db_sess.add(
                KernelRow(
                    id=kernel_id,
                    session_id=session_id,
                    agent=test_agent_id,
                    agent_addr="127.0.0.1:6001",
                    scaling_group=test_scaling_group_name,
                    resource_group_id=test_scaling_group_id,
                    cluster_idx=0,
                    cluster_role="main",
                    cluster_hostname=f"kernel-{uuid.uuid4().hex[:8]}",
                    image="python:3.8",
                    architecture="x86_64",
                    registry="docker.io",
                    container_id=f"container-{uuid.uuid4().hex[:8]}",
                    status=KernelStatus.RUNNING,
                    status_changed=datetime.now(tzutc()),
                    domain_name=test_domain.domain_name,
                    group_id=test_group_id,
                    user_uuid=test_user_uuid,
                    access_key=test_access_key,
                    mounts=[],
                    environ={},
                    vfolder_mounts=[],
                    preopen_ports=[],
                    repl_in_port=2001,
                    repl_out_port=2002,
                    stdin_port=2003,
                    stdout_port=2004,
                )
            )
            await db_sess.flush()

            db_sess.add(
                ResourceAllocationRow(
                    kernel_id=kernel_id,
                    slot_name="cpu",
                    requested=cpu_used,
                    used=cpu_used,
                    used_at=datetime.now(tzutc()),
                )
            )
            db_sess.add(
                ResourceAllocationRow(
                    kernel_id=kernel_id,
                    slot_name="mem",
                    requested=mem_used,
                    used=mem_used,
                    used_at=datetime.now(tzutc()),
                )
            )
            await db_sess.flush()

            for slot_name, capacity, used in [
                ("cpu", Decimal("10"), cpu_used),
                ("mem", Decimal("10240"), mem_used),
            ]:
                db_sess.add(
                    AgentResourceRow(
                        agent_id=test_agent_id,
                        agent_uuid=await _agent_uuid(db_sess, test_agent_id),
                        slot_name=slot_name,
                        capacity=capacity,
                        used=used,
                    )
                )
            await db_sess.flush()

        # First terminate - should free resources normally
        result1 = await db_source.update_kernel_status_terminated(kernel_id, "first-terminate")
        assert result1 is True

        # Second terminate - blocked by the terminal-status guard, and free_at is
        # already set, so agent_resources.used should remain at 0, not go negative
        result2 = await db_source.update_kernel_status_terminated(kernel_id, "second-terminate")
        assert result2 is False

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            agent_resources = (
                (
                    await db_sess.execute(
                        sa.select(AgentResourceRow).where(
                            AgentResourceRow.agent_id == test_agent_id,
                        )
                    )
                )
                .scalars()
                .all()
            )
            for ar in agent_resources:
                assert ar.used >= Decimal("0"), (
                    f"agent_resources.used for {ar.slot_name} must not be negative, got {ar.used}"
                )
