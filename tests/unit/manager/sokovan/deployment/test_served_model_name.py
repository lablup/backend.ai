from __future__ import annotations

import pytest

from ai.backend.common.config import ModelDefinition
from ai.backend.manager.sokovan.deployment.deployment_controller import DeploymentController

SERVED_MODEL_NAME = "deployment-1"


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


class TestWithServedModelName:
    @pytest.mark.parametrize(
        ("variant", "flag"),
        [
            ("vllm", "--served-model-name"),
            ("sglang", "--served-model-name"),
            ("mlxcel", "--alias"),
        ],
    )
    def test_appends_the_flag_of_the_variant(self, variant: str, flag: str) -> None:
        result = DeploymentController._with_served_model_name(
            _definition("serve '/models'"), variant, SERVED_MODEL_NAME
        )
        assert _start_command(result) == f"serve '/models' {flag} {SERVED_MODEL_NAME}"

    def test_leaves_a_variant_without_a_flag(self) -> None:
        definition = _definition("python server.py")
        assert (
            DeploymentController._with_served_model_name(definition, "custom", SERVED_MODEL_NAME)
            == definition
        )

    def test_appends_on_the_same_line_after_a_trailing_newline(self) -> None:
        definition = _definition("vllm serve /models\n")
        result = DeploymentController._with_served_model_name(definition, "vllm", SERVED_MODEL_NAME)
        assert (
            _start_command(result) == f"vllm serve /models --served-model-name {SERVED_MODEL_NAME}"
        )

    def test_leaves_an_empty_start_command(self) -> None:
        definition = _definition(None)
        assert (
            DeploymentController._with_served_model_name(definition, "vllm", SERVED_MODEL_NAME)
            == definition
        )

    def test_keeps_a_flag_the_start_command_already_sets(self) -> None:
        definition = _definition("vllm serve /models --served-model-name mine")
        assert (
            DeploymentController._with_served_model_name(definition, "vllm", SERVED_MODEL_NAME)
            == definition
        )

    @pytest.mark.parametrize(
        ("variant", "command"),
        [
            ("vllm", "vllm serve /models --served-model-name=mine"),
            ("mlxcel", "mlxcel serve -m /models --alias=mine"),
            ("mlxcel", "mlxcel serve -m /models -a mine"),
        ],
    )
    def test_keeps_a_flag_written_with_equals(self, variant: str, command: str) -> None:
        definition = _definition(command)
        assert (
            DeploymentController._with_served_model_name(definition, variant, SERVED_MODEL_NAME)
            == definition
        )

    def test_does_not_parse_the_start_command(self) -> None:
        result = DeploymentController._with_served_model_name(
            _definition("vllm serve /models 'unclosed"), "vllm", SERVED_MODEL_NAME
        )
        assert _start_command(result) == (
            f"vllm serve /models 'unclosed --served-model-name {SERVED_MODEL_NAME}"
        )

    def test_short_alias_flag_is_only_for_mlxcel(self) -> None:
        result = DeploymentController._with_served_model_name(
            _definition("vllm serve /models -a mine"), "vllm", SERVED_MODEL_NAME
        )
        assert _start_command(result) == (
            f"vllm serve /models -a mine --served-model-name {SERVED_MODEL_NAME}"
        )
