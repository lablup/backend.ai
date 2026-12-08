from __future__ import annotations

import logging
import os
import threading
import time
from typing import override

from ai.backend.common.msgpack import DEFAULT_PACK_OPTS, DEFAULT_UNPACK_OPTS
from ai.backend.logging.config import ConsoleConfig, LogDriver, LoggingConfig
from ai.backend.logging.logger import Logger
from ai.backend.logging.types import LogFormat, LogLevel, MsgpackOptions


class _HangingFlushHandler(logging.Handler):
    """Stands in for a stream handler whose lock the parent's log thread held at fork."""

    _hang: threading.Event

    def __init__(self, hang: threading.Event) -> None:
        super().__init__()
        self._hang = hang

    @override
    def flush(self) -> None:
        self._hang.wait()


def test_forked_worker_does_not_flush_inherited_handlers() -> None:
    config = LoggingConfig(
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
    msgpack_opts: MsgpackOptions = {
        "pack_opts": DEFAULT_PACK_OPTS,
        "unpack_opts": DEFAULT_UNPACK_OPTS,
    }
    root = logging.getLogger()
    handler = _HangingFlushHandler(threading.Event())  # never set: flush blocks forever
    root.addHandler(handler)
    try:
        pid = os.fork()
        if pid == 0:
            code = 1
            try:
                logger = Logger(
                    config,
                    is_master=False,
                    log_endpoint="",
                    msgpack_options=msgpack_opts,
                )
                with logger:
                    code = 0
            finally:
                os._exit(code)
        deadline = time.monotonic() + 10
        status = None
        while time.monotonic() < deadline:
            done, status = os.waitpid(pid, os.WNOHANG)
            if done:
                break
            time.sleep(0.05)
        else:
            os.kill(pid, 9)
            os.waitpid(pid, 0)
            raise AssertionError("worker hung in logging setup")
        assert os.waitstatus_to_exitcode(status) == 0
    finally:
        root.removeHandler(handler)
