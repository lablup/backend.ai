from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.dto.manager.v2.common import ResourceSlotInfo
from ai.backend.common.dto.manager.v2.kernel.response import (
    KernelClusterInfoGQLDTO,
    KernelLifecycleInfoGQLDTO,
    KernelNetworkInfoGQLDTO,
    KernelNode,
    KernelResourceInfoGQLDTO,
    KernelSessionInfoGQLDTO,
    KernelUserInfoGQLDTO,
    ResourceAllocationGQLDTO,
)
from ai.backend.common.dto.manager.v2.resource_slot.response import (
    AdminSearchResourceAllocationsPayload,
)
from ai.backend.manager.api.gql.base import UUIDFilter
from ai.backend.manager.api.gql.kernel.types import KernelV2GQL
from ai.backend.manager.api.gql.resource_slot.types import KernelResourceAllocationFilterGQL


class TestKernelV2ResourceAllocations:
    @pytest.fixture
    def kernel_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def allocation_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def kernel(self, kernel_id: uuid.UUID) -> KernelV2GQL:
        return KernelV2GQL.from_pydantic(
            KernelNode(
                id=kernel_id,
                field_id=kernel_id,
                session_info=KernelSessionInfoGQLDTO(
                    session_id=uuid.uuid4(), session_type="interactive"
                ),
                user_info=KernelUserInfoGQLDTO(),
                network=KernelNetworkInfoGQLDTO(),
                cluster=KernelClusterInfoGQLDTO(
                    cluster_role="main",
                    cluster_idx=1,
                    local_rank=0,
                    cluster_hostname="main1",
                ),
                resource=KernelResourceInfoGQLDTO(
                    allocation=ResourceAllocationGQLDTO(requested=ResourceSlotInfo(entries=[])),
                    shares=ResourceSlotInfo(entries=[]),
                ),
                lifecycle=KernelLifecycleInfoGQLDTO(status="RUNNING", result="undefined"),
            )
        )

    @pytest.fixture
    def info(self) -> MagicMock:
        info = MagicMock()
        info.context.adapters.resource_slot.search_allocations = AsyncMock(
            return_value=AdminSearchResourceAllocationsPayload(
                items=[], total_count=0, has_next_page=False, has_previous_page=False
            )
        )
        return info

    async def test_the_field_id_filter_is_searched_beside_the_kernel_id(
        self,
        kernel: KernelV2GQL,
        kernel_id: uuid.UUID,
        allocation_id: uuid.UUID,
        info: MagicMock,
    ) -> None:
        await kernel.resource_allocations(
            info=info,
            filter=KernelResourceAllocationFilterGQL(field_id=UUIDFilter(equals=allocation_id)),
        )

        searched = info.context.adapters.resource_slot.search_allocations.await_args.args[0].filter
        assert searched.field_id.equals == allocation_id
        assert searched.kernel_id.equals == kernel_id
