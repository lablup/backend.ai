from __future__ import annotations

from dataclasses import dataclass
from typing import Any, cast

import pytest

from ai.backend.agent.agent import AbstractAgent
from ai.backend.agent.errors.agent import PortConflictError, ReservedPortError
from ai.backend.agent.legacy_inference_env import (
    LegacyInferenceEnvTranslator,
    find_listen_host,
    find_listen_port,
)
from ai.backend.common.config import ModelConfig


@dataclass(frozen=True)
class CollectScenario:
    id: str
    environ: dict[str, str]
    expected: list[str]


class TestLegacyInferenceEnvTranslatorToCliArgs:
    @pytest.mark.parametrize(
        "scenario",
        [
            CollectScenario(id="empty_environ", environ={}, expected=[]),
            CollectScenario(
                id="ignores_unknown_keys",
                environ={"PATH": "/usr/bin", "VLLM_VERSION": "0.9.1"},
                expected=[],
            ),
            CollectScenario(
                id="skips_empty_values",
                environ={"VLLM_TP_SIZE": "", "VLLM_EXTRA_ARGS": ""},
                expected=[],
            ),
            CollectScenario(
                id="maps_flag_envs_with_values",
                environ={
                    "VLLM_QUANTIZATION": "awq",
                    "VLLM_TP_SIZE": "4",
                    "VLLM_PP_SIZE": "2",
                },
                expected=[
                    "--quantization",
                    "awq",
                    "--tensor-parallel-size",
                    "4",
                    "--pipeline-parallel-size",
                    "2",
                ],
            ),
            CollectScenario(
                id="shlex_splits_extra_args",
                environ={"VLLM_EXTRA_ARGS": "--trust-remote-code --max-model-len 524288"},
                expected=["--trust-remote-code", "--max-model-len", "524288"],
            ),
            CollectScenario(
                id="extra_args_appended_after_flag_envs",
                environ={
                    "VLLM_TP_SIZE": "4",
                    "VLLM_EXTRA_ARGS": "--trust-remote-code --reasoning-parser kimi_k2",
                },
                expected=[
                    "--tensor-parallel-size",
                    "4",
                    "--trust-remote-code",
                    "--reasoning-parser",
                    "kimi_k2",
                ],
            ),
            CollectScenario(
                id="shlex_respects_quotes",
                environ={"VLLM_EXTRA_ARGS": "--foo 'a b' --bar"},
                expected=["--foo", "a b", "--bar"],
            ),
            CollectScenario(
                id="maps_sglang_envs",
                environ={
                    "SGLANG_TP_SIZE": "8",
                    "SGLANG_EXTRA_ARGS": "--trust-remote-code",
                },
                expected=["--tensor-parallel-size", "8", "--trust-remote-code"],
            ),
            CollectScenario(
                id="keeps_quoted_json_arg_as_single_token",
                environ={
                    "VLLM_EXTRA_ARGS": (
                        '--hf-overrides \'{"rope_parameters": {"type": "yarn",'
                        ' "factor": 4.0}}\' --max-model-len 524288'
                    ),
                },
                expected=[
                    "--hf-overrides",
                    '{"rope_parameters": {"type": "yarn", "factor": 4.0}}',
                    "--max-model-len",
                    "524288",
                ],
            ),
            CollectScenario(
                id="preserves_key_value_and_dotted_tokens",
                environ={
                    "VLLM_EXTRA_ARGS": (
                        "--attention-config.use_trtllm_ragged_deepseek_prefill=True"
                        " --hf-overrides.rope_parameters.factor 2.0"
                    ),
                },
                expected=[
                    "--attention-config.use_trtllm_ragged_deepseek_prefill=True",
                    "--hf-overrides.rope_parameters.factor",
                    "2.0",
                ],
            ),
        ],
        ids=lambda scenario: scenario.id,
    )
    def test_to_cli_args(
        self,
        scenario: CollectScenario,
    ) -> None:
        assert LegacyInferenceEnvTranslator.to_cli_args(scenario.environ) == scenario.expected


