"""Project (group) export report definition."""

from __future__ import annotations

import json
from decimal import Decimal
from typing import Any

import sqlalchemy as sa
from sqlalchemy.dialects.postgresql import JSONB

from ai.backend.manager.models.association_container_registries_groups.row import (
    AssociationContainerRegistriesGroupsRow,
)
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.resource_group.row import (
    ResourceGroupForProjectRow,
    ResourceGroupRow,
)
from ai.backend.manager.models.resource_policy.row import ProjectResourcePolicyRow
from ai.backend.manager.repositories.base.export import (
    ExportFieldDef,
    ExportFieldType,
    JoinDef,
    ReportDef,
)

# =============================================================================
# Helper Functions
# =============================================================================


def _serialize_json(value: Any) -> str:
    """Serialize value to JSON string, converting sets to lists and Decimals to strings."""
    if not value:
        return ""

    def convert(obj: Any) -> Any:
        if isinstance(obj, Decimal):
            return str(obj)
        if isinstance(obj, set):
            return sorted(obj)
        if isinstance(obj, dict):
            return {k: convert(v) for k, v in obj.items()}
        if isinstance(obj, list):
            return [convert(i) for i in obj]
        return obj

    return json.dumps(convert(dict(value)))


# =============================================================================
# JOIN Definitions
# =============================================================================

# Resource Policy JOIN (N:1, no duplication)
RESOURCE_POLICY_JOIN = JoinDef(
    table=ProjectResourcePolicyRow.__table__,
    condition=ProjectRow.resource_policy == ProjectResourcePolicyRow.name,
)

# Scaling Group JOINs (1:N, causes duplication)
SCALING_GROUP_FOR_PROJECT_JOIN = JoinDef(
    table=ResourceGroupForProjectRow.__table__,
    condition=ProjectRow.id == ResourceGroupForProjectRow.group,
)
SCALING_GROUP_JOIN = JoinDef(
    table=ResourceGroupRow.__table__,
    condition=ResourceGroupForProjectRow.resource_group_id == ResourceGroupRow.id,
)
SCALING_GROUP_JOINS = (SCALING_GROUP_FOR_PROJECT_JOIN, SCALING_GROUP_JOIN)

# Container Registry JOIN (1:N, causes duplication)
# Matches both global registries (available to all projects) and
# explicitly associated registries (via the association table).
_assoc_table = AssociationContainerRegistriesGroupsRow.__table__
CONTAINER_REGISTRY_JOIN = JoinDef(
    table=ContainerRegistryRow.__table__,
    condition=sa.or_(
        ContainerRegistryRow.is_global.is_(True),
        sa
        .select(sa.literal(1))
        .where(
            sa.and_(
                _assoc_table.c.project_id == ProjectRow.id,
                _assoc_table.c.registry_id == ContainerRegistryRow.id,
            ),
        )
        .correlate(ProjectRow.__table__, ContainerRegistryRow.__table__)
        .exists(),
    ),
)

# The project's default registry, as {"registry", "project"}. Correlated to the project
# only, so CONTAINER_REGISTRY_JOIN does not leak into it when both are selected.
DEFAULT_REGISTRY = (
    sa
    .select(
        sa.func.jsonb_build_object(
            "registry",
            ContainerRegistryRow.registry_name,
            "project",
            ContainerRegistryRow.project,
            type_=JSONB,
        )
    )
    .join_from(
        AssociationContainerRegistriesGroupsRow,
        ContainerRegistryRow,
        ContainerRegistryRow.id == AssociationContainerRegistriesGroupsRow.registry_id,
    )
    .where(
        AssociationContainerRegistriesGroupsRow.project_id == ProjectRow.id,
        AssociationContainerRegistriesGroupsRow.is_default,
    )
    .correlate(ProjectRow)
    .scalar_subquery()
)

