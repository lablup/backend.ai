"""Unit tests for the service port override check."""

from __future__ import annotations

import pytest

from ai.backend.manager.errors.api import InvalidAPIParameters
from ai.backend.manager.sokovan.deployment.validators.service_port_args import (
    reject_service_port_override,
)


@pytest.mark.parametrize("env_key", ["VLLM_EXTRA_ARGS", "SGLANG_EXTRA_ARGS"])
@pytest.mark.parametrize(
    "value",
    ["--port 9999", "--max-model-len 4096 --port 9999", "--port=9999", "--host 127.0.0.1"],
)
def test_rejects_extra_args_with_port_or_host(env_key: str, value: str) -> None:
    with pytest.raises(InvalidAPIParameters) as exc_info:
        reject_service_port_override(preset_arg_keys=[], environ={env_key: value})
    assert env_key in str(exc_info.value)
    assert "service" in str(exc_info.value)


@pytest.mark.parametrize("key", ["--port", "--host"])
def test_rejects_preset_arg_key(key: str) -> None:
    with pytest.raises(InvalidAPIParameters):
        reject_service_port_override(preset_arg_keys=["--max-model-len", key], environ={})


def test_allows_arguments_without_port_or_host() -> None:
    reject_service_port_override(
        preset_arg_keys=["--max-model-len", "--tensor-parallel-size"],
        environ={"VLLM_EXTRA_ARGS": "--max-model-len 4096 --enable-prefix-caching", "A": "--port"},
    )


def test_does_not_match_longer_flag_names() -> None:
    reject_service_port_override(
        preset_arg_keys=["--port-range"],
        environ={"VLLM_EXTRA_ARGS": "--hostname x"},
    )


def test_ignores_malformed_quoting() -> None:
    reject_service_port_override(preset_arg_keys=[], environ={"VLLM_EXTRA_ARGS": "--a 'b"})
