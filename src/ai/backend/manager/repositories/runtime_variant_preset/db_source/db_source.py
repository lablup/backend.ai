"""Database source for runtime variant preset repository operations."""

from __future__ import annotations

import logging
from uuid import UUID

import sqlalchemy as sa

from ai.backend.common.data.entity.runtime_variant import RuntimeVariantID
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.data.runtime_variant_preset.types import RuntimeVariantPresetData
from ai.backend.manager.errors.resource import RuntimeVariantPresetNotFound
from ai.backend.manager.models.runtime_variant_preset.row import RuntimeVariantPresetRow
from ai.backend.manager.models.runtime_variant_preset.searchable_fields import (
    RuntimeVariantPresetSearchableFields,
)
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class RuntimeVariantPresetDBSource:
    _db: ExtendedAsyncSAEngine

    def __init__(self, db: ExtendedAsyncSAEngine) -> None:
        self._db = db

    async def get_by_id(self, preset_id: UUID) -> RuntimeVariantPresetData:
        async with self._db.begin_readonly_session_read_committed() as session:
            stmt = sa.select(RuntimeVariantPresetRow).where(RuntimeVariantPresetRow.id == preset_id)
            row = (await session.execute(stmt)).scalar_one_or_none()
            if row is None:
                raise RuntimeVariantPresetNotFound()
            return RuntimeVariantPresetSearchableFields.own.to_data(row)

    async def get_by_ids(self, preset_ids: list[UUID]) -> list[RuntimeVariantPresetData]:
        if not preset_ids:
            return []
        async with self._db.begin_readonly_session_read_committed() as session:
            stmt = sa.select(RuntimeVariantPresetRow).where(
                RuntimeVariantPresetRow.id.in_(preset_ids)
            )
            rows = (await session.execute(stmt)).scalars().all()
            return [RuntimeVariantPresetSearchableFields.own.to_data(row) for row in rows]

    async def get_by_runtime_variant(
        self, runtime_variant_id: RuntimeVariantID
    ) -> list[RuntimeVariantPresetData]:
        async with self._db.begin_readonly_session_read_committed() as session:
            stmt = (
                sa.select(RuntimeVariantPresetRow)
                .where(RuntimeVariantPresetRow.runtime_variant == runtime_variant_id)
                .order_by(RuntimeVariantPresetRow.rank)
            )
            rows = (await session.execute(stmt)).scalars().all()
            return [RuntimeVariantPresetSearchableFields.own.to_data(row) for row in rows]
