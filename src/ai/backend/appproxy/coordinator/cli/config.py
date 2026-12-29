"""
Configuration management CLI commands for Backend.AI AppProxy Coordinator.

This module provides CLI commands for generating and managing configuration files.
"""

import logging
import pathlib

import click

from ai.backend.appproxy.coordinator.config import ServerConfig
from ai.backend.common.cli import LazyGroup
from ai.backend.common.configs.generator import (
    GeneratorConfig,
    TOMLGenerator,
)
from ai.backend.common.configs.generator.cli import render
from ai.backend.common.meta import ConfigEnvironment
from ai.backend.logging.structured import StructuredLogger

from .context import CLIContext

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


@click.group()
def cli() -> None:
    """Configuration management commands."""
    pass


@cli.command()
@click.option(
    "-o",
    "--output",
    type=click.Path(
        file_okay=True,
        dir_okay=False,
        writable=True,
        path_type=pathlib.Path,
    ),
    default="./configs/app-proxy-coordinator/sample.toml.j2",
    help=(
        "Output path for the generated sample template. "
        "(default: ./configs/app-proxy-coordinator/sample.toml.j2)"
    ),
)
@click.option(
    "-e",
    "--env",
    type=click.Choice(["local", "prod"]),
    default="prod",
    help="Target environment for example values. (default: prod)",
)
@click.option(
    "--overwrite",
    is_flag=True,
    help="Overwrite the output file if it already exists.",
)
@click.option(
    "--unmask-secrets",
    is_flag=True,
    help="Show actual secret values instead of masking them.",
)
@click.pass_obj
def generate_sample(
    _cli_ctx: CLIContext,
    output: pathlib.Path,
    env: str,
    overwrite: bool,
    unmask_secrets: bool,
) -> None:
    """
    Generate a sample configuration template from the ServerConfig schema.

    This command creates a TOML configuration file with environment-specific examples
    (local or prod), proper secret masking, and comprehensive documentation from
    BackendAIConfigMeta annotations.

    \b
    Features:
    - Environment-specific examples (--env local|prod)
    - Secret field masking (use --unmask-secrets to show actual values)
    - Comprehensive field documentation from BackendAIConfigMeta
    """
    if output.exists() and not overwrite:
        click.echo(
            f"Error: Output file '{output}' already exists. Use --overwrite to replace it.",
            err=True,
        )
        return

    header_comment = f"""
Backend.AI AppProxy Coordinator Configuration ({env.upper()} Environment)

This is a sample configuration template for the Backend.AI AppProxy Coordinator.
Write a configuration file with `./backend.ai app-proxy-coordinator config render -t <template> -a NAME=VALUE -o <output>`.
All configuration options are documented with their descriptions,
default values, and environment-specific examples.

Generated using BackendAIConfigMeta annotations.
"""

    config_env = ConfigEnvironment.LOCAL if env == "local" else ConfigEnvironment.PROD

    try:
        generator_config = GeneratorConfig(
            mask_secrets=not unmask_secrets,
            include_version_comments=True,
        )
        generator = TOMLGenerator(env=config_env, config=generator_config)
        generator.generate_to_file(ServerConfig, output, header=header_comment.strip())
        log.info("sample configuration file generated", output_path=output)
    except Exception as e:
        raise click.ClickException(f"Failed to generate sample configuration: {e}") from e


@cli.group(
    cls=LazyGroup,
    import_name="ai.backend.appproxy.coordinator.cli.config_migrate:cli",
)
def migrate() -> None:
    """Migrate legacy configuration fields."""


cli.add_command(render)

if __name__ == "__main__":
    cli()
