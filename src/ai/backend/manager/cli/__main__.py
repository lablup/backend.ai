from __future__ import annotations

import pathlib
from typing import TYPE_CHECKING

import click

from ai.backend.cli.params import BoolExprType, OptionalType
from ai.backend.common.cli import LazyGroup

from .context import CLIContext

if TYPE_CHECKING:
    from ai.backend.logging.structured import StructuredLogger

# LogLevel values for click.Choice - avoid importing ai.backend.logging at module level
_LOG_LEVELS = ["CRITICAL", "ERROR", "WARNING", "INFO", "DEBUG", "TRACE", "NOTSET"]


def _get_logger() -> StructuredLogger:
    import logging

    from ai.backend.logging.structured import StructuredLogger

    return StructuredLogger(logging.getLogger("ai.backend.manager.cli"))


@click.group(invoke_without_command=False, context_settings={"help_option_names": ["-h", "--help"]})
@click.option(
    "-f",
    "--config-path",
    "--config",
    type=click.Path(
        file_okay=True,
        dir_okay=False,
        exists=True,
        path_type=pathlib.Path,
    ),
    default=None,
    help="The config file path. (default: ./manager.toml and /etc/backend.ai/manager.toml)",
)
@click.option(
    "--debug",
    is_flag=True,
    help="Set the logging level to DEBUG",
)
@click.option(
    "--log-level",
    type=click.Choice(_LOG_LEVELS, case_sensitive=False),
    default="NOTSET",
    help="Set the logging verbosity level",
)
@click.pass_context
def main(
    ctx: click.Context,
    log_level: str,
    debug: bool,
    config_path: pathlib.Path | None = None,
) -> None:
    """
    Manager Administration CLI
    """
    from setproctitle import setproctitle

    from ai.backend.logging.types import LogLevel

    setproctitle("backend.ai: manager.cli")
    if debug:
        log_level = "DEBUG"

    ctx.obj = ctx.with_resource(CLIContext(config_path=config_path, log_level=LogLevel(log_level)))


@main.command(
    context_settings=dict(
        ignore_unknown_options=True,
    )
)
@click.option(
    "--psql-container",
    "container_name",
    type=str,
    default=None,
    metavar="ID_OR_NAME",
    help=(
        "Open a postgres client shell using the psql executable "
        "shipped with the given postgres container. "
        'If not set or set as an empty string "", it will auto-detect '
        "the psql container from the halfstack. "
        'If set "-", it will use the host-provided psql executable. '
        "You may append additional arguments passed to the psql cli command. "
        "[default: auto-detect from halfstack]"
    ),
)
@click.option(
    "--psql-help",
    is_flag=True,
    help="Show the help text of the psql command instead of this dbshell command.",
)
@click.argument("psql_args", nargs=-1, type=click.UNPROCESSED)
@click.pass_obj
def dbshell(
    cli_ctx: CLIContext, container_name: str | None, psql_help: bool, psql_args: tuple[str, ...]
) -> None:
    """
    Run the database shell.

    All additional arguments and options except `--psql-container` and `--psql-help` are
    transparently forwarded to the psql command.
    For instance, you can use `-c` to execute a psql/SQL statement on the command line.

    Note that you do not have to specify connection-related options
    because the dbshell command fills them out from the manager configuration.
    """
    import asyncio
    import subprocess
    import sys

    from ai.backend.cli.types import ExitCode

    bootstrap_config = asyncio.run(cli_ctx.get_bootstrap_config())
    db_config = bootstrap_config.db
    _psql_args: list[str]
    if psql_help:
        _psql_args = ["--help"]
    else:
        _psql_args = list(psql_args)
    if not container_name:
        # Try to get the database container name of the halfstack
        candidate_container_names = subprocess.check_output(
            ["docker", "ps", "--format", "{{.Names}}", "--filter", "name=half-db"],
        )
        if not candidate_container_names:
            click.echo(
                "Could not find the halfstack postgres container. "
                "Please set the container name explicitly.",
                err=True,
            )
            sys.exit(ExitCode.FAILURE)
        container_name = None
        name_list = candidate_container_names.decode("utf-8").splitlines()
        for name in name_list:
            if "exporter" in name:
                continue  # Skip exporter containers
            container_name = name
            break
        if not container_name:
            click.echo(
                "Could not find the halfstack postgres container. "
                "Please set the container name explicitly.",
                err=True,
            )
            sys.exit(ExitCode.FAILURE)
    elif container_name == "-":
        # Use the host-provided psql command
        hosts = ",".join(addr.host for addr in db_config.addrs)
        ports = ",".join(str(addr.port) for addr in db_config.addrs)
        cmd = [
            "psql",
            (
                f"postgres://{db_config.user}:{db_config.password}@/{db_config.name}"
                f"?host={hosts}&port={ports}&target_session_attrs=primary"
            ),
            *_psql_args,
        ]
        subprocess.run(cmd, check=False)
        return
    # Use the container to start the psql client command
    _get_logger().info("using the db container", container_name=container_name)
    cmd = [
        "docker",
        "exec",
        "-i",
        "-t",
        container_name,
        "psql",
        "-U",
        db_config.user,
        "-d",
        db_config.name,
        *_psql_args,
    ]
    subprocess.run(cmd, check=False)


