from __future__ import annotations

import logging
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path

import pytest

from ai.backend.logging.consecutive_failure import ConsecutiveFailureLogger
from ai.backend.logging.structured import StructuredLogger

_LOGGER_NAME = "tests.logging.consecutive_failure"
_WRITE_REJECTED = ConnectionError("NOREPLICAS Not enough good replicas to write.")


@dataclass(frozen=True)
class _LoggedRecord:
    level: int
    message: str
    has_traceback: bool
    failure_count: int

    @classmethod
    def of(cls, record: logging.LogRecord) -> _LoggedRecord:
        return cls(
            level=record.levelno,
            message=record.getMessage(),
            has_traceback=record.exc_info is not None,
            failure_count=record.__dict__["log_tag_failure_count"],
        )


@dataclass(frozen=True)
class _OutcomeSequenceCase:
    situation: str
    outcomes: list[Callable[[ConsecutiveFailureLogger], None]]
    expected_records: list[_LoggedRecord]


@pytest.fixture
def operation_failures() -> ConsecutiveFailureLogger:
    return ConsecutiveFailureLogger(
        StructuredLogger(logging.getLogger(_LOGGER_NAME)),
        failure_msg="operation failed",
        recovery_msg="operation recovered",
    )


class TestConsecutiveFailureLogger:
    @pytest.mark.parametrize(
        "case",
        [
            _OutcomeSequenceCase(
                situation="error failures then a success",
                outcomes=[
                    lambda failures: failures.error(_WRITE_REJECTED),
                    lambda failures: failures.error(_WRITE_REJECTED),
                    ConsecutiveFailureLogger.succeeded,
                ],
                expected_records=[
                    _LoggedRecord(logging.ERROR, "operation failed", True, failure_count=1),
                    _LoggedRecord(logging.ERROR, "operation failed", False, failure_count=2),
                    _LoggedRecord(logging.INFO, "operation recovered", False, failure_count=2),
                ],
            ),
            _OutcomeSequenceCase(
                situation="warning failures then a success",
                outcomes=[
                    lambda failures: failures.warning(_WRITE_REJECTED),
                    lambda failures: failures.warning(_WRITE_REJECTED),
                    ConsecutiveFailureLogger.succeeded,
                ],
                expected_records=[
                    _LoggedRecord(logging.WARNING, "operation failed", True, failure_count=1),
                    _LoggedRecord(logging.WARNING, "operation failed", False, failure_count=2),
                    _LoggedRecord(logging.INFO, "operation recovered", False, failure_count=2),
                ],
            ),
            _OutcomeSequenceCase(
                situation="a success without failures",
                outcomes=[ConsecutiveFailureLogger.succeeded],
                expected_records=[],
            ),
            _OutcomeSequenceCase(
                situation="a failure after a recovery",
                outcomes=[
                    lambda failures: failures.error(_WRITE_REJECTED),
                    ConsecutiveFailureLogger.succeeded,
                    lambda failures: failures.error(_WRITE_REJECTED),
                ],
                expected_records=[
                    _LoggedRecord(logging.ERROR, "operation failed", True, failure_count=1),
                    _LoggedRecord(logging.INFO, "operation recovered", False, failure_count=1),
                    _LoggedRecord(logging.ERROR, "operation failed", True, failure_count=1),
                ],
            ),
        ],
        ids=lambda case: case.situation,
    )
    def test_logs_each_outcome(
        self,
        operation_failures: ConsecutiveFailureLogger,
        case: _OutcomeSequenceCase,
        caplog: pytest.LogCaptureFixture,
    ) -> None:
        with caplog.at_level(logging.INFO, logger=_LOGGER_NAME):
            for record_outcome in case.outcomes:
                record_outcome(operation_failures)

        assert [_LoggedRecord.of(record) for record in caplog.records] == case.expected_records

    def test_records_point_to_the_caller(
        self,
        operation_failures: ConsecutiveFailureLogger,
        caplog: pytest.LogCaptureFixture,
    ) -> None:
        with caplog.at_level(logging.INFO, logger=_LOGGER_NAME):
            operation_failures.error(_WRITE_REJECTED)
            operation_failures.warning(_WRITE_REJECTED)
            operation_failures.succeeded()

        assert [record.filename for record in caplog.records] == [Path(__file__).name] * 3
