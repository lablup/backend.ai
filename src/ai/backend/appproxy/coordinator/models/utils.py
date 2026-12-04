from __future__ import annotations

import asyncio
import functools
import json
import logging
from collections.abc import AsyncGenerator, Awaitable, Callable
from contextlib import AbstractAsyncContextManager as AbstractAsyncCtxMgr
from contextlib import asynccontextmanager as actxmgr
from typing import (
    Any,
    Concatenate,
    ParamSpec,
    TypeVar,
    overload,
    override,
)

import asyncpg
import sqlalchemy as sa
import sqlalchemy.exc
import sqlalchemy.sql.functions
from sqlalchemy.dialects import postgresql as psql
from sqlalchemy.engine import create_engine as _create_engine
from sqlalchemy.exc import DBAPIError
from sqlalchemy.ext.asyncio import AsyncConnection as SAConnection
from sqlalchemy.ext.asyncio import AsyncEngine as SAEngine
from sqlalchemy.ext.asyncio import AsyncSession as SASession
from sqlalchemy.ext.asyncio import async_sessionmaker
from tenacity import (
    AsyncRetrying,
    RetryError,
    TryAgain,
    retry_if_exception_type,
    stop_after_attempt,
    wait_exponential,
)

from ai.backend.appproxy.common.errors import DatabaseError
from ai.backend.appproxy.coordinator.config import DBConfig
from ai.backend.appproxy.coordinator.defs import LockID
from ai.backend.appproxy.coordinator.errors import TransactionResultError
from ai.backend.common.db.connector import PrimaryMemberConnector
from ai.backend.common.db.invalidator import FailedBeginInvalidator
from ai.backend.common.json import ExtendedJSONEncoder
from ai.backend.common.types import Sentinel
from ai.backend.logging.structured import StructuredLogger

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]
column_constraints = ["nullable", "index", "unique", "primary_key"]

# TODO: Implement begin(), begin_readonly() for AsyncSession also


