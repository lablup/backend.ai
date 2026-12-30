"""An artifact whose registry does not exist here is still returned, without the URL."""

from __future__ import annotations

from datetime import UTC, datetime
from types import SimpleNamespace
from unittest.mock import AsyncMock, MagicMock
from uuid import UUID, uuid4

import pytest

from ai.backend.common.data.artifact.types import ArtifactRegistryType
from ai.backend.common.dto.manager.v2.artifact.response import ArtifactNode
from ai.backend.common.dto.manager.v2.artifact.types import ArtifactAvailability, ArtifactType
from ai.backend.manager.api.gql.schema import schema

HUGGINGFACE_ID = uuid4()
RESERVOIR_ID = uuid4()
MISSING_ID = uuid4()

HUGGINGFACE = {"name": "huggingface", "url": "https://huggingface.co"}
RESERVOIR = {"name": "reservoir", "url": "http://remote"}


def _artifact(
    name: str, registry_id: UUID, registry_type: ArtifactRegistryType, source_registry_id: UUID
) -> ArtifactNode:
    artifact_id = uuid4()
    now = datetime.now(UTC)
    return ArtifactNode(
        id=artifact_id,
        entity_id=artifact_id,
        name=name,
        type=ArtifactType.MODEL,
        registry_id=registry_id,
        registry_type=registry_type,
        source_registry_id=source_registry_id,
        source_registry_type=ArtifactRegistryType.HUGGINGFACE,
        availability=ArtifactAvailability.ALIVE,
        scanned_at=now,
        updated_at=now,
        readonly=True,
    )


class TestArtifactWithMissingRegistry:
    @pytest.fixture
    def context(self) -> MagicMock:
        registries = {
            HUGGINGFACE_ID: SimpleNamespace(url=HUGGINGFACE["url"]),
            RESERVOIR_ID: SimpleNamespace(endpoint=RESERVOIR["url"]),
        }
        context = MagicMock()
        context.config_provider.config.api.max_gql_query_depth = None
        context.data_loaders.huggingface_registry_loader.load = AsyncMock(
            side_effect=registries.get
        )
        context.data_loaders.reservoir_registry_loader.load = AsyncMock(side_effect=registries.get)
        return context

    async def test_list_returns_every_artifact(self, context: MagicMock) -> None:
        items = [
            _artifact("local", HUGGINGFACE_ID, ArtifactRegistryType.HUGGINGFACE, HUGGINGFACE_ID),
            _artifact("scanned", RESERVOIR_ID, ArtifactRegistryType.RESERVOIR, MISSING_ID),
            _artifact("deleted", MISSING_ID, ArtifactRegistryType.RESERVOIR, HUGGINGFACE_ID),
        ]
        context.adapters.artifact.admin_search_gql = AsyncMock(
            return_value=SimpleNamespace(
                items=items, total_count=len(items), has_next_page=False, has_previous_page=False
            )
        )

        result = await schema.execute(
            "{ artifacts { edges { node { name registry { name url } source { name url } } } } }",
            context_value=context,
        )

        assert result.errors is None
        assert result.data is not None
        assert [edge["node"] for edge in result.data["artifacts"]["edges"]] == [
            {"name": "local", "registry": HUGGINGFACE, "source": HUGGINGFACE},
            {"name": "scanned", "registry": RESERVOIR, "source": HUGGINGFACE | {"url": None}},
            {"name": "deleted", "registry": RESERVOIR | {"url": None}, "source": HUGGINGFACE},
        ]

    async def test_single_artifact(self, context: MagicMock) -> None:
        artifact = _artifact("scanned", RESERVOIR_ID, ArtifactRegistryType.RESERVOIR, MISSING_ID)
        context.adapters.artifact.get = AsyncMock(return_value=artifact)

        result = await schema.execute(
            f'{{ artifact(id: "{artifact.id}") {{ name source {{ name url }} }} }}',
            context_value=context,
        )

        assert result.errors is None
        assert result.data == {
            "artifact": {"name": "scanned", "source": HUGGINGFACE | {"url": None}},
        }
