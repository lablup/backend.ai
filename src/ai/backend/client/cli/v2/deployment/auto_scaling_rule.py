"""User-facing CLI commands for deployment auto-scaling rules."""

from __future__ import annotations

import asyncio
import sys
import uuid
from decimal import Decimal
from typing import Any

import click

from ai.backend.client.cli.v2.helpers import (
    create_v2_registry,
    load_v2_config,
    parse_order_options,
    print_result,
)


def _run_async(coro_fn: Any) -> None:
    from ai.backend.client.exceptions import BackendAPIError

    try:
        asyncio.run(coro_fn())
    except BackendAPIError as e:
        data = e.args[2] if len(e.args) > 2 else {}
        title = data.get("title", "") if isinstance(data, dict) else ""
        msg = data.get("msg", "") if isinstance(data, dict) else ""
        status = e.args[0] if e.args else "?"
        detail = title or msg or str(e)
        click.echo(f"Error ({status}): {detail}", err=True)
        sys.exit(1)


@click.group(name="auto-scaling-rule")
def auto_scaling_rule() -> None:
    """Deployment auto-scaling rule commands."""


@auto_scaling_rule.command()
@click.option(
    "--deployment-id", required=True, type=click.UUID, help="Deployment UUID to attach the rule to."
)
@click.option(
    "--metric-source",
    required=True,
    type=click.Choice(["KERNEL", "INFERENCE_FRAMEWORK", "PROMETHEUS"], case_sensitive=False),
    help="Source of the metric.",
)
@click.option("--metric-name", required=True, type=str, help="Name of the metric to monitor.")
@click.option("--step-size", required=True, type=int, help="Scale step size (>= 1).")
@click.option(
    "--time-window", required=True, type=int, help="Time window in seconds for evaluation (>= 1)."
)
@click.option("--min-threshold", default=None, type=str, help="Minimum threshold for scaling.")
@click.option("--max-threshold", default=None, type=str, help="Maximum threshold for scaling.")
@click.option("--min-replicas", default=None, type=int, help="Minimum number of replicas.")
@click.option("--max-replicas", default=None, type=int, help="Maximum number of replicas.")
@click.option(
    "--prometheus-query-preset-id",
    default=None,
    type=click.UUID,
    help="Prometheus query preset UUID (required when metric source is PROMETHEUS).",
)
def create(
    deployment_id: uuid.UUID,
    metric_source: str,
    metric_name: str,
    step_size: int,
    time_window: int,
    min_threshold: str | None,
    max_threshold: str | None,
    min_replicas: int | None,
    max_replicas: int | None,
    prometheus_query_preset_id: uuid.UUID | None,
) -> None:
    """Create an auto-scaling rule for a deployment."""
    from ai.backend.common.dto.manager.v2.auto_scaling_rule.request import (
        CreateAutoScalingRuleInput,
    )
    from ai.backend.common.dto.manager.v2.auto_scaling_rule.types import AutoScalingMetricSource

    body = CreateAutoScalingRuleInput(
        model_deployment_id=deployment_id,
        metric_source=AutoScalingMetricSource(metric_source.upper()),
        metric_name=metric_name,
        step_size=step_size,
        time_window=time_window,
        min_threshold=Decimal(min_threshold) if min_threshold is not None else None,
        max_threshold=Decimal(max_threshold) if max_threshold is not None else None,
        min_replicas=min_replicas,
        max_replicas=max_replicas,
        prometheus_query_preset_id=prometheus_query_preset_id,
    )

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.create_auto_scaling_rule(body)
            print_result(result)
        finally:
            await registry.close()

    _run_async(_run)


