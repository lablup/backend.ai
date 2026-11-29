from __future__ import annotations

import asyncio
import uuid
from collections.abc import Sequence
from unittest.mock import MagicMock

import pytest
from strawberry.dataloader import DataLoader

from ai.backend.common.data.entity.agent import AgentUUID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.manager.api.gql.data_loader.data_loaders import DataLoaders
from ai.backend.manager.errors.permission import NotEnoughPermission


class TestEntityNodeLoader:
    @pytest.fixture
    def domain_ids(self) -> list[DomainID]:
        return [DomainID(uuid.uuid4()) for _ in range(3)]

    @pytest.fixture
    def agent_id(self) -> AgentUUID:
        return AgentUUID(uuid.uuid4())

    @pytest.fixture
    def domain_batches(self) -> list[list[DomainID]]:
        return []

    @pytest.fixture
    def nodes(self, domain_ids: list[DomainID], agent_id: AgentUUID) -> dict[uuid.UUID, MagicMock]:
        return {i: MagicMock() for i in [*domain_ids, agent_id]}

    @pytest.fixture
    def loaders(
        self,
        domain_ids: list[DomainID],
        domain_batches: list[list[DomainID]],
        nodes: dict[uuid.UUID, MagicMock],
    ) -> DataLoaders:
        async def load_domains(ids: Sequence[DomainID]) -> list[object]:
            domain_batches.append(list(ids))
            return [NotEnoughPermission() if i == domain_ids[1] else nodes[i] for i in ids]

        async def load_agents(ids: Sequence[AgentUUID]) -> list[object]:
            return [nodes[i] for i in ids]

        loaders = DataLoaders(MagicMock())
        loaders.__dict__["domain_by_id_loader"] = DataLoader(load_fn=load_domains)
        loaders.__dict__["agent_by_uuid_loader"] = DataLoader(load_fn=load_agents)
        return loaders

    async def test_a_denied_id_errors_only_its_own_result(
        self,
        loaders: DataLoaders,
        domain_ids: list[DomainID],
        agent_id: AgentUUID,
        nodes: dict[uuid.UUID, MagicMock],
    ) -> None:
        loader = loaders.entity_node_loader
        keys = [domain_ids[0], domain_ids[1], agent_id, domain_ids[2]]

        results = await asyncio.gather(*[loader.load(k) for k in keys], return_exceptions=True)

        assert results[0] is nodes[domain_ids[0]]
        assert isinstance(results[1], NotEnoughPermission)
        assert results[2] is nodes[agent_id]
        assert results[3] is nodes[domain_ids[2]]

    async def test_nodes_of_one_kind_are_read_in_one_batch(
        self,
        loaders: DataLoaders,
        domain_ids: list[DomainID],
        domain_batches: list[list[DomainID]],
    ) -> None:
        loader = loaders.entity_node_loader

        await asyncio.gather(*[loader.load(i) for i in domain_ids], return_exceptions=True)

        assert domain_batches == [domain_ids]