@main.command()
@click.pass_obj
def generate_api_keypair(_cli_ctx: CLIContext) -> None:
    """
    Generate a manager API keypair and print it out to stdout.
    """
    from ai.backend.common.auth.keypair import generate_keypair

    _get_logger().info("generating a manager API keypair")
    keypair = generate_keypair()
    ak, sk = keypair.access_key, keypair.secret_key
    print(f"Access Key: {ak} ({len(ak)} bytes)")
    print(f"Secret Key: {sk} ({len(sk)} bytes)")


@main.command()
@click.argument(
    "dst_dir",
    type=click.Path(
        file_okay=False,
        dir_okay=True,
        exists=True,
        writable=True,
        path_type=pathlib.Path,
    ),
)
@click.argument(
    "name",
    type=str,
)
@click.pass_obj
def generate_rpc_keypair(_cli_ctx: CLIContext, dst_dir: pathlib.Path, name: str) -> None:
    """
    Generate a ZeroMQ CURVE keypair for use in manager-agent RPC and print it out to stdout.

    \b
    DST_DIR: The target directory to store .key/.key_secret files
    NAME: The name of generated key files
    """
    from zmq.auth.certs import create_certificates, load_certificate

    from ai.backend.manager.errors.resource import ConfigurationLoadFailed

    _get_logger().info("generating an RPC keypair")
    public_key_path, secret_key_path = create_certificates(dst_dir, name)
    public_key, secret_key = load_certificate(secret_key_path)
    if secret_key is None:
        raise ConfigurationLoadFailed("Failed to load secret key from certificate")
    print(f"Public Key: {public_key.decode('ascii')} (stored at {public_key_path})")
    print(f"Secret Key: {secret_key.decode('ascii')} (stored at {secret_key_path})")


