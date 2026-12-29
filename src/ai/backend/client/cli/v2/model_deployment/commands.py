"""User-facing CLI commands for the model deployment v2 REST API."""

from __future__ import annotations

from typing import Any
from uuid import UUID

import click


@click.group(name="model-deployment")
def model_deployment() -> None:
    """Model deployment commands."""


@model_deployment.command()
@click.option("--project-id", required=True, type=click.UUID, help="Project UUID.")
@click.option("--name", required=True, type=str, help="Model deployment name.")
@click.option(
    "--resource-group-id", type=click.UUID, help="Resource group UUID. Needed without --recipe."
)
@click.option(
    "--initial-revision",
    type=str,
    help="First model revision as JSON string or @file path. Needed without --recipe.",
)
@click.option("--recipe", type=str, help="Recipe to start from, as JSON string or @file path.")
@click.option("--agent-id", "agent_ids", multiple=True, type=click.UUID, help="Agent UUID to link.")
@click.option("--open-to-public/--no-open-to-public", default=None, help="Open to the public.")
@click.option("--replica-count", type=int, help="Number of replicas.")
@click.option("--revision-history-limit", type=int, help="Number of revisions to keep.")
@click.option("--route-port", type=int, help="Port the route opens.")
@click.option("--strategy", type=str, help="Deployment strategy name.")
@click.option(
    "--strategy-settings", type=str, help="Strategy settings as JSON string or @file path."
)
@click.option("--tag", "tags", multiple=True, type=str, help="Tag (repeatable).")
def create(
    project_id: UUID,
    name: str,
    resource_group_id: UUID | None,
    initial_revision: str | None,
    recipe: str | None,
    agent_ids: tuple[UUID, ...],
    open_to_public: bool | None,
    replica_count: int | None,
    revision_history_limit: int | None,
    route_port: int | None,
    strategy: str | None,
    strategy_settings: str | None,
    tags: tuple[str, ...],
) -> None:
    """Create a model deployment."""

    from ai.backend.client.cli.v2.helpers import (
        create_v2_registry,
        load_model,
        load_v2_config,
        print_result,
        run_async,
    )
    from ai.backend.common.data.entity.agent import AgentUUID
    from ai.backend.common.data.entity.project import ProjectID
    from ai.backend.common.data.entity.resource_group import ResourceGroupID
    from ai.backend.common.dto.manager.v2.model_deployment.request import (
        CreateModelDeploymentInput,
        InitialModelRevisionInput,
        ModelRecipeStartInput,
    )

    body = CreateModelDeploymentInput(
        project_id=ProjectID(project_id),
        name=name,
        resource_group_id=ResourceGroupID(resource_group_id) if resource_group_id else None,
        initial_revision=(
            load_model(initial_revision, InitialModelRevisionInput)
            if initial_revision is not None
            else None
        ),
        recipe=load_model(recipe, ModelRecipeStartInput) if recipe is not None else None,
        agent_ids=[AgentUUID(agent_id) for agent_id in agent_ids] or None,
        open_to_public=open_to_public,
        replica_count=replica_count,
        revision_history_limit=revision_history_limit,
        route_port=route_port,
        strategy=strategy,
        strategy_settings=(
            load_model(strategy_settings, dict[str, Any]) if strategy_settings is not None else None
        ),
        tags=list(tags) or None,
    )

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            print_result(await registry.model_deployment.create(body))
        finally:
            await registry.close()

    run_async(_run)


@model_deployment.command()
@click.argument("model_deployment_id", type=click.UUID)
def get(model_deployment_id: UUID) -> None:
    """Get a model deployment by ID."""

    from ai.backend.client.cli.v2.helpers import (
        create_v2_registry,
        load_v2_config,
        print_result,
        run_async,
    )

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            print_result(await registry.model_deployment.get(model_deployment_id))
        finally:
            await registry.close()

    run_async(_run)


@model_deployment.command()
@click.argument("model_deployment_id", type=click.UUID)
@click.option("--name", type=str, help="New name.")
@click.option("--revision-history-limit", type=int, help="Number of revisions to keep.")
@click.option(
    "--deploying-timeout-seconds",
    type=int,
    help="Seconds a deployment may take before it is rolled back.",
)
@click.option("--strategy", type=str, help="Deployment strategy name.")
@click.option(
    "--strategy-settings", type=str, help="Strategy settings as JSON string or @file path."
)
def update(
    model_deployment_id: UUID,
    name: str | None,
    revision_history_limit: int | None,
    deploying_timeout_seconds: int | None,
    strategy: str | None,
    strategy_settings: str | None,
) -> None:
    """Update a model deployment."""

    from ai.backend.client.cli.v2.helpers import (
        create_v2_registry,
        load_model,
        load_v2_config,
        print_result,
        run_async,
    )
    from ai.backend.common.dto.manager.v2.model_deployment.request import (
        UpdateModelDeploymentInput,
    )
    from ai.backend.common.tristate.unset import UNSET

    body = UpdateModelDeploymentInput(
        name=name if name is not None else UNSET,
        revision_history_limit=(
            revision_history_limit if revision_history_limit is not None else UNSET
        ),
        deploying_timeout_seconds=(
            deploying_timeout_seconds if deploying_timeout_seconds is not None else UNSET
        ),
        strategy=strategy if strategy is not None else UNSET,
        strategy_settings=(
            load_model(strategy_settings, dict[str, Any])
            if strategy_settings is not None
            else UNSET
        ),
    )

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            print_result(await registry.model_deployment.update(model_deployment_id, body))
        finally:
            await registry.close()

    run_async(_run)


@model_deployment.command()
@click.argument("model_deployment_id", type=click.UUID)
@click.option("--force", is_flag=True, help="Do not wait for the resources to be released.")
def terminate(model_deployment_id: UUID, force: bool) -> None:
    """Request the termination of a model deployment."""

    from ai.backend.client.cli.v2.helpers import (
        create_v2_registry,
        load_v2_config,
        print_result,
        run_async,
    )
    from ai.backend.common.dto.manager.v2.model_deployment.request import (
        TerminateModelDeploymentInput,
    )

    body = TerminateModelDeploymentInput(force=True) if force else TerminateModelDeploymentInput()

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            print_result(await registry.model_deployment.terminate(model_deployment_id, body))
        finally:
            await registry.close()

    run_async(_run)


@model_deployment.command()
@click.argument("model_deployment_id", type=click.UUID)
def purge(model_deployment_id: UUID) -> None:
    """Delete a terminated model deployment and its deployment."""

    from ai.backend.client.cli.v2.helpers import (
        create_v2_registry,
        load_v2_config,
        print_result,
        run_async,
    )

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            print_result(await registry.model_deployment.purge(model_deployment_id))
        finally:
            await registry.close()

    run_async(_run)
