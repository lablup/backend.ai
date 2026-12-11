from __future__ import annotations

import enum
import errno
import logging
import os
import urllib.parse
from collections.abc import AsyncIterator, Iterator
from contextlib import asynccontextmanager as actxmgr
from contextlib import contextmanager
from datetime import UTC, datetime
from pathlib import Path, PurePath, PurePosixPath
from typing import TYPE_CHECKING, Any, Final

import trafaret as t
from aiohttp import hdrs, web

from ai.backend.common.json import dump_json_str
from ai.backend.logging.structured import StructuredLogger

from .errors import (
    InvalidConfigurationSourceError,
    InvalidPathError,
    InvalidSubpathError,
)
from .volumes.types import LoggingInternalMeta

if TYPE_CHECKING:
    from ai.backend.common.types import VFolderID

log = StructuredLogger(logging.getLogger(__spec__.name))

# The errnos of an O_NOFOLLOW open whose path is a symlink or not a directory.
NOFOLLOW_REFUSED_ERRNOS: Final = frozenset({errno.ELOOP, errno.ENOTDIR})


class CheckParamSource(enum.Enum):
    BODY = 0
    QUERY = 1


def fstime2datetime(t: float | int) -> datetime:
    return datetime.fromtimestamp(t, tz=UTC)


@contextmanager
def open_dir_nofollow(path: Path) -> Iterator[int]:
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        yield fd
    finally:
        os.close(fd)


def resolve_upload_target(
    vfid: VFolderID,
    vfpath: Path,
    relpath: str | PurePosixPath,
    dst_dir: str | None = None,
) -> Path:
    """Return the resolved upload destination, which must be strictly inside ``vfpath``."""
    root = vfpath.resolve()
    target = (root / (dst_dir or "") / relpath).resolve()
    if target == root or not target.is_relative_to(root):
        raise InvalidSubpathError(vfid, PurePosixPath(dst_dir or "", relpath))
    return target


def _stringify_data_error_keys(error: object) -> object:
    if isinstance(error, dict):
        return {str(key): _stringify_data_error_keys(value) for key, value in error.items()}
    return error


@actxmgr
async def check_params(
    request: web.Request,
    checker: t.Trafaret | None,
    *,
    read_from: CheckParamSource = CheckParamSource.BODY,
    _auth_required: bool = True,
) -> AsyncIterator[Any]:
    raw_params: Any = None
    if checker is None:
        if request.can_read_body:
            raise web.HTTPBadRequest(
                text=dump_json_str(
                    {
                        "type": "https://api.backend.ai/probs/storage/malformed-request",
                        "title": "Malformed request (request body should be empty)",
                    },
                ),
                content_type="application/problem+json",
            )
    elif read_from == CheckParamSource.BODY:
        raw_params = await request.json()
    elif read_from == CheckParamSource.QUERY:
        raw_params = request.query
    else:
        raise InvalidConfigurationSourceError("Invalid source for check_params() helper")
    try:
        if checker is None:
            yield None
        else:
            yield checker.check(raw_params)
    except t.DataError as e:
        log.trace("invalid API parameters: {}", e)
        raise web.HTTPBadRequest(
            text=dump_json_str(
                {
                    "type": "https://api.backend.ai/probs/storage/invalid-api-params",
                    "title": "Invalid API parameters",
                    # A `t.Or` failure keys its branches by index.
                    "data": _stringify_data_error_keys(e.as_dict()),
                },
            ),
            content_type="application/problem+json",
        ) from e
    except NotImplementedError as e:
        raise web.HTTPBadRequest(
            text=dump_json_str(
                {
                    "type": "https://api.backend.ai/probs/storage/unsupported-operation",
                    "title": "Unsupported operation by the storage backend",
                },
            ),
            content_type="application/problem+json",
        ) from e


