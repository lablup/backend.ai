from __future__ import annotations

import secrets
import uuid
from collections.abc import AsyncIterator
from dataclasses import dataclass
from datetime import datetime
from typing import Any
from unittest.mock import AsyncMock, MagicMock

import pytest
import sqlalchemy as sa
from dateutil.tz import tzutc
from sqlalchemy.ext.asyncio.engine import AsyncEngine as SAEngine

from ai.backend.common.bgtask.bgtask import BackgroundTaskManager
from ai.backend.common.data.entity.agent import AgentEntityType
from ai.backend.common.data.entity.domain import DomainEntityType
from ai.backend.common.data.entity.kernel import KernelFieldType
from ai.backend.common.data.entity.project import ProjectEntityType
from ai.backend.common.data.entity.resource_group import (
    ResourceGroupEntityType,
    ResourceGroupID,
    ResourceGroupName,
)
from ai.backend.common.data.entity.resource_preset import ResourcePresetEntityType
from ai.backend.common.data.entity.session import SessionEntityType, SessionID
from ai.backend.common.data.entity.user import UserEntityType
from ai.backend.common.data.entity.vfolder import VFolderEntityType
from ai.backend.common.plugin.monitor import ErrorPluginContext
from ai.backend.common.types import AgentId, ResourceSlot, SessionTypes
from ai.backend.manager.actions.registry.registry import ProcessorRegistry
from ai.backend.manager.actions.registry.types import (
    Concern,
    ConcernMeta,
    FieldGroupMeta,
    GroupMeta,
)

# Statically imported so that Pants includes these modules in the test PEX.
# build_root_app() loads them at runtime via importlib.import_module(),
# which Pants cannot trace statically.
from ai.backend.manager.api.rest.routing import RouteRegistry
from ai.backend.manager.api.rest.session.handler import SessionHandler
from ai.backend.manager.api.rest.session.registry import register_session_routes
from ai.backend.manager.api.rest.types import RouteDeps
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.data.kernel.types import KernelInfo, KernelStatus
from ai.backend.manager.data.session.types import SessionStatus
from ai.backend.manager.models.agent import AgentRow
from ai.backend.manager.models.domain.row import domains
from ai.backend.manager.models.kernel import kernels
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.session import SessionRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.registry import AgentRegistry
from ai.backend.manager.repositories.container_registry.db_source import ContainerRegistryDBSource
from ai.backend.manager.repositories.ops.v2.provider import V2DBOpsProvider
from ai.backend.manager.repositories.session.repository import SessionRepository
from ai.backend.manager.services.agent.processors import AgentProcessors
from ai.backend.manager.services.auth.processors import AuthProcessors
from ai.backend.manager.services.project.processors import ProjectProcessors
from ai.backend.manager.services.session.actions.lookup_bulk_kernel_owner import (
    LookupBulkKernelOwnerAction,
)
from ai.backend.manager.services.session.actions.lookup_kernel_field_owner import (
    LookupKernelFieldOwnerAction,
)
from ai.backend.manager.services.session.processors import SessionProcessors
from ai.backend.manager.services.session.resource_allocation.processors import (
    ResourceAllocationProcessors,
)
from ai.backend.manager.services.session.service import SessionService, SessionServiceArgs
from ai.backend.manager.services.user.processors import UserProcessors
from ai.backend.manager.services.vfolder.processors.vfolder import VFolderProcessors
from ai.backend.testutils.fixtures import DomainFixtureData


@dataclass
class KeypairFixtureData:
    access_key: str
    secret_key: str


@dataclass
class UserFixtureData:
    user_uuid: uuid.UUID
    keypair: KeypairFixtureData


@dataclass
class SessionSeedData:
    session_id: SessionID
    session_name: str
    kernel_id: uuid.UUID
    access_key: str
    domain_name: str
    user_uuid: uuid.UUID | None = None


@pytest.fixture()
def scheduling_controller_mock() -> AsyncMock:
    """Mock SchedulingController exposed as a fixture for test-level configuration."""
    return AsyncMock()


