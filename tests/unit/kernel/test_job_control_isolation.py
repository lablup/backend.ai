from __future__ import annotations

import asyncio
import inspect
import json
import os
import shutil
import subprocess
import sys
import textwrap
from collections.abc import Mapping
from pathlib import Path
from typing import Any, override
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.kernel.base import BaseRunner

# Prints "<pgid> <sid>" of the process itself.
_PROBE = "import os;print(os.getpgrp(),os.getsid(0))"
# The same line, written to argv[1], then the process stays alive like a service.
_SERVICE_PROBE = (
    "import os,sys,time;"
    "open(sys.argv[1],'w').write(f'{os.getpgrp()} {os.getsid(0)}');"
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
    pgid, sid = observed.split()
    assert int(pgid) != os.getpgrp()
    assert int(sid) != os.getsid(0)


@pytest.fixture
def runner() -> _Runner:
    return _Runner()


class TestRunnerChildIsolation:
    async def test_subproc_runs_in_own_session(self, runner: _Runner) -> None:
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
                handled = all(callable(signal.getsignal(sig)) for sig in SIGS)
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


# The container's PID 1 role (leader) owns the pty as its controlling terminal. The runner
# role is a child in another process group, so that group is not orphaned and job control
# stop signals really apply to it.
_PTY_SCRIPT = """
import asyncio, json, os, pty, select, signal, sys, time
from collections.abc import Mapping
from typing import Any, override
from unittest.mock import AsyncMock, MagicMock

from ai.backend.kernel.base import BaseRunner
from ai.backend.kernel.utils import ignore_job_control_stop_signals

{runner_source}


async def run_shell_service() -> int:
    # Like an app, the shell inherits the runner's stdin, stdout and stderr: the pty.
    runner = _Runner()
    runner.service_cmd = ["bash", "-lic", "true"]
    info = {{"name": "shell", "protocol": "tcp", "port": 0, "ports": [0], "options": {{}}}}
    await runner._start_service(info, launch_timeout=None)
    await asyncio.gather(*runner._background_tasks)
    return 0


def run_runner() -> None:
    try:
        os.setpgid(0, 0)
        ignore_job_control_stop_signals()
        os._exit(asyncio.run(run_shell_service()))
    except BaseException:
        os._exit(4)


def watch(runner_pid: int) -> None:
    deadline = time.monotonic() + 10
    while time.monotonic() < deadline:
        pid, status = os.waitpid(runner_pid, os.WNOHANG | os.WUNTRACED)
        if pid:
            if os.WIFSTOPPED(status):
                os.kill(runner_pid, signal.SIGKILL)
                os._exit(1)
            os._exit(0 if os.WEXITSTATUS(status) == 0 else 3)
        time.sleep(0.05)
    os.kill(runner_pid, signal.SIGKILL)
    os._exit(2)


leader_pid, master = pty.fork()
if leader_pid == 0:
    runner_pid = os.fork()
    if runner_pid == 0:
        run_runner()
    watch(runner_pid)

output = b""
while True:
    if select.select([master], [], [], 0.1)[0]:
        try:
            chunk = os.read(master, 4096)
        except OSError:
            chunk = b""
        output += chunk
    done, status = os.waitpid(leader_pid, os.WNOHANG)
    if done:
        break
print(json.dumps({{"code": os.WEXITSTATUS(status), "output": output.decode(errors="replace")}}))
"""


# Exit codes of the leader's watch(): how the runner role ended.
_PTY_EXIT_REASONS = {
    0: "finished",
    1: "stopped by a job control signal",
    2: "timed out",
    3: "exited with a failure or raised an exception",
}


class TestJobControlShellOnContainerTerminal:
    @pytest.fixture
    def script(self, tmp_path: Path) -> Path:
        if shutil.which("bash") is None:
            pytest.skip("bash is required")
        path = tmp_path / "pty_runner.py"
        path.write_text(_PTY_SCRIPT.format(runner_source=inspect.getsource(_Runner)))
        return path

    def test_interactive_shell_does_not_stop_the_runner(self, script: Path) -> None:
        completed = subprocess.run(
            [sys.executable, str(script)], capture_output=True, text=True, timeout=60, check=False
        )

        result = json.loads(completed.stdout)
        reason = _PTY_EXIT_REASONS.get(result["code"], "unknown")
        assert result["code"] == 0, f"{reason}: " + result["output"] + completed.stderr
