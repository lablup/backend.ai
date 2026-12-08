from __future__ import annotations

import os
import subprocess
import sys
import textwrap
from typing import Any
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.kernel.base import BaseRunner
from ai.backend.kernel.utils import ignore_tty_stop_signals

_PROBE = "import os,sys;print(os.getpgrp(),os.getsid(0),sys.stdin.isatty())"


@pytest.mark.asyncio
async def test_run_subproc_uses_own_session_without_tty_stdin() -> None:
    chunks: list[bytes] = []

    async def send(frames: list[bytes]) -> None:
        if frames[0] == b"stdout":
            chunks.append(frames[1])

    runner = MagicMock()
    runner.child_env = dict(os.environ)
    runner.outsock = MagicMock(send_multipart=AsyncMock(side_effect=send))
    ret = await BaseRunner.run_subproc(runner, [sys.executable, "-c", _PROBE])
    assert ret == 0
    pgid, sid, isatty = b"".join(chunks).decode().split()
    assert int(pgid) != os.getpgrp()
    assert int(sid) != os.getsid(0)
    assert isatty == "False"


def test_tty_stop_signals_do_not_stop_runner_and_reset_in_children() -> None:
    script = textwrap.dedent(
        """
        import os, signal, subprocess, sys
        from ai.backend.kernel.utils import ignore_tty_stop_signals
        ignore_tty_stop_signals()
        for s in (signal.SIGTTIN, signal.SIGTTOU, signal.SIGTSTP):
            os.kill(os.getpid(), s)
        child = "import signal;print(all(signal.getsignal(s) == signal.SIG_DFL for s in (signal.SIGTTIN, signal.SIGTTOU, signal.SIGTSTP)))"
        print(subprocess.run([sys.executable, "-c", child], capture_output=True, text=True).stdout.strip())
        """
    )
    result: Any = subprocess.run(
        [sys.executable, "-c", script], capture_output=True, text=True, timeout=30
    )
    assert result.stdout.strip() == "True", result.stderr