@pytest.fixture()
def session_repository(
    database_engine: ExtendedAsyncSAEngine,
) -> SessionRepository:
    """Real ``SessionRepository`` exposed as a fixture so individual tests can
    override or stub specific methods (e.g., ``resolve_image``) without
    monkey-patching the class globally."""
    return SessionRepository(
        database_engine,
        V2DBOpsProvider(database_engine),
        registry_db_source=ContainerRegistryDBSource(V2DBOpsProvider(database_engine)),
    )


@pytest.fixture()
async def session_processors(
    session_repository: SessionRepository,
    agent_registry: AsyncMock,
    background_task_manager: BackgroundTaskManager,
    error_monitor: ErrorPluginContext,
    appproxy_client_pool: AsyncMock,
    scheduling_controller_mock: AsyncMock,
    processor_registry: ProcessorRegistry[Any],
) -> SessionProcessors:
    """Real SessionProcessors with real SessionService and SessionRepository."""
    args = SessionServiceArgs(
        agent_registry=agent_registry,
        event_fetcher=AsyncMock(),
        background_task_manager=background_task_manager,
        event_hub=AsyncMock(),
        error_monitor=error_monitor,
        idle_checker_host=AsyncMock(),
        session_repository=session_repository,
        scheduler_repository=AsyncMock(),
        scheduling_controller=scheduling_controller_mock,
        appproxy_client_pool=appproxy_client_pool,
        user_repository=AsyncMock(),
    )
    service = SessionService(args)
    groups = processor_registry.concern(ConcernMeta(Concern.RESOURCE_GROUP))
    return SessionProcessors(
        processor_registry.group(GroupMeta(SessionEntityType())),
        groups.group(GroupMeta(ResourceGroupEntityType())),
        processor_registry.group(GroupMeta(SessionEntityType())).field_group(
            FieldGroupMeta(KernelFieldType()),
            KernelInfo,
            LookupKernelFieldOwnerAction,
            LookupBulkKernelOwnerAction,
        ),
        ResourceAllocationProcessors(
            groups.group(GroupMeta(UserEntityType())),
            groups.group(GroupMeta(ProjectEntityType())),
            groups.group(GroupMeta(DomainEntityType())),
            groups.group(GroupMeta(ResourceGroupEntityType())),
            groups.group(GroupMeta(SessionEntityType())),
            groups.group(GroupMeta(ResourcePresetEntityType())),
            AsyncMock(),
        ),
        service,
    )


@pytest.fixture()
def agent_processors_mock(processor_registry: ProcessorRegistry[Any]) -> AgentProcessors:
    """AgentProcessors with a mocked AgentService."""
    return AgentProcessors(
        processor_registry.group(GroupMeta(AgentEntityType())),
        AsyncMock(),
    )


@pytest.fixture()
def vfolder_processors_mock(processor_registry: ProcessorRegistry[Any]) -> VFolderProcessors:
    """VFolderProcessors with a mocked VFolderService."""
    return VFolderProcessors(processor_registry.group(GroupMeta(VFolderEntityType())), AsyncMock())


@pytest.fixture()
def server_module_registries(
    route_deps: RouteDeps,
    config_provider: ManagerConfigProvider,
    auth_processors: AuthProcessors,
    session_processors: SessionProcessors,
    agent_processors_mock: AgentProcessors,
    vfolder_processors_mock: VFolderProcessors,
    processor_registry: ProcessorRegistry[Any],
) -> list[RouteRegistry]:
    """Load only the modules required for session component tests."""
    return [
        register_session_routes(
            SessionHandler(
                project=ProjectProcessors(
                    processor_registry.group(GroupMeta(ProjectEntityType())), AsyncMock()
                ),
                user=UserProcessors(
                    processor_registry.group(GroupMeta(UserEntityType())),
                    AsyncMock(),
                ),
                auth=auth_processors,
                session=session_processors,
                agent=agent_processors_mock,
                vfolder=vfolder_processors_mock,
                config_provider=config_provider,
            ),
            route_deps,
        ),
    ]


