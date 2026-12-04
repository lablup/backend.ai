from collections.abc import Callable
from enum import Enum
from typing import Any, NamedTuple, TypeVar

import sqlalchemy as sa
import sqlalchemy.orm
import sqlalchemy.sql.elements


class ArrayFieldItem(NamedTuple):
    column_name: str


class JSONFieldItem(NamedTuple):
    column_name: str
    key_name: str


class ORMFieldItem(NamedTuple):
    column: (
        sa.orm.attributes.InstrumentedAttribute[Any]
        | sa.Column[Any]
        | sa.sql.elements.ColumnElement[Any]
    )


TEnum = TypeVar("TEnum", bound=Enum)


class EnumFieldItem[TEnum: Enum](NamedTuple):
    column_name: str
    enum_cls: type[TEnum]


FieldSpecItem = tuple[
    str | ArrayFieldItem | JSONFieldItem | EnumFieldItem[Any] | ORMFieldItem,
    Callable[[str], Any] | None,
]
OrderSpecItem = tuple[
    str | ArrayFieldItem | JSONFieldItem | EnumFieldItem[Any] | ORMFieldItem,
    Callable[[sa.Column[Any]], Any] | None,
]


def get_col_from_table(
    table: sa.Table | sa.sql.Join | type, column_name: str
) -> (
    sa.Column[Any]
    | sa.orm.attributes.InstrumentedAttribute[Any]
    | sa.sql.elements.KeyedColumnElement[Any]
):
    if isinstance(table, (sa.Table, sa.sql.Join)):
        col: sa.Column[Any] | sa.sql.elements.KeyedColumnElement[Any] = table.c[column_name]
        return col
    # For ORM class table
    attr: sa.orm.attributes.InstrumentedAttribute[Any] = getattr(table, column_name)
    return attr


class ExternalTableFilterSpec:
    """
    Specification for filtering on external tables that require JOINs.
    This allows filters on related tables (like project_name from ProjectRow)
    to be handled separately and passed to repository layer for JOIN operations.
    """

    def __init__(
        self,
        field_name: str,
        target_table: sa.Table,
        target_column: str,
        join_builder: Callable[[sa.Table | sa.sql.Join], sa.sql.Join],
        transform: Callable[[str], Any] | None = None,
    ) -> None:
        """
        Args:
            field_name: Name of the field in the filter expression (e.g., "project_name")
            target_table: SQLAlchemy table to apply the filter on (e.g., ProjectRow.__table__)
            target_column: Column name in the target table (e.g., "name")
            join_builder: Function that builds the JOIN clause given the base table or existing join
            transform: Optional transform function for the field value
        """
        self.field_name = field_name
        self.target_table = target_table
        self.target_column = target_column
        self.transform = transform
        self.join_builder = join_builder