@auto_scaling_rule.command()
@click.argument("deployment_id", type=click.UUID)
@click.option("--limit", type=int, default=20, help="Maximum number of items to return.")
@click.option("--offset", type=int, default=0, help="Number of items to skip.")
@click.option(
    "--order-by",
    multiple=True,
    help="Order by field:direction (e.g., created_at:desc).",
)
@click.option(
    "--last-triggered-at-is-null",
    type=bool,
    default=None,
    help="Filter by last_triggered_at null status (true=never triggered, false=triggered at least once).",
)
def search(
    deployment_id: uuid.UUID,
    limit: int,
    offset: int,
    order_by: tuple[str, ...],
    last_triggered_at_is_null: bool | None,
) -> None:
    """Search auto-scaling rules for a deployment."""
    from ai.backend.common.dto.manager.query import NullableDateTimeFilter
    from ai.backend.common.dto.manager.v2.deployment.request import (
        AutoScalingRuleFilter,
        AutoScalingRuleOrder,
        SearchAutoScalingRulesInput,
    )
    from ai.backend.common.dto.manager.v2.deployment.types import (
        AutoScalingRuleOrderField,
    )

    last_triggered_at_filter = (
        NullableDateTimeFilter(is_null=last_triggered_at_is_null)
        if last_triggered_at_is_null is not None
        else None
    )
    filter_dto = AutoScalingRuleFilter(
        deployment_id=deployment_id,
        last_triggered_at=last_triggered_at_filter,
    )
    orders = (
        parse_order_options(order_by, AutoScalingRuleOrderField, AutoScalingRuleOrder)
        if order_by
        else None
    )

    body = SearchAutoScalingRulesInput(
        filter=filter_dto,
        order=orders,
        limit=limit,
        offset=offset,
    )

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.search_auto_scaling_rules(deployment_id, body)
            print_result(result)
        finally:
            await registry.close()

    _run_async(_run)


@auto_scaling_rule.command()
@click.argument("rule_id", type=click.UUID)
def get(rule_id: uuid.UUID) -> None:
    """Get an auto-scaling rule by ID."""

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.get_auto_scaling_rule(rule_id)
            print_result(result)
        finally:
            await registry.close()

    _run_async(_run)


