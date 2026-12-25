"""Read-only v2 ops: the data-returning query paths."""

from __future__ import annotations

from collections.abc import Collection, Mapping, Sequence
from datetime import datetime
from typing import Any

import sqlalchemy as sa

from ai.backend.common.data.entity.types import (
    EntityIdentifier,
    EntityType,
    FieldData,
    FieldIdentifier,
    RuntimeEntityID,
)
from ai.backend.common.data.partial import PartialRecord
from ai.backend.manager.errors.repository import (
    AmbiguousEntityKeyError,
    EmptyOperationScopeError,
)
from ai.backend.manager.models.base import Base
from ai.backend.manager.models.clauses import QueryCondition
from ai.backend.manager.models.scopes import OperationScope
from ai.backend.manager.models.specs.lookup import (
    BulkDataLookup,
    BulkFieldKeyLookup,
    DataLookup,
    FieldKeyLookup,
    FieldOwnerKeyLookup,
    FieldOwnerLookup,
    RuntimeFieldOwnerLookup,
)
from ai.backend.manager.models.specs.owner_candidates import FieldOwnerCandidates
from ai.backend.manager.models.specs.querier import (
    BulkEntityQuerier,
    BulkFieldQuerier,
    DataQuerier,
    FieldQuerier,
    OwnedFieldQuerier,
    PartialDataQuerier,
)
from ai.backend.manager.models.specs.search.field import QueryColumn
from ai.backend.manager.models.specs.searcher import (
    GlobalSearcher,
    PartialSearcher,
    ScopedSearcher,
    Searcher,
    SearcherResult,
)
from ai.backend.manager.repositories.ops.v2.graph_read import V2GraphReadOpsBase


