"""Reconcile writes: a status transition and the history it leaves.

Every reconciled row (deployment, replica, replica group, session) advances the same
way — the status is written and the transition is recorded — so the pair is one
primitive rather than two calls a caller could get out of step. A repeated transition
merges onto the latest history row within the same scope instead of inserting another.

Two shapes: one row named by its id, and a batch selected by conditions whose owners
share one history table. The batch reads every owner's latest row in one query, so a
scheduling cycle covering hundreds of sessions costs one read.

The primitive sits here rather than in the general write ops because reconciliation is
the only thing that has it: :class:`ReconcileWriteOps` extends the general ops, so a
repository handed the general ones never sees it.
"""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass
from typing import Any, cast
from uuid import UUID

import sqlalchemy as sa
from sqlalchemy.orm import InstrumentedAttribute

from ai.backend.common.data.entity.types import EntityIdentifier, FieldData, FieldIdentifier
from ai.backend.manager.actions.types import ActionOperationType
from ai.backend.manager.actions.v2.ops.result import BulkFieldOpsResult
from ai.backend.manager.errors.base.field import FieldNotFoundError
from ai.backend.manager.errors.common import InternalServerError
from ai.backend.manager.models.base import Base
from ai.backend.manager.models.clauses import QueryCondition
from ai.backend.manager.models.mixins.history import ReconcileHistoryMixin
from ai.backend.manager.models.specs.creator import FieldCreator, FieldToCreate
from ai.backend.manager.models.specs.updater import DataBatchUpdater, GuardedDataUpdater
from ai.backend.manager.repositories.ops.v2.reconciler.conditions import ReconcileHistoryConditions
from ai.backend.manager.repositories.ops.v2.write import V2WriteOps


@dataclass
class ReconcileTransition[
    TOwnerID: EntityIdentifier,
    TStatusRow: Base,
    TStatusData,
    THistoryRow: Base,
    THistoryData: FieldData,
]:
    """One status change plus the history row recording it.

    ``match_conditions`` scope the search for the latest prior history — the same
    entity and category — so a recurrence merges onto that row.
    """

    owner_id: TOwnerID
    history_creator: FieldCreator[TOwnerID, THistoryRow, THistoryData]
    match_conditions: Sequence[QueryCondition]
    status_updater: GuardedDataUpdater[TStatusRow, TStatusData] | None = None


@dataclass
class BatchReconcileTransition[
    TOwnerID: EntityIdentifier,
    TStatusRow: Base,
    TStatusData,
    THistoryRow: Base,
    THistoryData: FieldData,
]:
    """One condition-selected status update plus the history each owner leaves.

    ``owner_column`` is the history column naming the owner, so the latest prior row
    of every owner is read in one query rather than one per transition.
    """

    histories: Sequence[FieldToCreate[TOwnerID, THistoryRow, THistoryData]]
    owner_column: InstrumentedAttribute[Any]
    status_updater: DataBatchUpdater[TStatusRow, TStatusData] | None = None


@dataclass(frozen=True)
class UpdatedRowChange[TData]:
    """One row a batch update wrote, as it was before the update and after it."""

    previous: TData
    current: TData


