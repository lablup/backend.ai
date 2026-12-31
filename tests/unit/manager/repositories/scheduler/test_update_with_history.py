"""
Tests for update_with_history functionality in ScheduleDBSource.
Tests that session status updates and history records are created atomically.
"""

import asyncio
import uuid
from collections.abc import AsyncGenerator
from datetime import datetime, timedelta
from decimal import Decimal

import pytest
import sqlalchemy as sa
from dateutil.tz import tzutc

from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.user.types import UserRole
from ai.backend.common.events.event_types.kernel.types import KernelLifecycleEventReason
from ai.backend.common.types import (
    AccessKey,
    ClusterMode,
    DefaultForUnspecified,
    ResourceSlot,
    SecretKey,
    SessionId,
    SessionResult,
    SessionTypes,
)
from ai.backend.manager.data.secret.types import KeyProviderType
from ai.backend.manager.data.session.options import SessionClusterSSH, SessionStoredOptions
from ai.backend.manager.data.session.types import SchedulingResult, SessionStatus
from ai.backend.manager.data.user.types import UserStatus
from ai.backend.manager.errors.kernel import ClusterSSHSetupNotStored
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.resource_group.row import ResourceGroupRow
from ai.backend.manager.models.resource_group.types import ResourceGroupOpts
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.scheduling_history.creators import SessionSchedulingHistoryCreator
from ai.backend.manager.models.scheduling_history.row import SessionSchedulingHistoryRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.session.updaters import SessionStatusBatchUpdater
from ai.backend.manager.models.user.row import UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.repositories.ops.v2.reconciler.provider import ReconcileOpsProvider
from ai.backend.manager.repositories.scheduler.db_source.db_source import ScheduleDBSource
from ai.backend.manager.repositories.scheduler.types.session import SessionHistoryToCreate
from ai.backend.manager.secret.pool import KeyProviderPool
from ai.backend.manager.secret.types import SecretValue
from ai.backend.manager.views.sokovan.session import SessionStatusTransition
from ai.backend.testutils.db import with_tables
from ai.backend.testutils.fixtures import DomainFixtureData


