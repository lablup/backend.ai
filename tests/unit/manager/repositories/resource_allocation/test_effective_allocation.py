"""Tests for the effective resource allocation read against a real database."""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator
from dataclasses import dataclass
from decimal import Decimal

import pytest

from ai.backend.common.types import (
    AccessKey,
    AgentId,
    DefaultForUnspecified,
    ResourceSlot,
    SlotName,
    SlotTypes,
)
from ai.backend.manager.data.agent.types import AgentStatus
from ai.backend.manager.models.agent import AgentRow
from ai.backend.manager.models.container_registry import ContainerRegistryRow
from ai.backend.manager.models.deployment_auto_scaling_policy import DeploymentAutoScalingPolicyRow
from ai.backend.manager.models.deployment_policy import DeploymentPolicyRow
from ai.backend.manager.models.deployment_revision import DeploymentRevisionRow
from ai.backend.manager.models.deployment_revision_preset import DeploymentRevisionPresetRow
from ai.backend.manager.models.domain import DomainRow
from ai.backend.manager.models.endpoint import EndpointRow
from ai.backend.manager.models.group import GroupRow
from ai.backend.manager.models.image import ImageRow
from ai.backend.manager.models.kernel import KernelRow
from ai.backend.manager.models.keypair import KeyPairRow
from ai.backend.manager.models.rbac_models import RoleRow, UserRoleRow
from ai.backend.manager.models.replica_group import ReplicaGroupRow
from ai.backend.manager.models.resource_policy import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_slot import (
    AgentResourceRow,
    ResourceAllocationRow,
    ResourceSlotTypeRow,
)
from ai.backend.manager.models.routing import RoutingRow
from ai.backend.manager.models.runtime_variant import RuntimeVariantRow
from ai.backend.manager.models.scaling_group import ScalingGroupOpts, ScalingGroupRow
from ai.backend.manager.models.session import SessionRow
from ai.backend.manager.models.user import UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder import VFolderRow
from ai.backend.manager.repositories.resource_allocation.db_source.db_source import (
    ResourceAllocationDBSource,
)
from ai.backend.testutils.db import with_tables


@dataclass(frozen=True)
class _Scope:
    domain_name: str
    project_id: uuid.UUID
    resource_group_name: str


class TestGetEffectiveAllocation:
    @pytest.fixture
    async def db(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine, None]:
        async with with_tables(
            database_connection,
            [
                DomainRow,
                ScalingGroupRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                RoleRow,
                UserRoleRow,
                UserRow,
                KeyPairRow,
                GroupRow,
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
                ResourceSlotTypeRow,
                AgentResourceRow,
                ResourceAllocationRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    async def scope(self, db: ExtendedAsyncSAEngine) -> _Scope:
        """A domain and a project without a resource limit, and a resource group."""
        suffix = uuid.uuid4().hex[:8]
        scope = _Scope(
            domain_name=f"domain-{suffix}",
            project_id=uuid.uuid4(),
            resource_group_name=f"rg-{suffix}",
        )
        policy_name = f"policy-{suffix}"
        async with db.begin_session() as db_sess:
            for rank, slot_name in enumerate(("cpu", "cuda.device")):
                db_sess.add(ResourceSlotTypeRow(slot_name=slot_name, slot_type="count", rank=rank))
            db_sess.add(DomainRow(name=scope.domain_name, total_resource_slots=ResourceSlot()))
            db_sess.add(
                ProjectResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_network_count=10,
                )
            )
            db_sess.add(
                ScalingGroupRow(
                    name=scope.resource_group_name,
                    driver="static",
                    scheduler="fifo",
                    scheduler_opts=ScalingGroupOpts(),
                    driver_opts={},
                    is_active=True,
                )
            )
            await db_sess.flush()
            db_sess.add(
                GroupRow(
                    id=scope.project_id,
                    name=f"project-{suffix}",
                    domain_name=scope.domain_name,
                    total_resource_slots=ResourceSlot(),
                    resource_policy=policy_name,
                )
            )
        return scope

    @pytest.fixture
    async def agent_with_only_cpu(self, db: ExtendedAsyncSAEngine, scope: _Scope) -> None:
        """One alive agent in the resource group that provides cpu 6 and no other slot."""
        agent_id = AgentId(f"agent-{uuid.uuid4().hex[:8]}")
        async with db.begin_session() as db_sess:
            db_sess.add(
                AgentRow(
                    id=agent_id,
                    status=AgentStatus.ALIVE,
                    region="local",
                    scaling_group=scope.resource_group_name,
                    available_slots=ResourceSlot({"cpu": Decimal("6")}),
                    occupied_slots=ResourceSlot(),
                    addr="127.0.0.1:6001",
                    version="1.0.0",
                    architecture="x86_64",
                )
            )
            await db_sess.flush()
            db_sess.add(AgentResourceRow(agent_id=agent_id, slot_name="cpu", capacity=Decimal("6")))

    async def test_slot_missing_from_resource_group_is_not_assignable(
        self,
        db: ExtendedAsyncSAEngine,
        scope: _Scope,
        agent_with_only_cpu: None,
    ) -> None:
        allocation = await ResourceAllocationDBSource(db).get_effective_allocation(
            access_key=AccessKey("test-access-key"),
            user_id=uuid.uuid4(),
            project_id=scope.project_id,
            domain_name=scope.domain_name,
            resource_policy={
                "total_resource_slots": ResourceSlot({"cpu": "10", "cuda.device": "4"}),
                "default_for_unspecified": DefaultForUnspecified.UNLIMITED,
            },
            rg_name=scope.resource_group_name,
            known_slot_types={
                SlotName("cpu"): SlotTypes.COUNT,
                SlotName("cuda.device"): SlotTypes.COUNT,
            },
            group_resource_visibility=False,
            hide_agents=False,
            is_admin=False,
        )

        assignable = {sq.slot_name: sq.quantity for sq in allocation.assignable}
        assert assignable == {"cpu": Decimal("6"), "cuda.device": Decimal("0")}