@main.command()
@click.option(
    "-r",
    "--retention",
    type=str,
    default="1yr",
    help=(
        "Age boundary for the Redis kernel-statistics cleanup this command still "
        "owns. e.g., 20d, 1mo, 6mo, 1yr. DB records are purged by the retention "
        "policy sweep (BEP-1063), not this option."
    ),
)
@click.option(
    "-v",
    "--vacuum-full",
    type=OptionalType(BoolExprType),
    default=False,
    help=(
        "Reclaim storage occupied by dead tuples. "
        "If not set or set False, it will run VACUUM without FULL. "
        "If set True, it will run VACUUM FULL. "
        "When VACUUM FULL is being processed, the database is locked. "
        "[default: False]"
    ),
)
@click.pass_obj
def clear_history(cli_ctx: CLIContext, retention: str, vacuum_full: bool) -> None:
    """
    Manual escape hatch over the automated DB record retention policy layer
    (BEP-1063). It triggers an immediate retention sweep (deleting records past
    each enabled policy's age boundary), cleans up terminated-kernel Redis
    statistics (a non-DB store the sweep does not touch), then runs PostgreSQL
    VACUUM / VACUUM FULL to reclaim disk space the sweep never reclaims.
    """
    import asyncio
    from datetime import UTC, datetime

    import sqlalchemy as sa
    from more_itertools import chunked

    from ai.backend.common.validators import TimeDuration
    from ai.backend.manager.models.base import ensure_all_tables_registered
    from ai.backend.manager.models.kernel.row import kernels
    from ai.backend.manager.repositories.db.engine import connect_database, vacuum_db
    from ai.backend.manager.repositories.ops.v2.retention.provider import RetentionOpsProvider
    from ai.backend.manager.repositories.retention.repository import RetentionRepository

    from .context import config_provider_ctx, redis_ctx

    log = _get_logger()
    today = datetime.now(UTC)
    duration = TimeDuration()
    expiration_date = today - duration.check_and_return(retention)
    bootstrap_config = asyncio.run(cli_ctx.get_bootstrap_config())

    async def _clear_redis_history() -> None:
        try:
            async with connect_database(bootstrap_config.db) as db:
                async with db.begin_readonly() as conn:
                    query = (
                        sa
                        .select(kernels.c.id)
                        .select_from(kernels)
                        .where(
                            (kernels.c.terminated_at < expiration_date),
                        )
                    )
                    result = await conn.execute(query)
                    target_kernels = [str(x.id) for x in result.all()]

            delete_count = 0
            async with redis_ctx(cli_ctx) as redis_conn_set:
                if len(target_kernels) > 0:
                    # Apply chunking to avoid excessive length of command params
                    # and indefinite blocking of the Redis server.
                    for kernel_ids in chunked(target_kernels, 32):
                        deleted = await redis_conn_set.stat.delete(kernel_ids)
                        delete_count += deleted
                    log.info(
                        "cleaned up redis statistics records",
                        deleted_count=delete_count,
                        expiration_date=expiration_date,
                    )

                # Sync and compact the persistent database of Redis
                redis_config = await redis_conn_set.stat.config_get(["appendonly"])
                if redis_config.get(b"appendonly") == b"yes":
                    await redis_conn_set.stat.execute_command(["BGREWRITEAOF"])
                    log.info("issued BGREWRITEAOF to the redis database")
                else:
                    await redis_conn_set.stat.execute_command(["BGSAVE", "SCHEDULE"])
                    log.info("issued BGSAVE to the redis database")
        except Exception:
            log.exception("unexpected error while cleaning up redis history")

    async def _force_retention_sweep() -> None:
        log.info("triggering an immediate db record retention sweep")
        # This standalone CLI process has not imported the full model tree, so
        # register every table before the sweep issues its first ORM query.
        ensure_all_tables_registered()
        async with (
            connect_database(bootstrap_config.db) as db,
            config_provider_ctx(cli_ctx) as config_provider,
        ):
            repository = RetentionRepository(RetentionOpsProvider(db), config_provider)
            results = await repository.sweep()
        total_deleted = sum(result.deleted_count for result in results)
        log.info(
            "retention sweep finished",
            deleted_count=total_deleted,
            category_count=len(results),
        )

    asyncio.run(_clear_redis_history())
    asyncio.run(_force_retention_sweep())
    asyncio.run(vacuum_db(bootstrap_config, vacuum_full))


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.dbschema:cli")
def schema() -> None:
    """Command set for managing the database schema."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.etcd:cli")
def etcd() -> None:
    """Command set for putting/getting data to/from etcd."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.fixture:cli")
def fixture() -> None:
    """Command set for managing fixtures."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.seed:cli")
def seed() -> None:
    """Command set for applying seed files."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.api:cli")
def api() -> None:
    """Command set for API schema inspection and manipulation."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.gql:cli")
def gql() -> None:
    """Command set for GraphQL schema."""
    # Deprecated in favor of "api" but kept for backward compatibility


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.image:cli")
def image() -> None:
    """Command set for managing images."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.redis:cli")
def redis() -> None:
    """Command set for Redis related operations."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.agent:cli")
def agent() -> None:
    """Command set for agent related operations."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.scheduler:cli")
def scheduler() -> None:
    """Command set for scheduler related operations."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.config:cli")
def config() -> None:
    """Command set for configuration management."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.dependencies:cli")
def dependencies() -> None:
    """Command set for dependency verification and validation."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.health:cli")
def health() -> None:
    """Command set for health checking."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.secret:cli")
def secret() -> None:
    """Command set for stored secret key encryption."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.ops:cli")
def ops() -> None:
    """Command set for inspecting the wired domain operation catalog."""


@main.group(cls=LazyGroup, import_name="ai.backend.manager.cli.permissions:cli")
def permissions() -> None:
    """Command set for the seed role declaration."""


if __name__ == "__main__":
    main()
