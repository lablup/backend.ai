from __future__ import annotations

import asyncio
import os
import subprocess
import sys
import textwrap
from collections.abc import Mapping
from pathlib import Path
from typing import Any, override
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.kernel.base import BaseRunner

# Prints "<pgid> <sid> <stdin is a tty>" of the process itself.
_PROBE = "import os,sys;print(os.getpgrp(),os.getsid(0),sys.stdin.isatty())"
# The same line, written to argv[1], then the process stays alive like a service.
_SERVICE_PROBE = (
    "import os,sys,time;"
    "open(sys.argv[1],'w').write(f'{os.getpgrp()} {os.getsid(0)} {sys.stdin.isatty()}');"
    "time.sleep(60)"
)


class _Runner(BaseRunner):
    """The smallest BaseRunner: only what run_subproc and _start_service touch."""

    log_prefix = "test-runner"
    service_cmd: list[str]
    send_multipart: AsyncMock

    def __init__(self) -> None:
        self.subproc = None
        self.service_parser = None
        self.services_running = {}
        self._background_tasks = set()
        self._service_lock = asyncio.Lock()
        self.child_env = dict(os.environ)
        self.send_multipart = AsyncMock()
        self.outsock = MagicMock(send_multipart=self.send_multipart)

    @override
    async def init_with_loop(self) -> None:
        pass

    @override
    async def build_heuristic(self) -> int:
        return 0

    @override
    async def execute_heuristic(self) -> int:
        return 0

    @override
    async def start_service(
        self, service_info: Mapping[str, Any]
    ) -> tuple[list[str], dict[str, str]]:
        return self.service_cmd, {}


def _assert_isolated_from_runner(observed: str) -> None:
    pgid, sid, isatty = observed.split()
    assert int(pgid) != os.getpgrp()
    assert int(sid) != os.getsid(0)
    assert isatty == "False"


@pytest.fixture
def runner() -> _Runner:
    return _Runner()


class TestRunnerChildIsolation:
    async def test_subproc_runs_in_own_session_without_tty_stdin(self, runner: _Runner) -> None:
        stdout: list[bytes] = []

        async def collect(frames: list[bytes]) -> None:
            if frames[0] == b"stdout":
                stdout.append(frames[1])

        runner.send_multipart.side_effect = collect

        retcode = await runner.run_subproc([sys.executable, "-c", _PROBE])

        assert retcode == 0
        _assert_isolated_from_runner(b"".join(stdout).decode())

    async def test_service_runs_in_own_session_and_stops_on_shutdown(
        self, runner: _Runner, tmp_path: Path
    ) -> None:
        result_file = tmp_path / "probe.txt"
        runner.service_cmd = [sys.executable, "-c", _SERVICE_PROBE, str(result_file)]
        service_info = {"name": "probe", "protocol": "tcp", "port": 0, "ports": [0], "options": {}}

        started = await runner._start_service(service_info, launch_timeout=None)
        proc = runner.services_running["probe"]
        async with asyncio.timeout(10):
            while not result_file.exists() or not result_file.read_text():
                await asyncio.sleep(0.05)
        await runner._shutdown_service("probe")

        assert started == {"status": "started"}
        _assert_isolated_from_runner(result_file.read_text())
        assert proc.returncode is not None


class TestIgnoreJobControlStopSignals:
    @pytest.fixture
    def script(self, tmp_path: Path) -> Path:
        path = tmp_path / "runner.py"
        path.write_text(
            textwrap.dedent(
                """
                import os
                import signal
                import subprocess
                import sys

                from ai.backend.kernel.utils import ignore_job_control_stop_signals

                SIGS = [signal.SIGTTIN, signal.SIGTTOU, signal.SIGTSTP]
                CHILD = (
                    "import signal,sys;"
                    "print(all(signal.getsignal(int(s)) == signal.SIG_DFL for s in sys.argv[1:]))"
                )

                ignore_job_control_stop_signals()
                for sig in SIGS:
                    os.kill(os.getpid(), sig)
                handled = all(signal.getsignal(sig) != signal.SIG_DFL for sig in SIGS)
                child = subprocess.run(
                    [sys.executable, "-c", CHILD, *map(str, SIGS)],
                    capture_output=True,
                    text=True,
                    check=False,
                )
                print("handled", handled, "children_default", child.stdout.strip())
                """
            )
        )
        return path

    def test_runner_handles_signals_and_children_get_default_actions(self, script: Path) -> None:
        result = subprocess.run(
            [sys.executable, str(script)], capture_output=True, text=True, timeout=30, check=False
        )

        assert result.stdout.strip() == "handled True children_default True", result.stderr
