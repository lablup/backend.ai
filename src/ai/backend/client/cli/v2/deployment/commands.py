"""User-facing CLI commands for the deployment v2 REST API."""

from __future__ import annotations

import asyncio
import json
from uuid import UUID

import click

from ai.backend.client.cli.v2.helpers import (
    EntityLabelTerm,
    create_v2_registry,
    entity_label_filter_options,
    entity_label_relations,
    load_v2_config,
    print_result,
)
from ai.backend.common.data.model_deployment.types import ModelDeploymentStatus


@click.group()
def deployment() -> None:
    """Deployment management commands."""


@deployment.command(name="project-search")
@click.argument("project_id", type=str)
@click.option("--limit", type=int, default=20, help="Maximum items to return.")
@click.option("--offset", type=int, default=0, help="Number of items to skip.")
@click.option(
    "--order-by",
    multiple=True,
    help="Order by field:direction (e.g., name:asc, created_at:desc).",
)
@click.option("--name-contains", default=None, type=str, help="Filter by name (contains).")
@click.option(
    "--status",
    type=click.Choice([status.value for status in ModelDeploymentStatus], case_sensitive=False),
    multiple=True,
    help="Filter by status (repeatable, e.g., --status DEPLOYING --status READY).",
)
@click.option(
    "--open-to-public",
    default=None,
    type=bool,
    help="Filter by public access (true/false).",
)
@entity_label_filter_options
def project_search(
    project_id: str,
    limit: int,
    offset: int,
    order_by: tuple[str, ...],
    name_contains: str | None,
    status: tuple[str, ...],
    open_to_public: bool | None,
    label: tuple[EntityLabelTerm, ...],
) -> None:
    """Search deployments within a project."""

    from ai.backend.common.dto.manager.query import StringFilter
    from ai.backend.common.dto.manager.v2.deployment.request import (
        AdminSearchDeploymentsInput,
        DeploymentFilter,
        DeploymentOrder,
        DeploymentStatusFilter,
    )
    from ai.backend.common.dto.manager.v2.deployment.types import DeploymentOrderField

    relations = entity_label_relations(label)
    filter_dto: DeploymentFilter | None = None
    if relations or name_contains or status or open_to_public is not None:
        filter_dto = DeploymentFilter(
            name=StringFilter(contains=name_contains) if name_contains else None,
            status=DeploymentStatusFilter(in_=list(status)) if status else None,
            open_to_public=open_to_public,
            AND=[DeploymentFilter(labels=rel) for rel in relations] or None,
        )

    orders: list[DeploymentOrder] | None = None
    if order_by:
        from ai.backend.common.dto.manager.v2.common import OrderDirection

        parsed: list[DeploymentOrder] = []
        for spec in order_by:
            parts = spec.split(":")
            field_name = parts[0]
            direction = OrderDirection(parts[1].lower()) if len(parts) > 1 else OrderDirection.DESC
            parsed.append(
                DeploymentOrder(field=DeploymentOrderField(field_name), direction=direction)
            )
        orders = parsed

    body = AdminSearchDeploymentsInput(
        filter=filter_dto,
        order=orders,
        limit=limit,
        offset=offset,
    )

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.project_search(UUID(project_id), body)
            print_result(result)
        finally:
            await registry.close()

    asyncio.run(_run())


@deployment.command()
@click.argument("deployment_id", type=str)
def get(deployment_id: str) -> None:
    """Get a deployment by ID."""

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.get(UUID(deployment_id))
            print_result(result)
        finally:
            await registry.close()

    asyncio.run(_run())


@deployment.command()
@click.option("--name", required=True, type=str, help="Deployment name.")
@click.option("--project-id", required=True, type=str, help="Project (group) UUID.")
@click.option("--domain-name", default="default", type=str, help="Domain name.")
@click.option("--resource-group", required=True, type=str, help="Resource group name.")
@click.option(
    "--designated-agent",
    "designated_agents",
    multiple=True,
    type=click.UUID,
    help="UUID of an agent of the resource group to place route sessions on. Repeatable.",
)
@click.option("--replicas", default=0, type=int, help="Number of replicas.")
@click.option("--open-to-public", default=False, is_flag=True, help="Make publicly accessible.")
@click.option(
    "--strategy",
    default="ROLLING",
    type=click.Choice(["ROLLING", "BLUE_GREEN"], case_sensitive=False),
    help="Deployment strategy.",
)
@click.option(
    "--initial-revision",
    default=None,
    type=str,
    help="Initial revision as JSON string or @file path. If omitted, deployment starts without a revision.",
)
def create(
    name: str,
    project_id: str,
    domain_name: str,
    resource_group: str,
    designated_agents: tuple[UUID, ...],
    replicas: int,
    open_to_public: bool,
    strategy: str,
    initial_revision: str | None,
) -> None:
    """Create a deployment."""

    from pathlib import Path

    from ai.backend.common.data.entity.resource_group import ResourceGroupName
    from ai.backend.common.data.model_deployment.types import DeploymentStrategy
    from ai.backend.common.dto.manager.v2.deployment.request import (
        CreateDeploymentInput,
        CreateRevisionInput,
        DeploymentStrategyInput,
        ModelDeploymentMetadataInput,
        ModelDeploymentNetworkAccessInput,
    )

    revision_dto: CreateRevisionInput | None = None
    if initial_revision is not None:
        if initial_revision.startswith("@"):
            with Path(initial_revision[1:]).open() as f:
                rev_data = json.load(f)
        else:
            rev_data = json.loads(initial_revision)
        revision_dto = CreateRevisionInput.model_validate(rev_data)

    body = CreateDeploymentInput(
        metadata=ModelDeploymentMetadataInput(
            project_id=project_id,
            domain_name=domain_name,
            resource_group_name=ResourceGroupName(resource_group),
            designated_agent_ids=list(designated_agents) or None,
            name=name,
        ),
        network_access=ModelDeploymentNetworkAccessInput(
            open_to_public=open_to_public,
        ),
        default_deployment_strategy=DeploymentStrategyInput(
            type=DeploymentStrategy(strategy),
        ),
        replica_count=replicas,
        initial_revision=revision_dto,
    )

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.create(body)
            print_result(result)
        finally:
            await registry.close()

    asyncio.run(_run())


