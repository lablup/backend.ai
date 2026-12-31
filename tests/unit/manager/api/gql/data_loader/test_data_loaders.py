from __future__ import annotations

import asyncio
import uuid
from collections.abc import Sequence
from datetime import UTC, datetime
from unittest.mock import AsyncMock, MagicMock

import pytest
from strawberry.dataloader import DataLoader

from ai.backend.common.data.entity.agent import AgentUUID
from ai.backend.common.data.entity.artifact import ArtifactID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.kernel import KernelID
from ai.backend.common.data.entity.object_storage import ObjectStorageID
from ai.backend.common.data.entity.session_group import SessionGroupID
from ai.backend.common.dto.manager.v2.kernel.response import (
    KernelLiveStatInfo,
    KernelLiveStatMetricInfo,
)
from ai.backend.common.dto.manager.v2.object_storage.response import ObjectStorageNode
from ai.backend.common.dto.manager.v2.session_group.response import SessionGroupNode
from ai.backend.common.dto.manager.v2.session_group.types import (
    SessionGroupPlacementDirectionEnum,
    SessionGroupPlacementEnforcementEnum,
)
from ai.backend.manager.api.gql.artifact import types as artifact_types
from ai.backend.manager.api.gql.data_loader.data_loaders import DataLoaders
from ai.backend.manager.api.gql.kernel.types import KernelV2LiveStatGQL, KernelV2LiveStatMetricGQL
from ai.backend.manager.errors.artifact_registry import ArtifactRegistryNotFoundError
from ai.backend.manager.errors.permission import NotEnoughPermission


class TestSessionGroupLoader:
    @pytest.fixture
    def readable_id(self) -> SessionGroupID:
        return SessionGroupID(uuid.uuid4())

    @pytest.fixture
    def empty_id(self) -> SessionGroupID:
        return SessionGroupID(uuid.uuid4())

    @pytest.fixture
    def denied_id(self) -> SessionGroupID:
        return SessionGroupID(uuid.uuid4())

    @pytest.fixture
    def adapters(
        self, readable_id: SessionGroupID, empty_id: SessionGroupID, denied_id: SessionGroupID
    ) -> MagicMock:
        answers: dict[SessionGroupID, SessionGroupNode | Exception | None] = {
            readable_id: SessionGroupNode(
                id=readable_id,
                entity_id=readable_id,
                domain_id=uuid.uuid4(),
                project_id=uuid.uuid4(),
                owner_user_id=uuid.uuid4(),
                placement_direction=SessionGroupPlacementDirectionEnum.PACK,
                placement_enforcement=SessionGroupPlacementEnforcementEnum.STRICT,
                created_at=datetime(2026, 10, 15, tzinfo=UTC),
            ),
            empty_id: None,
            denied_id: NotEnoughPermission(),
        }
        adapters = MagicMock()
        adapters.session_group.bulk_get_ids = AsyncMock(
            side_effect=lambda ids: [answers[group_id] for group_id in ids]
        )
        return adapters

    async def test_loads_for_many_sessions_read_the_groups_in_one_call(
        self,
        adapters: MagicMock,
        readable_id: SessionGroupID,
        empty_id: SessionGroupID,
    ) -> None:
        loader = DataLoaders(adapters).session_group_loader

        await asyncio.gather(loader.load(readable_id), loader.load(empty_id))

        adapters.session_group.bulk_get_ids.assert_awaited_once()

    async def test_each_id_gets_its_own_answer(
        self,
        adapters: MagicMock,
        readable_id: SessionGroupID,
        empty_id: SessionGroupID,
        denied_id: SessionGroupID,
    ) -> None:
        loader = DataLoaders(adapters).session_group_loader

        readable, empty, denied = await asyncio.gather(
            loader.load(readable_id),
            loader.load(empty_id),
            loader.load(denied_id),
            return_exceptions=True,
        )

        assert readable is not None
        assert not isinstance(readable, BaseException)
        assert readable.entity_id == readable_id
        assert empty is None
        assert isinstance(denied, NotEnoughPermission)