@pytest.fixture()
async def agent_fixture(
    db_engine: SAEngine,
    resource_group_name: ResourceGroupName,
    resource_group_id: ResourceGroupID,
) -> AsyncIterator[AgentId]:
    """Insert a test agent record and yield its ID."""
    agent_id = AgentId(f"i-test-agent-{secrets.token_hex(4)}")
    async with db_engine.begin() as conn:
        await conn.execute(
            sa.insert(AgentRow).values(
                id=agent_id,
                region="local",
                scaling_group=resource_group_name,
                resource_group_id=resource_group_id,
                addr="127.0.0.1:6001",
                version="test",
                architecture="x86_64",
            )
        )
    yield agent_id
    async with db_engine.begin() as conn:
        await conn.execute(sa.delete(AgentRow).where(AgentRow.id == agent_id))


@pytest.fixture()
async def session_seed(
    db_engine: SAEngine,
    domain_fixture: DomainFixtureData,
    group_fixture: uuid.UUID,
    admin_user_fixture: UserFixtureData,
    resource_group_name: ResourceGroupName,
    resource_group_id: ResourceGroupID,
    agent_fixture: AgentId,
) -> AsyncIterator[SessionSeedData]:
    """Seed a RUNNING session + kernel directly in the database.

    Since session creation requires a live agent (agent RPC for resource
    allocation and container creation), we bypass the API and insert rows
    directly. This allows testing read/update/error operations through
    the SDK v2 SessionClient.
    """
    unique = secrets.token_hex(4)
    session_id = SessionID(uuid.uuid4())
    session_name = f"test-session-{unique}"
    kernel_id = uuid.uuid4()
    now = datetime.now(tzutc())

    status_history: dict[str, Any] = {
        SessionStatus.PENDING.name: now.isoformat(),
        SessionStatus.RUNNING.name: now.isoformat(),
    }

    async with db_engine.begin() as conn:
        await conn.execute(
            sa.insert(SessionRow.__table__).values(
                id=session_id,
                creation_id=f"cid-{unique}",
                name=session_name,
                session_type=SessionTypes.INTERACTIVE,
                cluster_size=1,
                cluster_mode="single-node",
                domain_name=domain_fixture.domain_name,
                domain_id=domain_fixture.domain_id,
                group_id=group_fixture,
                user_uuid=admin_user_fixture.user_uuid,
                access_key=admin_user_fixture.keypair.access_key,
                scaling_group_name=resource_group_name,
                resource_group_id=resource_group_id,
                status=SessionStatus.RUNNING,
                status_info="",
                status_history=status_history,
                created_at=now,
            )
        )
        await conn.execute(
            sa.insert(kernels).values(
                id=kernel_id,
                session_id=session_id,
                session_creation_id=f"cid-{unique}",
                session_name=session_name,
                session_type=SessionTypes.INTERACTIVE,
                cluster_role="main",
                cluster_idx=0,
                cluster_hostname="main0",
                cluster_mode="single-node",
                cluster_size=1,
                domain_name=domain_fixture.domain_name,
                group_id=group_fixture,
                user_uuid=admin_user_fixture.user_uuid,
                access_key=admin_user_fixture.keypair.access_key,
                scaling_group=resource_group_name,
                resource_group_id=resource_group_id,
                agent=agent_fixture,
                container_id=f"container-{unique}",
                status=KernelStatus.RUNNING,
                status_info="",
                repl_in_port=0,
                repl_out_port=0,
                stdin_port=0,
                stdout_port=0,
                created_at=now,
            )
        )

    yield SessionSeedData(
        session_id=session_id,
        session_name=session_name,
        kernel_id=kernel_id,
        access_key=admin_user_fixture.keypair.access_key,
        domain_name=domain_fixture.domain_name,
        user_uuid=admin_user_fixture.user_uuid,
    )

    async with db_engine.begin() as conn:
        await conn.execute(kernels.delete().where(kernels.c.session_id == session_id))
        await conn.execute(
            SessionRow.__table__.delete().where(SessionRow.__table__.c.id == session_id)
        )