# Field definitions for project export
PROJECT_FIELDS: list[ExportFieldDef] = [
    ExportFieldDef(
        key="id",
        name="ID",
        description="Project UUID",
        field_type=ExportFieldType.UUID,
        column=ProjectRow.id,
    ),
    ExportFieldDef(
        key="name",
        name="Name",
        description="Project name",
        field_type=ExportFieldType.STRING,
        column=ProjectRow.name,
    ),
    ExportFieldDef(
        key="description",
        name="Description",
        description="Project description",
        field_type=ExportFieldType.STRING,
        column=ProjectRow.description,
    ),
    ExportFieldDef(
        key="domain_name",
        name="Domain",
        description="Domain name",
        field_type=ExportFieldType.STRING,
        column=ProjectRow.domain_name,
    ),
    ExportFieldDef(
        key="is_active",
        name="Active",
        description="Active status",
        field_type=ExportFieldType.BOOLEAN,
        column=ProjectRow.is_active,
    ),
    ExportFieldDef(
        key="total_resource_slots",
        name="Resource Slots",
        description="Total resource slots allocated",
        field_type=ExportFieldType.JSON,
        column=ProjectRow.total_resource_slots,
        formatter=_serialize_json,
    ),
    ExportFieldDef(
        key="created_at",
        name="Created At",
        description="Creation time",
        field_type=ExportFieldType.DATETIME,
        column=ProjectRow.created_at,
        formatter=lambda v: v.isoformat() if v else "",
    ),
    ExportFieldDef(
        key="modified_at",
        name="Modified At",
        description="Last modification time",
        field_type=ExportFieldType.DATETIME,
        column=ProjectRow.updated_at,
        formatter=lambda v: v.isoformat() if v else "",
    ),
    # =========================================================================
    # Folder Host Permission (no JOIN needed, already in ProjectRow as JSONB)
    # =========================================================================
    ExportFieldDef(
        key="allowed_vfolder_hosts",
        name="Allowed VFolder Hosts",
        description="Allowed virtual folder hosts with permissions",
        field_type=ExportFieldType.JSON,
        column=ProjectRow.allowed_vfolder_hosts,
        formatter=_serialize_json,
    ),
    # =========================================================================
    # Default Container Registry (the project's default registry association)
    # =========================================================================
    ExportFieldDef(
        key="container_registry",
        name="Container Registry",
        description="Container registry and project for image commit",
        field_type=ExportFieldType.JSON,
        column=DEFAULT_REGISTRY,
        formatter=_serialize_json,
    ),
    # =========================================================================
    # Resource Policy Fields (N:1, no duplication)
    # =========================================================================
    ExportFieldDef(
        key="resource_policy_name",
        name="Resource Policy Name",
        description="Project resource policy name",
        field_type=ExportFieldType.STRING,
        column=ProjectResourcePolicyRow.name,
        joins=frozenset({RESOURCE_POLICY_JOIN}),
    ),
    ExportFieldDef(
        key="resource_policy_max_vfolder_count",
        name="Resource Policy Max VFolder Count",
        description="Maximum number of virtual folders allowed",
        field_type=ExportFieldType.INTEGER,
        column=ProjectResourcePolicyRow.max_vfolder_count,
        joins=frozenset({RESOURCE_POLICY_JOIN}),
    ),
    ExportFieldDef(
        key="resource_policy_max_quota_scope_size",
        name="Resource Policy Max Quota Scope Size",
        description="Maximum quota scope size in bytes",
        field_type=ExportFieldType.INTEGER,
        column=ProjectResourcePolicyRow.max_quota_scope_size,
        joins=frozenset({RESOURCE_POLICY_JOIN}),
    ),
    ExportFieldDef(
        key="resource_policy_max_network_count",
        name="Resource Policy Max Network Count",
        description="Maximum number of networks allowed",
        field_type=ExportFieldType.INTEGER,
        column=ProjectResourcePolicyRow.max_network_count,
        joins=frozenset({RESOURCE_POLICY_JOIN}),
    ),
    ExportFieldDef(
        key="resource_policy_created_at",
        name="Resource Policy Created At",
        description="Resource policy creation time",
        field_type=ExportFieldType.DATETIME,
        column=ProjectResourcePolicyRow.created_at,
        formatter=lambda v: v.isoformat() if v else "",
        joins=frozenset({RESOURCE_POLICY_JOIN}),
    ),
    # =========================================================================
    # Scaling Group Fields (1:N, causes duplication)
    # =========================================================================
    ExportFieldDef(
        key="scaling_group_name",
        name="Scaling Group Name",
        description="Scaling group name",
        field_type=ExportFieldType.STRING,
        column=ResourceGroupRow.name,
        joins=SCALING_GROUP_JOINS,
    ),
    ExportFieldDef(
        key="scaling_group_description",
        name="Scaling Group Description",
        description="Scaling group description",
        field_type=ExportFieldType.STRING,
        column=ResourceGroupRow.description,
        joins=SCALING_GROUP_JOINS,
    ),
    ExportFieldDef(
        key="scaling_group_is_active",
        name="Scaling Group Is Active",
        description="Scaling group active status",
        field_type=ExportFieldType.BOOLEAN,
        column=ResourceGroupRow.is_active,
        joins=SCALING_GROUP_JOINS,
    ),
    ExportFieldDef(
        key="scaling_group_is_public",
        name="Scaling Group Is Public",
        description="Scaling group public status",
        field_type=ExportFieldType.BOOLEAN,
        column=ResourceGroupRow.is_public,
        joins=SCALING_GROUP_JOINS,
    ),
    ExportFieldDef(
        key="scaling_group_driver",
        name="Scaling Group Driver",
        description="Scaling group driver type",
        field_type=ExportFieldType.STRING,
        column=ResourceGroupRow.driver,
        joins=SCALING_GROUP_JOINS,
    ),
    ExportFieldDef(
        key="scaling_group_scheduler",
        name="Scaling Group Scheduler",
        description="Scaling group scheduler type",
        field_type=ExportFieldType.STRING,
        column=ResourceGroupRow.scheduler,
        joins=SCALING_GROUP_JOINS,
    ),
    ExportFieldDef(
        key="scaling_group_created_at",
        name="Scaling Group Created At",
        description="Scaling group creation time",
        field_type=ExportFieldType.DATETIME,
        column=ResourceGroupRow.created_at,
        formatter=lambda v: v.isoformat() if v else "",
        joins=SCALING_GROUP_JOINS,
    ),
    # =========================================================================
    # Container Registry Fields (1:N, causes duplication)
    # =========================================================================
    ExportFieldDef(
        key="container_registry_id",
        name="Container Registry ID",
        description="Container registry UUID",
        field_type=ExportFieldType.UUID,
        column=ContainerRegistryRow.id,
        joins=(CONTAINER_REGISTRY_JOIN,),
    ),
    ExportFieldDef(
        key="container_registry_url",
        name="Container Registry URL",
        description="Container registry URL",
        field_type=ExportFieldType.STRING,
        column=ContainerRegistryRow.url,
        joins=(CONTAINER_REGISTRY_JOIN,),
    ),
    ExportFieldDef(
        key="container_registry_name",
        name="Container Registry Name",
        description="Container registry name",
        field_type=ExportFieldType.STRING,
        column=ContainerRegistryRow.registry_name,
        joins=(CONTAINER_REGISTRY_JOIN,),
    ),
    ExportFieldDef(
        key="container_registry_type",
        name="Container Registry Type",
        description="Container registry type (docker, harbor, etc.)",
        field_type=ExportFieldType.ENUM,
        column=ContainerRegistryRow.type,
        formatter=lambda v: str(v) if v else "",
        joins=(CONTAINER_REGISTRY_JOIN,),
    ),
    ExportFieldDef(
        key="container_registry_project",
        name="Container Registry Project",
        description="Container registry project",
        field_type=ExportFieldType.STRING,
        column=ContainerRegistryRow.project,
        joins=(CONTAINER_REGISTRY_JOIN,),
    ),
    ExportFieldDef(
        key="container_registry_is_global",
        name="Container Registry Is Global",
        description="Container registry global status",
        field_type=ExportFieldType.BOOLEAN,
        column=ContainerRegistryRow.is_global,
        joins=(CONTAINER_REGISTRY_JOIN,),
    ),
]


# Report definition
PROJECT_REPORT = ReportDef(
    report_key="projects",
    name="Projects",
    description="Project (group) export report",
    select_from=ProjectRow.__table__,
    fields=PROJECT_FIELDS,
)
