"""Verifies the vfolder_mounts and image type enum migration against a real database.

Each case builds the legacy shape in a scratch schema that is the only entry of the
search_path, so the type names other tests leave in ``public`` do not leak in.
"""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator

import pytest
import sqlalchemy as sa
from sqlalchemy.ext.asyncio import AsyncConnection

from ai.backend.manager.models.alembic.versions.a7c41d9e2b58_align_vfolder_mounts_and_imagetype import (
    align_vfolder_mounts_and_imagetype,
)
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine

_VALUES = "'COMPUTE', 'SYSTEM', 'SERVICE'"


@pytest.fixture
async def conn(
    database_connection: ExtendedAsyncSAEngine,
) -> AsyncGenerator[AsyncConnection]:
    schema = f"mig_{uuid.uuid4().hex[:8]}"
    async with database_connection.connect() as connection:
        await connection.execute(sa.text(f"CREATE SCHEMA {schema}"))
        await connection.execute(sa.text(f"SET search_path TO {schema}"))
        try:
            yield connection
        finally:
            await connection.rollback()
            await connection.execute(sa.text("SET search_path TO DEFAULT"))
            await connection.execute(sa.text(f"DROP SCHEMA IF EXISTS {schema} CASCADE"))
            await connection.commit()


async def _exec(conn: AsyncConnection, sql: str) -> None:
    await conn.execute(sa.text(sql))


async def _scalar(conn: AsyncConnection, sql: str) -> object:
    return (await conn.execute(sa.text(sql))).scalar()


async def _column_type(conn: AsyncConnection, table: str, column: str, field: str) -> object:
    return await _scalar(
        conn,
        f"SELECT {field} FROM information_schema.columns"
        f" WHERE table_schema = current_schema() AND table_name = '{table}'"
        f" AND column_name = '{column}'",
    )


async def _type_names(conn: AsyncConnection) -> set[str]:
    rows = await conn.execute(
        sa.text(
            "SELECT typname FROM pg_type WHERE typname IN ('image_type', 'imagetype')"
            " AND typnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema())"
        )
    )
    return set(rows.scalars())


async def _run(conn: AsyncConnection) -> None:
    await conn.run_sync(align_vfolder_mounts_and_imagetype)


async def test_vfolder_mounts_json_becomes_jsonb(conn: AsyncConnection) -> None:
    await _exec(conn, "CREATE TABLE kernels (id int, vfolder_mounts json)")
    await _exec(conn, """INSERT INTO kernels VALUES (1, '[{"a": 1}]')""")
    await _run(conn)
    assert await _column_type(conn, "kernels", "vfolder_mounts", "data_type") == "jsonb"
    assert await _scalar(conn, """SELECT vfolder_mounts @> '[{"a": 1}]' FROM kernels""") is True


async def test_vfolder_mounts_jsonb_is_left_alone(conn: AsyncConnection) -> None:
    await _exec(conn, "CREATE TABLE kernels (id int, vfolder_mounts jsonb)")
    await _run(conn)
    assert await _column_type(conn, "kernels", "vfolder_mounts", "data_type") == "jsonb"


async def test_image_type_only_is_renamed(conn: AsyncConnection) -> None:
    await _exec(conn, f"CREATE TYPE image_type AS ENUM ({_VALUES})")
    await _exec(conn, "CREATE TABLE images (id int, type image_type NOT NULL)")
    await _exec(conn, "INSERT INTO images VALUES (1, 'SYSTEM')")
    await _run(conn)
    assert await _type_names(conn) == {"imagetype"}
    assert await _column_type(conn, "images", "type", "udt_name") == "imagetype"
    assert await _scalar(conn, "SELECT type::text FROM images") == "SYSTEM"


async def test_imagetype_only_is_left_alone(conn: AsyncConnection) -> None:
    await _exec(conn, f"CREATE TYPE imagetype AS ENUM ({_VALUES})")
    await _exec(conn, "CREATE TABLE images (id int, type imagetype NOT NULL)")
    await _run(conn)
    assert await _type_names(conn) == {"imagetype"}
    assert await _column_type(conn, "images", "type", "udt_name") == "imagetype"


async def test_both_types_move_the_column_and_drop_the_old_type(
    conn: AsyncConnection,
) -> None:
    await _exec(conn, f"CREATE TYPE image_type AS ENUM ({_VALUES})")
    await _exec(conn, f"CREATE TYPE imagetype AS ENUM ({_VALUES})")
    await _exec(
        conn,
        "CREATE TABLE images (id int, type image_type NOT NULL DEFAULT 'COMPUTE'::image_type)",
    )
    await _exec(conn, "INSERT INTO images VALUES (1, 'SERVICE')")
    await _run(conn)
    assert await _type_names(conn) == {"imagetype"}
    assert await _column_type(conn, "images", "type", "udt_name") == "imagetype"
    assert await _scalar(conn, "SELECT type::text FROM images") == "SERVICE"


async def test_both_types_keep_the_old_type_while_another_column_uses_it(
    conn: AsyncConnection,
) -> None:
    await _exec(conn, f"CREATE TYPE image_type AS ENUM ({_VALUES})")
    await _exec(conn, f"CREATE TYPE imagetype AS ENUM ({_VALUES})")
    await _exec(conn, "CREATE TABLE images (id int, type image_type NOT NULL)")
    await _exec(conn, "CREATE TABLE other (t image_type)")
    await _run(conn)
    assert await _type_names(conn) == {"image_type", "imagetype"}
    assert await _column_type(conn, "images", "type", "udt_name") == "imagetype"