def _model(name: str, start_command: str | None) -> ModelConfig:
    return ModelConfig.model_validate({
        "name": name,
        "model_path": f"/models/{name}",
        "service": {
            "port": 8000,
            "shell": "/bin/bash",
            "start_command": start_command,
        },
    })


class TestAppendLegacyInferenceEnvTranslator:
    def test_appends_to_existing_start_command(self) -> None:
        models = [_model("vllm", "vllm serve /models")]
        environ = {"VLLM_EXTRA_ARGS": "--trust-remote-code", "VLLM_TP_SIZE": "4"}

        result = AbstractAgent._append_legacy_inference_env_args(
            cast(AbstractAgent[Any, Any], object()),
            models,
            environ,
        )

        assert result is models
        service = models[0].service
        assert service is not None
        assert service.start_command == (
            "vllm serve /models --tensor-parallel-size 4 --trust-remote-code"
        )

    def test_appends_raw_dash_args_to_existing_start_command(self) -> None:
        models = [_model("vllm", "vllm serve /models")]
        environ = {"VLLM_EXTRA_ARGS": "--max-model-len 524288 --served-model-name 'llama 3'"}

        result = AbstractAgent._append_legacy_inference_env_args(
            cast(AbstractAgent[Any, Any], object()),
            models,
            environ,
        )

        assert result is models
        service = models[0].service
        assert service is not None
        assert service.start_command == (
            "vllm serve /models --max-model-len 524288 --served-model-name 'llama 3'"
        )

    def test_noop_without_legacy_env(self) -> None:
        models = [_model("vllm", "vllm serve /models")]

        AbstractAgent._append_legacy_inference_env_args(
            cast(AbstractAgent[Any, Any], object()),
            models,
            {"PATH": "/usr/bin"},
        )

        service = models[0].service
        assert service is not None
        assert service.start_command == "vllm serve /models"

    def test_skips_model_without_service(self) -> None:
        models = [
            ModelConfig.model_validate({"name": "no-service", "model_path": "/models/x"}),
            _model("vllm", "vllm serve /models"),
        ]

        AbstractAgent._append_legacy_inference_env_args(
            cast(AbstractAgent[Any, Any], object()),
            models,
            {"VLLM_EXTRA_ARGS": "--trust-remote-code"},
        )

        assert models[0].service is None
        service = models[1].service
        assert service is not None
        assert service.start_command == "vllm serve /models --trust-remote-code"


class TestFindListenPort:
    @pytest.mark.parametrize(
        ("start_command", "environ", "expected"),
        [
            ("vllm serve /models", {}, None),
            (None, {"VLLM_EXTRA_ARGS": "--port 9999"}, None),
            ("vllm serve /models --port 9999", {}, 9999),
            ("vllm serve /models --port=9999", {}, 9999),
            ("vllm serve /models", {"VLLM_EXTRA_ARGS": "--port 9999"}, 9999),
            ("sglang serve --port=9000", {"SGLANG_EXTRA_ARGS": "--port 9999"}, 9999),
            ("vllm serve --port 8001", {"VLLM_EXTRA_ARGS": "--port=8002 --port 8003"}, 8003),
            ("vllm serve /models --port abc", {}, None),
            ("vllm serve /models --port 0", {}, None),
            ("vllm serve /models --port 70000", {}, None),
            ("vllm serve /models --port 9999 --port abc", {}, None),
            ("vllm serve /models --port", {}, None),
            ("vllm serve --port-range 10", {}, None),
            ("vllm serve 'unclosed", {}, None),
            ("vllm serve /models", {"VLLM_EXTRA_ARGS": "--port 'unclosed"}, None),
        ],
    )
    def test_find_listen_port(
        self, start_command: str | None, environ: dict[str, str], expected: int | None
    ) -> None:
        assert find_listen_port(start_command, environ) == expected