@pytest.fixture()
async def terminated_session_seed(
    db_engine: SAEngine,
    domain_fixture: DomainFixtureData,
    group_fixture: uuid.UUID,
    admin_user_fixture: UserFixtureData,
    resource_group_name: ResourceGroupName,
    resource_group_id: ResourceGroupID,
) -> AsyncIterator[SessionSeedData]:
    """Seed a TERMINATED session with container_log in the kernel.

    Used for testing get_container_logs which reads logs from the database
    for terminated sessions (no agent RPC needed).
    """
    unique = secrets.token_hex(4)
    session_id = SessionID(uuid.uuid4())
    session_name = f"test-terminated-{unique}"
    kernel_id = uuid.uuid4()
    now = datetime.now(tzutc())

    status_history: dict[str, Any] = {
        SessionStatus.PENDING.name: now.isoformat(),
        SessionStatus.RUNNING.name: now.isoformat(),
        SessionStatus.TERMINATED.name: now.isoformat(),
    }

    async with db_engine.begin() as conn:
        await conn.execute(
            sa.insert(SessionRow.__table__).values(
                id=session_id,
                creation_id=f"cid-{unique}",
                name=session_name,
                session_type=SessionTypes.INTERACTIVE,
                cluster_size=1,
                cluster_mode="single-node",
                domain_name=domain_fixture.domain_name,
                domain_id=domain_fixture.domain_id,
                group_id=group_fixture,
                user_uuid=admin_user_fixture.user_uuid,
                access_key=admin_user_fixture.keypair.access_key,
                scaling_group_name=resource_group_name,
                resource_group_id=resource_group_id,
                status=SessionStatus.TERMINATED,
                status_info="user-requested",
                status_history=status_history,
                created_at=now,
                terminated_at=now,
            )
        )
        await conn.execute(
            sa.insert(kernels).values(
                id=kernel_id,
                session_id=session_id,
                session_creation_id=f"cid-{unique}",
                session_name=session_name,
                session_type=SessionTypes.INTERACTIVE,
                cluster_role="main",
                cluster_idx=0,
                cluster_hostname="main0",
                cluster_mode="single-node",
                cluster_size=1,
                domain_name=domain_fixture.domain_name,
                group_id=group_fixture,
                user_uuid=admin_user_fixture.user_uuid,
                access_key=admin_user_fixture.keypair.access_key,
                scaling_group=resource_group_name,
                resource_group_id=resource_group_id,
                status=KernelStatus.TERMINATED,
                status_info="user-requested",
                repl_in_port=0,
                repl_out_port=0,
                stdin_port=0,
                stdout_port=0,
                created_at=now,
                terminated_at=now,
                container_log=b"Hello from terminated container\n",
            )
        )

    yield SessionSeedData(
        session_id=session_id,
        session_name=session_name,
        kernel_id=kernel_id,
        access_key=admin_user_fixture.keypair.access_key,
        domain_name=domain_fixture.domain_name,
        user_uuid=admin_user_fixture.user_uuid,
    )

    async with db_engine.begin() as conn:
        await conn.execute(kernels.delete().where(kernels.c.session_id == session_id))
        await conn.execute(
            SessionRow.__table__.delete().where(SessionRow.__table__.c.id == session_id)
        )


