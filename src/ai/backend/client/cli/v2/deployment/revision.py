"""User-facing CLI commands for deployment revisions."""

from __future__ import annotations

import asyncio
import json
from pathlib import Path
from uuid import UUID

import click

from ai.backend.client.cli.v2.helpers import (
    create_v2_registry,
    load_v2_config,
    print_result,
)
from ai.backend.common.config import DEFAULT_SHELL


@click.group()
def revision() -> None:
    """Deployment revision commands."""


@revision.command()
@click.argument("deployment_id", type=str)
@click.option(
    "--config",
    required=True,
    type=str,
    help=(
        "Revision config as JSON string or @file path. model_mount_config is required. "
        "image and model_runtime_config are required unless --preset-id supplies them."
    ),
)
@click.option("--preset-id", default=None, type=str, help="Revision preset UUID to apply.")
@click.option(
    "--auto-activate", is_flag=True, default=False, help="Activate immediately after creation."
)
@click.option(
    "--shell",
    "shell",
    is_flag=False,
    flag_value=DEFAULT_SHELL,
    default=None,
    type=str,
    help=(
        "Shell to wrap the model service command with (`[shell, '-c', command]`). "
        f"Bare --shell uses {DEFAULT_SHELL}. Omit to keep the config/baseline as-is."
    ),
)
@click.option(
    "--no-shell",
    is_flag=True,
    default=False,
    help="Disable shell wrapping.",
)
def add(
    deployment_id: str,
    config: str,
    preset_id: str | None,
    auto_activate: bool,
    shell: str | None,
    no_shell: bool,
) -> None:
    """Add a new revision to a deployment."""

    from ai.backend.common.dto.manager.v2.deployment.request import (
        AddRevisionInput,
    )

    if config.startswith("@"):
        with Path(config[1:]).open() as f:
            data = json.load(f)
    else:
        data = json.loads(config)

    data["deployment_id"] = deployment_id
    if preset_id is not None:
        data["revision_preset_id"] = preset_id
    if auto_activate:
        data.setdefault("options", {})["auto_activate"] = True
    if no_shell and shell is not None:
        raise click.UsageError("--shell and --no-shell are mutually exclusive.")
    if no_shell or shell is not None:
        # Explicit null disables shell wrapping over any baseline in the draft merge.
        # `or {}` also normalizes containers present as explicit null in the config.
        shell_value = None if no_shell else shell
        model_def = data.get("model_definition") or {}
        data["model_definition"] = model_def
        models = model_def.get("models") or [{}]
        model_def["models"] = models
        for model in models:
            if not isinstance(model, dict):
                continue  # let DTO validation report invalid entries
            service = model.get("service") or {}
            model["service"] = service
            service["shell"] = shell_value
    body = AddRevisionInput.model_validate(data)

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.add_revision(UUID(deployment_id), body)
            print_result(result)
        finally:
            await registry.close()

    asyncio.run(_run())


@revision.command()
@click.argument("revision_id", type=str)
def get(revision_id: str) -> None:
    """Get a revision by ID."""

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.get_revision(UUID(revision_id))
            print_result(result)
        finally:
            await registry.close()

    asyncio.run(_run())


@revision.command()
@click.argument("deployment_id", type=str)
def current(deployment_id: str) -> None:
    """Get the current active revision of a deployment."""

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.get_current_revision(UUID(deployment_id))
            print_result(result)
        finally:
            await registry.close()

    asyncio.run(_run())


@revision.command()
@click.argument("deployment_id", type=str)
@click.option(
    "--revision-number", type=int, default=None, help="Filter by revision number (exact match)."
)
@click.option("--limit", type=int, default=20, help="Maximum number of results to return.")
@click.option("--offset", type=int, default=0, help="Number of results to skip.")
def search(deployment_id: str, revision_number: int | None, limit: int, offset: int) -> None:
    """Search revisions for a deployment."""

    from ai.backend.common.dto.manager.query import IntFilter
    from ai.backend.common.dto.manager.v2.deployment.request import (
        AdminSearchRevisionsInput,
        RevisionFilter,
    )

    filter_dto: RevisionFilter | None = None
    if revision_number is not None:
        filter_dto = RevisionFilter(revision_number=IntFilter(equals=revision_number))

    body = AdminSearchRevisionsInput(
        filter=filter_dto,
        limit=limit,
        offset=offset,
    )

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.search_revisions(UUID(deployment_id), body)
            print_result(result)
        finally:
            await registry.close()

    asyncio.run(_run())


@revision.command()
@click.argument("deployment_id", type=str)
@click.argument("revision_id", type=str)
def activate(deployment_id: str, revision_id: str) -> None:
    """Activate a specific revision for a deployment."""

    from ai.backend.common.dto.manager.v2.deployment.request import (
        ActivateRevisionInput,
    )

    body = ActivateRevisionInput(
        deployment_id=UUID(deployment_id),
        revision_id=UUID(revision_id),
    )

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.activate_revision(body)
            print_result(result)
        finally:
            await registry.close()

    asyncio.run(_run())
