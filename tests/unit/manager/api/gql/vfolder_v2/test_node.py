from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.entity.vfolder import VFolderUUID

from ai.backend.manager.api.gql.schema import schema
from ai.backend.manager.api.gql.vfolder_v2.types.node import VFolderGQL

# The schema import above must stay first: importing vfolder_v2 directly hits a circular
# import on this release.
_SCHEMA = schema


class TestVFolderResolveNodes:
    @pytest.fixture
    def existing_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def missing_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def vfolder_node(self) -> MagicMock:
        return MagicMock()

    @pytest.fixture
    def mock_info(
        self, existing_id: uuid.UUID, missing_id: uuid.UUID, vfolder_node: MagicMock
    ) -> MagicMock:
        answers = {VFolderUUID(existing_id): vfolder_node, VFolderUUID(missing_id): None}
        info = MagicMock()
        info.context.data_loaders.vfolder_loader.load_many = AsyncMock(
            side_effect=lambda ids: [answers[vfolder_id] for vfolder_id in ids]
        )
        return info

    async def test_existing_vfolder_is_returned(
        self, mock_info: MagicMock, existing_id: uuid.UUID, vfolder_node: MagicMock
    ) -> None:
        result = await VFolderGQL.resolve_nodes(info=mock_info, node_ids=[str(existing_id)])

        assert list(result) == [vfolder_node]

    async def test_missing_vfolder_is_none_and_order_is_kept(
        self,
        mock_info: MagicMock,
        existing_id: uuid.UUID,
        missing_id: uuid.UUID,
        vfolder_node: MagicMock,
    ) -> None:
        result = await VFolderGQL.resolve_nodes(
            info=mock_info, node_ids=[str(missing_id), str(existing_id)]
        )

        assert list(result) == [None, vfolder_node]