@pytest.fixture()
async def user_session_seed(
    db_engine: SAEngine,
    domain_fixture: DomainFixtureData,
    group_fixture: uuid.UUID,
    regular_user_fixture: UserFixtureData,
    resource_group_name: ResourceGroupName,
    resource_group_id: ResourceGroupID,
) -> AsyncIterator[SessionSeedData]:
    """Seed a RUNNING session owned by the regular user."""
    unique = secrets.token_hex(4)
    session_id = SessionID(uuid.uuid4())
    session_name = f"test-user-session-{unique}"
    kernel_id = uuid.uuid4()
    now = datetime.now(tzutc())

    status_history: dict[str, Any] = {
        SessionStatus.PENDING.name: now.isoformat(),
        SessionStatus.RUNNING.name: now.isoformat(),
    }

    async with db_engine.begin() as conn:
        await conn.execute(
            sa.insert(SessionRow.__table__).values(
                id=session_id,
                creation_id=f"cid-{unique}",
                name=session_name,
                session_type=SessionTypes.INTERACTIVE,
                cluster_size=1,
                cluster_mode="single-node",
                domain_name=domain_fixture.domain_name,
                domain_id=domain_fixture.domain_id,
                group_id=group_fixture,
                user_uuid=regular_user_fixture.user_uuid,
                access_key=regular_user_fixture.keypair.access_key,
                scaling_group_name=resource_group_name,
                resource_group_id=resource_group_id,
                status=SessionStatus.RUNNING,
                status_info="",
                status_history=status_history,
                created_at=now,
            )
        )
        await conn.execute(
            sa.insert(kernels).values(
                id=kernel_id,
                session_id=session_id,
                session_creation_id=f"cid-{unique}",
                session_name=session_name,
                session_type=SessionTypes.INTERACTIVE,
                cluster_role="main",
                cluster_idx=0,
                cluster_hostname="main0",
                cluster_mode="single-node",
                cluster_size=1,
                domain_name=domain_fixture.domain_name,
                group_id=group_fixture,
                user_uuid=regular_user_fixture.user_uuid,
                access_key=regular_user_fixture.keypair.access_key,
                scaling_group=resource_group_name,
                resource_group_id=resource_group_id,
                status=KernelStatus.RUNNING,
                status_info="",
                repl_in_port=0,
                repl_out_port=0,
                stdin_port=0,
                stdout_port=0,
                created_at=now,
            )
        )

    yield SessionSeedData(
        session_id=session_id,
        session_name=session_name,
        kernel_id=kernel_id,
        access_key=regular_user_fixture.keypair.access_key,
        domain_name=domain_fixture.domain_name,
        user_uuid=regular_user_fixture.user_uuid,
    )

    async with db_engine.begin() as conn:
        await conn.execute(kernels.delete().where(kernels.c.session_id == session_id))
        await conn.execute(
            SessionRow.__table__.delete().where(SessionRow.__table__.c.id == session_id)
        )


@dataclass(frozen=True)
class OtherDomainProject:
    domain_name: str
    project_id: uuid.UUID
    project_name: str


@pytest.fixture()
async def other_domain_project(
    db_engine: SAEngine,
    resource_policy_fixture: str,
) -> AsyncIterator[OtherDomainProject]:
    """A project of a domain no test user belongs to."""
    domain_name = f"other-domain-{secrets.token_hex(6)}"
    project = OtherDomainProject(
        domain_name=domain_name,
        project_id=uuid.uuid4(),
        project_name=f"other-project-{secrets.token_hex(6)}",
    )
    async with db_engine.begin() as conn:
        await conn.execute(
            sa.insert(domains).values(
                name=domain_name,
                is_active=True,
                total_resource_slots=ResourceSlot(),
            )
        )
        await conn.execute(
            sa.insert(ProjectRow.__table__).values(
                id=project.project_id,
                name=project.project_name,
                is_active=True,
                domain_name=domain_name,
                resource_policy=resource_policy_fixture,
            )
        )
    yield project
    async with db_engine.begin() as conn:
        await conn.execute(
            ProjectRow.__table__.delete().where(ProjectRow.__table__.c.id == project.project_id)
        )
        await conn.execute(domains.delete().where(domains.c.name == domain_name))


@pytest.fixture()
def mock_create_session(
    agent_registry: AgentRegistry, session_repository: SessionRepository
) -> AsyncMock:
    """The agent registry accepts the session, and the image lookup is stubbed."""
    image_row = MagicMock()
    image_row.id = uuid.uuid4()
    session_repository.resolve_image = AsyncMock(return_value=image_row)  # type: ignore[method-assign]
    mock = AsyncMock(
        return_value={
            "sessionId": "00000000-0000-0000-0000-000000000001",
            "sessionName": "project-session",
            "status": "PENDING",
            "service_ports": [],
            "servicePorts": [],
            "created": True,
        }
    )
    agent_registry.create_session = mock  # type: ignore[method-assign]
    return mock
