from __future__ import annotations

import logging
import warnings
from typing import TYPE_CHECKING

import click
import graphene

from ai.backend.manager.api.gql_legacy.schema import Mutation, Query

if TYPE_CHECKING:
    from .context import CLIContext

log = logging.getLogger(__spec__.name)  # ty: ignore[missing-union-attribute]


@click.group()
def cli() -> None:
    pass


@cli.command()
@click.pass_obj
def show(_cli_ctx: CLIContext) -> None:
    """Show the legacy GraphQL schema (deprecated: use `mgr api dump-gql-schema`)."""
    warnings.warn(
        "The 'gql' subcommand is deprecated. Use the 'api' subcommand.",
        DeprecationWarning,
        stacklevel=2,
    )
    schema = graphene.Schema(query=Query, mutation=Mutation, auto_camelcase=False)
    log.info("======== GraphQL API Schema ========")
    print(str(schema))