@deployment.command(name="estimate-memory")
@click.option("--project-id", required=True, type=str, help="Project (group) UUID.")
@click.option("--resource-group", required=True, type=str, help="Resource group name.")
@click.option(
    "--designated-agent",
    "designated_agents",
    multiple=True,
    type=click.UUID,
    help="UUID of an agent of the resource group to place route sessions on. Repeatable.",
)
@click.option(
    "--revision",
    required=True,
    type=str,
    help="Revision as JSON string or @file path, the same input as the initial revision of create.",
)
def estimate_memory(
    project_id: str,
    resource_group: str,
    designated_agents: tuple[UUID, ...],
    revision: str,
) -> None:
    """Estimate the memory a deployment needs, before it is created."""

    from pathlib import Path

    from ai.backend.common.data.entity.resource_group import ResourceGroupName
    from ai.backend.common.dto.manager.v2.deployment.request import CreateRevisionInput
    from ai.backend.common.dto.manager.v2.deployment_memory_estimate.request import (
        EstimateDeploymentMemoryInput,
    )

    if revision.startswith("@"):
        with Path(revision[1:]).open() as f:
            rev_data = json.load(f)
    else:
        rev_data = json.loads(revision)

    body = EstimateDeploymentMemoryInput(
        project_id=UUID(project_id),
        resource_group_name=ResourceGroupName(resource_group),
        designated_agent_ids=list(designated_agents) or None,
        revision=CreateRevisionInput.model_validate(rev_data),
    )

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.estimate_memory(body)
            print_result(result)
        finally:
            await registry.close()

    asyncio.run(_run())


@deployment.command()
@click.argument("deployment_id", type=str)
@click.option("--name", default=None, type=str, help="Updated deployment name.")
@click.option("--replicas", default=None, type=int, help="Number of replicas.")
@click.option("--open-to-public", default=None, type=bool, help="Network visibility.")
@click.option("--preferred-domain-name", default=None, type=str, help="Preferred domain name.")
@click.option(
    "--designated-agent",
    "designated_agents",
    multiple=True,
    type=click.UUID,
    help="Replace the designated agents with these UUIDs. Repeatable.",
)
@click.option(
    "--clear-designated-agents",
    is_flag=True,
    default=False,
    help="Remove every designated agent.",
)
def update(
    deployment_id: str,
    name: str | None,
    replicas: int | None,
    open_to_public: bool | None,
    preferred_domain_name: str | None,
    designated_agents: tuple[UUID, ...],
    clear_designated_agents: bool,
) -> None:
    """Update deployment metadata."""
    if designated_agents and clear_designated_agents:
        raise click.BadParameter(
            "--designated-agent and --clear-designated-agents are mutually exclusive"
        )

    from ai.backend.common.dto.manager.v2.deployment.request import (
        UpdateDeploymentInput,
    )
    from ai.backend.common.tristate.unset import UNSET

    body = UpdateDeploymentInput(
        name=name if name is not None else UNSET,
        replica_count=replicas if replicas is not None else UNSET,
        open_to_public=open_to_public if open_to_public is not None else UNSET,
        preferred_domain_name=(
            preferred_domain_name if preferred_domain_name is not None else UNSET
        ),
        designated_agent_ids=(
            []
            if clear_designated_agents
            else list(designated_agents)
            if designated_agents
            else UNSET
        ),
    )

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.update(UUID(deployment_id), body)
            print_result(result)
        finally:
            await registry.close()

    asyncio.run(_run())


@deployment.command()
@click.argument("deployment_id", type=str)
def delete(deployment_id: str) -> None:
    """Delete a deployment by ID."""

    async def _run() -> None:
        from ai.backend.common.dto.manager.v2.deployment.request import (
            DeleteDeploymentInput,
        )

        body = DeleteDeploymentInput(id=UUID(deployment_id))
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.delete(body)
            print_result(result)
        finally:
            await registry.close()

    asyncio.run(_run())
