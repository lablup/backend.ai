from __future__ import annotations

from unittest.mock import MagicMock

from ai.backend.manager.models.image.row import ImageRow


class TestImageResourcesCpuMin:
    def test_cpu_min_is_compared_numerically(self) -> None:
        image = MagicMock(spec=ImageRow)
        image._resources = {"cpu": {"min": "9"}}
        image.get_resources_from_labels.return_value = {"cpu": {"min": "10"}}

        resources = ImageRow.resources.__get__(image, ImageRow)

        assert str(resources["cpu"]["min"]) == "10"
