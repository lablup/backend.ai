from __future__ import annotations

from typing import Final, LiteralString

from ai.backend.logging.structured import LogValue, StructuredLogger

__all__ = ("ConsecutiveFailureLogger",)


class ConsecutiveFailureLogger:
    """
    Logs a run of failures of one repeated operation: the first at error with its traceback,
    later ones as one warning line, and the first success after the run at info.
    """

    _log: Final[StructuredLogger]
    _failure_msg: Final[LiteralString]
    _recovery_msg: Final[LiteralString]
    _failure_count: int

    def __init__(
        self,
        log: StructuredLogger,
        *,
        failure_msg: LiteralString,
        recovery_msg: LiteralString,
    ) -> None:
        self._log = log
        self._failure_msg = failure_msg
        self._recovery_msg = recovery_msg
        self._failure_count = 0

    def failed(self, error: BaseException, /, **fields: LogValue) -> None:
        self._failure_count += 1
        if self._failure_count == 1:
            self._log.error(
                self._failure_msg,
                exc_info=error,
                stacklevel=2,
                failure_count=self._failure_count,
                **fields,
            )
        else:
            self._log.warning(
                self._failure_msg,
                exc_info=None,
                stacklevel=2,
                error_repr=repr(error),
                failure_count=self._failure_count,
                **fields,
            )

    def succeeded(self, **fields: LogValue) -> None:
        if self._failure_count > 0:
            self._log.info(
                self._recovery_msg,
                stacklevel=2,
                failure_count=self._failure_count,
                **fields,
            )
        self._failure_count = 0