@auto_scaling_rule.command()
@click.argument("rule_id", type=click.UUID)
@click.option(
    "--metric-source",
    default=None,
    type=click.Choice(["KERNEL", "INFERENCE_FRAMEWORK", "PROMETHEUS"], case_sensitive=False),
    help="Updated metric source.",
)
@click.option("--metric-name", default=None, type=str, help="Updated metric name.")
@click.option("--step-size", default=None, type=int, help="Updated scale step size.")
@click.option("--time-window", default=None, type=int, help="Updated time window in seconds.")
@click.option("--min-threshold", default=None, type=str, help="Updated minimum threshold.")
@click.option("--max-threshold", default=None, type=str, help="Updated maximum threshold.")
@click.option("--min-replicas", default=None, type=int, help="Updated minimum replicas.")
@click.option("--max-replicas", default=None, type=int, help="Updated maximum replicas.")
@click.option(
    "--prometheus-query-preset-id",
    default=None,
    type=click.UUID,
    help="Updated Prometheus query preset UUID (omit = no change).",
)
@click.option(
    "--set-null-min-threshold",
    is_flag=True,
    default=False,
    help="Clear min_threshold. Mutually exclusive with --min-threshold.",
)
@click.option(
    "--set-null-max-threshold",
    is_flag=True,
    default=False,
    help="Clear max_threshold. Mutually exclusive with --max-threshold.",
)
@click.option(
    "--set-null-min-replicas",
    is_flag=True,
    default=False,
    help="Clear min_replicas. Mutually exclusive with --min-replicas.",
)
@click.option(
    "--set-null-max-replicas",
    is_flag=True,
    default=False,
    help="Clear max_replicas. Mutually exclusive with --max-replicas.",
)
@click.option(
    "--set-null-prometheus-query-preset-id",
    is_flag=True,
    default=False,
    help="Clear prometheus_query_preset_id. Mutually exclusive with --prometheus-query-preset-id.",
)
def update(
    rule_id: uuid.UUID,
    metric_source: str | None,
    metric_name: str | None,
    step_size: int | None,
    time_window: int | None,
    min_threshold: str | None,
    max_threshold: str | None,
    min_replicas: int | None,
    max_replicas: int | None,
    prometheus_query_preset_id: uuid.UUID | None,
    set_null_min_threshold: bool,
    set_null_max_threshold: bool,
    set_null_min_replicas: bool,
    set_null_max_replicas: bool,
    set_null_prometheus_query_preset_id: bool,
) -> None:
    """Update an auto-scaling rule."""
    from ai.backend.common.dto.manager.v2.auto_scaling_rule.request import (
        UpdateAutoScalingRuleInput,
    )
    from ai.backend.common.dto.manager.v2.auto_scaling_rule.types import AutoScalingMetricSource
    from ai.backend.common.tristate.unset import UNSET

    if min_threshold is not None and set_null_min_threshold:
        raise click.UsageError(
            "--min-threshold and --set-null-min-threshold are mutually exclusive."
        )
    if max_threshold is not None and set_null_max_threshold:
        raise click.UsageError(
            "--max-threshold and --set-null-max-threshold are mutually exclusive."
        )
    if min_replicas is not None and set_null_min_replicas:
        raise click.UsageError("--min-replicas and --set-null-min-replicas are mutually exclusive.")
    if max_replicas is not None and set_null_max_replicas:
        raise click.UsageError("--max-replicas and --set-null-max-replicas are mutually exclusive.")
    if prometheus_query_preset_id is not None and set_null_prometheus_query_preset_id:
        raise click.UsageError(
            "--prometheus-query-preset-id and --set-null-prometheus-query-preset-id are mutually exclusive."
        )

    body = UpdateAutoScalingRuleInput(
        id=rule_id,
        metric_name=metric_name if metric_name is not None else UNSET,
        step_size=step_size if step_size is not None else UNSET,
        time_window=time_window if time_window is not None else UNSET,
        min_threshold=(
            None
            if set_null_min_threshold
            else Decimal(min_threshold)
            if min_threshold is not None
            else UNSET
        ),
        max_threshold=(
            None
            if set_null_max_threshold
            else Decimal(max_threshold)
            if max_threshold is not None
            else UNSET
        ),
        min_replicas=(
            None if set_null_min_replicas else min_replicas if min_replicas is not None else UNSET
        ),
        max_replicas=(
            None if set_null_max_replicas else max_replicas if max_replicas is not None else UNSET
        ),
        prometheus_query_preset_id=(
            None
            if set_null_prometheus_query_preset_id
            else prometheus_query_preset_id
            if prometheus_query_preset_id is not None
            else UNSET
        ),
    )
    # Passing UNSET here fails validation: CIStrEnum raises TypeError for a non-string value.
    if metric_source is not None:
        body.metric_source = AutoScalingMetricSource(metric_source.upper())

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.update_auto_scaling_rule(rule_id, body)
            print_result(result)
        finally:
            await registry.close()

    _run_async(_run)


@auto_scaling_rule.command()
@click.argument("rule_id", type=click.UUID)
def delete(rule_id: uuid.UUID) -> None:
    """Delete an auto-scaling rule."""
    from ai.backend.common.dto.manager.v2.auto_scaling_rule.request import (
        DeleteAutoScalingRuleInput,
    )

    body = DeleteAutoScalingRuleInput(id=rule_id)

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.delete_auto_scaling_rule(body)
            print_result(result)
        finally:
            await registry.close()

    _run_async(_run)


@auto_scaling_rule.command(name="bulk-delete")
@click.argument("rule_ids", nargs=-1, required=True, type=click.UUID)
def bulk_delete(rule_ids: tuple[uuid.UUID, ...]) -> None:
    """Bulk delete auto-scaling rules."""
    from ai.backend.common.dto.manager.v2.auto_scaling_rule.request import (
        BulkDeleteAutoScalingRulesInput,
    )

    body = BulkDeleteAutoScalingRulesInput(ids=list(rule_ids))

    async def _run() -> None:
        registry = await create_v2_registry(load_v2_config())
        try:
            result = await registry.deployment.bulk_delete_auto_scaling_rules(body)
            print_result(result)
        finally:
            await registry.close()

    _run_async(_run)
