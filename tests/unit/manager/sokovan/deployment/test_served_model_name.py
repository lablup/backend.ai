from __future__ import annotations

import uuid

import pytest

from ai.backend.common.config import ModelDefinition
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.manager.sokovan.deployment.deployment_controller import DeploymentController

DEPLOYMENT_ID = DeploymentID(uuid.UUID("01a230e5-2f00-7168-b1a3-758c15cc6e85"))
SERVED_MODEL_NAME = DeploymentController._served_model_name(DEPLOYMENT_ID)


def _definition(start_command: str | None) -> ModelDefinition:
    service: dict[str, object] = {"port": 8000}
    if start_command is not None:
        service["start_command"] = start_command
    return ModelDefinition.model_validate({
        "models": [{"name": "m", "model_path": "/models", "service": service}]
    })


def _start_command(definition: ModelDefinition) -> str | None:
    service = definition.models[0].service
    assert service is not None
    return service.start_command


class TestServedModelName:
    def test_is_the_deployment_id(self) -> None:
        assert SERVED_MODEL_NAME == "01a230e5-2f00-7168-b1a3-758c15cc6e85"


class TestWithServedModelName:
    @pytest.mark.parametrize(
        ("variant", "option"),
        [
            ("vllm", "--served-model-name"),
            ("sglang", "--served-model-name"),
            ("mlxcel", "--alias"),
        ],
    )
    def test_appends_the_option_of_the_variant(self, variant: str, option: str) -> None:
        result = DeploymentController._with_served_model_name(
            _definition("serve '/models'"), variant, SERVED_MODEL_NAME
        )
        assert _start_command(result) == f"serve '/models' {option} {SERVED_MODEL_NAME}"

    def test_leaves_a_variant_without_an_option(self) -> None:
        definition = _definition("python server.py")
        assert (
            DeploymentController._with_served_model_name(definition, "custom", SERVED_MODEL_NAME)
            == definition
        )

    def test_leaves_an_empty_start_command(self) -> None:
        definition = _definition(None)
        assert (
            DeploymentController._with_served_model_name(definition, "vllm", SERVED_MODEL_NAME)
            == definition
        )

    def test_keeps_an_option_the_start_command_already_sets(self) -> None:
        definition = _definition("vllm serve /models --served-model-name mine")
        assert (
            DeploymentController._with_served_model_name(definition, "vllm", SERVED_MODEL_NAME)
            == definition
        )

    def test_does_not_change_the_input(self) -> None:
        definition = _definition("vllm serve /models")
        DeploymentController._with_served_model_name(definition, "vllm", SERVED_MODEL_NAME)
        assert _start_command(definition) == "vllm serve /models"
