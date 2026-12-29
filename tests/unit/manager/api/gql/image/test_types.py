from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.dto.manager.v2.image.response import (
    ImageAliasNode,
    ImageIdentityInfoDTO,
    ImageMetadataInfoDTO,
    ImageNode,
    ImageRequirementsInfoDTO,
    SearchImageAliasesPayload,
)
from ai.backend.common.dto.manager.v2.image.types import ImageStatusType, ImageTypeEnum
from ai.backend.manager.api.gql.image.types import ImageV2GQL


class TestImageV2Aliases:
    @pytest.fixture
    def image_id(self) -> ImageID:
        return ImageID(uuid.uuid4())

    @pytest.fixture
    def image(self, image_id: ImageID) -> ImageV2GQL:
        return ImageV2GQL.from_pydantic(
            ImageNode(
                id=image_id,
                entity_id=image_id,
                name="registry.example.com/stable/python:3.13",
                image="stable/python",
                registry="registry.example.com",
                registry_id=uuid.uuid4(),
                architecture="x86_64",
                size_bytes=100,
                type=ImageTypeEnum.COMPUTE,
                status=ImageStatusType.ALIVE,
                config_digest="sha256:abc",
                is_local=False,
                customized=False,
                identity=ImageIdentityInfoDTO(
                    canonical_name="registry.example.com/stable/python:3.13",
                    namespace="stable/python",
                    architecture="x86_64",
                ),
                metadata=ImageMetadataInfoDTO(size_bytes=100, status=ImageStatusType.ALIVE),
                requirements=ImageRequirementsInfoDTO(),
            )
        )

    @pytest.fixture
    def info_with_one_alias(self) -> MagicMock:
        alias_id = uuid.uuid4()
        info = MagicMock()
        info.context.adapters.image.scoped_search_aliases = AsyncMock(
            return_value=SearchImageAliasesPayload(
                items=[ImageAliasNode(id=alias_id, field_id=alias_id, alias="python")],
                total_count=1,
                has_next_page=False,
                has_previous_page=False,
            )
        )
        return info

    async def test_the_aliases_are_searched_by_the_image_id(
        self, image: ImageV2GQL, image_id: ImageID, info_with_one_alias: MagicMock
    ) -> None:
        connection = await image.aliases(info=info_with_one_alias)

        assert connection is not None
        assert [edge.node.alias for edge in connection.edges] == ["python"]
        search = info_with_one_alias.context.adapters.image.scoped_search_aliases
        assert search.await_args.args[0] == image_id