class TestKernelLiveStatLoader:
    @pytest.fixture
    def sampled_id(self) -> KernelID:
        return KernelID(uuid.uuid4())

    @pytest.fixture
    def unsampled_id(self) -> KernelID:
        return KernelID(uuid.uuid4())

    @pytest.fixture
    def adapters(self, sampled_id: KernelID, unsampled_id: KernelID) -> MagicMock:
        live_stat = KernelLiveStatInfo(
            metrics=[
                KernelLiveStatMetricInfo(
                    metric_name="cpu_util",
                    current="12.5",
                    capacity="400",
                    pct="3.12",
                    unit_hint="percent",
                    stats_max="20",
                    stats_avg="10",
                    stats_rate="0",
                    stats_diff="12.5",
                )
            ]
        )
        answers = {sampled_id: live_stat, unsampled_id: None}
        adapters = MagicMock()
        adapters.metric.batch_get_kernel_live_stats = AsyncMock(
            side_effect=lambda ids: [answers[kernel_id] for kernel_id in ids]
        )
        return adapters

    async def test_loads_for_many_kernels_read_the_stats_in_one_call(
        self, adapters: MagicMock, sampled_id: KernelID, unsampled_id: KernelID
    ) -> None:
        loader = DataLoaders(adapters).kernel_live_stat_loader

        sampled, unsampled = await asyncio.gather(
            loader.load(sampled_id), loader.load(unsampled_id)
        )

        adapters.metric.batch_get_kernel_live_stats.assert_awaited_once()
        assert isinstance(sampled, KernelV2LiveStatGQL)
        (metric,) = sampled.metrics
        assert isinstance(metric, KernelV2LiveStatMetricGQL)
        assert metric.metric_name == "cpu_util"
        assert metric.stats_diff == "12.5"
        assert unsampled is None


class TestArtifactLoader:
    @pytest.fixture
    def ids(self) -> list[ArtifactID]:
        return [ArtifactID(uuid.uuid4()) for _ in range(3)]

    @pytest.fixture
    def adapters(self, ids: list[ArtifactID]) -> MagicMock:
        dtos: list[MagicMock | Exception | None] = [
            MagicMock(registry_id="ok"),
            MagicMock(registry_id="missing"),
            MagicMock(registry_id="ok"),
        ]
        adapters = MagicMock()
        adapters.artifact.batch_load_by_ids = AsyncMock(return_value=dtos)
        return adapters

    @pytest.fixture(autouse=True)
    def patch_types(self, monkeypatch: pytest.MonkeyPatch) -> None:
        async def get_registry_url(loaders: object, registry_id: str, registry_type: object) -> str:
            if registry_id == "missing":
                raise ArtifactRegistryNotFoundError("registry missing")
            return "url"

        monkeypatch.setattr(artifact_types, "get_registry_url", get_registry_url)
        monkeypatch.setattr(artifact_types, "to_artifact_gql_node", lambda dto, r, s: dto)
        monkeypatch.setattr(artifact_types.Artifact, "from_pydantic", staticmethod(lambda n: n))

    async def test_a_registry_failure_errors_only_its_artifact(
        self, adapters: MagicMock, ids: list[ArtifactID]
    ) -> None:
        loader = DataLoaders(adapters).artifact_loader

        results = await asyncio.gather(*[loader.load(i) for i in ids], return_exceptions=True)

        assert not isinstance(results[0], Exception)
        assert isinstance(results[1], ArtifactRegistryNotFoundError)
        assert not isinstance(results[2], Exception)


class TestObjectStorageLoader:
    @pytest.fixture
    def storage_id(self) -> ObjectStorageID:
        return ObjectStorageID(uuid.uuid4())

    @pytest.fixture
    def adapters(self, storage_id: ObjectStorageID, region: str | None) -> MagicMock:
        node = ObjectStorageNode(
            id=storage_id,
            entity_id=storage_id,
            name="minio",
            host="local",
            access_key="access",
            secret_key="secret",
            endpoint="http://127.0.0.1:9000",
            region=region,
        )
        adapters = MagicMock()
        adapters.object_storage.batch_load_by_ids = AsyncMock(return_value=[node])
        return adapters

    @pytest.mark.parametrize(("region", "expected"), [("us-east-1", "us-east-1"), (None, "")])
    async def test_region(
        self, adapters: MagicMock, storage_id: ObjectStorageID, expected: str
    ) -> None:
        """``ObjectStorage.region`` is non-null in the schema but nullable in the DB"""
        loader = DataLoaders(adapters).object_storage_loader

        storage = await loader.load(storage_id)

        assert storage is not None
        assert storage.region == expected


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
