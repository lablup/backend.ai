"""`mgr seed apply` writes the role files through the role preset upserters."""

from __future__ import annotations

from pathlib import Path
from typing import Any

import pytest
import sqlalchemy as sa
from sqlalchemy.exc import IntegrityError

from ai.backend.common.data.entity.global_entity import GlobalEntityName
from ai.backend.common.data.entity.types import GlobalEntityType
from ai.backend.manager.cli.role_fixture import RoleFixture
from ai.backend.manager.data.permission.global_entity import global_entity_id
from ai.backend.manager.models.rbac_models.role_permission_preset.row import (
    RolePermissionPresetRow,
)
from ai.backend.manager.models.rbac_models.role_preset.row import RolePresetRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.manager.repositories.seed.repository import SeedRepository
from ai.backend.manager.seed.factory import create_seed_kind_registry
from ai.backend.manager.seed.role_preset.seed import RolePresetSeed
from ai.backend.manager.seed.runner import SeedApplier, SeedPlan, SeedPlanner
from ai.backend.manager.seed.types import SeedKind


@pytest.fixture
def plan(role_seed_dir: Path) -> SeedPlan:
    return SeedPlanner(create_seed_kind_registry()).plan([role_seed_dir])


async def _presets(db: ExtendedAsyncSAEngine) -> dict[str, tuple[str, str, bool, bool]]:
    async with db.begin_readonly() as conn:
        rows = await conn.execute(
            sa.select(
                RolePresetRow.id,
                RolePresetRow.name,
                RolePresetRow.scope_type,
                RolePresetRow.auto_assign,
                RolePresetRow.deleted_at,
            )
        )
        return {
            str(row.id): (
                row.name,
                str(row.scope_type),
                row.auto_assign,
                row.deleted_at is not None,
            )
            for row in rows
        }


async def _permissions(db: ExtendedAsyncSAEngine) -> set[tuple[str, str, int]]:
    async with db.begin_readonly() as conn:
        rows = await conn.execute(
            sa.select(
                RolePermissionPresetRow.role_preset_id,
                RolePermissionPresetRow.entity_type,
                RolePermissionPresetRow.permission,
            )
        )
        return {
            (str(row.role_preset_id), str(row.entity_type), int(row.permission)) for row in rows
        }


async def _global_members(db: ExtendedAsyncSAEngine) -> set[str]:
    """The role presets the global node holds as members."""
    global_node = (
        sa
        .select(VirtualEntityRow.id)
        .where(
            VirtualEntityRow.entity_type == GlobalEntityType(),
            VirtualEntityRow.entity_id == global_entity_id(GlobalEntityName.GLOBAL),
        )
        .scalar_subquery()
    )
    async with db.begin_readonly() as conn:
        rows = await conn.execute(
            sa
            .select(VirtualEntityRow.entity_id)
            .join(EntityMembershipRow, EntityMembershipRow.member_entity_id == VirtualEntityRow.id)
            .where(
                EntityMembershipRow.virtual_entity_id == global_node,
                VirtualEntityRow.entity_type == "role_preset",
            )
        )
        return {str(row.entity_id) for row in rows}


def _seeds(plan: SeedPlan) -> list[RolePresetSeed]:
    return [item for item in plan.batches[0].items() if isinstance(item, RolePresetSeed)]


def _fixture(plan: SeedPlan) -> dict[str, Any]:
    return RoleFixture(_seeds(plan)).render_presets()