async def log_manager_api_entry(
    log: StructuredLogger,
    name: str,
    params: Any,
) -> None:
    if params is not None:
        if "src_vfid" in params and "dst_vfid" in params:
            log.debug(
                "ManagerAPI::{}(v:{}, f:{} -> dst_v: {}, dst_f:{})",
                name.upper(),
                params["src_volume"],
                params["src_vfid"],
                params["dst_volume"],
                params["dst_vfid"],
            )
        elif "relpaths" in params:
            relpaths = params["relpaths"]
            paths_summary = str(relpaths[0]) + "..." if relpaths else "(empty)"
            log.debug(
                "ManagerAPI::{}(v:{}, f:{}, p*:{})",
                name.upper(),
                params["volume"],
                params["vfid"],
                paths_summary,
            )
        elif "relpath" in params:
            log.debug(
                "ManagerAPI::{}(v:{}, f:{}, p:{})",
                name.upper(),
                params["volume"],
                params["vfid"],
                params["relpath"],
            )
        elif "vfid" in params:
            log.debug(
                "ManagerAPI::{}(v:{}, f:{})",
                name.upper(),
                params["volume"],
                params["vfid"],
            )
        elif "volume" in params:
            log.debug(
                "ManagerAPI::{}(v:{})",
                name.upper(),
                params["volume"],
            )
        return
    log.debug(
        "ManagerAPI::{}()",
        name.upper(),
    )


async def log_manager_api_entry_new(
    log: StructuredLogger,
    name: str,
    params: Any,
) -> None:
    if params is None:
        log.debug(
            "ManagerAPI::{}()",
            name.upper(),
        )
    elif isinstance(params, LoggingInternalMeta):
        log.debug(
            "ManagerAPI::{}({})",
            name.upper(),
            params.to_logging_str(),
        )
    else:
        log.debug(
            "ManagerAPI::{}({})",
            name.upper(),
            str(params),
        )


async def log_client_api_entry(
    log: StructuredLogger,
    name: str,
    params: Any,
) -> None:
    if params is None:
        log.debug(
            "ClientFacingAPI::{}()",
            name.upper(),
        )
    elif isinstance(params, LoggingInternalMeta):
        log.debug(
            "ClientFacingAPI::{}({})",
            name.upper(),
            params.to_logging_str(),
        )
    else:
        log.debug(
            "ClientFacingAPI::{}({})",
            name.upper(),
            str(params),
        )


def normalize_filepath(filepath: str) -> str:
    """
    Normalize a filepath by removing path traversal components and extra slashes.

    Args:
        filepath: The filepath to normalize

    Returns:
        Normalized filepath string

    Raises:
        InvalidPathError: If the filepath is empty, contains invalid characters, or attempts path traversal
    """
    if not filepath:
        raise InvalidPathError("Filepath cannot be empty")

    # Convert to PurePath to handle cross-platform path normalization
    path = PurePath(filepath)

    # Check for path traversal attempts
    for part in path.parts:
        if part in (".", ".."):
            raise InvalidPathError(f"Path traversal not allowed: {filepath}")
        if "\x00" in part:  # Null byte
            raise InvalidPathError(f"Invalid character in filepath: {filepath}")

    # Convert back to string with forward slashes (POSIX style)
    normalized = str(path).replace("\\", "/")

    # Remove leading slash if present (we want relative paths)
    return normalized.removeprefix("/")


def build_attachment_headers(
    filename: str,
    content_type: str | None = None,
) -> dict[str, str]:
    """Build RFC-compliant attachment headers with UTF-8 filename support.

    Args:
        filename: The filename to include in Content-Disposition header.
        content_type: MIME type for Content-Type header. Defaults to application/octet-stream.

    Returns:
        Dictionary containing Content-Type and Content-Disposition headers.

    Note:
        This function generates headers compliant with:
        - RFC-2616 sec2.2: Basic filename in ASCII
        - RFC-5987: Extended filename with UTF-8 encoding for international characters
    """
    ascii_filename = filename.encode("ascii", errors="ignore").decode("ascii").replace('"', r"\"")
    encoded_filename = urllib.parse.quote(filename, encoding="utf-8")
    return {
        hdrs.CONTENT_TYPE: content_type or "application/octet-stream",
        hdrs.CONTENT_DISPOSITION: " ".join([
            f'attachment;filename="{ascii_filename}";',
            f"filename*=UTF-8''{encoded_filename}",
        ]),
    }