class TestUpdateWithHistory:
    """Test suite for update_with_history functionality."""

    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        """Database connection with tables created. TRUNCATE CASCADE handles cleanup."""
        async with with_tables(
            database_connection,
            [
                # FK dependency order: parents first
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
                SessionRow,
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
        """Create test domain and return domain name."""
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

        yield DomainFixtureData(domain_name=DomainName(domain_name), domain_id=test_domain_id)

    @pytest.fixture
    async def test_scaling_group_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_scaling_group_id: ResourceGroupID,
    ) -> AsyncGenerator[str]:
        """Create test scaling group and return scaling group name."""
        sg_name = f"test-sgroup-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            sg = ResourceGroupRow(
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
            db_sess.add(sg)
            await db_sess.flush()

        yield sg_name

    @pytest.fixture
    async def test_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        """Create test resource policy and return policy name."""
        policy_name = f"test-policy-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            project_policy = ProjectResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=-1,
                max_network_count=10,
            )
            db_sess.add(project_policy)
            await db_sess.flush()

        yield policy_name

    @pytest.fixture
    async def test_user_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        """Create test user resource policy and return policy name."""
        policy_name = f"test-user-policy-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            user_policy = UserResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=-1,
                max_session_count_per_model_session=10,
                max_customized_image_count=3,
            )
            db_sess.add(user_policy)
            await db_sess.flush()

        yield policy_name

    @pytest.fixture
    async def test_keypair_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        """Create test keypair resource policy and return policy name."""
        policy_name = f"test-keypair-policy-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            keypair_policy = KeyPairResourcePolicyRow(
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
            db_sess.add(keypair_policy)
            await db_sess.flush()

        yield policy_name

    @pytest.fixture
    async def test_user_uuid(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user_resource_policy_name: str,
    ) -> AsyncGenerator[uuid.UUID]:
        """Create test user and return user UUID."""
        user_uuid = uuid.uuid4()

        async with db_with_cleanup.begin_session() as db_sess:
            user = UserRow(
                uuid=user_uuid,
                email=f"test-user-{uuid.uuid4().hex[:8]}@test.com",
                username=f"test-user-{uuid.uuid4().hex[:8]}",
                role=UserRole.USER,
                status=UserStatus.ACTIVE,
                domain_name=test_domain.domain_name,
                resource_policy=test_user_resource_policy_name,
                domain_id=test_domain.domain_id,
            )
            db_sess.add(user)
            await db_sess.flush()

        yield user_uuid

    @pytest.fixture
    async def test_access_key(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_user_uuid: uuid.UUID,
        test_keypair_resource_policy_name: str,
    ) -> AsyncGenerator[AccessKey]:
        """Create test keypair and return access key."""
        access_key = AccessKey(f"AKIA{uuid.uuid4().hex[:16].upper()}")

        async with db_with_cleanup.begin_session() as db_sess:
            keypair = KeyPairRow(
                access_key=access_key,
                secret_key=SecretValue(SecretKey(f"SK{uuid.uuid4().hex}")),
                is_active=True,
                is_admin=False,
                resource_policy=test_keypair_resource_policy_name,
                rate_limit=1000,
                num_queries=0,
                user=test_user_uuid,
            )
            db_sess.add(keypair)
            await db_sess.flush()

        yield access_key

    @pytest.fixture
    async def test_group_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_resource_policy_name: str,
    ) -> AsyncGenerator[uuid.UUID]:
        """Create test group and return group ID."""
        group_id = uuid.uuid4()

        async with db_with_cleanup.begin_session() as db_sess:
            group = ProjectRow(
                id=group_id,
                name=f"test-group-{uuid.uuid4().hex[:8]}",
                description="Test group",
                is_active=True,
                domain_name=test_domain.domain_name,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts={},
                resource_policy=test_resource_policy_name,
            )
            db_sess.add(group)
            await db_sess.flush()

        yield group_id

    @pytest.fixture
    async def test_session_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
    ) -> AsyncGenerator[SessionId]:
        """Create test session in PREPARING status and return session ID."""
        session_id = SessionId(uuid.uuid4())

        async with db_with_cleanup.begin_session() as db_sess:
            session = SessionRow(
                id=session_id,
                creation_id=f"creation-{uuid.uuid4().hex[:8]}",
                name=f"test-session-{uuid.uuid4().hex[:8]}",
                session_type=SessionTypes.INTERACTIVE,
                domain_id=test_domain_id,
                domain_name=test_domain.domain_name,
                group_id=test_group_id,
                user_uuid=test_user_uuid,
                resource_group_id=test_scaling_group_id,
                scaling_group_name=test_scaling_group_name,
                status=SessionStatus.PREPARING,
                status_info="preparing",
                result=SessionResult.UNDEFINED,
                cluster_mode=ClusterMode.SINGLE_NODE,
                cluster_size=1,
                vfolder_mounts={},
                environ={},
                priority=0,
                created_at=datetime.now(tzutc()),
                num_queries=0,
                use_host_network=False,
            )
            db_sess.add(session)
            await db_sess.flush()

        yield session_id

    @pytest.fixture
    async def cancelled_session_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_session_id: SessionId,
    ) -> SessionId:
        """The test session, cancelled by a termination request."""
        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa
                .update(SessionRow)
                .where(SessionRow.id == test_session_id)
                .values(status=SessionStatus.CANCELLED)
            )
        return test_session_id

    @pytest.fixture
    async def deprioritizing_session_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
    ) -> SessionId:
        """A session still DEPRIORITIZING, as the deprioritize handler read it."""
        session_id = SessionId(uuid.uuid4())
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                SessionRow(
                    id=session_id,
                    creation_id=f"creation-{uuid.uuid4().hex[:8]}",
                    name=f"test-session-{uuid.uuid4().hex[:8]}",
                    session_type=SessionTypes.INTERACTIVE,
                    domain_id=test_domain_id,
                    domain_name=test_domain.domain_name,
                    group_id=test_group_id,
                    user_uuid=test_user_uuid,
                    resource_group_id=test_scaling_group_id,
                    scaling_group_name=test_scaling_group_name,
                    status=SessionStatus.DEPRIORITIZING,
                    status_info="deprioritizing",
                    result=SessionResult.UNDEFINED,
                    cluster_mode=ClusterMode.SINGLE_NODE,
                    cluster_size=1,
                    vfolder_mounts={},
                    environ={},
                    priority=0,
                    created_at=datetime.now(tzutc()),
                    num_queries=0,
                    use_host_network=False,
                )
            )
        return session_id

    async def test_from_statuses_leaves_a_session_that_left_them(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        cancelled_session_id: SessionId,
        deprioritizing_session_id: SessionId,
    ) -> None:
        """A session cancelled after the deprioritize handler read it stays CANCELLED
        with no history of the skipped transition; one still DEPRIORITIZING moves."""
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )
        updater = SessionStatusBatchUpdater(
            session_ids=[cancelled_session_id, deprioritizing_session_id],
            to_status=SessionStatus.PENDING,
            status_changed_at=datetime.now(tzutc()),
            from_statuses=frozenset({SessionStatus.DEPRIORITIZING}),
        )
        histories = [
            SessionHistoryToCreate(
                session_id=SessionID(sid),
                creator=SessionSchedulingHistoryCreator(
                    phase="deprioritize-sessions",
                    result=SchedulingResult.SUCCESS,
                    message="deprioritize-sessions success",
                    from_status=SessionStatus.DEPRIORITIZING,
                    to_status=SessionStatus.PENDING,
                ),
            )
            for sid in (cancelled_session_id, deprioritizing_session_id)
        ]

        updated = await db_source.update_with_history(updater, histories)

        assert updated == [
            SessionStatusTransition(
                session_id=deprioritizing_session_id,
                from_status=SessionStatus.DEPRIORITIZING,
                to_status=SessionStatus.PENDING,
            )
        ]
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            rows = await db_sess.execute(
                sa.select(SessionRow.id, SessionRow.status).where(
                    SessionRow.id.in_([cancelled_session_id, deprioritizing_session_id])
                )
            )
            statuses: dict[SessionId, SessionStatus] = {row.id: row.status for row in rows}
            history_owners = (
                await db_sess.scalars(
                    sa.select(SessionSchedulingHistoryRow.session_id).where(
                        SessionSchedulingHistoryRow.session_id.in_([
                            cancelled_session_id,
                            deprioritizing_session_id,
                        ])
                    )
                )
            ).all()
        assert statuses[cancelled_session_id] == SessionStatus.CANCELLED
        assert statuses[deprioritizing_session_id] == SessionStatus.PENDING
        assert list(history_owners) == [deprioritizing_session_id]

    async def test_cluster_ssh_setup_stored_first_wins_and_pending_deletes_it(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_session_id: SessionId,
    ) -> None:
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )
        first, second = (
            SessionClusterSSH(
                public_key=f"public-{name}",
                private_key=f"private-{name}",
                port_mapping={"node-a": ("agent-1", port)},
            )
            for name, port in (("first", 30000), ("second", 30001))
        )
        with pytest.raises(ClusterSSHSetupNotStored):
            await db_source.store_session_cluster_ssh(test_session_id, first)

        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa
                .update(SessionRow)
                .where(SessionRow.id == test_session_id)
                .values(status=SessionStatus.PREPARED)
            )
        overlapping = await asyncio.gather(
            db_source.store_session_cluster_ssh(test_session_id, first),
            db_source.store_session_cluster_ssh(test_session_id, second),
        )
        stored = await db_source.get_session_cluster_ssh(test_session_id)
        assert stored in (first, second)
        assert overlapping == [stored, stored]

        await db_source.mark_sessions_status(
            [test_session_id], SessionStatus.PENDING, KernelLifecycleEventReason.RESCHEDULED
        )

        assert await db_source.get_session_cluster_ssh(test_session_id) is None
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            options = await db_sess.scalar(
                sa.select(SessionRow.options).where(SessionRow.id == test_session_id)
            )
        assert options == SessionStoredOptions()

    @pytest.mark.parametrize(
        ("to_status", "kept"),
        [
            (SessionStatus.CREATING, True),
            (SessionStatus.TERMINATING, True),
            (SessionStatus.PENDING, False),
            (SessionStatus.RUNNING, False),
            (SessionStatus.TERMINATED, False),
            (SessionStatus.CANCELLED, False),
            (SessionStatus.ERROR, False),
        ],
    )
    async def test_status_change_keeps_or_deletes_cluster_ssh_setup(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_session_id: SessionId,
        to_status: SessionStatus,
        kept: bool,
    ) -> None:
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )
        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa
                .update(SessionRow)
                .where(SessionRow.id == test_session_id)
                .values(status=SessionStatus.PREPARED)
            )
        await db_source.store_session_cluster_ssh(
            test_session_id, SessionClusterSSH(public_key="public", private_key="private")
        )

        await db_source.update_with_history(
            SessionStatusBatchUpdater(
                session_ids=[test_session_id],
                to_status=to_status,
                status_changed_at=datetime.now(tzutc()),
            ),
            [],
        )

        assert (await db_source.get_session_cluster_ssh(test_session_id) is not None) is kept

    async def test_update_with_history_success(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_session_id: SessionId,
    ) -> None:
        """Test update_with_history updates session and creates history record atomically."""
        # Setup
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        from_status = SessionStatus.PREPARING
        to_status = SessionStatus.PREPARED

        # Create updater and history creator
        updater = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=to_status,
            status_changed_at=datetime.now(tzutc()),
            reason="test-success",
        )

        histories = [
            SessionHistoryToCreate(
                session_id=SessionID(test_session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="prepare",
                    result=SchedulingResult.SUCCESS,
                    message="Preparation completed successfully",
                    from_status=from_status,
                    to_status=to_status,
                ),
            )
        ]

        # Execute
        updated = await db_source.update_with_history(updater, histories)

        # Verify - the status change is returned with the status the row held before
        assert updated == [
            SessionStatusTransition(
                session_id=test_session_id, from_status=from_status, to_status=to_status
            )
        ]

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            # Check session status
            stmt = sa.select(SessionRow).where(SessionRow.id == test_session_id)
            updated_session = await db_sess.scalar(stmt)
            assert updated_session is not None
            assert updated_session.status == SessionStatus.PREPARED
            assert updated_session.status_info == "test-success"

            # Check history record
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id == test_session_id
            )
            history_record = await db_sess.scalar(history_stmt)
            assert history_record is not None
            assert history_record.phase == "prepare"
            assert history_record.result == str(SchedulingResult.SUCCESS)
            assert history_record.from_status == str(from_status)
            assert history_record.to_status == str(to_status)
            assert history_record.message == "Preparation completed successfully"

    async def test_update_with_history_same_status_returns_unchanged_transition(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_session_id: SessionId,
    ) -> None:
        """A session already in the target status is returned with from_status == to_status."""
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )
        updater = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=SessionStatus.PREPARING,
            status_changed_at=datetime.now(tzutc()),
            reason="test-same-status",
        )

        updated = await db_source.update_with_history(updater, [])

        assert updated == [
            SessionStatusTransition(
                session_id=test_session_id,
                from_status=SessionStatus.PREPARING,
                to_status=SessionStatus.PREPARING,
            )
        ]

    async def test_update_with_history_failure(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_session_id: SessionId,
    ) -> None:
        """Test update_with_history records failure status correctly."""
        # Setup
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        from_status = SessionStatus.PREPARING
        to_status = SessionStatus.ERROR

        # Create updater and history creator for failure case
        updater = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=to_status,
            status_changed_at=datetime.now(tzutc()),
            reason="agent-lost",
        )

        histories = [
            SessionHistoryToCreate(
                session_id=SessionID(test_session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="prepare",
                    result=SchedulingResult.FAILURE,
                    message="Agent connection lost during preparation",
                    from_status=from_status,
                    to_status=to_status,
                    error_code="AGENT_LOST",
                ),
            )
        ]

        # Execute
        updated = await db_source.update_with_history(updater, histories)

        # Verify
        assert len(updated) == 1

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            # Check session status
            stmt = sa.select(SessionRow).where(SessionRow.id == test_session_id)
            updated_session = await db_sess.scalar(stmt)
            assert updated_session is not None
            assert updated_session.status == SessionStatus.ERROR
            assert updated_session.status_info == "agent-lost"

            # Check history record with error code
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id == test_session_id
            )
            history_record = await db_sess.scalar(history_stmt)
            assert history_record is not None
            assert history_record.result == str(SchedulingResult.FAILURE)
            assert history_record.error_code == "AGENT_LOST"

    async def test_update_with_history_multiple_sessions(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
    ) -> None:
        """Test update_with_history handles multiple sessions."""
        # Create multiple sessions
        session_ids: list[SessionId] = []

        async with db_with_cleanup.begin_session() as db_sess:
            for _ in range(3):
                session_id = SessionId(uuid.uuid4())
                session_ids.append(session_id)
                session = SessionRow(
                    id=session_id,
                    creation_id=f"creation-{uuid.uuid4().hex[:8]}",
                    name=f"test-session-{uuid.uuid4().hex[:8]}",
                    session_type=SessionTypes.INTERACTIVE,
                    domain_id=test_domain_id,
                    domain_name=test_domain.domain_name,
                    group_id=test_group_id,
                    user_uuid=test_user_uuid,
                    resource_group_id=test_scaling_group_id,
                    scaling_group_name=test_scaling_group_name,
                    status=SessionStatus.PREPARING,
                    status_info="preparing",
                    result=SessionResult.UNDEFINED,
                    cluster_mode=ClusterMode.SINGLE_NODE,
                    cluster_size=1,
                    vfolder_mounts={},
                    environ={},
                    priority=0,
                    created_at=datetime.now(tzutc()),
                    num_queries=0,
                    use_host_network=False,
                )
                db_sess.add(session)

        # Setup
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        from_status = SessionStatus.PREPARING
        to_status = SessionStatus.PREPARED

        # Create updater for all sessions
        updater = SessionStatusBatchUpdater(
            session_ids=session_ids,
            to_status=to_status,
            status_changed_at=datetime.now(tzutc()),
            reason="batch-success",
        )

        # Create history records for all sessions
        histories = [
            SessionHistoryToCreate(
                session_id=SessionID(session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="prepare",
                    result=SchedulingResult.SUCCESS,
                    message="Batch preparation completed",
                    from_status=from_status,
                    to_status=to_status,
                ),
            )
            for session_id in session_ids
        ]

        # Execute
        updated = await db_source.update_with_history(updater, histories)

        # Verify - all sessions should be updated
        assert len(updated) == 3

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            # Check all sessions are updated
            stmt = sa.select(SessionRow).where(SessionRow.id.in_(session_ids))
            result = await db_sess.execute(stmt)
            updated_sessions = result.scalars().all()
            assert len(updated_sessions) == 3
            for session in updated_sessions:
                assert session.status == SessionStatus.PREPARED

            # Check all history records are created
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id.in_(session_ids)
            )
            history_result = await db_sess.execute(history_stmt)
            history_records = history_result.scalars().all()
            assert len(history_records) == 3

    async def test_update_with_history_no_matching_sessions(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """Test update_with_history when no sessions match the condition."""
        # Setup with non-existent session ID
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )
        non_existent_id = SessionId(uuid.uuid4())

        updater = SessionStatusBatchUpdater(
            session_ids=[non_existent_id],
            to_status=SessionStatus.PREPARED,
            status_changed_at=datetime.now(tzutc()),
            reason="test",
        )

        histories = [
            SessionHistoryToCreate(
                session_id=SessionID(non_existent_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="prepare",
                    result=SchedulingResult.SUCCESS,
                    message="Test message",
                    from_status=SessionStatus.PREPARING,
                    to_status=SessionStatus.PREPARED,
                ),
            )
        ]

        # Execute - should not fail, but update count should be 0
        updated = await db_source.update_with_history(updater, histories)

        # Verify - no sessions updated, so no history is recorded either
        assert len(updated) == 0

    async def test_update_with_history_empty_histories(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_session_id: SessionId,
    ) -> None:
        """Test update_with_history with no history to record."""
        # Setup
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        to_status = SessionStatus.PREPARED

        updater = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=to_status,
            status_changed_at=datetime.now(tzutc()),
            reason="test-empty-history",
        )

        histories: list[SessionHistoryToCreate] = []

        # Execute
        updated = await db_source.update_with_history(updater, histories)

        # Verify - session should be updated, no history records
        assert len(updated) == 1

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            stmt = sa.select(SessionRow).where(SessionRow.id == test_session_id)
            updated_session = await db_sess.scalar(stmt)
            assert updated_session is not None
            assert updated_session.status == SessionStatus.PREPARED

            # No history records should exist
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id == test_session_id
            )
            history_record = await db_sess.scalar(history_stmt)
            assert history_record is None

    async def test_update_with_history_merge_same_phase_error_to_status(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_session_id: SessionId,
    ) -> None:
        """Test that repeated calls with same phase+error_code+to_status merge (increment attempts).

        Neither ``from_status`` nor which attempt result was recorded is part
        of the merge key — only attempt-vs-skip is (see the skip test below).
        """
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        # First call - creates history record
        updater1 = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=SessionStatus.PREPARING,
            status_changed_at=datetime.now(tzutc()),
            reason="retry-1",
        )
        histories1 = [
            SessionHistoryToCreate(
                session_id=SessionID(test_session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="schedule",
                    result=SchedulingResult.FAILURE,
                    message="No resources available",
                    from_status=SessionStatus.PENDING,
                    to_status=SessionStatus.PREPARING,
                    error_code="RESOURCE_EXHAUSTED",
                ),
            )
        ]
        await db_source.update_with_history(updater1, histories1)

        # Verify first record created with attempts=1
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id == test_session_id
            )
            first_record = await db_sess.scalar(history_stmt)
            assert first_record is not None
            first_record_id = first_record.id
            assert first_record.attempts == 1

        # Second call - same phase + error_code + to_status -> should merge
        updater2 = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=SessionStatus.PREPARING,
            status_changed_at=datetime.now(tzutc()),
            reason="retry-2",
        )
        histories2 = [
            SessionHistoryToCreate(
                session_id=SessionID(test_session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="schedule",
                    result=SchedulingResult.FAILURE,
                    message="Still no resources",
                    from_status=SessionStatus.PENDING,
                    to_status=SessionStatus.PREPARING,
                    error_code="RESOURCE_EXHAUSTED",
                ),
            )
        ]
        await db_source.update_with_history(updater2, histories2)

        # Verify merged - same record, attempts=2
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id == test_session_id
            )
            records = (await db_sess.execute(history_stmt)).scalars().all()
            assert len(records) == 1  # Still only one record
            assert records[0].id == first_record_id  # Same record
            assert records[0].attempts == 2  # Incremented

        # Third call - should merge again
        updater3 = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=SessionStatus.PREPARING,
            status_changed_at=datetime.now(tzutc()),
            reason="retry-3",
        )
        histories3 = [
            SessionHistoryToCreate(
                session_id=SessionID(test_session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="schedule",
                    result=SchedulingResult.SUCCESS,
                    message="Third attempt",
                    from_status=SessionStatus.SCHEDULED,
                    to_status=SessionStatus.PREPARING,
                    error_code="RESOURCE_EXHAUSTED",
                ),
            )
        ]
        await db_source.update_with_history(updater3, histories3)

        # Verify merged - attempts=3
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id == test_session_id
            )
            records = (await db_sess.execute(history_stmt)).scalars().all()
            assert len(records) == 1
            assert records[0].attempts == 3

    async def test_update_with_history_no_merge_skipped_after_failure(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_session_id: SessionId,
    ) -> None:
        """Skips are counted, but on their own record.

        Skips must be visible and countable, while ``attempts`` on the
        attempt record stays the number the give-up (deprioritization)
        classification is allowed to see.
        """
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        updater = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=SessionStatus.PENDING,
            status_changed_at=datetime.now(tzutc()),
            reason="attempted",
        )
        await db_source.update_with_history(
            updater,
            [
                SessionHistoryToCreate(
                    session_id=SessionID(test_session_id),
                    creator=SessionSchedulingHistoryCreator(
                        phase="schedule",
                        result=SchedulingResult.NEED_RETRY,
                        message="No resources available",
                        to_status=SessionStatus.PENDING,
                    ),
                )
            ],
        )

        # Same phase and to_status, but nothing was attempted these two cycles
        for _ in range(2):
            await db_source.update_with_history(
                updater,
                [
                    SessionHistoryToCreate(
                        session_id=SessionID(test_session_id),
                        creator=SessionSchedulingHistoryCreator(
                            phase="schedule",
                            result=SchedulingResult.SKIPPED,
                            message="Not attempted",
                            to_status=SessionStatus.PENDING,
                        ),
                    )
                ],
            )

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id == test_session_id
            )
            records = (await db_sess.execute(history_stmt)).scalars().all()
            attempts_by_result = {r.result: r.attempts for r in records}
            # The skips are counted on their own record...
            assert attempts_by_result[str(SchedulingResult.SKIPPED)] == 2
            # ...and the attempt record keeps the count give-up may see
            assert attempts_by_result[str(SchedulingResult.NEED_RETRY)] == 1

    async def test_update_with_history_no_merge_different_phase(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_session_id: SessionId,
    ) -> None:
        """Test that different phase creates new record (no merge)."""
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        # First call
        updater1 = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=SessionStatus.PREPARING,
            status_changed_at=datetime.now(tzutc()),
            reason="first",
        )
        histories1 = [
            SessionHistoryToCreate(
                session_id=SessionID(test_session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="schedule",
                    result=SchedulingResult.FAILURE,
                    message="First",
                    to_status=SessionStatus.PREPARING,
                    error_code="ERROR_A",
                ),
            )
        ]
        await db_source.update_with_history(updater1, histories1)

        # Second call - different phase
        updater2 = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=SessionStatus.PREPARING,
            status_changed_at=datetime.now(tzutc()),
            reason="second",
        )
        histories2 = [
            SessionHistoryToCreate(
                session_id=SessionID(test_session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="prepare",
                    result=SchedulingResult.FAILURE,
                    message="Second",
                    to_status=SessionStatus.PREPARING,
                    error_code="ERROR_A",
                ),
            )
        ]
        await db_source.update_with_history(updater2, histories2)

        # Verify - two separate records
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id == test_session_id
            )
            records = (await db_sess.execute(history_stmt)).scalars().all()
            assert len(records) == 2
            phases = {r.phase for r in records}
            assert phases == {"schedule", "prepare"}
            assert all(r.attempts == 1 for r in records)

    async def test_update_with_history_no_merge_different_error_code(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_session_id: SessionId,
    ) -> None:
        """Test that different error_code creates new record (no merge)."""
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        # First call
        updater1 = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=SessionStatus.PREPARING,
            status_changed_at=datetime.now(tzutc()),
            reason="first",
        )
        histories1 = [
            SessionHistoryToCreate(
                session_id=SessionID(test_session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="schedule",
                    result=SchedulingResult.FAILURE,
                    message="First",
                    to_status=SessionStatus.PREPARING,
                    error_code="ERROR_A",
                ),
            )
        ]
        await db_source.update_with_history(updater1, histories1)

        # Second call - different error_code
        updater2 = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=SessionStatus.PREPARING,
            status_changed_at=datetime.now(tzutc()),
            reason="second",
        )
        histories2 = [
            SessionHistoryToCreate(
                session_id=SessionID(test_session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="schedule",
                    result=SchedulingResult.FAILURE,
                    message="Second",
                    to_status=SessionStatus.PREPARING,
                    error_code="ERROR_B",
                ),
            )
        ]
        await db_source.update_with_history(updater2, histories2)

        # Verify - two separate records
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id == test_session_id
            )
            records = (await db_sess.execute(history_stmt)).scalars().all()
            assert len(records) == 2
            error_codes = {r.error_code for r in records}
            assert error_codes == {"ERROR_A", "ERROR_B"}

    async def test_update_with_history_no_merge_different_to_status(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_session_id: SessionId,
    ) -> None:
        """Test that different to_status creates new record (no merge)."""
        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        # First call
        updater1 = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=SessionStatus.PREPARING,
            status_changed_at=datetime.now(tzutc()),
            reason="first",
        )
        histories1 = [
            SessionHistoryToCreate(
                session_id=SessionID(test_session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="schedule",
                    result=SchedulingResult.SUCCESS,
                    message="First",
                    to_status=SessionStatus.PREPARING,
                    error_code=None,
                ),
            )
        ]
        await db_source.update_with_history(updater1, histories1)

        # Second call - different to_status
        updater2 = SessionStatusBatchUpdater(
            session_ids=[test_session_id],
            to_status=SessionStatus.SCHEDULED,
            status_changed_at=datetime.now(tzutc()),
            reason="second",
        )
        histories2 = [
            SessionHistoryToCreate(
                session_id=SessionID(test_session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="schedule",
                    result=SchedulingResult.SUCCESS,
                    message="Second",
                    to_status=SessionStatus.SCHEDULED,
                    error_code=None,
                ),
            )
        ]
        await db_source.update_with_history(updater2, histories2)

        # Verify - two separate records
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id == test_session_id
            )
            records = (await db_sess.execute(history_stmt)).scalars().all()
            assert len(records) == 2
            to_statuses = {r.to_status for r in records}
            assert to_statuses == {str(SessionStatus.PREPARING), str(SessionStatus.SCHEDULED)}

    async def test_update_with_history_merge_multiple_sessions_batch(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
    ) -> None:
        """Test merge logic works correctly with multiple sessions in batch."""
        # Create multiple sessions
        session_ids: list[SessionId] = []
        async with db_with_cleanup.begin_session() as db_sess:
            for _ in range(3):
                session_id = SessionId(uuid.uuid4())
                session_ids.append(session_id)
                session = SessionRow(
                    id=session_id,
                    creation_id=f"creation-{uuid.uuid4().hex[:8]}",
                    name=f"test-session-{uuid.uuid4().hex[:8]}",
                    session_type=SessionTypes.INTERACTIVE,
                    domain_id=test_domain_id,
                    domain_name=test_domain.domain_name,
                    group_id=test_group_id,
                    user_uuid=test_user_uuid,
                    resource_group_id=test_scaling_group_id,
                    scaling_group_name=test_scaling_group_name,
                    status=SessionStatus.PREPARING,
                    status_info="preparing",
                    result=SessionResult.UNDEFINED,
                    cluster_mode=ClusterMode.SINGLE_NODE,
                    cluster_size=1,
                    vfolder_mounts={},
                    environ={},
                    priority=0,
                    created_at=datetime.now(tzutc()),
                    num_queries=0,
                    use_host_network=False,
                )
                db_sess.add(session)

        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        # First batch call - creates 3 history records
        updater1 = SessionStatusBatchUpdater(
            session_ids=session_ids,
            to_status=SessionStatus.PREPARING,
            status_changed_at=datetime.now(tzutc()),
            reason="batch-1",
        )
        histories1 = [
            SessionHistoryToCreate(
                session_id=SessionID(sid),
                creator=SessionSchedulingHistoryCreator(
                    phase="schedule",
                    result=SchedulingResult.FAILURE,
                    message="First attempt",
                    to_status=SessionStatus.PREPARING,
                    error_code="RESOURCE_EXHAUSTED",
                ),
            )
            for sid in session_ids
        ]
        await db_source.update_with_history(updater1, histories1)

        # Verify 3 records with attempts=1
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id.in_(session_ids)
            )
            records = (await db_sess.execute(history_stmt)).scalars().all()
            assert len(records) == 3
            assert all(r.attempts == 1 for r in records)

        # Second batch call - same phase+error_code+to_status -> all should merge
        updater2 = SessionStatusBatchUpdater(
            session_ids=session_ids,
            to_status=SessionStatus.PREPARING,
            status_changed_at=datetime.now(tzutc()),
            reason="batch-2",
        )
        histories2 = [
            SessionHistoryToCreate(
                session_id=SessionID(sid),
                creator=SessionSchedulingHistoryCreator(
                    phase="schedule",
                    result=SchedulingResult.FAILURE,
                    message="Second attempt",
                    to_status=SessionStatus.PREPARING,
                    error_code="RESOURCE_EXHAUSTED",
                ),
            )
            for sid in session_ids
        ]
        await db_source.update_with_history(updater2, histories2)

        # Verify still 3 records but all with attempts=2
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            history_stmt = sa.select(SessionSchedulingHistoryRow).where(
                SessionSchedulingHistoryRow.session_id.in_(session_ids)
            )
            records = (await db_sess.execute(history_stmt)).scalars().all()
            assert len(records) == 3
            assert all(r.attempts == 2 for r in records)

    async def test_running_transition_preserves_requested_starts_at(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_domain: DomainFixtureData,
        test_scaling_group_id: ResourceGroupID,
        test_scaling_group_name: str,
        test_group_id: uuid.UUID,
        test_user_uuid: uuid.UUID,
    ) -> None:
        """The RUNNING transition writes starts_at without touching the
        reserved start time recorded at enqueue."""
        session_id = SessionId(uuid.uuid4())
        requested_starts_at = datetime.now(tzutc()) - timedelta(minutes=30)

        async with db_with_cleanup.begin_session() as db_sess:
            session = SessionRow(
                id=session_id,
                creation_id=f"creation-{uuid.uuid4().hex[:8]}",
                name=f"test-session-{uuid.uuid4().hex[:8]}",
                session_type=SessionTypes.BATCH,
                domain_id=test_domain_id,
                domain_name=test_domain.domain_name,
                group_id=test_group_id,
                user_uuid=test_user_uuid,
                resource_group_id=test_scaling_group_id,
                scaling_group_name=test_scaling_group_name,
                status=SessionStatus.CREATING,
                result=SessionResult.UNDEFINED,
                cluster_mode=ClusterMode.SINGLE_NODE,
                cluster_size=1,
                vfolder_mounts={},
                environ={},
                priority=0,
                created_at=datetime.now(tzutc()),
                requested_starts_at=requested_starts_at,
                num_queries=0,
                use_host_network=False,
            )
            db_sess.add(session)
            await db_sess.flush()

        status_changed_at = datetime.now(tzutc())
        updater = SessionStatusBatchUpdater(
            session_ids=[session_id],
            to_status=SessionStatus.RUNNING,
            status_changed_at=status_changed_at,
        )
        histories = [
            SessionHistoryToCreate(
                session_id=SessionID(session_id),
                creator=SessionSchedulingHistoryCreator(
                    phase="start",
                    result=SchedulingResult.SUCCESS,
                    message="Session started",
                    from_status=SessionStatus.CREATING,
                    to_status=SessionStatus.RUNNING,
                ),
            )
        ]

        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )
        updated = await db_source.update_with_history(updater, histories)
        assert len(updated) == 1

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            stmt = sa.select(SessionRow).where(SessionRow.id == session_id)
            updated_session = await db_sess.scalar(stmt)
            assert updated_session is not None
            assert updated_session.status == SessionStatus.RUNNING
            assert updated_session.starts_at == status_changed_at
            assert updated_session.requested_starts_at == requested_starts_at
