from __future__ import annotations

from typing import Any
from unittest.mock import AsyncMock, MagicMock

from ai.backend.manager.models.image.row import (
    ImagePermissionContextBuilder,
    ImageRow,
)


class TestImageResourcesCpuMin:
    def test_cpu_min_is_compared_numerically(self) -> None:
        image = MagicMock(spec=ImageRow)
        image._resources = {"cpu": {"min": "9"}}
        image.get_resources_from_labels.return_value = {"cpu": {"min": "10"}}

        resources = ImageRow.resources.__get__(image, ImageRow)

        assert str(resources["cpu"]["min"]) == "10"


class TestGlobalRegistryWithoutProjects:
    async def test_user_without_projects_gets_no_global_images_and_no_error(self) -> None:
        db_session = MagicMock()
        db_session.scalars = AsyncMock()
        db_session.execute = AsyncMock()
        ctx: Any = MagicMock()
        builder = ImagePermissionContextBuilder(db_session)

        perm_ctx = await builder._in_project_scopes_global(ctx, [])

        assert perm_ctx.object_id_to_additional_permission_map == {}
        db_session.scalars.assert_not_called()
        db_session.execute.assert_not_called()
