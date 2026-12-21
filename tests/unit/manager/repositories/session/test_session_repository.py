"""
Tests for SessionRepository functionality.
Tests the repository layer with real database operations.
"""

from __future__ import annotations

import asyncio
import uuid
from collections.abc import AsyncGenerator
from dataclasses import dataclass
from datetime import datetime
from decimal import Decimal

import pytest
import sqlalchemy as sa
from dateutil.tz import tzutc

from ai.backend.common.auth.password import PasswordHashAlgorithm, PasswordInfo
from ai.backend.common.container_registry import ContainerRegistryType
from ai.backend.common.data.entity.agent import AgentUUID
from ai.backend.common.data.entity.container_registry import ContainerRegistryID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.types import (
    AccessKey,
    AgentId,
    ClusterMode,
    DefaultForUnspecified,
    KernelId,
    ResourceSlot,
    SessionId,
    SessionResult,
    SessionTypes,
)
from ai.backend.manager.data.agent.types import AgentStatus
from ai.backend.manager.data.image.types import ImageStatus, ImageType
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.session.types import SessionStatus
from ai.backend.manager.data.session_template.types import TemplateType
from ai.backend.manager.errors.kernel import QuotaExceeded, SessionAlreadyExists, SessionNotFound
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import ProjectRow, ProjectType
from ai.backend.manager.models.resource_group.row import ResourceGroupRow
from ai.backend.manager.models.resource_group.types import ResourceGroupOpts
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_slot.aggregates import batch_load_session_allocations
from ai.backend.manager.models.resource_slot.row import ResourceAllocationRow, ResourceSlotTypeRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.session_designated_agent.row import SessionDesignatedAgentRow
from ai.backend.manager.models.session_template.row import SessionTemplateRow
from ai.backend.manager.models.user.row import UserRole, UserRow, UserStatus
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.repositories.container_registry.db_source import ContainerRegistryDBSource
from ai.backend.manager.repositories.ops.v2.provider import V2DBOpsProvider
from ai.backend.manager.repositories.session.repository import SessionRepository
from ai.backend.manager.secret.types import SecretValue
from ai.backend.testutils.db import with_tables


@dataclass
class SessionTestData:
    domain_id: DomainID
    domain_name: str
    resource_group_id: ResourceGroupID
    user_id: uuid.UUID
    group_id: uuid.UUID
    session_id: SessionId
    kernel_id: KernelId
    access_key: AccessKey


@pytest.fixture
def test_domain_id() -> DomainID:
    return DomainID(uuid.uuid4())


@pytest.fixture
def test_scaling_group_id() -> ResourceGroupID:
    return ResourceGroupID(uuid.uuid4())


