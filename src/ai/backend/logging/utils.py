from __future__ import annotations

import logging
import warnings
from collections.abc import Generator, Iterable, Mapping, MutableMapping
from contextlib import contextmanager
from contextvars import ContextVar
from types import MappingProxyType, TracebackType
from typing import Any, LiteralString, TypedDict, cast, override

from ai.backend.logging.otel import LegacyOtelLogging, OpenTelemetrySpec, apply_otel_tracer

_EMPTY_MAPPING: Mapping[str, Any] = MappingProxyType({})
_log_context_fields: ContextVar[Mapping[str, Any]] = ContextVar(
    "log_context_fields", default=_EMPTY_MAPPING
)

__all__ = (
    "BraceMessage",
    "BraceStyleAdapter",
    "enforce_debug_logging",
    "with_log_context_fields",
)

_TRACE_LEVEL = 5
_TRACE_LEVEL_NAME = "TRACE"


def _register_custom_loglevels() -> None:
    if _TRACE_LEVEL_NAME not in logging.getLevelNamesMapping():
        logging.addLevelName(_TRACE_LEVEL, _TRACE_LEVEL_NAME)


# Taken from the typeshed module for logging
type _SysExcInfoType = (
    tuple[type[BaseException], BaseException, TracebackType | None] | tuple[None, None, None]
)
type _ExcInfoType = None | bool | _SysExcInfoType | BaseException


class ContextKWArgs(TypedDict):
    exc_info: _ExcInfoType
    stack_info: bool
    stacklevel: int
    extra: Mapping[str, object] | None


class BraceMessage:
    __slots__ = ("args", "fmt", "kwargs")

    def __init__(self, fmt: str, args: tuple[Any, ...], kwargs: Mapping[str, Any]) -> None:
        self.fmt = fmt
        self.args = args
        self.kwargs = kwargs

    @override
    def __str__(self) -> str:
        return self.fmt.format(*self.args, **self.kwargs)


class BraceStyleAdapter(logging.LoggerAdapter[logging.Logger]):
    """Deprecated. Use `ai.backend.logging.structured.StructuredLogger`."""

    def __init__(self, logger: logging.Logger) -> None:
        warnings.warn(
            "BraceStyleAdapter is deprecated; use ai.backend.logging.structured.StructuredLogger",
            DeprecationWarning,
            stacklevel=2,
        )
        super().__init__(logger)
        LegacyOtelLogging.register(logger)

    @override
    def log(
        self,
        level: int,
        msg: object,
        *args: Any,
        exc_info: _ExcInfoType = None,
        stack_info: bool = False,
        stacklevel: int = 1,
        extra: Mapping[str, object] | None = None,
        **user_kwargs: Any,
    ) -> None:
        if self.isEnabledFor(level):
            context_kwargs: ContextKWArgs = {
                "exc_info": exc_info,
                "stack_info": stack_info,
                "stacklevel": stacklevel,
                "extra": extra,
            }
            msg, processed_kwargs = self.process(
                msg, cast(MutableMapping[str, Any], context_kwargs)
            )
            context_kwargs = cast(ContextKWArgs, processed_kwargs)
            if not isinstance(msg, str):
                raise TypeError("msg must be a string after processing")
            user_kwargs["extra"] = context_kwargs["extra"]
            self.logger._log(level, BraceMessage(msg, args, user_kwargs), (), **context_kwargs)

    @override
    def process(
        self,
        msg: object,
        kwargs: MutableMapping[str, object],
    ) -> tuple[object, MutableMapping[str, object]]:
        kwargs["stacklevel"] = cast(int, kwargs.get("stacklevel", 1)) + 1
        kwargs["extra"] = {
            **_log_context_fields.get(),
            **(cast(dict[str, Any], kwargs["extra"] or {})),
        }
        return msg, kwargs

    def trace(
        self,
        msg: LiteralString,
        *args: Any,
        exc_info: _ExcInfoType = None,
        stack_info: bool = False,
        stacklevel: int = 1,
        extra: Mapping[str, object] | None = None,
        **kwargs: Any,
    ) -> None:
        self.log(
            _TRACE_LEVEL,
            msg,
            *args,
            exc_info=exc_info,
            stack_info=stack_info,
            stacklevel=stacklevel,
            extra=extra,
            **kwargs,
        )

    @classmethod
    def apply_otel(cls, spec: OpenTelemetrySpec) -> None:
        """Deprecated. Use `LegacyOtelLogging(spec).attach()` and `apply_otel_tracer(spec)`."""
        LegacyOtelLogging(spec).attach()
        apply_otel_tracer(spec)


def enforce_debug_logging(loggers: Iterable[str]) -> None:
    # Backend.AI's daemon logging:
    # - All handlers are added to the root logger only.
    #   -> Need to override the log level of the root logger's handlers.
    # - Each logger has separate logging level.
    #   -> Need to override the log level of the individual loggers.
    root_logger = logging.getLogger()
    for handler in root_logger.handlers:
        handler.setLevel(logging.DEBUG)
    for name in loggers:
        instance = logging.getLogger(name)
        instance.setLevel(logging.DEBUG)


@contextmanager
def with_log_context_fields(fields: Mapping[str, Any]) -> Generator[Mapping[str, Any]]:
    """Deprecated. Use `ai.backend.logging.structured.with_log_context`."""
    warnings.warn(
        "with_log_context_fields is deprecated; use ai.backend.logging.structured.with_log_context",
        DeprecationWarning,
        stacklevel=3,
    )
    current_fields = _log_context_fields.get()
    new_fields = {**current_fields, **fields}
    token = _log_context_fields.set(new_fields)
    try:
        yield new_fields
    finally:
        _log_context_fields.reset(token)
