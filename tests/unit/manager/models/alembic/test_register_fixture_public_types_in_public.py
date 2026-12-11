"""Runs the registration of fixture-written public types against a real database and
reads the graph rows back."""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator
from dataclasses import dataclass

import pytest
import sqlalchemy as sa
from sqlalchemy import Table

from ai.backend.common.config import DefaultModelDefinition
from ai.backend.common.data.entity.global_entity import GlobalEntityName
from ai.backend.common.data.entity.login_client_type import (
    LoginClientTypeEntityType,
    LoginClientTypeID,
)
from ai.backend.common.data.entity.runtime_variant import (
    RuntimeVariantEntityType,
    RuntimeVariantID,
)
from ai.backend.common.data.entity.types import EntityType, GlobalEntityType
from ai.backend.common.data.entity.virtual_entity import VirtualEntityID
from ai.backend.manager.data.permission.global_entity import global_entity_id
from ai.backend.manager.models.alembic.versions import (
    b64641f4c210_register_fixture_public_types_in_public as revision,
)
from ai.backend.manager.models.login_client_type.row import LoginClientTypeRow
from ai.backend.manager.models.prometheus_query_preset.row import PrometheusQueryPresetRow
from ai.backend.manager.models.prometheus_query_preset_category.row import (
    PrometheusQueryPresetCategoryRow,
)
from ai.backend.manager.models.resource_slot.row import ResourceSlotTypeRow
from ai.backend.manager.models.runtime_variant.row import RuntimeVariantRow
from ai.backend.manager.models.runtime_variant_preset.row import RuntimeVariantPresetRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.testutils.db import HasTable, with_tables

_TABLES: list[Table | type[HasTable]] = [
    LoginClientTypeRow,
    PrometheusQueryPresetCategoryRow,
    PrometheusQueryPresetRow,
    ResourceSlotTypeRow,
    RuntimeVariantRow,
    RuntimeVariantPresetRow,
]


@dataclass(frozen=True)
class _FixtureRows:
    """The ids of the rows written straight into their tables, as a fixture writes them."""

    runtime_variant_id: RuntimeVariantID
    login_client_type_id: LoginClientTypeID


@pytest.fixture
async def db(
    global_entity_ids: ExtendedAsyncSAEngine,
) -> AsyncGenerator[ExtendedAsyncSAEngine, None]:
    async with with_tables(global_entity_ids, _TABLES):
        yield global_entity_ids


@pytest.fixture
async def fixture_rows(db: ExtendedAsyncSAEngine) -> _FixtureRows:
    rows = _FixtureRows(
        runtime_variant_id=RuntimeVariantID(uuid.uuid4()),
        login_client_type_id=LoginClientTypeID(uuid.uuid4()),
    )
    async with db.begin_session() as session:
        session.add(
            RuntimeVariantRow(
                id=rows.runtime_variant_id,
                name="vllm",
                default_model_definition=DefaultModelDefinition(),
            )
        )
        session.add(LoginClientTypeRow(id=rows.login_client_type_id, name="webui"))
    return rows


async def _register(db: ExtendedAsyncSAEngine) -> None:
    async with db.begin() as conn:
        await conn.run_sync(revision.register_public_types)


async def _node_id(
    db: ExtendedAsyncSAEngine, entity_type: EntityType, entity_id: uuid.UUID
) -> VirtualEntityID:
    async with db.begin_readonly_session() as session:
        return (
            await session.scalars(
                sa.select(VirtualEntityRow.id).where(
                    VirtualEntityRow.entity_type == entity_type,
                    VirtualEntityRow.entity_id == entity_id,
                )
            )
        ).one()


async def _scopes_of(db: ExtendedAsyncSAEngine, node_id: VirtualEntityID) -> set[VirtualEntityID]:
    """The nodes that own and govern the node, counted only where both edges exist."""
    async with db.begin_readonly_session() as session:
        owners = set(
            (
                await session.scalars(
                    sa.select(EntityMembershipRow.virtual_entity_id).where(
                        EntityMembershipRow.member_entity_id == node_id
                    )
                )
            ).all()
        )
        governors = set(
            (
                await session.scalars(
                    sa.select(ScopeBindingRow.scope_entity_id).where(
                        ScopeBindingRow.virtual_entity_id == node_id
                    )
                )
            ).all()
        )
    assert owners == governors
    return owners


class TestRegisterPublicTypes:
    @pytest.fixture
    async def global_and_public(self, db: ExtendedAsyncSAEngine) -> set[VirtualEntityID]:
        return {
            await _node_id(db, GlobalEntityType(), global_entity_id(GlobalEntityName.GLOBAL)),
            await _node_id(db, GlobalEntityType(), global_entity_id(GlobalEntityName.PUBLIC)),
        }

    @pytest.fixture
    async def variant_in_global_only(
        self, db: ExtendedAsyncSAEngine, fixture_rows: _FixtureRows
    ) -> VirtualEntityID:
        """The runtime variant as a fixture load before this revision leaves it: a node
        owning and governing itself, and the `global` scope, but not `public`."""
        global_node = await _node_id(
            db, GlobalEntityType(), global_entity_id(GlobalEntityName.GLOBAL)
        )
        async with db.begin_session() as session:
            node = VirtualEntityRow(
                entity_type=RuntimeVariantEntityType(), entity_id=fixture_rows.runtime_variant_id
            )
            session.add(node)
            await session.flush()
            for scope in (node.id, global_node):
                session.add(
                    EntityMembershipRow(
                        virtual_entity_id=scope, member_entity_id=node.id, capped=False
                    )
                )
                session.add(
                    ScopeBindingRow(
                        virtual_entity_id=node.id, scope_entity_id=scope, permission_cap=None
                    )
                )
            return node.id

    async def test_a_fixture_row_is_owned_by_itself_global_and_public(
        self,
        db: ExtendedAsyncSAEngine,
        fixture_rows: _FixtureRows,
        global_and_public: set[VirtualEntityID],
    ) -> None:
        await _register(db)

        variant = await _node_id(db, RuntimeVariantEntityType(), fixture_rows.runtime_variant_id)
        client_type = await _node_id(
            db, LoginClientTypeEntityType(), fixture_rows.login_client_type_id
        )
        assert await _scopes_of(db, variant) == {variant, *global_and_public}
        assert await _scopes_of(db, client_type) == {client_type, *global_and_public}

    async def test_a_row_in_global_only_gains_public_and_keeps_its_node(
        self,
        db: ExtendedAsyncSAEngine,
        fixture_rows: _FixtureRows,
        variant_in_global_only: VirtualEntityID,
        global_and_public: set[VirtualEntityID],
    ) -> None:
        await _register(db)

        variant = await _node_id(db, RuntimeVariantEntityType(), fixture_rows.runtime_variant_id)
        assert variant == variant_in_global_only
        assert await _scopes_of(db, variant) == {variant, *global_and_public}

    async def test_running_it_twice_leaves_the_same_edges(
        self,
        db: ExtendedAsyncSAEngine,
        fixture_rows: _FixtureRows,
        global_and_public: set[VirtualEntityID],
    ) -> None:
        await _register(db)
        await _register(db)

        variant = await _node_id(db, RuntimeVariantEntityType(), fixture_rows.runtime_variant_id)
        assert await _scopes_of(db, variant) == {variant, *global_and_public}
