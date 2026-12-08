<<<<<<< HEAD
pytest_plugins = [
    "ai.backend.testutils.otel",
]
=======
import logging
import threading
from collections.abc import Iterator
from typing import override

import pytest

from ai.backend.common.msgpack import DEFAULT_PACK_OPTS, DEFAULT_UNPACK_OPTS
from ai.backend.logging.config import ConsoleConfig, LogDriver, LoggingConfig
from ai.backend.logging.structured import StructuredLogger, with_log_context
from ai.backend.logging.types import LogFormat, LogLevel, MsgpackOptions

pytest_plugins = [
    "ai.backend.testutils.otel",
]

_RECORD_LOGGER_NAME = "tests.logging.records"


class _HangingFlushHandler(logging.Handler):
    # Stands in for a handler whose lock the parent's log thread held at fork.
    @override
    def flush(self) -> None:
        threading.Event().wait()


@pytest.fixture
def structured_record(caplog: pytest.LogCaptureFixture) -> logging.LogRecord:
    logger = StructuredLogger(logging.getLogger(_RECORD_LOGGER_NAME))
    with (
        caplog.at_level(logging.INFO, logger=_RECORD_LOGGER_NAME),
        with_log_context(context_field="context-value"),
    ):
        logger.warning("mock error message", call_field=1)
    [record] = caplog.records
    return record


@pytest.fixture
def logging_config() -> LoggingConfig:
    return LoggingConfig(
        version=1,
        level=LogLevel.DEBUG,
        disable_existing_loggers=False,
        handlers={},
        loggers={},
        pkg_ns={"": LogLevel.DEBUG},
        drivers=[LogDriver.CONSOLE],
        console=ConsoleConfig(colored=False, format=LogFormat.VERBOSE),
        file=None,
        logstash=None,
        graylog=None,
    )


@pytest.fixture
def msgpack_opts() -> MsgpackOptions:
    return {"pack_opts": DEFAULT_PACK_OPTS, "unpack_opts": DEFAULT_UNPACK_OPTS}


@pytest.fixture
def hanging_root_handler() -> Iterator[logging.Handler]:
    handler = _HangingFlushHandler()
    root = logging.getLogger()
    root.addHandler(handler)
    yield handler
    root.removeHandler(handler)
>>>>>>> 4bf1f30c (fix(BAI-2147): fix forked webserver workers hanging on inherited log handlers (#17658))
