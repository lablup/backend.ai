"""A legacy session creation request names its project by `group` or by `project_id`."""

from __future__ import annotations

import uuid
from typing import Any

import pytest

from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.dto.manager.session.request import (
    CreateClusterRequest,
    CreateFromParamsRequest,
    CreateFromTemplateRequest,
)
from ai.backend.common.exception import BackendAISchemaValidationFailed

REQUESTS: list[tuple[type[Any], dict[str, Any]]] = [
    (CreateFromParamsRequest, {"session_name": "s1", "image": "python:3.13"}),
    (CreateFromTemplateRequest, {"template_id": str(uuid.uuid4())}),
    (CreateClusterRequest, {"session_name": "s1", "template_id": str(uuid.uuid4())}),
]


@pytest.mark.parametrize(("request_cls", "required"), REQUESTS)
class TestProjectIdRequest:
    def test_project_id_alone_is_accepted(
        self, request_cls: type[Any], required: dict[str, Any]
    ) -> None:
        project_id = ProjectID(uuid.uuid4())

        request = request_cls.model_validate({**required, "project_id": str(project_id)})

        assert request.project_id == project_id

    def test_group_and_project_id_together_are_rejected(
        self, request_cls: type[Any], required: dict[str, Any]
    ) -> None:
        with pytest.raises(BackendAISchemaValidationFailed):
            request_cls.model_validate({
                **required,
                "group": "my-project",
                "project_id": str(uuid.uuid4()),
            })

    def test_group_alone_leaves_project_id_unset(
        self, request_cls: type[Any], required: dict[str, Any]
    ) -> None:
        request = request_cls.model_validate({**required, "group": "my-project"})

        assert request.project_id is None
