"""Regression tests: cancellation paths must set ``resource_allocations.free_at``
in the same transaction. Covers ``_cancel_pending_sessions`` (via
``mark_sessions_terminating``) and ``cancel_kernels_for_failed_image``.
"""

import uuid
from collections.abc import AsyncGenerator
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
    AgentId,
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
from ai.backend.manager.data.session.options import SessionClusterSSH, SessionStoredOptions
from ai.backend.manager.data.session.types import SessionStatus
from ai.backend.manager.data.user.types import UserStatus
from ai.backend.manager.exceptions import convert_to_status_data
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
from ai.backend.manager.views.sokovan.session import SessionStatusTransition
from ai.backend.testutils.db import TableOrORM, with_tables
from ai.backend.testutils.fixtures import DomainFixtureData


async def _agent_uuid(db_sess: SASession, agent_id: str) -> AgentUUID:
    """The agent's entity id, which the slot row records beside its name."""
    return (await db_sess.scalars(sa.select(AgentRow.uuid).where(AgentRow.id == agent_id))).one()


_BASE_TABLES: list[TableOrORM] = [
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
]


class TestCancelFreesResourceAllocations:
    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(database_connection, _BASE_TABLES):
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

    async def _insert_session(
        self,
        db: ExtendedAsyncSAEngine,
        *,
        kernel_status: KernelStatus,
        domain_name: str,
        domain_id: DomainID,
        resource_group_name: str,
        resource_group_id: ResourceGroupID,
        group_id: uuid.UUID,
        user_uuid: uuid.UUID,
        access_key: AccessKey,
        agent_id: str | None,
        image: str = "python:3.8",
        session_status: SessionStatus | None = None,
    ) -> tuple[SessionId, KernelId]:
        session_id = SessionId(uuid.uuid4())
        kernel_id = KernelId(uuid.uuid4())
        cpu = Decimal("2")
        mem = Decimal("4096")
        session_status = session_status or (
            SessionStatus.PENDING
            if kernel_status == KernelStatus.PENDING
            else SessionStatus.PREPARING
        )

        async with db.begin_session() as db_sess:
            db_sess.add(
                SessionRow(
                    id=session_id,
                    name=f"test-session-{uuid.uuid4().hex[:8]}",
                    session_type=SessionTypes.INTERACTIVE,
                    domain_name=domain_name,
                    domain_id=domain_id,
                    group_id=group_id,
                    user_uuid=user_uuid,
                    scaling_group_name=resource_group_name,
                    resource_group_id=resource_group_id,
                    status=session_status,
                    status_info="test",
                    cluster_mode=ClusterMode.SINGLE_NODE,
                    created_at=datetime.now(tzutc()),
                    images=[image],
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
                    image=image,
                    architecture="x86_64",
                    registry="docker.io",
                    container_id=None,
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

            # A kernel past PENDING holds its amount in ``reserved``.
            held = kernel_status in KernelStatus.resource_requested_statuses()
            now = datetime.now(tzutc())
            db_sess.add(
                ResourceAllocationRow(
                    kernel_id=kernel_id,
                    slot_name="cpu",
                    requested=cpu,
                    reserved=cpu if held else Decimal(0),
                    reserved_at=now if held else None,
                    used=None,
                )
            )
            db_sess.add(
                ResourceAllocationRow(
                    kernel_id=kernel_id,
                    slot_name="mem",
                    requested=mem,
                    reserved=mem if held else Decimal(0),
                    reserved_at=now if held else None,
                    used=None,
                )
            )
            await db_sess.flush()

        return session_id, kernel_id

    @pytest.fixture
    async def pending_session(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_domain_id: DomainID,
        test_scaling_group_name: str,
        test_scaling_group_id: ResourceGroupID,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_access_key: AccessKey,
        resource_slot_types: None,
    ) -> tuple[SessionId, KernelId]:
        return await self._insert_session(
            db_with_cleanup,
            kernel_status=KernelStatus.PENDING,
            domain_name=test_domain.domain_name,
            domain_id=test_domain_id,
            resource_group_name=test_scaling_group_name,
            resource_group_id=test_scaling_group_id,
            group_id=test_group_id,
            user_uuid=test_user_uuid,
            access_key=test_access_key,
            agent_id=None,
        )

    @pytest.fixture
    async def deprioritizing_session(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_domain_id: DomainID,
        test_scaling_group_name: str,
        test_scaling_group_id: ResourceGroupID,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_access_key: AccessKey,
        resource_slot_types: None,
    ) -> tuple[SessionId, KernelId]:
        return await self._insert_session(
            db_with_cleanup,
            kernel_status=KernelStatus.PENDING,
            session_status=SessionStatus.DEPRIORITIZING,
            domain_name=test_domain.domain_name,
            domain_id=test_domain_id,
            resource_group_name=test_scaling_group_name,
            resource_group_id=test_scaling_group_id,
            group_id=test_group_id,
            user_uuid=test_user_uuid,
            access_key=test_access_key,
            agent_id=None,
        )

    @pytest.fixture
    async def pulling_session_on_agent(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_domain_id: DomainID,
        test_scaling_group_name: str,
        test_scaling_group_id: ResourceGroupID,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
        test_access_key: AccessKey,
        test_agent_id: str,
        resource_slot_types: None,
    ) -> tuple[SessionId, KernelId, str]:
        session_id, kernel_id = await self._insert_session(
            db_with_cleanup,
            kernel_status=KernelStatus.PULLING,
            domain_name=test_domain.domain_name,
            domain_id=test_domain_id,
            resource_group_name=test_scaling_group_name,
            resource_group_id=test_scaling_group_id,
            group_id=test_group_id,
            user_uuid=test_user_uuid,
            access_key=test_access_key,
            agent_id=test_agent_id,
            image="python:3.8",
        )
        return session_id, kernel_id, test_agent_id

    async def _assert_all_freed(self, db: ExtendedAsyncSAEngine, kernel_id: KernelId) -> None:
        async with db.begin_readonly_session() as db_sess:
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
                assert alloc.free_at is not None, f"free_at must be set on slot {alloc.slot_name}"

    async def test_cancel_pending_sessions_sets_free_at(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        pending_session: tuple[SessionId, KernelId],
    ) -> None:
        session_id, kernel_id = pending_session
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )
        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa
                .update(SessionRow)
                .where(SessionRow.id == session_id)
                .values(
                    options=SessionStoredOptions(
                        cluster_ssh=SessionClusterSSH(public_key="public", private_key="private")
                    )
                )
            )

        result = await db_source.mark_sessions_terminating([session_id])

        assert session_id in result.cancelled_sessions
        await self._assert_all_freed(db_with_cleanup, kernel_id)
        assert await db_source.get_session_cluster_ssh(session_id) is None

    async def test_cancel_deprioritizing_session_cancels_session_and_kernels(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        deprioritizing_session: tuple[SessionId, KernelId],
    ) -> None:
        session_id, kernel_id = deprioritizing_session
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        result = await db_source.mark_sessions_terminating([session_id])

        assert result.cancelled_sessions == [session_id]
        assert result.terminating_sessions == []
        assert result.transitions[0].from_status == SessionStatus.DEPRIORITIZING
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            session_status = await db_sess.scalar(
                sa.select(SessionRow.status).where(SessionRow.id == session_id)
            )
            kernel_status = await db_sess.scalar(
                sa.select(KernelRow.status).where(KernelRow.id == kernel_id)
            )
        assert session_status == SessionStatus.CANCELLED
        assert kernel_status == KernelStatus.CANCELLED
        await self._assert_all_freed(db_with_cleanup, kernel_id)

    async def test_cancel_kernels_for_failed_image_sets_free_at(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        pulling_session_on_agent: tuple[SessionId, KernelId, str],
    ) -> None:
        session_id, kernel_id, agent_id = pulling_session_on_agent
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        affected = await db_source.cancel_kernels_for_failed_image(
            AgentId(agent_id), "python:3.8", "image pull failed for test"
        )

        assert session_id in affected
        await self._assert_all_freed(db_with_cleanup, kernel_id)

    async def test_check_and_cancel_session_returns_transition_once(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        pulling_session_on_agent: tuple[SessionId, KernelId, str],
    ) -> None:
        session_id, _kernel_id, agent_id = pulling_session_on_agent
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )
        await db_source.cancel_kernels_for_failed_image(
            AgentId(agent_id), "python:3.8", "image pull failed for test"
        )

        first = await db_source.check_and_cancel_session_if_needed(session_id)
        second = await db_source.check_and_cancel_session_if_needed(session_id)

        assert first == SessionStatusTransition(
            session_id=session_id,
            from_status=SessionStatus.PREPARING,
            to_status=SessionStatus.CANCELLED,
        )
        assert second is None

    async def test_failed_image_cancellation_records_termination_time(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        pulling_session_on_agent: tuple[SessionId, KernelId, str],
    ) -> None:
        session_id, kernel_id, agent_id = pulling_session_on_agent
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        await db_source.cancel_kernels_for_failed_image(
            AgentId(agent_id), "python:3.8", "image pull failed for test"
        )
        await db_source.check_and_cancel_session_if_needed(session_id)

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            kernel_terminated_at = await db_sess.scalar(
                sa.select(KernelRow.terminated_at).where(KernelRow.id == kernel_id)
            )
            session_terminated_at = await db_sess.scalar(
                sa.select(SessionRow.terminated_at).where(SessionRow.id == session_id)
            )
        assert kernel_terminated_at is not None
        assert session_terminated_at is not None

    async def _seed_agent_reserved(
        self, db: ExtendedAsyncSAEngine, agent_id: str, *, cpu: Decimal, mem: Decimal
    ) -> None:
        # A reserved (SCHEDULED/PULLING) kernel holds this much on the agent.
        async with db.begin_session() as db_sess:
            db_sess.add(
                AgentResourceRow(
                    agent_id=agent_id,
                    agent_uuid=await _agent_uuid(db_sess, agent_id),
                    slot_name="cpu",
                    capacity=Decimal("10"),
                    reserved=cpu,
                )
            )
            db_sess.add(
                AgentResourceRow(
                    agent_id=agent_id,
                    agent_uuid=await _agent_uuid(db_sess, agent_id),
                    slot_name="mem",
                    capacity=Decimal("10240"),
                    reserved=mem,
                )
            )
            await db_sess.flush()

    async def _agent_reserved(self, db: ExtendedAsyncSAEngine, agent_id: str) -> dict[str, Decimal]:
        async with db.begin_readonly_session() as db_sess:
            rows = (
                await db_sess.execute(
                    sa.select(AgentResourceRow.slot_name, AgentResourceRow.reserved).where(
                        AgentResourceRow.agent_id == agent_id
                    )
                )
            ).all()
            return {row.slot_name: row.reserved for row in rows}

    async def test_cancel_kernels_for_failed_image_releases_agent_resources(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        pulling_session_on_agent: tuple[SessionId, KernelId, str],
    ) -> None:
        _session_id, kernel_id, agent_id = pulling_session_on_agent
        await self._seed_agent_reserved(
            db_with_cleanup, agent_id, cpu=Decimal("2"), mem=Decimal("4096")
        )
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        await db_source.cancel_kernels_for_failed_image(
            AgentId(agent_id), "python:3.8", "image pull failed for test"
        )

        reserved = await self._agent_reserved(db_with_cleanup, agent_id)
        assert reserved["cpu"] == Decimal("0")
        assert reserved["mem"] == Decimal("0")
        await self._assert_all_freed(db_with_cleanup, kernel_id)

    async def test_mark_session_cancelled_releases_agent_resources(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        pulling_session_on_agent: tuple[SessionId, KernelId, str],
    ) -> None:
        session_id, kernel_id, agent_id = pulling_session_on_agent
        await self._seed_agent_reserved(
            db_with_cleanup, agent_id, cpu=Decimal("2"), mem=Decimal("4096")
        )
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        await db_source.mark_session_cancelled(
            session_id, convert_to_status_data(RuntimeError("failed to start"))
        )

        reserved = await self._agent_reserved(db_with_cleanup, agent_id)
        assert reserved["cpu"] == Decimal("0")
        assert reserved["mem"] == Decimal("0")
        await self._assert_all_freed(db_with_cleanup, kernel_id)
