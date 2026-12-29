from __future__ import annotations

from typing import Any
from unittest.mock import AsyncMock, MagicMock, patch
from uuid import uuid4

import sqlalchemy as sa

from ai.backend.common.types import SlotName
from ai.backend.manager.models.image.row import (
    ImageAccessCriteria,
    ImagePermissionContextBuilder,
    ImageRow,
)


class TestImageResourcesCpuMin:
    def test_cpu_min_is_compared_numerically(self) -> None:
        image = MagicMock(spec=ImageRow)
        image._resources = {"cpu": {"min": "9"}}
        image.get_resources_from_labels.return_value = {"cpu": {"min": "10"}}

        resources = ImageRow.resources.__get__(image, ImageRow)

        assert str(resources[SlotName("cpu")]["min"]) == "10"


class TestGlobalRegistryWithoutProjects:
    async def test_user_without_projects_gets_no_global_images_and_no_error(self) -> None:
        image = MagicMock(spec=ImageRow)
        image.id = uuid4()
        scalars_result = MagicMock()
        scalars_result.unique.return_value = [image]
        db_session = MagicMock()
        db_session.scalars = AsyncMock(return_value=scalars_result)
        ctx: Any = MagicMock()
        builder = ImagePermissionContextBuilder(db_session)

        with (
            patch.object(
                builder, "_get_allowed_registries_for_user", AsyncMock(return_value=set())
            ),
            patch.object(ImageAccessCriteria, "is_accessible_image", return_value=True),
        ):
            perm_ctx = await builder._in_project_scopes_by_registry_condition(
                ctx, [], lambda _ids: sa.true(), True
            )

        assert image.id not in perm_ctx.object_id_to_additional_permission_map
        assert perm_ctx.object_id_to_additional_permission_map == {}
