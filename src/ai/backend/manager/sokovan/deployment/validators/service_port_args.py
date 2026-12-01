"""Reject engine arguments that change the model service port or listen address.

The runtime variant's model definition fixes the service port and the health check
targets it. An engine argument that moves the port or the listen address leaves the
replica ``warming_up`` until the probe times out.
"""

from __future__ import annotations

import shlex
from collections.abc import Iterable, Mapping

from ai.backend.manager.errors.api import InvalidAPIParameters

# Environment variables whose value is appended to the engine start command.
ENGINE_EXTRA_ARGS_ENVS: tuple[str, ...] = ("VLLM_EXTRA_ARGS", "SGLANG_EXTRA_ARGS")

_FORBIDDEN_FLAGS: Mapping[str, str] = {
    "--port": "the service port",
    "--host": "the listen address",
}


def _flag_of(token: str) -> str | None:
    flag = token.split("=", 1)[0]
    return flag if flag in _FORBIDDEN_FLAGS else None


def reject_service_port_override(
    *,
    preset_arg_keys: Iterable[str],
    environ: Mapping[str, object],
) -> None:
    """Raise ``InvalidAPIParameters`` when an engine argument sets the service port or host.

    ``preset_arg_keys`` are the keys of the ``args``-target runtime variant preset values;
    ``environ`` is the revision environment, whose ``*_EXTRA_ARGS`` values are shell-split.
    """
    for key in preset_arg_keys:
        flag = _flag_of(key)
        if flag is not None:
            raise _error(flag, "runtime variant preset value")
    for env_key in ENGINE_EXTRA_ARGS_ENVS:
        value = environ.get(env_key)
        if not isinstance(value, str) or not value:
            continue
        try:
            tokens = shlex.split(value)
        except ValueError:
            # Malformed quoting is reported by the agent when it builds the command.
            continue
        for token in tokens:
            flag = _flag_of(token)
            if flag is not None:
                raise _error(flag, env_key)


def _error(flag: str, source: str) -> InvalidAPIParameters:
    return InvalidAPIParameters(
        extra_msg=(
            f"Engine argument '{flag}' in {source} is not allowed: it changes "
            f"{_FORBIDDEN_FLAGS[flag]} of the model service, which is fixed so the "
            "health check can reach it. Remove the argument."
        )
    )
