"""VFolder sub-app lifecycle hooks.

Extracted from the legacy ``api/vfolder.py`` module so that the
``rest/vfolder`` package owns its own startup/shutdown concerns.
"""

from __future__ import annotations

import logging
from types import TracebackType

import aiotools
import attrs
from aiohttp import web

from ai.backend.logging.structured import StructuredLogger

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


async def storage_task_exception_handler(
    exc_type: type[BaseException],  # noqa: ARG001
    exc_obj: BaseException,
    exc_tb: TracebackType,  # noqa: ARG001
) -> None:
    log.error("vfolder removal failed", exc_info=exc_obj)


@attrs.define(slots=True, auto_attribs=True, init=False)
class PrivateContext:
    database_ptask_group: aiotools.PersistentTaskGroup  # ty: ignore[deprecated]
    storage_ptask_group: aiotools.PersistentTaskGroup  # ty: ignore[deprecated]


async def init(app: web.Application) -> None:
    app_ctx: PrivateContext = app["folders.context"]
    app_ctx.database_ptask_group = aiotools.PersistentTaskGroup()  # ty: ignore[deprecated]
    app_ctx.storage_ptask_group = aiotools.PersistentTaskGroup(  # ty: ignore[deprecated]
        exception_handler=storage_task_exception_handler
    )


async def shutdown(app: web.Application) -> None:
    app_ctx: PrivateContext = app["folders.context"]
    await app_ctx.database_ptask_group.shutdown()
    await app_ctx.storage_ptask_group.shutdown()
