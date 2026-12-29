from __future__ import annotations

import asyncio
import enum
import logging
import time
from abc import ABC, abstractmethod
from collections.abc import Awaitable, Callable
from dataclasses import dataclass
from typing import Final, ParamSpec, TypeVar, override

from aiohttp import web

from ai.backend.common.exception import (
    BackendAIError,
    ErrorCode,
    ErrorDetail,
    ErrorDomain,
    ErrorOperation,
    UnreachableError,
)
from ai.backend.common.resilience.policy import Policy
from ai.backend.common.resilience.resilience import get_current_operation
from ai.backend.logging.structured import StructuredLogger

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

P = ParamSpec("P")
R = TypeVar("R")


class ResilienceRetryError(BackendAIError, web.HTTPInternalServerError):
    """Raised when retry logic encounters an unexpected error."""

    error_type = "https://api.backend.ai/probs/resilience-retry-error"
    error_title = "Resilience retry error."

    @override
    def error_code(self) -> ErrorCode:
        return ErrorCode(
            domain=ErrorDomain.BACKENDAI,
            operation=ErrorOperation.GENERIC,
            error_detail=ErrorDetail.INTERNAL_ERROR,
        )


class BackoffStrategy(enum.StrEnum):
    """Backoff strategy for retry policies."""

    FIXED = "fixed"
    EXPONENTIAL = "exponential"


DEFAULT_NON_RETRYABLE_ERRORS: Final = (
    TypeError,
    NameError,
    AttributeError,
)


@dataclass
class RetryArgs:
    """Arguments for RetryPolicy."""

    max_retries: int = 3
    retry_delay: float = 0.1
    backoff_strategy: BackoffStrategy = BackoffStrategy.FIXED
    max_delay: float = 10.0
    non_retryable_exceptions: tuple[type[Exception], ...] = ()


class RetryPolicy(Policy):
    """
    Retry policy that automatically retries failed operations.

    Built on top of tenacity library, providing async context manager interface
    for consistent policy composition.

    Retries all exceptions except those specified in non_retryable_exceptions.
    Non-retryable exceptions (e.g., BackendAIError) propagate immediately without retry.

    Supports both fixed delay and exponential backoff strategies.
    """

    _max_retries: int
    _retry_delay: float
    _backoff_strategy: BackoffStrategy
    _max_delay: float
    _non_retryable_exceptions: tuple[type[Exception], ...]

    def __init__(self, args: RetryArgs) -> None:
        """
        Initialize RetryPolicy.

        Args:
            args: Retry arguments
        """
        self._max_retries = args.max_retries
        self._retry_delay = args.retry_delay
        self._backoff_strategy = args.backoff_strategy
        self._max_delay = args.max_delay
        self._non_retryable_exceptions = (
            *DEFAULT_NON_RETRYABLE_ERRORS,
            *args.non_retryable_exceptions,
        )

    @override
    async def execute(
        self,
        next_call: Callable[P, Awaitable[R]],
        *args: P.args,
        **kwargs: P.kwargs,
    ) -> R:
        """
        Execute with retry logic.

        Automatically retries all exceptions except non-retryable ones.
        Non-retryable exceptions propagate immediately without retry.
        """
        last_exception: Exception | None = None

        for attempt in range(1, self._max_retries + 1):
            try:
                return await next_call(*args, **kwargs)
            except self._non_retryable_exceptions:
                raise
            except Exception as e:
                last_exception = e

                # Wait before next retry (but not after the last attempt)
                if attempt < self._max_retries:
                    log.warning(
                        "retryable call failed",
                        attempt_count=attempt,
                        max_retries=self._max_retries,
                        error_repr=repr(e),
                        operation_name=get_current_operation(),
                    )
                    delay = self._calculate_delay(attempt)
                    await asyncio.sleep(delay)

        if last_exception is not None:
            raise last_exception
        raise UnreachableError("RetryPolicy failed without capturing an exception.")

    def _calculate_delay(self, attempt: int) -> float:
        """Calculate delay based on backoff strategy."""
        match self._backoff_strategy:
            case BackoffStrategy.EXPONENTIAL:
                # Exponential backoff: delay * (2 ^ (attempt - 1))
                delay = self._retry_delay * (2 ** (attempt - 1))
                return min(delay, self._max_delay)
            case _:
                # Fixed delay
                return self._retry_delay


class ReconnectErrorClassifier(ABC):
    """Decides whether an error means the connection was lost or the leader is changing."""

    @abstractmethod
    def is_reconnect_error(self, error: BaseException) -> bool:
        raise NotImplementedError


@dataclass
class ReconnectRetryArgs:
    """Arguments for ReconnectRetryPolicy."""

    classifier: ReconnectErrorClassifier
    timeout: float = 60.0
    initial_delay: float = 0.1
    max_delay: float = 2.0


class ReconnectRetryPolicy(Policy):
    """
    Retries a call that failed with a reconnect error until the time window ends.

    The delay starts at ``initial_delay``, doubles up to ``max_delay`` and never
    exceeds the remaining time. Past the window, the last error is raised.
    Errors the classifier does not judge as reconnect errors are raised at once.
    """

    _classifier: ReconnectErrorClassifier
    _timeout: float
    _initial_delay: float
    _max_delay: float

    def __init__(self, args: ReconnectRetryArgs) -> None:
        self._classifier = args.classifier
        self._timeout = args.timeout
        self._initial_delay = args.initial_delay
        self._max_delay = args.max_delay

    @override
    async def execute(
        self,
        next_call: Callable[P, Awaitable[R]],
        *args: P.args,
        **kwargs: P.kwargs,
    ) -> R:
        started = time.monotonic()
        delay = self._initial_delay
        attempt = 0
        while True:
            attempt += 1
            try:
                return await next_call(*args, **kwargs)
            except Exception as e:
                if not self._classifier.is_reconnect_error(e):
                    raise
                remaining = self._timeout - (time.monotonic() - started)
                if remaining <= 0:
                    raise
                wait = min(delay, remaining)
                log.warning(
                    "reconnect retry",
                    attempt_count=attempt,
                    retry_delay=wait,
                    remaining_time=remaining,
                    error_repr=repr(e),
                    operation_name=get_current_operation(),
                )
                await asyncio.sleep(wait)
                delay = min(delay * 2, self._max_delay)