class TestSessionRepository:
    """Test cases for SessionRepository using real database"""

    @pytest.fixture
    async def db_with_cleanup(
        self, database_connection: ExtendedAsyncSAEngine
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(
            database_connection,
            [
                # FK dependency order: parents before children
                DomainRow,
                ResourceGroupRow,
                AgentRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                UserRow,
                ProjectRow,
                KeyPairRow,
                ContainerRegistryRow,
                ImageRow,
                SessionRow,
                KernelRow,
                ResourceSlotTypeRow,
                ResourceAllocationRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    def repository(self, db_with_cleanup: ExtendedAsyncSAEngine) -> SessionRepository:
        return SessionRepository(
            db_with_cleanup,
            V2DBOpsProvider(db_with_cleanup),
            registry_db_source=ContainerRegistryDBSource(V2DBOpsProvider(db_with_cleanup)),
        )

    @pytest.fixture
    async def session_with_kernel(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_scaling_group_id: ResourceGroupID,
    ) -> SessionTestData:
        """Create a session with kernel for testing search operations."""
        domain_name = "test-domain"
        user_id = uuid.uuid4()
        group_id = uuid.uuid4()
        session_id = SessionId(uuid.uuid4())
        kernel_id = KernelId(uuid.uuid4())
        access_key = AccessKey("TESTKEY12345678")

        async with db_with_cleanup.begin_session() as db_sess:
            # Create domain
            domain = DomainRow(
                id=test_domain_id,
                name=domain_name,
                description="Test domain",
                is_active=True,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts={},
                allowed_docker_registries=[],
                integration_id=None,
            )
            db_sess.add(domain)

            # Create scaling group
            resource_group = ResourceGroupRow(
                id=test_scaling_group_id,
                name="default",
                is_active=True,
                is_public=True,
                driver="static",
                driver_opts={},
                scheduler="fifo",
                scheduler_opts=ResourceGroupOpts(),
            )
            db_sess.add(resource_group)

            # Create resource policies
            user_resource_policy = UserResourcePolicyRow(
                name="default-user-policy",
                max_vfolder_count=100,
                max_quota_scope_size=-1,
                max_session_count_per_model_session=10,
                max_customized_image_count=10,
            )
            db_sess.add(user_resource_policy)

            project_resource_policy = ProjectResourcePolicyRow(
                name="default-project-policy",
                max_vfolder_count=100,
                max_quota_scope_size=-1,
                max_network_count=10,
            )
            db_sess.add(project_resource_policy)

            keypair_resource_policy = KeyPairResourcePolicyRow(
                name="default-keypair-policy",
                default_for_unspecified=DefaultForUnspecified.UNLIMITED,
                total_resource_slots=ResourceSlot(),
                max_session_lifetime=0,
                max_concurrent_sessions=10,
                max_concurrent_sftp_sessions=5,
                max_containers_per_session=1,
                idle_timeout=3600,
            )
            db_sess.add(keypair_resource_policy)

            await db_sess.flush()

            # Create user
            user = UserRow(
                uuid=user_id,
                username="testuser",
                email="test@example.com",
                password=None,
                need_password_change=False,
                full_name="Test User",
                description="Test user",
                status=UserStatus.ACTIVE,
                status_info="",
                domain_name=domain_name,
                role=UserRole.USER,
                resource_policy=user_resource_policy.name,
                allowed_client_ip=None,
                totp_key=None,
                domain_id=test_domain_id,
            )
            db_sess.add(user)

            # Create group
            group = ProjectRow(
                id=group_id,
                name="test-group",
                description="Test group",
                is_active=True,
                domain_name=domain_name,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts={},
                resource_policy=project_resource_policy.name,
                type=ProjectType.GENERAL,
            )
            db_sess.add(group)

            await db_sess.flush()

            # Create keypair
            keypair = KeyPairRow(
                user=user_id,
                access_key=access_key,
                secret_key=SecretValue("test-secret-key"),
                is_active=True,
                is_admin=False,
                resource_policy=keypair_resource_policy.name,
                rate_limit=1000,
            )
            db_sess.add(keypair)

            await db_sess.flush()

            # Create session
            now = datetime.now(tzutc())
            session = SessionRow(
                id=session_id,
                creation_id="test-creation-id",
                name="test-session",
                session_type=SessionTypes.INTERACTIVE,
                cluster_mode=ClusterMode.SINGLE_NODE,
                cluster_size=1,
                domain_id=test_domain_id,
                domain_name=domain_name,
                group_id=group_id,
                user_uuid=user_id,
                access_key=access_key,
                tag=None,
                status=SessionStatus.RUNNING,
                status_info=None,
                status_data=None,
                status_history={},
                result=SessionResult.UNDEFINED,
                created_at=now,
                terminated_at=None,
                starts_at=None,
                startup_command=None,
                callback_url=None,
                vfolder_mounts=[],
                environ=None,
                bootstrap_script=None,
                use_host_network=False,
                resource_group_id=test_scaling_group_id,
                scaling_group_name="default",
            )
            db_sess.add(session)

            await db_sess.flush()

            # Create kernel
            kernel = KernelRow(
                id=kernel_id,
                session_id=session_id,
                session_type=SessionTypes.INTERACTIVE,
                domain_name=domain_name,
                group_id=group_id,
                user_uuid=user_id,
                access_key=access_key,
                cluster_mode=ClusterMode.SINGLE_NODE.value,
                cluster_size=1,
                cluster_role="main",
                cluster_idx=0,
                local_rank=0,
                cluster_hostname="main",
                scaling_group="default",
                resource_group_id=test_scaling_group_id,
                image="cr.backend.ai/stable/python:latest",
                architecture="x86_64",
                registry="cr.backend.ai",
                agent=None,
                agent_addr=None,
                container_id=None,
                repl_in_port=2000,
                repl_out_port=2001,
                stdin_port=2002,
                stdout_port=2003,
                use_host_network=False,
                status=KernelStatus.RUNNING,
                status_info=None,
                status_data=None,
                status_history={},
                status_changed=now,
                result=SessionResult.UNDEFINED,
                created_at=now,
                terminated_at=None,
                starts_at=None,
                occupied_shares={},
                environ=None,
                vfolder_mounts=[],
                attached_devices={},
                resource_opts=None,
                preopen_ports=None,
                bootstrap_script=None,
                startup_command=None,
            )
            db_sess.add(kernel)

            await db_sess.commit()

        return SessionTestData(
            domain_id=test_domain_id,
            domain_name=domain_name,
            resource_group_id=test_scaling_group_id,
            user_id=user_id,
            group_id=group_id,
            session_id=session_id,
            kernel_id=kernel_id,
            access_key=access_key,
        )

    # =========================================================================
    # Tests - resolve_session_id
    # =========================================================================

    async def _insert_session(
        self,
        db: ExtendedAsyncSAEngine,
        base: SessionTestData,
        *,
        name: str,
        access_key: AccessKey,
        status: SessionStatus,
    ) -> SessionId:
        """Insert an extra session reusing the prerequisite rows from the fixture."""
        session_id = SessionId(uuid.uuid4())
        async with db.begin_session() as db_sess:
            db_sess.add(
                SessionRow(
                    id=session_id,
                    creation_id=session_id.hex,
                    name=name,
                    session_type=SessionTypes.INTERACTIVE,
                    cluster_mode=ClusterMode.SINGLE_NODE,
                    cluster_size=1,
                    domain_id=base.domain_id,
                    domain_name=base.domain_name,
                    group_id=base.group_id,
                    user_uuid=base.user_id,
                    access_key=access_key,
                    tag=None,
                    status=status,
                    status_info=None,
                    status_data=None,
                    status_history={},
                    result=SessionResult.UNDEFINED,
                    created_at=datetime.now(tzutc()),
                    terminated_at=None,
                    starts_at=None,
                    startup_command=None,
                    callback_url=None,
                    vfolder_mounts=[],
                    environ=None,
                    bootstrap_script=None,
                    use_host_network=False,
                    resource_group_id=base.resource_group_id,
                    scaling_group_name="default",
                )
            )
            await db_sess.commit()
        return session_id

    async def _insert_other_keypair(
        self, db: ExtendedAsyncSAEngine, base: SessionTestData
    ) -> AccessKey:
        other_key = AccessKey("OTHERKEY1234567")
        async with db.begin_session() as db_sess:
            db_sess.add(
                KeyPairRow(
                    user=base.user_id,
                    access_key=other_key,
                    secret_key=SecretValue("other-secret-key"),
                    is_active=True,
                    is_admin=False,
                    resource_policy="default-keypair-policy",
                    rate_limit=1000,
                )
            )
            await db_sess.commit()
        return other_key

    async def test_batch_get_owner_id_by_session_leaves_out_an_unknown_session(
        self,
        repository: SessionRepository,
        session_with_kernel: SessionTestData,
    ) -> None:
        unknown_id = SessionId(uuid.uuid4())

        owner_ids = await repository.batch_get_owner_id_by_session([
            session_with_kernel.session_id,
            unknown_id,
        ])

        assert owner_ids == {session_with_kernel.session_id: UserID(session_with_kernel.user_id)}

    async def test_resolve_session_id_by_name_and_user(
        self,
        repository: SessionRepository,
        session_with_kernel: SessionTestData,
    ) -> None:
        resolved = await repository.resolve_session_id("test-session", session_with_kernel.user_id)
        assert resolved == session_with_kernel.session_id

    async def test_resolve_session_id_not_found(
        self,
        repository: SessionRepository,
        session_with_kernel: SessionTestData,
    ) -> None:
        # Unknown name, and a name owned by a different user, both raise SessionNotFound.
        with pytest.raises(SessionNotFound):
            await repository.resolve_session_id("nonexistent", session_with_kernel.user_id)
        with pytest.raises(SessionNotFound):
            await repository.resolve_session_id("test-session", uuid.uuid4())

    async def test_resolve_session_id_ignores_terminal_namesake(
        self,
        repository: SessionRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        session_with_kernel: SessionTestData,
    ) -> None:
        """A terminal (TERMINATED) session sharing the name must not shadow the live one,
        even when created under a different access key of the same user."""
        other_key = await self._insert_other_keypair(db_with_cleanup, session_with_kernel)
        await self._insert_session(
            db_with_cleanup,
            session_with_kernel,
            name="test-session",
            access_key=other_key,
            status=SessionStatus.TERMINATED,
        )

        resolved = await repository.resolve_session_id("test-session", session_with_kernel.user_id)
        assert resolved == session_with_kernel.session_id

    async def test_resolve_session_id_returns_uuid_input_as_is(
        self,
        repository: SessionRepository,
        session_with_kernel: SessionTestData,
    ) -> None:
        """A UUID-shaped input is already a session id, so it is returned verbatim without
        a name lookup. This resolver only disambiguates name-vs-id for legacy callers, so an
        arbitrary UUID resolves to itself even when no such session exists."""
        some_id = uuid.uuid4()
        resolved = await repository.resolve_session_id(str(some_id), session_with_kernel.user_id)
        assert resolved == SessionId(some_id)

    async def test_rename_rejects_name_of_same_user_session_under_other_keypair(
        self,
        repository: SessionRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        session_with_kernel: SessionTestData,
    ) -> None:
        other_key = await self._insert_other_keypair(db_with_cleanup, session_with_kernel)
        await self._insert_session(
            db_with_cleanup,
            session_with_kernel,
            name="taken",
            access_key=other_key,
            status=SessionStatus.RUNNING,
        )

        with pytest.raises(SessionAlreadyExists):
            await repository.update_session_name(session_with_kernel.session_id, "taken")

    # =========================================================================
    # Tests - get_session_with_routing_minimal
    # =========================================================================

    async def test_routing_minimal_returns_info(
        self,
        repository: SessionRepository,
        session_with_kernel: SessionTestData,
    ) -> None:
        info = await repository.get_session_with_routing_minimal(
            SessionID(session_with_kernel.session_id)
        )
        assert info.session.id == session_with_kernel.session_id
        assert info.session.access_key == session_with_kernel.access_key
        assert info.main_kernel_id == session_with_kernel.kernel_id

    async def test_routing_minimal_not_found_for_unknown_id(
        self,
        repository: SessionRepository,
    ) -> None:
        with pytest.raises(SessionNotFound):
            await repository.get_session_with_routing_minimal(SessionID(uuid.uuid4()))

    async def test_routing_minimal_excludes_terminated(
        self,
        repository: SessionRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        session_with_kernel: SessionTestData,
    ) -> None:
        terminated_id = await self._insert_session(
            db_with_cleanup,
            session_with_kernel,
            name="terminated-session",
            access_key=session_with_kernel.access_key,
            status=SessionStatus.TERMINATED,
        )
        with pytest.raises(SessionNotFound):
            await repository.get_session_with_routing_minimal(SessionID(terminated_id))

    # =========================================================================
    # Tests - in-progress customized image commits
    # =========================================================================

    async def _start_commit(
        self, repository: SessionRepository, base: SessionTestData, limit: int
    ) -> uuid.UUID:
        commit_id = uuid.uuid4()
        await repository.start_customized_image_commit(
            UserID(base.user_id), SessionID(base.session_id), commit_id, limit
        )
        return commit_id

    @pytest.fixture
    async def registered_customized_image(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        session_with_kernel: SessionTestData,
    ) -> None:
        registry_name = "registry.example.com"
        async with db_with_cleanup.begin_session() as db_sess:
            registry = ContainerRegistryRow(
                id=ContainerRegistryID(uuid.uuid4()),
                url=f"https://{registry_name}",
                registry_name=registry_name,
                type=ContainerRegistryType.DOCKER,
                project="test",
            )
            db_sess.add(registry)
            await db_sess.flush()
            db_sess.add(
                ImageRow(
                    name=f"{registry_name}/test/python:latest-customized_1",
                    registry=registry_name,
                    registry_id=registry.id,
                    project="test",
                    image="python",
                    tag="latest-customized_1",
                    architecture="x86_64",
                    is_local=False,
                    type=ImageType.COMPUTE,
                    config_digest="sha256:test",
                    size_bytes=1024,
                    accelerators=None,
                    resources={},
                    labels={},
                    status=ImageStatus.ALIVE,
                    customized=True,
                    creator_id=UserID(session_with_kernel.user_id),
                )
            )

    async def test_start_counts_in_progress_commits(
        self,
        repository: SessionRepository,
        session_with_kernel: SessionTestData,
    ) -> None:
        await self._start_commit(repository, session_with_kernel, limit=2)
        await self._start_commit(repository, session_with_kernel, limit=2)

        with pytest.raises(QuotaExceeded):
            await self._start_commit(repository, session_with_kernel, limit=2)

    @pytest.mark.usefixtures("registered_customized_image")
    async def test_start_counts_registered_images_with_in_progress_commits(
        self,
        repository: SessionRepository,
        session_with_kernel: SessionTestData,
    ) -> None:
        await self._start_commit(repository, session_with_kernel, limit=2)

        with pytest.raises(QuotaExceeded) as exc_info:
            await self._start_commit(repository, session_with_kernel, limit=2)
        assert exc_info.value.extra_data == {"limit": 2, "current": 2}

    async def test_concurrent_starts_stay_within_limit(
        self,
        repository: SessionRepository,
        session_with_kernel: SessionTestData,
    ) -> None:
        results = await asyncio.gather(
            *(self._start_commit(repository, session_with_kernel, limit=2) for _ in range(5)),
            return_exceptions=True,
        )

        assert sum(isinstance(r, uuid.UUID) for r in results) == 2
        assert sum(isinstance(r, QuotaExceeded) for r in results) == 3

    async def test_finished_commit_leaves_the_quota(
        self,
        repository: SessionRepository,
        session_with_kernel: SessionTestData,
    ) -> None:
        commit_id = await self._start_commit(repository, session_with_kernel, limit=1)

        await repository.finish_customized_image_commit(
            SessionID(session_with_kernel.session_id), commit_id
        )

        await self._start_commit(repository, session_with_kernel, limit=1)

    async def test_start_ignores_commits_of_terminated_kernels(
        self,
        repository: SessionRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        session_with_kernel: SessionTestData,
    ) -> None:
        await self._start_commit(repository, session_with_kernel, limit=1)
        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa
                .update(KernelRow)
                .where(KernelRow.id == session_with_kernel.kernel_id)
                .values(status=KernelStatus.TERMINATED)
            )

        await self._start_commit(repository, session_with_kernel, limit=1)


class TestBatchLoadSessionAllocations:
    """Test that the session slot values are aggregated from the normalized
    resource_allocations table instead of the deprecated JSONB columns."""

    @pytest.fixture
    async def db_with_resource_tables(
        self, database_connection: ExtendedAsyncSAEngine
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(
            database_connection,
            [
                DomainRow,
                ResourceGroupRow,
                AgentRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                UserRow,
                ProjectRow,
                KeyPairRow,
                ContainerRegistryRow,
                ImageRow,
                SessionRow,
                KernelRow,
                ResourceSlotTypeRow,
                ResourceAllocationRow,
                SessionDesignatedAgentRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    async def session_with_allocations(
        self,
        db_with_resource_tables: ExtendedAsyncSAEngine,
        test_domain_id: DomainID,
        test_scaling_group_id: ResourceGroupID,
    ) -> SessionTestData:
        """Create a session with resource_allocations (but empty JSONB occupying_slots)."""
        domain_name = "test-domain"
        user_id = uuid.uuid4()
        group_id = uuid.uuid4()
        session_id = SessionId(uuid.uuid4())
        kernel_id = KernelId(uuid.uuid4())
        access_key = AccessKey("TESTKEY12345678")

        async with db_with_resource_tables.begin_session() as db_sess:
            domain = DomainRow(
                id=test_domain_id,
                name=domain_name,
                description="Test domain",
                is_active=True,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts={},
                allowed_docker_registries=[],
                integration_id=None,
            )
            db_sess.add(domain)

            resource_group = ResourceGroupRow(
                id=test_scaling_group_id,
                name="default",
                is_active=True,
                is_public=True,
                driver="static",
                driver_opts={},
                scheduler="fifo",
                scheduler_opts=ResourceGroupOpts(),
            )
            db_sess.add(resource_group)

            user_resource_policy = UserResourcePolicyRow(
                name="default-user-policy",
                max_vfolder_count=100,
                max_quota_scope_size=-1,
                max_session_count_per_model_session=10,
                max_customized_image_count=10,
            )
            db_sess.add(user_resource_policy)

            project_resource_policy = ProjectResourcePolicyRow(
                name="default-project-policy",
                max_vfolder_count=100,
                max_quota_scope_size=-1,
                max_network_count=10,
            )
            db_sess.add(project_resource_policy)

            keypair_resource_policy = KeyPairResourcePolicyRow(
                name="default-keypair-policy",
                default_for_unspecified=DefaultForUnspecified.UNLIMITED,
                total_resource_slots=ResourceSlot(),
                max_session_lifetime=0,
                max_concurrent_sessions=10,
                max_concurrent_sftp_sessions=5,
                max_containers_per_session=1,
                idle_timeout=3600,
            )
            db_sess.add(keypair_resource_policy)
            await db_sess.flush()

            user = UserRow(
                uuid=user_id,
                username="testuser",
                email="test@example.com",
                password=None,
                need_password_change=False,
                full_name="Test User",
                description="Test user",
                status=UserStatus.ACTIVE,
                status_info="",
                domain_name=domain_name,
                role=UserRole.USER,
                resource_policy=user_resource_policy.name,
                allowed_client_ip=None,
                totp_key=None,
                domain_id=test_domain_id,
            )
            db_sess.add(user)

            group = ProjectRow(
                id=group_id,
                name="test-group",
                description="Test group",
                is_active=True,
                domain_name=domain_name,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts={},
                resource_policy=project_resource_policy.name,
                type=ProjectType.GENERAL,
            )
            db_sess.add(group)
            await db_sess.flush()

            keypair = KeyPairRow(
                user=user_id,
                access_key=access_key,
                secret_key=SecretValue("test-secret-key"),
                is_active=True,
                is_admin=False,
                resource_policy=keypair_resource_policy.name,
                rate_limit=1000,
            )
            db_sess.add(keypair)
            await db_sess.flush()

            now = datetime.now(tzutc())
            # Session with EMPTY occupying_slots (simulating post-Phase 3 state)
            session = SessionRow(
                id=session_id,
                creation_id="test-creation-id",
                name="test-session",
                session_type=SessionTypes.INTERACTIVE,
                cluster_mode=ClusterMode.SINGLE_NODE,
                cluster_size=1,
                domain_id=test_domain_id,
                domain_name=domain_name,
                group_id=group_id,
                user_uuid=user_id,
                access_key=access_key,
                tag=None,
                status=SessionStatus.RUNNING,
                status_info=None,
                status_data=None,
                status_history={},
                result=SessionResult.UNDEFINED,
                created_at=now,
                terminated_at=None,
                starts_at=None,
                startup_command=None,
                callback_url=None,
                vfolder_mounts=[],
                environ=None,
                bootstrap_script=None,
                use_host_network=False,
                resource_group_id=test_scaling_group_id,
                scaling_group_name="default",
            )
            db_sess.add(session)
            await db_sess.flush()

            kernel = KernelRow(
                id=kernel_id,
                session_id=session_id,
                session_type=SessionTypes.INTERACTIVE,
                domain_name=domain_name,
                group_id=group_id,
                user_uuid=user_id,
                access_key=access_key,
                cluster_mode=ClusterMode.SINGLE_NODE.value,
                cluster_size=1,
                cluster_role="main",
                cluster_idx=0,
                local_rank=0,
                cluster_hostname="main",
                scaling_group="default",
                resource_group_id=test_scaling_group_id,
                image="cr.backend.ai/stable/python:latest",
                architecture="x86_64",
                registry="cr.backend.ai",
                agent=None,
                agent_addr=None,
                container_id=None,
                repl_in_port=2000,
                repl_out_port=2001,
                stdin_port=2002,
                stdout_port=2003,
                use_host_network=False,
                status=KernelStatus.RUNNING,
                status_info=None,
                status_data=None,
                status_history={},
                status_changed=now,
                result=SessionResult.UNDEFINED,
                created_at=now,
                terminated_at=None,
                starts_at=None,
                occupied_shares={},
                environ=None,
                vfolder_mounts=[],
                attached_devices={},
                resource_opts=None,
                preopen_ports=None,
                bootstrap_script=None,
                startup_command=None,
            )
            db_sess.add(kernel)
            await db_sess.flush()

            # Seed resource_slot_types (required FK for resource_allocations)
            for slot_name, slot_type in [("cpu", "count"), ("mem", "bytes")]:
                db_sess.add(ResourceSlotTypeRow(slot_name=slot_name, slot_type=slot_type))
            await db_sess.flush()

            # Create normalized resource_allocations (the source of truth)
            db_sess.add(
                ResourceAllocationRow(
                    kernel_id=kernel_id,
                    slot_name="cpu",
                    requested=Decimal("2.000000"),
                    used=Decimal("1.500000"),
                )
            )
            db_sess.add(
                ResourceAllocationRow(
                    kernel_id=kernel_id,
                    slot_name="mem",
                    requested=Decimal("2147483648"),
                    used=None,  # NULL used -> falls back to requested
                )
            )
            await db_sess.commit()

        return SessionTestData(
            domain_id=test_domain_id,
            domain_name=domain_name,
            resource_group_id=test_scaling_group_id,
            user_id=user_id,
            group_id=group_id,
            session_id=session_id,
            kernel_id=kernel_id,
            access_key=access_key,
        )

    async def test_used_slots_come_from_resource_allocations(
        self,
        db_with_resource_tables: ExtendedAsyncSAEngine,
        session_with_allocations: SessionTestData,
    ) -> None:
        """Verify the aggregate reads resource_allocations, not the JSONB column."""
        session_id = SessionId(session_with_allocations.session_id)
        async with db_with_resource_tables.begin_readonly_session() as db_sess:
            stmt = sa.select(SessionRow).where(SessionRow.id == session_id)
            session_row = await db_sess.scalar(stmt)
            assert session_row is not None

            aggregates = await batch_load_session_allocations(db_sess, [session_id])

        slots = aggregates[session_id].used
        assert len(slots) == 2
        # cpu: used=1.5 takes precedence over requested=2.0
        assert slots["cpu"] == Decimal("1.500000")
        # mem: used=NULL -> requested=2147483648
        assert slots["mem"] == Decimal("2147483648")

    async def test_empty_session_ids(
        self,
        db_with_resource_tables: ExtendedAsyncSAEngine,
    ) -> None:
        """Verify that an empty id list is handled gracefully."""
        async with db_with_resource_tables.begin_readonly_session() as db_sess:
            assert await batch_load_session_allocations(db_sess, []) == {}

    @pytest.fixture
    async def designated_agent_id(
        self,
        db_with_resource_tables: ExtendedAsyncSAEngine,
        session_with_allocations: SessionTestData,
    ) -> AgentId:
        """An agent the session designates."""
        agent_id = AgentId(f"i-{uuid.uuid4().hex[:12]}")
        agent_uuid = AgentUUID(uuid.uuid4())
        async with db_with_resource_tables.begin_session() as db_sess:
            db_sess.add(
                AgentRow(
                    id=agent_id,
                    uuid=agent_uuid,
                    status=AgentStatus.ALIVE,
                    region="local",
                    scaling_group="default",
                    resource_group_id=session_with_allocations.resource_group_id,
                    addr="127.0.0.1:6001",
                    version="1.0.0",
                    architecture="x86_64",
                )
            )
            await db_sess.flush()
            db_sess.add(
                SessionDesignatedAgentRow(
                    session_id=SessionID(session_with_allocations.session_id),
                    agent_uuid=agent_uuid,
                )
            )
        return agent_id

    async def test_the_designated_agents_come_back_by_agent_id(
        self,
        db_with_resource_tables: ExtendedAsyncSAEngine,
        session_with_allocations: SessionTestData,
        designated_agent_id: AgentId,
    ) -> None:
        repository = SessionRepository(
            db_with_resource_tables,
            V2DBOpsProvider(db_with_resource_tables),
            registry_db_source=ContainerRegistryDBSource(V2DBOpsProvider(db_with_resource_tables)),
        )
        session_id = SessionID(session_with_allocations.session_id)

        designated = await repository.bulk_get_designated_agent_ids_by_session([session_id])

        assert designated == {session_id: [designated_agent_id]}

    async def test_a_session_designating_no_agent_is_absent(
        self,
        db_with_resource_tables: ExtendedAsyncSAEngine,
        session_with_allocations: SessionTestData,
    ) -> None:
        repository = SessionRepository(
            db_with_resource_tables,
            V2DBOpsProvider(db_with_resource_tables),
            registry_db_source=ContainerRegistryDBSource(V2DBOpsProvider(db_with_resource_tables)),
        )

        designated = await repository.bulk_get_designated_agent_ids_by_session([
            SessionID(session_with_allocations.session_id)
        ])

        assert designated == {}

    async def test_repository_aggregate_returns_computed_slots(
        self,
        db_with_resource_tables: ExtendedAsyncSAEngine,
        session_with_allocations: SessionTestData,
    ) -> None:
        """Verify the repository aggregate returns values computed from
        resource_allocations, not the empty JSONB column."""
        repository = SessionRepository(
            db_with_resource_tables,
            V2DBOpsProvider(db_with_resource_tables),
            registry_db_source=ContainerRegistryDBSource(V2DBOpsProvider(db_with_resource_tables)),
        )
        session_id = SessionId(session_with_allocations.session_id)
        aggregates = await repository.batch_get_resource_allocation_by_session([session_id])

        slots = aggregates[session_id].used
        assert slots["cpu"] == Decimal("1.500000")
        assert slots["mem"] == Decimal("2147483648")


class TestGetTemplateInfoById:
    """Regression tests for get_template_info_by_id (BA-5623).

    Verifies that the SQLAlchemy Row -> dict conversion works correctly.
    The bug was: dict(row) raises TypeError; fix is dict(row._mapping).
    """

    @pytest.fixture
    async def db_with_cleanup(
        self, database_connection: ExtendedAsyncSAEngine
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(
            database_connection,
            [
                DomainRow,
                ResourceGroupRow,
                AgentRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                UserRow,
                ProjectRow,
                SessionTemplateRow,
                KeyPairRow,
                ContainerRegistryRow,
                ImageRow,
                SessionRow,
                KernelRow,
                ResourceSlotTypeRow,
                ResourceAllocationRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    def repository(self, db_with_cleanup: ExtendedAsyncSAEngine) -> SessionRepository:
        return SessionRepository(
            db_with_cleanup,
            V2DBOpsProvider(db_with_cleanup),
            registry_db_source=ContainerRegistryDBSource(V2DBOpsProvider(db_with_cleanup)),
        )

    @pytest.fixture
    async def active_template(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> tuple[uuid.UUID, str]:
        """Insert an active session_template. Returns (template_id, name)."""
        return await self._create_template(db_with_cleanup, is_active=True, name="test-template")

    @pytest.fixture
    async def inactive_template(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> tuple[uuid.UUID, str]:
        """Insert an inactive session_template. Returns (template_id, name)."""
        return await self._create_template(
            db_with_cleanup, is_active=False, name="inactive-template"
        )

    async def _create_template(
        self,
        db: ExtendedAsyncSAEngine,
        *,
        is_active: bool,
        name: str,
    ) -> tuple[uuid.UUID, str]:
        """Create prerequisite rows and insert a session_template.

        Returns (template_id, name).
        """
        domain_id = DomainID(uuid.uuid4())
        template_id = uuid.uuid4()
        domain_name = f"test-domain-{template_id.hex[:8]}"
        user_uuid = uuid.uuid4()
        policy_name = f"policy-{template_id.hex[:8]}"

        async with db.begin_session() as db_sess:
            db_sess.add(
                DomainRow(
                    id=domain_id,
                    name=domain_name,
                    description="Test domain",
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    allowed_docker_registries=[],
                    integration_id=None,
                )
            )
            await db_sess.flush()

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
                    username=f"user-{template_id.hex[:8]}",
                    email=f"user-{template_id.hex[:8]}@example.com",
                    password=PasswordInfo(
                        password="test",
                        algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
                        rounds=100_000,
                        salt_size=32,
                    ),
                    domain_id=domain_id,
                    need_password_change=False,
                    full_name="Test User",
                    description="",
                    status=UserStatus.ACTIVE,
                    status_info="active",
                    domain_name=domain_name,
                    role=UserRole.USER,
                    resource_policy=policy_name,
                )
            )
            await db_sess.flush()

            await db_sess.execute(
                sa.insert(SessionTemplateRow).values(
                    id=template_id,
                    is_active=is_active,
                    domain_name=domain_name,
                    group_id=None,
                    user_uuid=user_uuid,
                    type=TemplateType.TASK,
                    name=name,
                    template={
                        "api_version": "v1",
                        "kind": "taskTemplate",
                        "metadata": {"name": name},
                        "spec": {
                            "kernel": {
                                "image": "cr.backend.ai/stable/python:3.9-ubuntu20.04",
                                "architecture": "x86_64",
                            },
                        },
                    },
                )
            )
            await db_sess.commit()

        return template_id, name

    async def test_returns_dict_with_correct_keys(
        self,
        repository: SessionRepository,
        active_template: tuple[uuid.UUID, str],
    ) -> None:
        """BA-5623 regression: dict(row) must not raise TypeError."""
        template_id, name = active_template
        result = await repository.get_template_info_by_id(template_id)

        assert result is not None
        assert isinstance(result, dict)
        assert result["id"] == template_id
        assert result["name"] == name
        assert result["is_active"] is True
        assert result["type"] == TemplateType.TASK
        assert (
            result["template"]["spec"]["kernel"]["image"]
            == "cr.backend.ai/stable/python:3.9-ubuntu20.04"
        )

    async def test_returns_none_for_nonexistent_id(
        self,
        repository: SessionRepository,
    ) -> None:
        result = await repository.get_template_info_by_id(uuid.uuid4())
        assert result is None

    async def test_returns_none_for_inactive_template(
        self,
        repository: SessionRepository,
        inactive_template: tuple[uuid.UUID, str],
    ) -> None:
        """Inactive templates should not be returned."""
        template_id, _ = inactive_template
        result = await repository.get_template_info_by_id(template_id)
        assert result is None