class ExtendedAsyncSAEngine(SAEngine):
    """
    A subclass to add a few more convenience methods to the SQLAlchemy's async engine.
    """

    def __init__(self, *args: Any, **kwargs: Any) -> None:
        self._txn_concurrency_threshold = kwargs.pop("_txn_concurrency_threshold", 0)
        self.lock_conn_timeout: float | None = (
            kwargs.pop("_lock_conn_timeout", 0) or None
        )  # Convert 0 to `None`
        super().__init__(*args, **kwargs)
        self._readonly_txn_count = 0
        self._generic_txn_count = 0
        self._sess_factory = async_sessionmaker(self, expire_on_commit=False)
        self._readonly_sess_factory = async_sessionmaker(self)

    def _check_generic_txn_cnt(self) -> None:
        if (
            self._txn_concurrency_threshold > 0
            and self._generic_txn_count >= self._txn_concurrency_threshold
        ):
            log.warning(
                "concurrent generic transactions reached the threshold",
                transaction_count=self._generic_txn_count,
                threshold_count=self._txn_concurrency_threshold,
            )

    def _check_readonly_txn_cnt(self) -> None:
        if (
            self._txn_concurrency_threshold > 0
            and self._readonly_txn_count >= self._txn_concurrency_threshold
        ):
            log.warning(
                "concurrent read-only transactions reached the threshold",
                transaction_count=self._readonly_txn_count,
                threshold_count=self._txn_concurrency_threshold,
            )

    @actxmgr
    async def _begin(self, connection: SAConnection) -> AsyncGenerator[SAConnection]:
        """
        Begin generic transaction within the given connection.
        """
        conn_with_exec_opts = await connection.execution_options(
            postgresql_readonly=False,
        )
        async with conn_with_exec_opts.begin():
            self._generic_txn_count += 1
            self._check_generic_txn_cnt()
            try:
                yield connection
            finally:
                self._generic_txn_count -= 1

    @actxmgr
    async def _begin_readonly(
        self, connection: SAConnection, deferrable: bool = False
    ) -> AsyncGenerator[SAConnection]:
        """
        Begin read-only transaction within the given connection.
        """
        conn_with_exec_opts = await connection.execution_options(
            postgresql_readonly=True,
            postgresql_deferrable=deferrable,
        )
        async with conn_with_exec_opts.begin():
            self._readonly_txn_count += 1
            self._check_readonly_txn_cnt()
            try:
                yield conn_with_exec_opts
            finally:
                self._readonly_txn_count -= 1

    @actxmgr
    @override
    async def begin(self, bind: SAConnection | None = None) -> AsyncGenerator[SAConnection]:
        if bind is None:
            async with self.connect() as _bind, self._begin(_bind) as conn:
                yield conn
        else:
            async with self._begin(bind) as conn:
                yield conn

    @actxmgr
    async def begin_readonly(
        self, bind: SAConnection | None = None, deferrable: bool = False
    ) -> AsyncGenerator[SAConnection]:
        if bind is None:
            async with self.connect() as _bind:
                async with self._begin_readonly(_bind, deferrable) as conn:
                    yield conn
        else:
            async with self._begin_readonly(bind, deferrable) as conn:
                yield conn

    async def ping(self) -> None:
        """
        Ping the database to check if the connection is alive.

        Raises:
            DatabaseError: If the ping fails or connection is not available
        """
        async with self.begin_readonly() as conn:
            result = await conn.execute(sa.text("SELECT 1"))
            scalar_result = result.scalar()
            if scalar_result != 1:
                raise DatabaseError("Database ping failed: unexpected result")

    @actxmgr
    async def begin_session(
        self,
        bind: SAConnection | None = None,
        expire_on_commit: bool = False,
        commit_on_end: bool = True,
    ) -> AsyncGenerator[SASession]:
        @actxmgr
        async def _begin_session(connection: SAConnection) -> AsyncGenerator[SASession]:
            async with self._begin(connection) as conn:
                self._sess_factory.configure(bind=conn, expire_on_commit=expire_on_commit)
                session = self._sess_factory()
                yield session
                if commit_on_end:
                    await session.commit()

        if bind is None:
            async with self.connect() as _bind, _begin_session(_bind) as sess:
                yield sess
        else:
            async with _begin_session(bind) as sess:
                yield sess

    @actxmgr
    async def begin_readonly_session(
        self,
        bind: SAConnection | None = None,
        deferrable: bool = False,
    ) -> AsyncGenerator[SASession]:
        @actxmgr
        async def _begin_session(connection: SAConnection) -> AsyncGenerator[SASession]:
            async with self._begin_readonly(connection, deferrable) as conn:
                self._readonly_sess_factory.configure(bind=conn)
                session = self._readonly_sess_factory()
                yield session

        if bind is None:
            async with self.connect() as _conn, _begin_session(_conn) as sess:
                yield sess
        else:
            async with _begin_session(bind) as sess:
                yield sess

    @actxmgr
    async def advisory_lock(self, lock_id: LockID) -> AsyncGenerator[None]:
        lock_acquired = False
        # Here we use the session-level advisory lock,
        # which follows the lifetime of underlying DB connection.
        # As such, we should keep using one single connection for both lock and unlock ops.
        async with self.connect() as lock_conn:
            try:
                # It is usually a BAD practice to directly interpolate strings into SQL statements,
                # but in this case:
                #  - The lock ID is only given from trusted codes.
                #  - asyncpg does not support parameter interpolation with raw SQL statements.
                async with asyncio.timeout(self.lock_conn_timeout):
                    await lock_conn.exec_driver_sql(
                        f"SELECT pg_advisory_lock({lock_id:d});",
                    )
                    lock_acquired = True
                    yield
            except sa.exc.DBAPIError as e:
                if getattr(e.orig, "pgcode", None) == "55P03":  # lock not available error
                    # This may happen upon shutdown after some time.
                    raise asyncio.CancelledError() from e
                raise
            except asyncio.CancelledError:
                raise
            finally:
                if lock_acquired and not lock_conn.closed:
                    try:
                        await lock_conn.exec_driver_sql(
                            f"SELECT pg_advisory_unlock({lock_id:d})",
                        )
                    except sa.exc.InterfaceError:
                        log.warning(
                            "advisory lock connection already closed; skipping unlock",
                            lock_id=lock_id,
                        )


P = ParamSpec("P")
TQueryResult = TypeVar("TQueryResult")


@overload
async def execute_with_txn_retry[**P, TQueryResult](
    txn_func: Callable[Concatenate[SASession, P], Awaitable[TQueryResult]],
    begin_trx: Callable[..., AbstractAsyncCtxMgr[SASession]],
    connection: SAConnection,
    *args: P.args,
    **kwargs: P.kwargs,
) -> TQueryResult: ...


# Setting "type ignore" here becuase Mypy deduces all fields and attributes in `sqlalchemy` module to `Any` type
# including `SASession` and `SAConnection`.
@overload
async def execute_with_txn_retry[**P, TQueryResult](
    txn_func: Callable[Concatenate[SAConnection, P], Awaitable[TQueryResult]],
    begin_trx: Callable[..., AbstractAsyncCtxMgr[SAConnection]],
    connection: SAConnection,
    *args: P.args,
    **kwargs: P.kwargs,
) -> TQueryResult: ...


# TODO: Allow `SASession` parameter only, remove type overloading and remove `begin_trx` after migrating Core APIs to ORM APIs.
async def execute_with_txn_retry[**P, TQueryResult](
    txn_func: Callable[Concatenate[SASession, P], Awaitable[TQueryResult]]
    | Callable[Concatenate[SAConnection, P], Awaitable[TQueryResult]],
    begin_trx: Callable[..., AbstractAsyncCtxMgr[SASession]]
    | Callable[..., AbstractAsyncCtxMgr[SAConnection]],
    connection: SAConnection,
    *args: P.args,
    **kwargs: P.kwargs,
) -> TQueryResult:
    """
    Execute DB related function by retrying transaction in a given connection.

    The transaction retry resolves Postgres's Serialization error.
    Reference: https://www.postgresql.org/docs/current/mvcc-serialization-failure-handling.html
    """

    result: TQueryResult | Sentinel = Sentinel.TOKEN
    max_attempts = 10
    try:
        async for attempt in AsyncRetrying(
            wait=wait_exponential(multiplier=0.02, min=0.02, max=1.0),
            stop=stop_after_attempt(max_attempts),
            retry=retry_if_exception_type(TryAgain),
        ):
            with attempt:
                try:
                    async with begin_trx(bind=connection) as session_or_conn:
                        result = await txn_func(session_or_conn, *args, **kwargs)  # ty: ignore[invalid-argument-type]
                except DBAPIError as e:
                    if is_db_retry_error(e):
                        raise TryAgain from e
                    raise
    except RetryError as e:
        raise TimeoutError(
            f"DB serialization failed after {max_attempts} retry transactions"
        ) from e
    if result is Sentinel.TOKEN:
        raise TransactionResultError("Transaction did not produce a result")
    return result


