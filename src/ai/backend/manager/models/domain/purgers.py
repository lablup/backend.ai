"""Purge specs for the domains table."""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass
from typing import Any, override

import sqlalchemy as sa
from sqlalchemy.orm import InstrumentedAttribute

from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.types import EntityIdentifier
from ai.backend.common.types import KernelId
from ai.backend.manager.data.domain.types import DomainData
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.errors.resource import (
    DomainHasActiveKernels,
    DomainHasGroups,
    DomainHasUsers,
)
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.domain.searchable_fields import DomainSearchableFields
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.specs.purger import EntityPurger, FieldBatchPurger
from ai.backend.manager.models.specs.types import ConflictCheck
from ai.backend.manager.models.user.row import UserRow


@dataclass
class DomainPurger(EntityPurger[DomainRow, DomainData]):
    """Removes a domain along with the scope it was."""

    domain_id: DomainID
    name: str

    @override
    def entity_id(self) -> EntityIdentifier:
        return self.domain_id

    @override
    def row_class(self) -> type[DomainRow]:
        return DomainRow

    @override
    def target_id_column(self) -> InstrumentedAttribute[Any]:
        return DomainRow.id

    @override
    def conflict_checks(self) -> Sequence[ConflictCheck]:
        return (
            ConflictCheck(
                condition=lambda: UserRow.domain_name == self.name,
                error=DomainHasUsers("There are users bound to the domain. Remove users first."),
            ),
            ConflictCheck(
                condition=lambda: ProjectRow.domain_name == self.name,
                error=DomainHasGroups("There are groups bound to the domain. Remove groups first."),
            ),
        )

    @override
    def to_data(self, row: DomainRow) -> DomainData:
        return DomainSearchableFields.own.to_data(row)


@dataclass
class DomainKernelPurger(FieldBatchPurger[DomainID, KernelRow, KernelId]):
    """Clears the kernel rows a domain leaves behind, before the domain itself goes.

    Kernels stand outside the RBAC graph, so nothing is torn down with them. The owner
    here is the domain the purge is authorized on, not the session each kernel belongs
    to: the sweep is bounded by the domain going away.
    """

    name: str

    @override
    def build_subquery(self, owner_id: DomainID) -> sa.sql.Select[Any]:
        return (
            sa
            .select(KernelRow)
            .join(DomainRow, DomainRow.name == KernelRow.domain_name)
            .where(DomainRow.id == owner_id)
        )

    @override
    def conflict_checks(self) -> Sequence[ConflictCheck]:
        return (
            ConflictCheck(
                condition=lambda: (
                    (KernelRow.domain_name == self.name)
                    & (KernelRow.status.in_(KernelStatus.current_resource_usage_statuses()))
                ),
                error=DomainHasActiveKernels(
                    "Domain has some active kernels. Terminate them first."
                ),
            ),
        )

    @override
    def to_data(self, row: KernelRow) -> KernelId:
        return row.id