class ReconcileWriteOps(V2WriteOps):
    """The general v2 write ops plus the status-with-history transition."""

    async def batch_update_returning_previous[TRow: Base, TData](
        self, updater: DataBatchUpdater[TRow, TData]
    ) -> list[UpdatedRowChange[TData]]:
        """Update every row the spec selects, with NO scope filter, and return each
        updated row before and after the update. The rows are locked when read, so
        the previous value is the one the update replaced."""
        row_class = updater.row_class
        mapper = sa.inspect(row_class)
        query = sa.select(*row_class.__table__.columns)
        for condition in updater.conditions():
            query = query.where(condition())
        locked = await self._sess.execute(query.with_for_update())
        previous: dict[tuple[Any, ...], TData] = {}
        for record in locked.fetchall():
            row = row_class(**dict(record._mapping))
            previous[tuple(mapper.primary_key_from_instance(row))] = updater.to_data(row)
        updated = await self._batch_update_returning_rows(None, updater)
        return [
            UpdatedRowChange(
                previous=previous[tuple(mapper.primary_key_from_instance(row))],
                current=updater.to_data(row),
            )
            for row in updated
        ]

    async def apply_transitions(
        self, transitions: Sequence[ReconcileTransition[Any, Any, Any, Any, Any]]
    ) -> None:
        """Write each transition's status and history in this transaction."""
        for transition in transitions:
            await self._apply_transition(transition)

    async def partial_apply_transitions(
        self, transitions: Sequence[ReconcileTransition[Any, Any, Any, Any, Any]]
    ) -> BulkFieldOpsResult[Any]:
        """Write each transition in its own savepoint and report per status row; a failed
        one leaves neither status nor history."""
        successes: dict[FieldIdentifier, Any] = {}
        errors: dict[FieldIdentifier, Exception] = {}
        for transition in transitions:
            updater = transition.status_updater
            if updater is None:
                raise InternalServerError("a transition without a status updater")
            target_id = updater.target_id_value()
            if not isinstance(target_id, FieldIdentifier):
                raise InternalServerError(f"status row id is not a field id: {target_id!r}")
            try:
                async with self._sess.begin_nested():
                    row = await self._apply_transition(transition)
                    if row is None:
                        raise FieldNotFoundError(
                            f"{updater.row_class.__name__} {target_id} not found",
                            field_type=target_id.field_type(),
                            operation=ActionOperationType.UPDATE,
                        )
                    successes[target_id] = updater.to_data(row)
            except Exception as e:
                errors[target_id] = e
        return BulkFieldOpsResult(successes=successes, errors=errors)

    async def _apply_transition(
        self, transition: ReconcileTransition[Any, Any, Any, Any, Any]
    ) -> Base | None:
        """Write one transition's status and history; returns the written status row."""
        row: Base | None = None
        updater = transition.status_updater
        if updater is not None:
            row = await self._update_row_returning(
                updater.row_class,
                updater.target_id_column(),
                updater.target_id_value(),
                updater.guard_checks(),
                updater.build_values(),
                updater.integrity_error_checks,
            )
        await self._record_history(transition)
        return row

    async def _record_history(
        self, transition: ReconcileTransition[Any, Any, Any, Any, Any]
    ) -> None:
        new_row = cast(
            ReconcileHistoryMixin, transition.history_creator.build_row(transition.owner_id)
        )
        history_class = type(new_row)
        last = await self._latest_history(history_class, transition.match_conditions)
        if last is not None and last.should_merge_with(new_row):
            await self._sess.execute(
                sa
                .update(history_class)
                .where(history_class.id == last.id)
                .values(attempts=last.attempts + 1)
            )
            return
        await self._insert_row(
            cast(Base, new_row), transition.history_creator.integrity_error_checks()
        )

    async def _latest_history(
        self,
        history_class: type[ReconcileHistoryMixin],
        conditions: Sequence[QueryCondition],
    ) -> ReconcileHistoryMixin | None:
        """The newest history row in the scope the conditions name, locked for update."""
        query = sa.select(history_class)
        for condition in conditions:
            query = query.where(condition())
        query = query.order_by(sa.desc(history_class.created_at)).limit(1).with_for_update()
        return (await self._sess.execute(query)).scalars().first()

    async def apply_batch_transition[
        TOwnerID: EntityIdentifier,
        TStatusRow: Base,
        TStatusData,
        THistoryRow: Base,
        THistoryData: FieldData,
    ](
        self,
        transition: BatchReconcileTransition[
            TOwnerID, TStatusRow, TStatusData, THistoryRow, THistoryData
        ],
    ) -> list[TStatusData]:
        """Write the status of every row the spec selects and the history the
        transition leaves, in this transaction; a repeat merges onto each owner's
        latest row instead of inserting another.

        Returns what the status update wrote — empty when the transition carries none.
        """
        updated: list[TStatusData] = []
        if transition.status_updater is not None:
            updated = await self.batch_update_in_global(transition.status_updater)
        await self._record_batch_history(transition.histories, transition.owner_column)
        return updated

    async def _record_batch_history[TOwnerID: EntityIdentifier, TRow: Base, TData: FieldData](
        self,
        histories: Sequence[FieldToCreate[TOwnerID, TRow, TData]],
        owner_column: InstrumentedAttribute[Any],
    ) -> None:
        if not histories:
            return
        new_rows = [cast(ReconcileHistoryMixin, h.creator.build_row(h.owner_id)) for h in histories]
        history_class = type(new_rows[0])
        counted_owner_ids: list[TOwnerID] = []
        uncounted_owner_ids: list[TOwnerID] = []
        for new_row, history in zip(new_rows, histories, strict=True):
            if new_row.counts_attempts():
                counted_owner_ids.append(history.owner_id)
            else:
                uncounted_owner_ids.append(history.owner_id)
        latest: dict[Any, ReconcileHistoryMixin] = {}
        if counted_owner_ids:
            latest |= await self._latest_history_per_owner(
                history_class,
                owner_column,
                counted_owner_ids,
                ReconcileHistoryConditions.counted(history_class)(),
            )
        if uncounted_owner_ids:
            latest |= await self._latest_history_per_owner(
                history_class, owner_column, uncounted_owner_ids, sa.true()
            )
        merge_ids: list[UUID] = []
        rows_to_insert: list[Base] = []
        for new_row, history in zip(new_rows, histories, strict=True):
            last = latest.get(history.owner_id)
            if last is not None and last.should_merge_with(new_row):
                merge_ids.append(last.id)
            else:
                rows_to_insert.append(cast(Base, new_row))
        if merge_ids:
            await self._sess.execute(
                sa
                .update(history_class)
                .where(history_class.id.in_(merge_ids))
                .values(attempts=history_class.attempts + 1)
            )
        if rows_to_insert:
            await self._insert_rows(rows_to_insert, histories[0].creator.integrity_error_checks())

    async def _latest_history_per_owner(
        self,
        history_class: type[ReconcileHistoryMixin],
        owner_column: InstrumentedAttribute[Any],
        owner_ids: Sequence[EntityIdentifier],
        condition: sa.ColumnElement[bool],
    ) -> dict[Any, ReconcileHistoryMixin]:
        """The newest history row of each owner matching the condition, in one query."""
        query = (
            sa
            .select(history_class)
            .where(owner_column.in_(owner_ids), condition)
            .distinct(owner_column)
            .order_by(owner_column, sa.desc(history_class.created_at))
        )
        rows = (await self._sess.execute(query)).scalars().all()
        return {getattr(row, owner_column.key): row for row in rows}
