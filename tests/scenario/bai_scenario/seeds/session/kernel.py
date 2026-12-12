"""Write specs for a kernel group of a session, and a kernel under it with what it asked for in each slot."""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass
from datetime import UTC, datetime
from decimal import Decimal
from typing import override

from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.resource_slot import ResourceSlotName
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.types import ResourceSlotEntry
from ai.backend.manager.data.image.types import ImageData
from ai.backend.manager.data.kernel.types import KernelInfo
from ai.backend.manager.data.kernel_group.types import KernelGroupData
from ai.backend.manager.data.session.creation import ImageInfo
from ai.backend.manager.data.session.options import (
    KernelExecutionSpec,
    KernelGroup,
    KernelResourceConfig,
)
from ai.backend.manager.data.session.spec import KernelSpec
from ai.backend.manager.data.session.types import SessionEntityData
from ai.backend.manager.models.kernel.creators import KernelCreator
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.kernel_group.creators import KernelGroupCreator
from ai.backend.manager.models.resource_slot.creators import KernelResourceAllocationCreator
from ai.backend.testutils.scenario_steps import Says
from bai_scenario.seeds.seeder import TestSeedFieldCreator, TestSeedFieldWithNestedRows
from bai_scenario.seeds.session.session import session_spec


def _execution_spec(
    image: ImageData, slots: tuple[tuple[str, Decimal], ...]
) -> KernelExecutionSpec:
    return KernelExecutionSpec(
        resource_input=KernelResourceConfig(
            image_id=ImageID(image.id),
            resources=[
                ResourceSlotEntry(resource_type=ResourceSlotName(name), quantity=str(amount))
                for name, amount in slots
            ],
        )
    )


@dataclass(frozen=True)
class TestSeedMainKernelGroupOf(TestSeedFieldCreator[SessionEntityData, KernelGroupData]):
    """The main role of the session, asking for the given amount in each slot.

    The image is a value an earlier row answered.
    """

    image: ImageData
    slots: tuple[tuple[str, Decimal], ...]

    @override
    def kind(self) -> str:
        return Says("main 커널 그룹 하나를 갖습니다", english="has one main kernel group")

    @override
    def owner_id(self, owner: SessionEntityData) -> SessionID:
        return SessionID(owner.id)

    @override
    def seed(self) -> KernelGroupCreator:
        return KernelGroupCreator(
            group=KernelGroup(
                role="main",
                replica_count=1,
                execution_spec=_execution_spec(self.image, self.slots),
            )
        )


@dataclass(frozen=True)
class _SeedKernelCreator(KernelCreator):
    """A kernel as enqueued, or with its container when ``container_id`` is set. The manager
    records the container through the scheduler repository when the agent reports it, not a
    write spec."""

    container_id: str | None = None

    @override
    def build_row(self, owner_id: SessionID) -> KernelRow:
        row = super().build_row(owner_id)
        row.container_id = self.container_id
        return row


@dataclass(frozen=True)
class TestSeedKernelOf(TestSeedFieldWithNestedRows[SessionEntityData, KernelInfo]):
    """The main kernel of the session, with what it asked for in each slot written under it.

    The session, its group and the image are values earlier rows answered. The kernel
    waits as enqueued, so what it asked for is recorded but nothing is held on an agent yet.
    """

    session: SessionEntityData
    group: KernelGroupData
    image: ImageData
    slots: tuple[tuple[str, Decimal], ...]
    container_id: str | None = None

    @override
    def kind(self) -> str:
        asked = ", ".join(f"{name} {amount}" for name, amount in self.slots)
        if self.container_id is not None:
            return Says(
                f"요구량이 {asked}이고 컨테이너가 있는 커널 하나를 갖습니다",
                english=f"has one kernel asking for {asked}, with its container",
            )
        return Says(
            f"요구량이 {asked}인 커널 하나를 갖습니다",
            english=f"has one kernel asking for {asked}",
        )

    @override
    def owner_id(self, owner: SessionEntityData) -> SessionID:
        return SessionID(owner.id)

    @override
    def field(self) -> KernelCreator:
        if (
            self.session.name is None
            or self.session.access_key is None
            or self.session.user_uuid is None
        ):
            raise LookupError("the session was laid without a name, an access key or an owner")
        kernel_spec = KernelSpec(
            cluster_role="main",
            cluster_idx=1,
            cluster_hostname="main1",
            local_rank=0,
            execution_spec=_execution_spec(self.image, self.slots),
        )
        return _SeedKernelCreator(
            spec=session_spec(
                session_id=SessionID(self.session.id),
                name=self.session.name,
                access_key=self.session.access_key,
                user_uuid=self.session.user_uuid,
                domain_id=self.session.domain_id,
                domain_name=self.session.domain_name,
                project_id=self.session.group_id,
                resource_group_id=self.session.resource_group_id,
                resource_group_name=self.session.resource_group_name,
                kernel_specs=(kernel_spec,),
            ),
            kernel_spec=kernel_spec,
            image_info=ImageInfo(
                id=self.image.id,
                canonical=str(self.image.name),
                architecture=self.image.architecture,
                registry=self.image.registry,
                labels={},
                resource_spec={},
            ),
            enqueue_time=datetime.now(UTC),
            kernel_group_id=self.group.id,
            container_id=self.container_id,
        )

    @override
    def nested(self) -> Sequence[KernelResourceAllocationCreator]:
        return [
            KernelResourceAllocationCreator(slot_name=name, requested=amount)
            for name, amount in self.slots
        ]