class V2ReadOps(V2GraphReadOpsBase):
    """Read-only operations bound to a single session; data-returning paths only."""

    async def current_time(self) -> datetime:
        """DB-sourced current time, consistent across servers (not a per-server clock)."""
        return (await self._sess.execute(sa.select(sa.func.now()))).scalar_one()

    async def query_data[TRow: Base, TData](
        self, querier: DataQuerier[TRow, TData]
    ) -> TData | None:
        """Fetch a single row by primary key and return it as its ``data/`` type."""
        if isinstance(querier, PartialDataQuerier) and querier.fields is not None:
            return await self._query_partial_data(querier, querier.fields)
        row_class = querier.row_class()
        result = await self._sess.execute(
            sa.select(row_class).where(querier.entity_id_column() == querier.entity_id_value())
        )
        row = result.scalar_one_or_none()
        if row is None:
            return None
        return querier.to_data(row)

    async def _query_partial_data[TRow: Base, TPartial: PartialRecord](
        self,
        querier: PartialDataQuerier[TRow, TPartial],
        fields: Collection[QueryColumn[Any, Any, Any]],
    ) -> TPartial | None:
        columns = self._partial_columns(querier.id_column(), fields)
        result = await self._sess.execute(
            sa.select(*(column.column for column in columns)).where(
                querier.entity_id_column() == querier.entity_id_value()
            )
        )
        row = result.one_or_none()
        if row is None:
            return None
        return self._to_partial(querier.partial_class(), columns, row)

    def _partial_columns(
        self,
        id_column: QueryColumn[Any, Any, Any],
        fields: Collection[QueryColumn[Any, Any, Any]],
    ) -> list[QueryColumn[Any, Any, Any]]:
        """The id column first, then each requested column once."""
        columns = [id_column]
        names = {id_column.name}
        for column in fields:
            if column.name not in names:
                names.add(column.name)
                columns.append(column)
        return columns

    def _to_partial[TPartial: PartialRecord](
        self,
        partial_class: type[TPartial],
        columns: Sequence[QueryColumn[Any, Any, Any]],
        row: sa.Row[Any],
    ) -> TPartial:
        return partial_class(**{column.name: row[i] for i, column in enumerate(columns)})

    async def query_bulk_data[TRow: Base, TData](
        self,
        querier: BulkEntityQuerier[TRow, TData],
        entity_ids: Sequence[EntityIdentifier],
    ) -> Mapping[EntityIdentifier, TData]:
        """Read the named entities, keyed by the ids the caller passed.

        An id matching no row is absent rather than an error: the caller decides
        whether that is a miss or one failed item among many.
        """
        if not entity_ids:
            return {}
        id_column = querier.entity_id_column()
        rows = (
            await self._sess.scalars(
                sa.select(querier.row_class()).where(id_column.in_(entity_ids))
            )
        ).all()
        found = {getattr(row, id_column.key): querier.to_data(row) for row in rows}
        return {entity_id: found[entity_id] for entity_id in entity_ids if entity_id in found}

    async def lookup_entity_id[TRow: Base, TEntityID: EntityIdentifier](
        self, lookup: DataLookup[TRow, TEntityID]
    ) -> TEntityID | None:
        """Resolve a key that is not a primary key into the id of the entity it names.

        Reads at most two rows and rejects the second: a lookup key is expected to
        be unique, so more than one match means the conditions are wrong or the
        constraint that should enforce it is missing.
        """
        row_class = lookup.row_class()
        query = sa.select(row_class)
        for condition in lookup.conditions():
            query = query.where(condition())
        result = await self._sess.execute(query.limit(2))
        rows = result.scalars().all()
        if not rows:
            return None
        if len(rows) > 1:
            raise AmbiguousEntityKeyError(
                f"The given key matches more than one {row_class.__name__}"
            )
        return lookup.to_entity_id(rows[0])

    async def lookup_entity_ids[TKey, TEntityID: EntityIdentifier](
        self, lookup: BulkDataLookup[TKey, TEntityID], keys: Sequence[TKey]
    ) -> Mapping[TKey, TEntityID]:
        """Resolve several keys into the ids of the entities they name.

        A key matching no row is absent from the mapping rather than an error: the
        caller decides whether that is a miss or one failed item among many.
        """
        if not keys:
            return {}
        rows = (await self._sess.execute(lookup.build_query(keys))).all()
        resolved = {row[0]: lookup.to_entity_id(row[1]) for row in rows}
        return {key: resolved[key] for key in keys if key in resolved}

    async def lookup_field_owners(
        self, lookup: FieldOwnerLookup[Any, Any], field_ids: Sequence[FieldIdentifier]
    ) -> Mapping[FieldIdentifier, EntityIdentifier]:
        """Read the owning entity of each named field row.

        A row that is gone is absent from the mapping rather than an error: the caller
        decides whether that is a miss or one failed item among many.
        """
        if not field_ids:
            return {}
        rows = (await self._sess.execute(lookup.build_query(field_ids))).all()
        owners = {row[0]: lookup.to_entity_id(row[1]) for row in rows}
        return {field_id: owners[field_id] for field_id in field_ids if field_id in owners}

    async def lookup_runtime_field_owners(
        self, lookup: RuntimeFieldOwnerLookup[Any], field_ids: Sequence[FieldIdentifier]
    ) -> Mapping[FieldIdentifier, RuntimeEntityID]:
        """Read the owning entity of each named field row whose owner is polymorphic.

        The counterpart of :meth:`lookup_field_owners` for the other lookup root: the
        query selects the owner's type third and the spec builds the identifier from it.
        Separate rather than branching, so a spec cannot reach the path that reads only
        the id and loses the kind.
        """
        if not field_ids:
            return {}
        rows = (await self._sess.execute(lookup.build_query(field_ids))).all()
        owners = {row[0]: lookup.owner_of(EntityType(row[2]), row[1]) for row in rows}
        return {field_id: owners[field_id] for field_id in field_ids if field_id in owners}

    async def read_field_owner_candidates(
        self, candidates: FieldOwnerCandidates[Any], field_ids: Sequence[FieldIdentifier]
    ) -> Mapping[FieldIdentifier, Sequence[RuntimeEntityID]]:
        """Read the owners of each named field row; a row with none is absent."""
        if not field_ids:
            return {}
        query = sa.union_all(*candidates.owners_of(field_ids))
        rows = (await self._sess.execute(query)).all()
        owners: dict[FieldIdentifier, list[RuntimeEntityID]] = {}
        for field_id, owner_id, owner_type in rows:
            owner = RuntimeEntityID(owner_type, owner_id)
            found = owners.setdefault(field_id, [])
            if owner not in found:
                found.append(owner)
        return {field_id: owners[field_id] for field_id in field_ids if field_id in owners}

    async def lookup_field_owner_by_key[TOwnerID: EntityIdentifier](
        self, lookup: FieldOwnerKeyLookup[TOwnerID]
    ) -> TOwnerID | None:
        """Read the entity owning the field row the key names; ``None`` if nothing matches."""
        rows = (await self._sess.execute(lookup.build_query().limit(2))).all()
        if not rows:
            return None
        if len(rows) > 1:
            raise AmbiguousEntityKeyError(
                "A field owner key matched more than one row, so it is not a key."
            )
        return lookup.to_entity_id(rows[0][0])

    async def lookup_field_by_key[TFieldID: FieldIdentifier, TOwnerID: EntityIdentifier](
        self, lookup: FieldKeyLookup[TFieldID, TOwnerID]
    ) -> tuple[TFieldID, TOwnerID] | None:
        """Read the field row the key names and the entity owning it; ``None`` if
        nothing matches."""
        rows = (await self._sess.execute(lookup.build_query().limit(2))).all()
        if not rows:
            return None
        if len(rows) > 1:
            raise AmbiguousEntityKeyError(
                "A field row key matched more than one row, so it is not a key."
            )
        return lookup.to_field_id(rows[0][0]), lookup.to_entity_id(rows[0][1])

    async def lookup_fields_by_keys[TKey, TFieldID: FieldIdentifier, TOwnerID: EntityIdentifier](
        self, lookup: BulkFieldKeyLookup[TKey, TFieldID, TOwnerID], keys: Sequence[TKey]
    ) -> Mapping[TKey, tuple[TFieldID, TOwnerID]]:
        """Read the field row each key names and its owner; a key matching no row is
        absent."""
        if not keys:
            return {}
        rows = (await self._sess.execute(lookup.build_query(keys))).all()
        resolved = {
            row[0]: (lookup.to_field_id(row[1]), lookup.to_entity_id(row[2])) for row in rows
        }
        return {key: resolved[key] for key in keys if key in resolved}

    async def query_owned_fields[TOwnerID: EntityIdentifier, TRow: Base, TData: FieldData](
        self,
        querier: OwnedFieldQuerier[TOwnerID, TRow, TData],
        owner_ids: Sequence[TOwnerID],
    ) -> Mapping[TOwnerID, TData]:
        """Read the row each named entity designates, keyed by that entity.

        An owner designating nothing is absent from the mapping. A second row for the
        same owner is a fault rather than a pick: the querier's SELECT names one row,
        so two mean the narrowing is wrong or the constraint enforcing it is missing.
        """
        if not owner_ids:
            return {}
        owner_column = querier.owner_id_column()
        rows = (
            await self._sess.scalars(querier.build_select().where(owner_column.in_(owner_ids)))
        ).all()
        designated: dict[TOwnerID, TData] = {}
        for row in rows:
            owner_id = getattr(row, owner_column.key)
            if owner_id in designated:
                raise AmbiguousEntityKeyError(
                    f"{querier.__class__.__name__} matched more than one row for one owner."
                )
            designated[owner_id] = querier.to_data(row)
        return designated

    async def query_field_data[TRow: Base, TData: FieldData](
        self, querier: FieldQuerier[TRow, TData]
    ) -> TData | None:
        """Fetch one field row by its own id and return it as its ``data/`` type."""
        row_class = querier.row_class()
        result = await self._sess.execute(
            sa.select(row_class)
            .where(querier.target_id_column() == querier.target_id_value())
            .options(*querier.load_options())
        )
        row = result.scalar_one_or_none()
        if row is None:
            return None
        return querier.to_data(row)

    async def query_bulk_field_data[TRow: Base, TData: FieldData](
        self,
        querier: BulkFieldQuerier[TRow, TData],
        field_ids: Sequence[FieldIdentifier],
    ) -> Mapping[FieldIdentifier, TData]:
        """Read the named field rows, keyed by the ids the caller passed.

        An id matching no row is absent rather than an error, as in
        :meth:`query_bulk_data`.
        """
        if not field_ids:
            return {}
        id_column = querier.target_id_column()
        rows = (
            await self._sess.scalars(
                sa.select(querier.row_class())
                .where(id_column.in_(field_ids))
                .options(*querier.load_options())
            )
        ).all()
        found = {getattr(row, id_column.key): querier.to_data(row) for row in rows}
        return {field_id: found[field_id] for field_id in field_ids if field_id in found}

    async def search_with_scopes[TRow: Base, TData](
        self,
        scopes: Sequence[OperationScope],
        searcher: Searcher[TRow, TData],
    ) -> SearcherResult[TData]:
        """Run a searcher restricted to the given scopes; at least one is required."""
        if not scopes:
            raise EmptyOperationScopeError(
                "search_with_scopes requires at least one scope; "
                "use search_in_global for an explicit unscoped global search."
            )
        return await self._search(scopes, searcher, ())

    async def scoped_search[TRow: Base, TData](
        self,
        scoped: ScopedSearcher[TRow, TData],
    ) -> SearcherResult[TData]:
        """Run a searcher restricted to its scopes and narrowed by its uses."""
        if not scoped.scopes:
            raise EmptyOperationScopeError(
                "scoped_search requires at least one scope; "
                "use search_in_global for an explicit unscoped global search."
            )
        return await self._search(
            scoped.scopes, scoped.searcher, [used.condition for used in scoped.used_by]
        )

    async def global_search[TRow: Base, TData](
        self,
        global_searcher: GlobalSearcher[TRow, TData],
    ) -> SearcherResult[TData]:
        """Run a searcher across the entire table, narrowed by its uses.

        Permitted only for callers that already hold full authority.
        """
        return await self._search(
            (),
            global_searcher.searcher,
            [used.condition for used in global_searcher.used_by],
        )

    async def search_in_global[TRow: Base, TData](
        self,
        searcher: Searcher[TRow, TData],
    ) -> SearcherResult[TData]:
        """Run a searcher across the entire table, with NO scope filter.

        Permitted only for callers that already hold full authority — superadmin
        endpoints or internal system operations.
        """
        return await self._search((), searcher, ())

    async def _search[TRow: Base, TData](
        self,
        scopes: Sequence[OperationScope],
        searcher: Searcher[TRow, TData],
        used_by: Sequence[QueryCondition],
    ) -> SearcherResult[TData]:
        """Run the searcher's SELECT with its conditions, orders, and pagination.

        Scope conditions form a single OR group AND-merged with the searcher's own
        conditions; each scope's existence checks are validated first.
        """
        query = searcher.build_select()
        count_query = sa.select(sa.func.count()).select_from(query.froms[0])
        partial: tuple[type[Any], list[QueryColumn[Any, Any, Any]]] | None = None
        if isinstance(searcher, PartialSearcher) and searcher.fields is not None:
            partial_columns = self._partial_columns(searcher.id_column(), searcher.fields)
            partial = (searcher.partial_class(), partial_columns)
            query = query.with_only_columns(*(column.column for column in partial_columns))
        if scopes:
            await self._validate_scope_existence(scopes)
            scope_clause = self._scopes_condition(scopes)
            query = query.where(scope_clause)
            count_query = count_query.where(scope_clause)
        for condition in (*used_by, *searcher.conditions):
            query = query.where(condition())
            count_query = count_query.where(condition())
        # Pagination applies its own default order (cursor pagination includes the
        # cursor condition); the searcher's orders follow as secondary criteria.
        query = searcher.pagination.apply(query)
        for order in searcher.orders:
            query = query.order_by(order)
        rows = list((await self._sess.execute(searcher.pagination.attach_count(query))).all())
        total_count = searcher.pagination.count_from_rows(rows)
        if total_count is None:
            # Strategy could not derive the count from rows: run the count query.
            total_count = (await self._sess.execute(count_query)).scalar() or 0
        page_info = searcher.pagination.compute_page_info(rows, total_count)
        items: list[TData]
        if partial is None:
            # build_select selects a single entity, so the row's first element is TRow.
            items = [searcher.to_data(row[0]) for row in page_info.rows]
        else:
            partial_class, partial_columns = partial
            items = [
                self._to_partial(partial_class, partial_columns, row) for row in page_info.rows
            ]
        return SearcherResult(
            items=items,
            total_count=total_count,
            has_next_page=page_info.has_next_page,
            has_previous_page=page_info.has_previous_page,
        )
