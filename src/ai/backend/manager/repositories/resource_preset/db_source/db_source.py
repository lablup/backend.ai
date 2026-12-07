"""Database source for resource preset repository operations."""

from __future__ import annotations

import logging
from collections.abc import Mapping
from decimal import Decimal
from typing import Any, cast
from uuid import UUID

import sqlalchemy as sa
from sqlalchemy.ext.asyncio import AsyncSession as SASession

from ai.backend.common.data.entity.domain import DomainName
from ai.backend.common.data.entity.global_entity import GlobalEntityName
from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.resource_group import ResourceGroupName
from ai.backend.common.data.entity.resource_preset import ResourcePresetID
from ai.backend.common.data.entity.types import EntityIdentifier
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.exception import InvalidAPIParameters
from ai.backend.common.types import (
    DefaultForUnspecified,
    ResourceSlot,
    SlotName,
    SlotQuantity,
    SlotTypes,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.data.agent.types import AgentStatus
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.permission.global_entity import global_entity_id
from ai.backend.manager.data.resource_preset.types import (
    ResourcePresetData,
)
from ai.backend.manager.errors.resource import (
    DomainNotFound,
    InvalidPresetQuery,
    ProjectNotFound,
    ResourceGroupNotFound,
    ResourcePresetNotFound,
)
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.domain.lookups import DomainNameLookup
from ai.backend.manager.models.domain.row import domains
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.lookups import ProjectNameInDomainLookup
from ai.backend.manager.models.project.row import groups
from ai.backend.manager.models.resource_group.lookups import ResourceGroupNameLookup
from ai.backend.manager.models.resource_group.searchers import AllowedResourceGroupsSearch
from ai.backend.manager.models.resource_policy.row import KeyPairResourcePolicyRow
from ai.backend.manager.models.resource_preset.creators import ResourcePresetCreator
from ai.backend.manager.models.resource_preset.purgers import ResourcePresetPurger
from ai.backend.manager.models.resource_preset.queriers import ResourcePresetQuerier
from ai.backend.manager.models.resource_preset.row import ResourcePresetRow
from ai.backend.manager.models.resource_preset.searchable_fields import (
    ResourcePresetSearchableFields,
)
from ai.backend.manager.models.resource_preset.updaters import (
    ResourcePresetResourceGroupUpdater,
    ResourcePresetUpdater,
)
from ai.backend.manager.models.resource_slot.row import (
    AgentResourceRow,
    ResourceAllocationRow,
    ResourceSlotTypeRow,
)
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.virtual_entity.queries import user_scope_membership_exists
from ai.backend.manager.repositories.ops.v2.share.provider import ShareOpsProvider
from ai.backend.manager.repositories.ops.v2.share.write import V2ShareWriteOps
from ai.backend.manager.repositories.resource_slot.types import (
    add_quantities,
    min_quantities,
    quantities_ge,
    resource_slot_to_quantities,
    subtract_quantities,
)

from .types import (
    CheckPresetsDBData,
    DomainNameFilter,
    GroupIdFilter,
    KeypairResourceData,
    NonPrivateSessionFilter,
    PerResourceGroupResourceData,
    PresetAllocatabilityData,
    ResourceOccupancyFilter,
    ResourceUsageData,
    UserIdFilter,
)

log = StructuredLogger(logging.getLogger(__spec__.name))


class ResourcePresetDBSource:
    """Database source for resource preset operations."""

    _db: ExtendedAsyncSAEngine
    _v2_ops: ShareOpsProvider

    def __init__(
        self,
        db: ExtendedAsyncSAEngine,
        v2_ops: ShareOpsProvider,
    ) -> None:
        self._db = db
        self._v2_ops = v2_ops

    async def create_preset(self, creator: ResourcePresetCreator) -> ResourcePresetData:
        """
        Creates a new resource preset.
        Raises ResourcePresetConflict if a preset with the same name and scaling group already exists.
        """
        async with self._v2_ops.write_ops() as w:
            return await w.create_entity(creator)

    async def get_preset_by_id(self, preset_id: UUID) -> ResourcePresetData:
        """
        Gets a resource preset by ID.
        Raises ResourcePresetNotFound if the preset doesn't exist.
        """
        async with self._db.begin_readonly_session_read_committed() as session:
            preset_row = await self._get_preset_by_id(session, preset_id)
            if preset_row is None:
                raise ResourcePresetNotFound()
            return ResourcePresetSearchableFields.own.to_data(preset_row)

    async def get_preset_by_name(self, name: str) -> ResourcePresetData:
        """
        Gets a resource preset by name.
        Raises ResourcePresetNotFound if the preset doesn't exist.
        """
        async with self._db.begin_readonly_session_read_committed() as session:
            preset_row = await self._get_preset_by_name(session, name)
            if preset_row is None:
                raise ResourcePresetNotFound()
            return ResourcePresetSearchableFields.own.to_data(preset_row)

    async def get_preset_by_id_or_name(
        self, preset_id: UUID | None, name: str | None
    ) -> ResourcePresetData:
        """
        Gets a resource preset by ID or name.
        ID takes precedence if both are provided.
        Raises ResourcePresetNotFound if the preset doesn't exist.
        """
        async with self._db.begin_readonly_session_read_committed() as session:
            preset_row = await self._get_preset_by_id_or_name(session, preset_id, name)
            return ResourcePresetSearchableFields.own.to_data(preset_row)

    async def _get_preset_by_id_or_name(
        self, db_sess: SASession, preset_id: UUID | None, name: str | None
    ) -> ResourcePresetRow:
        if preset_id is not None:
            preset_row = await self._get_preset_by_id(db_sess, preset_id)
        elif name is not None:
            preset_row = await self._get_preset_by_name(db_sess, name)
        else:
            raise InvalidPresetQuery("Either preset_id or name must be provided")

        if preset_row is None:
            raise ResourcePresetNotFound()
        return preset_row

    async def update_preset(self, updater: ResourcePresetUpdater) -> ResourcePresetData:
        """
        Modifies an existing resource preset.
        Raises ResourcePresetNotFound if the preset doesn't exist.
        """
        async with self._v2_ops.write_ops() as w:
            preset = await w.update_data(updater)
        if preset is None:
            raise ResourcePresetNotFound(f"Resource preset with ID {updater.preset_id} not found.")
        return preset

    async def set_preset_resource_group(
        self, updater: ResourcePresetResourceGroupUpdater
    ) -> ResourcePresetData:
        """Write the preset's resource group and move it to the scope that group stands
        for, in one transaction. Membership of `global` is left as it is.
        """
        async with self._v2_ops.write_ops() as w:
            before = await w.query_data(ResourcePresetQuerier(preset_id=updater.preset_id))
            if before is None:
                raise ResourcePresetNotFound(
                    f"Resource preset with ID {updater.preset_id} not found."
                )
            preset = await w.update_data(updater)
            if preset is None:
                raise ResourcePresetNotFound(
                    f"Resource preset with ID {updater.preset_id} not found."
                )
            leaving = await self._preset_scope(w, before.resource_group_name)
            landing = await self._preset_scope(w, preset.resource_group_name)
            if leaving != landing:
                await w.remove_membership([leaving], [updater.preset_id])
                await w.add_membership([landing], [updater.preset_id])
            return preset

    async def _preset_scope(
        self, w: V2ShareWriteOps, resource_group_name: str | None
    ) -> EntityIdentifier:
        """The scope a preset belongs to: `public` while it is bound to no resource
        group, that resource group once it is."""
        if resource_group_name is None:
            return global_entity_id(GlobalEntityName.PUBLIC)
        resource_group_id = await w.lookup_entity_id(
            ResourceGroupNameLookup(name=ResourceGroupName(resource_group_name))
        )
        if resource_group_id is None:
            raise ResourceGroupNotFound(resource_group_name)
        return resource_group_id

    async def delete_preset(self, preset_id: ResourcePresetID) -> ResourcePresetData:
        """
        Deletes a resource preset.
        Returns the deleted preset data.
        Raises ResourcePresetNotFound if the preset doesn't exist.
        """
        async with self._v2_ops.write_ops() as w:
            data = await w.purge_entity(ResourcePresetPurger(preset_id=preset_id))
        if data is None:
            raise ResourcePresetNotFound(f"Resource preset with ID {preset_id} not found.")
        return data

    async def list_presets(
        self, resource_group_name: str | None = None
    ) -> list[ResourcePresetData]:
        """
        Lists all resource presets.
        If scaling_group_name is provided, returns presets for that scaling group and global presets.
        """
        async with self._db.begin_readonly_session_read_committed() as session:
            query = sa.select(ResourcePresetRow)
            if resource_group_name is not None:
                query = query.where(
                    sa.or_(
                        ResourcePresetRow.scaling_group_name.is_(None),
                        ResourcePresetRow.scaling_group_name == resource_group_name,
                    )
                )
            else:
                query = query.where(ResourcePresetRow.scaling_group_name.is_(None))

            presets = []
            async for row in await session.stream_scalars(query):
                presets.append(ResourcePresetSearchableFields.own.to_data(row))

        return presets

    async def known_slot_types(self) -> Mapping[SlotName, SlotTypes]:
        """
        The system-wide registry of enabled resource slot types.
        """
        async with self._db.begin_readonly_session_read_committed() as session:
            stmt = sa.select(ResourceSlotTypeRow.slot_name, ResourceSlotTypeRow.slot_type).where(
                ResourceSlotTypeRow.enabled.is_(True)
            )
            rows = (await session.execute(stmt)).all()
        return {SlotName(row.slot_name): SlotTypes(row.slot_type) for row in rows}

    async def check_presets_data(
        self,
        user_id: UUID,
        group_name: str | None,
        group_id: UUID | None,
        domain_name: str,
        known_slot_types: Mapping[SlotName, SlotTypes],
        resource_group: str | None = None,
        *,
        is_superadmin: bool = False,
    ) -> CheckPresetsDBData:
        """
        Fetch all data needed for checking presets from database.
        This includes resource limits, occupancy, and preset allocatability.

        A `group_name` is looked up in `domain_name`. A `group_id` may be in any domain,
        and the project's domain replaces `domain_name` for the limits and occupancy.
        """
        project_id: ProjectID | None = None
        if group_id is not None:
            # Read before `read_ops` takes its connection, so one request holds one at a time.
            async with self._db.begin_readonly_session() as conn:
                project_domain = await conn.scalar(
                    sa.select(groups.c.domain_name).where(groups.c.id == group_id)
                )
            if project_domain is None:
                raise ProjectNotFound(f"Project not found (id: {group_id})")
            project_id = ProjectID(group_id)
            domain_name = project_domain
        elif group_name is None:
            raise InvalidAPIParameters("Give exactly one of group and group_id.")
        async with self._v2_ops.read_ops() as r:
            domain_id = await r.lookup_entity_id(DomainNameLookup(name=DomainName(domain_name)))
            if domain_id is None:
                raise DomainNotFound(f"Domain not found (name: {domain_name})")
            if project_id is None:
                looked_up = await r.lookup_entity_id(
                    ProjectNameInDomainLookup(
                        domain_name=DomainName(domain_name), project_name=str(group_name)
                    )
                )
                if looked_up is None:
                    raise ProjectNotFound(f"Project not found (name: {group_name})")
                project_id = looked_up
            search = AllowedResourceGroupsSearch(
                domain_id=domain_id, project_ids=[project_id], user_id=UserID(user_id)
            )
            allowed = await r.search_with_scopes(search.operation_scopes(), search.searcher())
        async with self._db.begin_readonly_session() as conn:
            # Fetch all database data at once
            return await self._fetch_all_check_presets_data(
                conn,
                [rg.name for rg in allowed.items],
                user_id,
                project_id,
                domain_name,
                known_slot_types,
                resource_group,
                is_superadmin=is_superadmin,
            )

    async def _get_group_info(
        self,
        db_sess: SASession,
        user_id: UUID,
        project_id: UUID,
        *,
        is_superadmin: bool,
    ) -> tuple[UUID, Mapping[str, str]]:
        """
        Get group ID and resource slots for a project.

        :raises ProjectNotFound: If the project does not exist, or the user is neither a
            member nor a superadmin
        """
        query = sa.select(groups.c.id, groups.c.total_resource_slots).where(
            groups.c.id == project_id
        )
        if not is_superadmin:
            query = query.where(
                user_scope_membership_exists(ProjectEntityType(), groups.c.id, user_id)
            )
        result = await db_sess.execute(query)
        row = result.first()
        if row is None:
            raise ProjectNotFound(f"Project not found (id: {project_id})")

        return row.id, row.total_resource_slots

    async def _get_domain_resource_slots(
        self,
        db_sess: SASession,
        domain_name: str,
        known_slot_types: Mapping[SlotName, SlotTypes],
    ) -> ResourceUsageData:
        """
        Get domain resource slots.

        :param db_sess: Database session
        :param domain_name: Domain name
        :return: ResourceUsageData with domain resource slots
        """
        query = sa.select(domains.c.total_resource_slots).where(domains.c.name == domain_name)
        result = await db_sess.execute(query)
        row = result.first()
        if row is None:
            raise DomainNotFound(f"Domain not found (name: {domain_name})")
        domain_resource_slots = row[0]
        if domain_resource_slots is None:
            raise DomainNotFound(f"Domain not found (name: {domain_name})")
        domain_resource_policy = {
            "total_resource_slots": domain_resource_slots,
            "default_for_unspecified": DefaultForUnspecified.UNLIMITED,
        }
        limits_slot = ResourceSlot.from_policy(
            domain_resource_policy, cast(Mapping[str, Any], known_slot_types)
        )
        limits = resource_slot_to_quantities(limits_slot)
        occupied = await self._get_resource_occupancy(
            db_sess, known_slot_types, filters=[DomainNameFilter(domain_name)]
        )
        remaining = subtract_quantities(limits, occupied)
        return ResourceUsageData(
            limits=limits,
            occupied=occupied,
            remaining=remaining,
        )

    async def _get_user_session_occupancy_per_sgroup(
        self,
        db_sess: SASession,
        user_id: UUID,
        sgroup_names: list[str],
        known_slot_types: Mapping[SlotName, SlotTypes],
    ) -> dict[str, list[SlotQuantity]]:
        """
        Get user's session resource occupancy per scaling group.

        Uses normalized resource_allocations table joined with kernels, sessions,
        and resource_slot_types for rank ordering.

        :param db_sess: Database session
        :param user_id: User ID
        :param sgroup_names: List of scaling group names
        :param known_slot_types: Known slot types for initialization
        :return: Dictionary of scaling group name to occupied resources
        """
        rst = ResourceSlotTypeRow.__table__
        j = (
            sa.join(
                ResourceAllocationRow, KernelRow, ResourceAllocationRow.kernel_id == KernelRow.id
            )
            .join(SessionRow, KernelRow.session_id == SessionRow.id)
            .join(rst, ResourceAllocationRow.slot_name == rst.c.slot_name)
        )
        effective_amount = sa.func.coalesce(
            ResourceAllocationRow.used, ResourceAllocationRow.requested
        )
        query = (
            sa.select(
                SessionRow.scaling_group_name,
                ResourceAllocationRow.slot_name,
                sa.func.sum(effective_amount).label("total"),
            )
            .select_from(j)
            .where(
                (KernelRow.user_uuid == user_id)
                & (ResourceAllocationRow.free_at.is_(None))
                & (
                    KernelRow.status.in_(
                        KernelStatus.resource_occupied_statuses()
                        | KernelStatus.resource_requested_statuses()
                    )
                )
                & (SessionRow.scaling_group_name.in_(sgroup_names))
            )
            .group_by(SessionRow.scaling_group_name, ResourceAllocationRow.slot_name, rst.c.rank)
            .order_by(SessionRow.scaling_group_name, rst.c.rank)
        )
        result = await db_sess.execute(query)

        per_sgroup_occupancy: dict[str, list[SlotQuantity]] = {sg: [] for sg in sgroup_names}
        for row in result:
            if row.total is not None:
                per_sgroup_occupancy[row.scaling_group_name].append(
                    SlotQuantity(row.slot_name, row.total)
                )

        # Fill missing slot types with zero for each scaling group so callers always
        # receive a complete list of known slots (not an empty list when no sessions exist).
        for sg in sgroup_names:
            existing_slots = {sq.slot_name for sq in per_sgroup_occupancy[sg]}
            for slot_name in known_slot_types.keys():
                if str(slot_name) not in existing_slots:
                    per_sgroup_occupancy[sg].append(SlotQuantity(str(slot_name), Decimal(0)))

        return per_sgroup_occupancy

    async def _get_agent_available_resources(
        self,
        db_sess: SASession,
        sgroup_names: list[str],
        known_slot_types: Mapping[SlotName, SlotTypes],
    ) -> tuple[dict[str, list[SlotQuantity]], list[list[SlotQuantity]]]:
        """
        Get available resources from agents in given scaling groups.

        Uses normalized agent_resources table joined with resource_slot_types
        for rank ordering. Calculates remaining resources (capacity - used)
        per agent, then aggregates per scaling group.

        :param db_sess: Database session
        :param sgroup_names: List of scaling group names
        :param known_slot_types: Known slot types for initialization
        :return: Tuple of (per_sgroup_remaining, agent_slots_list)
        """
        rst = ResourceSlotTypeRow.__table__
        j = sa.join(AgentResourceRow, AgentRow, AgentResourceRow.agent_id == AgentRow.id).join(
            rst, AgentResourceRow.slot_name == rst.c.slot_name
        )
        query = (
            sa.select(
                AgentRow.id.label("agent_id"),
                AgentRow.scaling_group,
                AgentResourceRow.slot_name,
                AgentResourceRow.capacity,
                AgentResourceRow.used,
                rst.c.rank,
            )
            .select_from(j)
            .where(
                sa.and_(
                    AgentRow.scaling_group.in_(sgroup_names),
                    AgentRow.schedulable == sa.true(),
                    AgentRow.status == AgentStatus.ALIVE,
                )
            )
            .order_by(AgentRow.id, rst.c.rank)
        )
        result = await db_sess.execute(query)
        rows = result.all()

        # Build remaining list[SlotQuantity] per agent, track scaling group
        agent_data: dict[str, tuple[str, list[SlotQuantity]]] = {}
        for row in rows:
            aid = row.agent_id
            if aid not in agent_data:
                agent_data[aid] = (row.scaling_group, [])
            agent_data[aid][1].append(SlotQuantity(row.slot_name, row.capacity - row.used))

        # Aggregate per scaling group
        per_sgroup_remaining: dict[str, list[SlotQuantity]] = {sg: [] for sg in sgroup_names}
        agent_slots: list[list[SlotQuantity]] = []

        for _aid, (resource_group, remaining) in agent_data.items():
            agent_slots.append(remaining)
            if resource_group:
                per_sgroup_remaining[resource_group] = add_quantities(
                    per_sgroup_remaining[resource_group], remaining
                )

        # Zero-fill missing slot types per scaling group. Without this, slots no
        # alive schedulable agent provides fall through the caller's
        # min_quantities clamp (missing slots default to the OTHER list's value),
        # so an agent-less group reported the policy remaining — often Infinity —
        # as its free capacity instead of zero.
        for sg in sgroup_names:
            existing_slots = {sq.slot_name for sq in per_sgroup_remaining[sg]}
            for slot_name in known_slot_types.keys():
                if str(slot_name) not in existing_slots:
                    per_sgroup_remaining[sg].append(SlotQuantity(str(slot_name), Decimal(0)))

        return per_sgroup_remaining, agent_slots

    async def _get_resource_occupancy(
        self,
        db_sess: SASession,
        known_slot_types: Mapping[SlotName, SlotTypes],
        filters: list[ResourceOccupancyFilter] | None = None,
    ) -> list[SlotQuantity]:
        """
        Get resource occupancy with filters.

        Uses normalized resource_allocations table joined with kernels and
        resource_slot_types for rank ordering.
        Active allocations are identified by free_at IS NULL.

        :param db_sess: Database session
        :param known_slot_types: Known slot types for initialization
        :param filters: List of filter objects to apply
        :return: Total occupied resources, rank-ordered
        """
        all_resource_statuses = (
            KernelStatus.resource_occupied_statuses() | KernelStatus.resource_requested_statuses()
        )
        conditions: list[Any] = [
            ResourceAllocationRow.free_at.is_(None),
            KernelRow.status.in_(all_resource_statuses),
        ]

        if filters:
            for filter_obj in filters:
                conditions.append(filter_obj.get_condition())

        rst = ResourceSlotTypeRow.__table__
        j = sa.join(
            ResourceAllocationRow, KernelRow, ResourceAllocationRow.kernel_id == KernelRow.id
        ).join(rst, ResourceAllocationRow.slot_name == rst.c.slot_name)
        effective_amount = sa.func.coalesce(
            ResourceAllocationRow.used, ResourceAllocationRow.requested
        )
        query = (
            sa.select(
                ResourceAllocationRow.slot_name,
                sa.func.sum(effective_amount).label("total"),
            )
            .select_from(j)
            .where(sa.and_(*conditions))
            .group_by(ResourceAllocationRow.slot_name, rst.c.rank)
            .order_by(rst.c.rank)
        )

        result = await db_sess.execute(query)
        quantities = [
            SlotQuantity(row.slot_name, row.total) for row in result if row.total is not None
        ]
        if not quantities:
            return [
                SlotQuantity(str(slot_name), Decimal(0)) for slot_name in known_slot_types.keys()
            ]
        return quantities

    async def _get_user_resource_usage(
        self,
        db_sess: SASession,
        user_id: UUID,
        known_slot_types: Mapping[SlotName, SlotTypes],
    ) -> ResourceUsageData:
        """User resource usage, counted as the scheduler does."""
        policy_row = (
            await db_sess.execute(
                sa.select(
                    KeyPairResourcePolicyRow.total_resource_slots,
                    KeyPairResourcePolicyRow.default_for_unspecified,
                )
                .select_from(KeyPairRow)
                .join(
                    KeyPairResourcePolicyRow,
                    KeyPairRow.resource_policy == KeyPairResourcePolicyRow.name,
                )
                .where((KeyPairRow.user == user_id) & KeyPairRow.is_default)
            )
        ).one_or_none()
        # No default keypair: unlimited, as in the scheduler. The auth middleware already requires one.
        resource_policy: Mapping[str, Any] = (
            {
                "total_resource_slots": policy_row.total_resource_slots,
                "default_for_unspecified": policy_row.default_for_unspecified,
            }
            if policy_row is not None
            else {
                "total_resource_slots": ResourceSlot(),
                "default_for_unspecified": DefaultForUnspecified.UNLIMITED,
            }
        )
        limits_slot = ResourceSlot.from_policy(
            resource_policy, cast(Mapping[str, Any], known_slot_types)
        )
        limits = resource_slot_to_quantities(limits_slot)
        occupied = await self._get_resource_occupancy(
            db_sess,
            known_slot_types,
            filters=[UserIdFilter(user_id), NonPrivateSessionFilter()],
        )
        remaining = subtract_quantities(limits, occupied)

        return ResourceUsageData(
            limits=limits,
            occupied=occupied,
            remaining=remaining,
        )

    async def _get_group_resource_usage(
        self,
        db_sess: SASession,
        group_id: UUID,
        group_resource_slots: Mapping[str, str],
        known_slot_types: Mapping[SlotName, SlotTypes],
    ) -> ResourceUsageData:
        """Get group resource usage (limits, occupied, remaining)."""
        group_resource_policy = {
            "total_resource_slots": group_resource_slots,
            "default_for_unspecified": DefaultForUnspecified.UNLIMITED,
        }
        limits_slot = ResourceSlot.from_policy(
            group_resource_policy, cast(Mapping[str, Any], known_slot_types)
        )
        limits = resource_slot_to_quantities(limits_slot)
        occupied = await self._get_resource_occupancy(
            db_sess, known_slot_types, filters=[GroupIdFilter(group_id)]
        )
        remaining = subtract_quantities(limits, occupied)

        return ResourceUsageData(
            limits=limits,
            occupied=occupied,
            remaining=remaining,
        )

    async def _fetch_all_check_presets_data(
        self,
        conn: SASession,
        allowed_resource_group_names: list[str],
        user_id: UUID,
        project_id: UUID,
        domain_name: str,
        known_slot_types: Mapping[SlotName, SlotTypes],
        resource_group: str | None = None,
        *,
        is_superadmin: bool = False,
    ) -> CheckPresetsDBData:
        """
        Fetch all data needed for check_presets in a single method.
        """
        keypair_usage = await self._get_user_resource_usage(conn, user_id, known_slot_types)

        # Get group info and resource usage
        group_id, group_resource_slots = await self._get_group_info(
            conn, user_id, project_id, is_superadmin=is_superadmin
        )
        group_usage = await self._get_group_resource_usage(
            conn, group_id, group_resource_slots, known_slot_types
        )

        # Get domain resource slots and usage
        domain_usage = await self._get_domain_resource_slots(conn, domain_name, known_slot_types)
        # Take minimum remaining resources across all scopes
        final_remaining = min_quantities(
            keypair_usage.remaining,
            group_usage.remaining,
            domain_usage.remaining,
        )

        sgroup_names = allowed_resource_group_names
        if resource_group is not None:
            if resource_group not in sgroup_names:
                raise ResourceGroupNotFound(
                    f"Scaling group not found or not allowed (name: {resource_group})"
                )
            sgroup_names = [resource_group]

        # Get user's session occupancy per scaling group
        per_sgroup_occupancy = await self._get_user_session_occupancy_per_sgroup(
            conn, user_id, sgroup_names, known_slot_types
        )

        # Get agent available resources per scaling group
        per_sgroup_agent_remaining, agent_slots = await self._get_agent_available_resources(
            conn, sgroup_names, known_slot_types
        )

        # Build per scaling group data
        per_sgroup: dict[str, PerResourceGroupResourceData] = {}
        empty_quantities: list[SlotQuantity] = []
        for sgname in sgroup_names:
            per_sgroup[sgname] = PerResourceGroupResourceData(
                using=per_sgroup_occupancy.get(sgname, empty_quantities),
                remaining=per_sgroup_agent_remaining.get(sgname, empty_quantities),
            )

        # Calculate total scaling group remaining
        sgroup_remaining: list[SlotQuantity] = []
        for remaining in per_sgroup_agent_remaining.values():
            sgroup_remaining = add_quantities(sgroup_remaining, remaining)

        # Apply final remaining limits to per scaling group remaining
        for sgname, sg_data in per_sgroup.items():
            sg_data.remaining = min_quantities(final_remaining, sg_data.remaining)

        sgroup_remaining = min_quantities(final_remaining, sgroup_remaining)

        # Fetch resource presets
        preset_data_list = await self.list_presets(resource_group)

        # Check preset allocatability
        presets = []
        for preset_data in preset_data_list:
            allocatable = False
            preset_slots = resource_slot_to_quantities(
                preset_data.resource_slots.normalize_slots_by_known_slots(
                    known_slot_types, ignore_unknown=True
                )
            )
            for agent_slot in agent_slots:
                if quantities_ge(agent_slot, preset_slots) and quantities_ge(
                    final_remaining, preset_slots
                ):
                    allocatable = True
                    break

            presets.append(
                PresetAllocatabilityData(
                    preset=preset_data,
                    allocatable=allocatable,
                )
            )

        # Build KeypairResourceData with all usage information
        keypair_data = KeypairResourceData(
            limits=keypair_usage.limits,
            occupied=keypair_usage.occupied,
            remaining=final_remaining,  # Use the minimum remaining across all scopes
            group_limits=group_usage.limits,
            group_occupied=group_usage.occupied,
            group_remaining=group_usage.remaining,
            resource_group_remaining=sgroup_remaining,
        )

        return CheckPresetsDBData(
            known_slot_types=known_slot_types,
            keypair_data=keypair_data,
            per_sgroup_data=per_sgroup,
            presets=presets,
        )

    async def _get_preset_by_id(
        self, session: SASession, preset_id: UUID
    ) -> ResourcePresetRow | None:
        """
        Private method to get a preset by ID using an existing session.
        """
        return cast(
            ResourcePresetRow | None,
            await session.scalar(
                sa.select(ResourcePresetRow).where(ResourcePresetRow.id == preset_id)
            ),
        )

    async def _get_preset_by_name(self, session: SASession, name: str) -> ResourcePresetRow | None:
        """
        Private method to get a preset by name using an existing session.
        """
        return cast(
            ResourcePresetRow | None,
            await session.scalar(
                sa.select(ResourcePresetRow).where(ResourcePresetRow.name == name)
            ),
        )