def _inlined_definition(start_command: str | None, port: int = 8000) -> dict[str, Any]:
    return {
        "models": [
            {
                "name": "m",
                "model_path": "/models/m",
                "service": {"port": port, "shell": "/bin/bash", "start_command": start_command},
            }
        ]
    }


async def _load(
    start_command: str | None,
    environ: dict[str, Any],
    service_ports: list[Any] | None = None,
) -> tuple[Any, list[Any]]:
    ports: list[Any] = service_ports if service_ports is not None else []
    model_folder: Any = type("MF", (), {"name": "f", "vfid": "id"})()
    kernel_config: Any = {"internal_data": {"model_definition": _inlined_definition(start_command)}}
    definition = await AbstractAgent._load_model_definition(
        cast(AbstractAgent[Any, Any], object()),
        [model_folder],
        environ,
        ports,
        kernel_config,
    )
    return definition, ports


class TestLoadModelDefinitionListenPort:
    async def test_keeps_definition_port_without_port_arg(self) -> None:
        definition, ports = await _load("vllm serve /models", {})
        assert definition.models[0].service.port == 8000
        assert ports[0]["container_ports"] == (8000,)

    @pytest.mark.parametrize("arg", ["--port 9999", "--port=9999"])
    async def test_start_command_port_is_used(self, arg: str) -> None:
        definition, ports = await _load(f"vllm serve /models {arg}", {})
        assert definition.models[0].service.port == 9999
        assert ports[0]["container_ports"] == (9999,)
        assert ports[0]["name"] == "m-9999"

    async def test_extra_args_port_is_used(self) -> None:
        definition, ports = await _load("vllm serve /models", {"VLLM_EXTRA_ARGS": "--port 9999"})
        assert definition.models[0].service.port == 9999
        assert ports[0]["container_ports"] == (9999,)

    async def test_last_port_wins_between_preset_and_extra_args(self) -> None:
        definition, _ = await _load(
            "vllm serve /models --port 8001", {"VLLM_EXTRA_ARGS": "--port 8002"}
        )
        assert definition.models[0].service.port == 8002

    async def test_invalid_port_keeps_definition_port(self) -> None:
        definition, ports = await _load("vllm serve /models --port abc", {})
        assert definition.models[0].service.port == 8000
        assert ports[0]["container_ports"] == (8000,)

    async def test_same_result_when_loaded_again_for_restart(self) -> None:
        environ = {"VLLM_EXTRA_ARGS": "--port 9999"}
        first, _ = await _load("vllm serve /models", dict(environ))
        second, _ = await _load("vllm serve /models", dict(environ))
        assert first.models[0].service.port == second.models[0].service.port == 9999

    async def test_reserved_port_is_rejected(self) -> None:
        with pytest.raises(ReservedPortError):
            await _load("vllm serve /models --port 2001", {})

    async def test_conflict_with_builtin_service_is_rejected(self) -> None:
        builtin = [{"name": "jupyter", "container_ports": (9999,)}]
        with pytest.raises(PortConflictError):
            await _load("vllm serve /models --port 9999", {}, builtin)


class TestFindListenHost:
    @pytest.mark.parametrize(
        ("start_command", "environ", "expected"),
        [
            ("vllm serve /models", {}, None),
            ("vllm serve /models --host 127.0.0.1", {}, "127.0.0.1"),
            ("vllm serve /models --host=127.0.0.1", {}, "127.0.0.1"),
            ("vllm serve --host 0.0.0.0", {"VLLM_EXTRA_ARGS": "--host 127.0.0.1"}, "127.0.0.1"),
            ("vllm serve /models --host", {}, None),
            ("vllm serve 'unclosed --host x", {}, None),
        ],
    )
    def test_find_listen_host(
        self, start_command: str, environ: dict[str, str], expected: str | None
    ) -> None:
        assert find_listen_host(start_command, environ) == expected


class TestLoadModelDefinitionListenHost:
    async def test_loads_with_unreachable_host(self) -> None:
        definition, ports = await _load("vllm serve /models --host 127.0.0.1", {})
        assert definition.models[0].service.port == 8000
        assert len(ports) == 1
