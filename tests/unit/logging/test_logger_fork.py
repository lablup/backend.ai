from __future__ import annotations

import os
import signal
import time

import pytest

from ai.backend.logging.config import LoggingConfig
from ai.backend.logging.logger import Logger
from ai.backend.logging.types import MsgpackOptions

_WORKER_TIMEOUT = 10.0


def _wait_exit_code(pid: int) -> int | None:
    """Return the child's exit code, or None if it is still running after the timeout."""
    deadline = time.monotonic() + _WORKER_TIMEOUT
    while time.monotonic() < deadline:
        done, status = os.waitpid(pid, os.WNOHANG)
        if done:
            return os.waitstatus_to_exitcode(status)
        time.sleep(0.05)
    os.kill(pid, signal.SIGKILL)
    os.waitpid(pid, 0)
    return None


class TestLoggerWorkerSetup:
    @pytest.mark.usefixtures("hanging_root_handler")
    def test_forked_worker_does_not_flush_inherited_handlers(
        self,
        logging_config: LoggingConfig,
        msgpack_opts: MsgpackOptions,
    ) -> None:
        pid = os.fork()
        if pid == 0:
            code = 1
            try:
                with Logger(
                    logging_config,
                    is_master=False,
                    log_endpoint="",
                    msgpack_options=msgpack_opts,
                ):
                    code = 0
            finally:
                os._exit(code)

        assert _wait_exit_code(pid) == 0