def create_async_engine(
    *args: Any,
    _txn_concurrency_threshold: int = 0,
    async_creator: Callable[[], Awaitable[asyncpg.Connection]] | None = None,
    **kwargs: Any,
) -> ExtendedAsyncSAEngine:
    kwargs["future"] = True
    sync_engine: sa.engine.Engine
    if async_creator is not None:
        # Same adaptation as sqlalchemy.ext.asyncio.create_async_engine(async_creator=...)
        kwargs["creator"] = lambda: sync_engine.dialect.loaded_dbapi.connect(
            async_creator_fn=async_creator
        )
    sync_engine = _create_engine(*args, **kwargs)
    return ExtendedAsyncSAEngine(
        sync_engine,
        _txn_concurrency_threshold=_txn_concurrency_threshold,
    )


@actxmgr
async def connect_database(
    db_config: DBConfig,
    isolation_level: str = "SERIALIZABLE",
) -> AsyncGenerator[ExtendedAsyncSAEngine]:
    from .base import pgsql_connect_opts

    db_url = sa.engine.URL.create(
        "postgresql+asyncpg",
        username=db_config.user,
        password=db_config.password,
        database=db_config.name,
    )
    members = [(addr.host, addr.port) for addr in db_config.addrs]

    version_check_db = create_async_engine(
        db_url,
        async_creator=PrimaryMemberConnector(
            members,
            user=db_config.user,
            password=db_config.password,
            database=db_config.name,
            connect_timeout=db_config.connect_timeout,
            connect_kwargs={},
        ).connect,
    )
    async with version_check_db.begin() as conn:
        result = await conn.execute(sa.text("show server_version"))
        version_str: str | None = result.scalar()
        if not version_str:
            raise DatabaseError("cannot fetch server_version")
        major, minor, *_ = map(int, version_str.partition(" ")[0].split("."))
        if (major, minor) < (11, 0):
            pgsql_connect_opts["server_settings"].pop("jit")
    await version_check_db.dispose()

    db = create_async_engine(
        db_url,
        async_creator=PrimaryMemberConnector(
            members,
            user=db_config.user,
            password=db_config.password,
            database=db_config.name,
            connect_timeout=db_config.connect_timeout,
            connect_kwargs=pgsql_connect_opts,
        ).connect,
        pool_size=db_config.pool_size,
        pool_recycle=db_config.pool_recycle,
        pool_pre_ping=db_config.pool_pre_ping,
        max_overflow=db_config.max_overflow,
        json_serializer=functools.partial(json.dumps, cls=ExtendedJSONEncoder),
        isolation_level=isolation_level,
        future=True,
        _txn_concurrency_threshold=max(
            int(db_config.pool_size + max(0, db_config.max_overflow) * 0.5),
            2,
        ),
    )
    FailedBeginInvalidator().listen(db.sync_engine)
    yield db
    await db.dispose()


def _populate_column(column: sa.Column[Any]) -> sa.Column[Any]:
    column_attrs = dict(column.__dict__)
    name = column_attrs.pop("name")
    return sa.Column(name, column.type, **{k: column_attrs[k] for k in column_constraints})


def regenerate_table(table: sa.Table, new_metadata: sa.MetaData) -> sa.Table:
    """
    This function can be used to regenerate table which belongs to SQLAlchemy ORM Class,
    which can be helpful when you're tring to build fresh new table for use on diffrent context
    than main manager logic (e.g. test code).
    Check out tests/test_image.py for more details.
    """
    return sa.Table(
        table.name,
        new_metadata,
        *[_populate_column(c) for c in table.columns],
    )


def agg_to_str(column: sa.Column[Any]) -> sqlalchemy.sql.functions.Function[Any]:
    # https://docs.sqlalchemy.org/en/14/dialects/postgresql.html#sqlalchemy.dialects.postgresql.aggregate_order_by
    return sa.func.string_agg(column, psql.aggregate_order_by(sa.literal_column("','"), column))


def agg_to_array(column: sa.Column[Any]) -> sqlalchemy.sql.functions.Function[Any]:
    return sa.func.array_agg(psql.aggregate_order_by(column, column.asc()))


def is_db_retry_error(e: Exception) -> bool:
    return isinstance(e, DBAPIError) and getattr(e.orig, "pgcode", None) == "40001"