class TestApply:
    async def test_an_empty_database_gets_the_fixture_rows(
        self,
        db: ExtendedAsyncSAEngine,
        repository: SeedRepository,
        plan: SeedPlan,
        role_seed_dir: Path,
    ) -> None:
        results = await SeedApplier(repository).apply(plan, overwrite=False)

        assert len(results[SeedKind.ROLE_PRESET].succeeded) == len(plan.batches[0].items())
        assert results[SeedKind.ROLE_PRESET].skipped == []
        fixture = _fixture(plan)
        assert await _presets(db) == {
            row["id"]: (row["name"], row["scope_type"], row["auto_assign"], False)
            for row in fixture["role_presets"]
        }
        assert await _permissions(db) == {
            (row["role_preset_id"], row["entity_type"], row["permission"])
            for row in fixture["role_permission_presets"]
        }

    async def test_a_created_preset_is_created_in_global(
        self,
        db: ExtendedAsyncSAEngine,
        repository: SeedRepository,
        plan: SeedPlan,
        role_seed_dir: Path,
    ) -> None:
        await SeedApplier(repository).apply(plan, overwrite=False)
        assert await _global_members(db) == {row["id"] for row in _fixture(plan)["role_presets"]}

    async def test_an_existing_preset_is_skipped_and_listed(
        self,
        db: ExtendedAsyncSAEngine,
        repository: SeedRepository,
        plan: SeedPlan,
        domain_admin_id: str,
    ) -> None:
        await SeedApplier(repository).apply(plan, overwrite=False)
        async with db.begin_session() as sess:
            await sess.execute(
                sa
                .update(RolePresetRow)
                .where(RolePresetRow.id == domain_admin_id)
                .values(name="renamed")
            )
        permissions = await _permissions(db)

        results = await SeedApplier(repository).apply(plan, overwrite=False)

        assert results[SeedKind.ROLE_PRESET].succeeded == []
        assert len(results[SeedKind.ROLE_PRESET].skipped) == len(plan.batches[0].items())
        assert all(
            failure.reason.startswith("exists") for failure in results[SeedKind.ROLE_PRESET].skipped
        )
        assert (await _presets(db))[domain_admin_id][0] == "renamed"
        assert await _permissions(db) == permissions

    async def test_a_missing_permission_is_inserted_under_an_existing_preset(
        self,
        db: ExtendedAsyncSAEngine,
        repository: SeedRepository,
        plan: SeedPlan,
        domain_admin_id: str,
    ) -> None:
        await SeedApplier(repository).apply(plan, overwrite=False)
        permissions = await _permissions(db)
        async with db.begin_session() as sess:
            await sess.execute(
                sa
                .update(RolePresetRow)
                .where(RolePresetRow.id == domain_admin_id)
                .values(name="renamed")
            )
            await sess.execute(
                sa.delete(RolePermissionPresetRow).where(
                    RolePermissionPresetRow.role_preset_id == domain_admin_id
                )
            )

        results = await SeedApplier(repository).apply(plan, overwrite=False)

        assert results[SeedKind.ROLE_PRESET].succeeded == [domain_admin_id]
        assert (await _presets(db))[domain_admin_id][0] == "renamed"
        assert await _permissions(db) == permissions

    async def test_overwrite_restores_the_seed_values_and_keeps_a_soft_delete(
        self,
        db: ExtendedAsyncSAEngine,
        repository: SeedRepository,
        plan: SeedPlan,
        domain_admin_id: str,
    ) -> None:
        await SeedApplier(repository).apply(plan, overwrite=False)
        presets = await _presets(db)
        permissions = await _permissions(db)
        async with db.begin_session() as sess:
            await sess.execute(
                sa
                .update(RolePresetRow)
                .where(RolePresetRow.id == domain_admin_id)
                .values(name="renamed", auto_assign=True, deleted_at=sa.func.now())
            )
            await sess.execute(
                sa.delete(RolePermissionPresetRow).where(
                    RolePermissionPresetRow.role_preset_id == domain_admin_id
                )
            )

        results = await SeedApplier(repository).apply(plan, overwrite=True)

        name, scope_type, auto_assign, _ = presets[domain_admin_id]
        assert len(results[SeedKind.ROLE_PRESET].succeeded) == len(plan.batches[0].items())
        assert await _presets(db) == {
            **presets,
            domain_admin_id: (name, scope_type, auto_assign, True),
        }
        assert await _permissions(db) == permissions

    async def test_overwrite_rewrites_a_stated_entity_type_to_its_grant(
        self,
        db: ExtendedAsyncSAEngine,
        repository: SeedRepository,
        plan: SeedPlan,
        domain_admin_id: str,
    ) -> None:
        """domain_admin states `agent: [read]` and `app_config: []`."""
        await SeedApplier(repository).apply(plan, overwrite=False)
        permissions = await _permissions(db)
        async with db.begin_session() as sess:
            await sess.execute(
                sa.insert(RolePermissionPresetRow).values([
                    {"role_preset_id": domain_admin_id, "entity_type": "agent", "permission": 16},
                    {
                        "role_preset_id": domain_admin_id,
                        "entity_type": "app_config",
                        "permission": 1,
                    },
                ])
            )

        await SeedApplier(repository).apply(plan, overwrite=True)

        assert await _permissions(db) == permissions

    async def test_overwrite_keeps_an_entity_type_the_seed_leaves_out(
        self,
        db: ExtendedAsyncSAEngine,
        repository: SeedRepository,
        plan: SeedPlan,
        domain_admin_id: str,
    ) -> None:
        [seed] = [seed for seed in _seeds(plan) if str(seed.id) == domain_admin_id]
        await repository.partial_write([seed.write()], overwrite=False)
        async with db.begin_session() as sess:
            await sess.execute(
                sa.insert(RolePermissionPresetRow).values(
                    role_preset_id=domain_admin_id, entity_type="app_config", permission=1
                )
            )
        stated_agent_only = seed.model_copy(
            update={"permissions": {"agent": seed.permissions["agent"]}}
        )

        await repository.partial_write([stated_agent_only.write()], overwrite=True)

        assert (domain_admin_id, "app_config", 1) in await _permissions(db)

    async def test_a_permission_row_is_unique_per_preset_type_and_bit(
        self,
        db: ExtendedAsyncSAEngine,
        repository: SeedRepository,
        plan: SeedPlan,
        domain_admin_id: str,
    ) -> None:
        """The upserter keys a permission row on this constraint."""
        await SeedApplier(repository).apply(plan, overwrite=False)
        with pytest.raises(IntegrityError):
            async with db.begin_session() as sess:
                await sess.execute(
                    sa.insert(RolePermissionPresetRow).values(
                        role_preset_id=domain_admin_id, entity_type="agent", permission=1
                    )
                )
