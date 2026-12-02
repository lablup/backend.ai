from __future__ import annotations

import shlex
from collections.abc import Mapping

from ai.backend.agent.errors.agent import InvalidArgumentError

__all__ = ("LegacyInferenceEnvTranslator",)


class LegacyInferenceEnvTranslator:
    """Translate legacy ``VLLM_*`` / ``SGLANG_*`` env vars into CLI args the baseline lost.

    Replaces the image ``start-*.sh`` wrapper the baseline ``start_command`` overrides.
    """

    # Env key -> CLI flag; value appended after the flag.
    _FLAG_BY_ENV: Mapping[str, str] = {
        "VLLM_QUANTIZATION": "--quantization",
        "VLLM_TP_SIZE": "--tensor-parallel-size",
        "VLLM_PP_SIZE": "--pipeline-parallel-size",
        "SGLANG_QUANTIZATION": "--quantization",
        "SGLANG_TP_SIZE": "--tensor-parallel-size",
        "SGLANG_PP_SIZE": "--pipeline-parallel-size",
    }

    # Raw arg-string keys: shell-split, appended last (override the flags above).
    _RAW_ARG_ENVS: tuple[str, ...] = ("VLLM_EXTRA_ARGS", "SGLANG_EXTRA_ARGS")

    @staticmethod
    def to_cli_args(environ: Mapping[str, str]) -> list[str]:
        args: list[str] = []
        for env_key, flag in LegacyInferenceEnvTranslator._FLAG_BY_ENV.items():
            value = environ.get(env_key)
            if value:
                args.append(flag)
                args.append(value)
        for env_key in LegacyInferenceEnvTranslator._RAW_ARG_ENVS:
            value = environ.get(env_key)
            if value:
                try:
                    args.extend(shlex.split(value))
                except ValueError as e:
                    raise InvalidArgumentError(f"Malformed quoting in {env_key}: {e}") from e
        return args


def find_listen_port(start_command: str | None, environ: Mapping[str, str]) -> int | None:
    """Return the last ``--port N`` / ``--port=N`` of the final model service command line.

    The final command line is ``start_command`` followed by the args
    :meth:`LegacyInferenceEnvTranslator.to_cli_args` appends. Returns ``None`` when there is
    no ``--port``, its value is not a port number (1-65535), or the command line cannot be parsed.
    """
    if not start_command:
        return None
    try:
        tokens = [*shlex.split(start_command), *LegacyInferenceEnvTranslator.to_cli_args(environ)]
    except (ValueError, InvalidArgumentError):
        return None
    port: int | None = None
    for index, token in enumerate(tokens):
        if token == "--port":
            raw = tokens[index + 1] if index + 1 < len(tokens) else None
        elif token.startswith("--port="):
            raw = token.removeprefix("--port=")
        else:
            continue
        port = int(raw) if raw is not None and raw.isascii() and raw.isdigit() else None
        if port is not None and not 1 <= port <= 65535:
            port = None
    return port
