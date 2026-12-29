"""
The kernel main program.
"""

from __future__ import annotations

import argparse
import ctypes
import ctypes.util
import importlib
import os
import signal
import sys
from pathlib import Path

from . import lang_map
from .compat import asyncio_run_forever
from .utils import ignore_job_control_stop_signals


def setproctitle(title: str) -> None:
    # setproctitle package doesn't work for unknown reasons
    # We don't need a portable implementation, so here is a Linux-only version
    libc_path = ctypes.util.find_library("c")
    libc = ctypes.CDLL(libc_path)
    PR_SET_NAME = 15
    raw_title = ctypes.c_char_p(title.encode())
    libc.prctl(PR_SET_NAME, raw_title)


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser()
    parser.add_argument("--debug", action="store_true", default=False)
    parser.add_argument("--session-id", type=str, required=True)
    parser.add_argument(
        "--cluster-role", dest="cluster_roles", type=str, action="append", required=True
    )
    parser.add_argument("lang", type=str, choices=lang_map.keys())
    parser.add_argument("runtime_path", type=Path, nargs="?", default=None)
    if os.environ.get("BACKEND_REEXECED") == "1":
        args_path = Path(f"/tmp/{os.getpid()}.krunner-args")
        args = args_path.read_text().split("\0")
        args_path.unlink()
    else:
        args = None  # read from sys.argv
    return parser.parse_args(args)


def main(args: argparse.Namespace) -> None:
    ignore_job_control_stop_signals()
    cls_name = lang_map[args.lang]
    imp_path, cls_name = cls_name.rsplit(".", 1)
    mod = importlib.import_module(imp_path)
    cls = getattr(mod, cls_name)

    if args.runtime_path is None:
        runtime_path = Path(cls.default_runtime_path)
    else:
        runtime_path = args.runtime_path
    runner = cls(runtime_path)

    # Replace stdin with a "null" file
    # (trying to read stdin will raise EOFError immediately afterwards.)
    sys.stdin = Path(os.devnull).open(encoding="latin1")
    setproctitle("backend.ai: kernel runner")
    asyncio_run_forever(
        runner._init(args),
        runner._shutdown(),
        stop_signals={signal.SIGINT, signal.SIGTERM},
        debug=args.debug,
    )


args = parse_args()
main(args)
