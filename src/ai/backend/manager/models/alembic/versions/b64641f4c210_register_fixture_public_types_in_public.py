"""Register fixture-written public types in public

An install loads the rows of the types every user reads as fixture rows after the
migrations have run, so the graph backfills saw empty tables: the rows are not in the
`public` scope, and a non-superadmin read of one fails. Put each row in the graph and
in the `global` and `public` scopes, the rows a creation of the entity writes.

Revision ID: b64641f4c210
Revises: a582c2dd9d36
Create Date: 2026-12-11

"""

from __future__ import annotations

import sqlalchemy as sa
from alembic import op

# revision identifiers, used by Alembic.
revision = "b64641f4c210"  # Part of: 26.9.9
down_revision = "a582c2dd9d36"
branch_labels = None
depends_on = None


def register_public_types(conn: sa.Connection) -> None:
    """Give each row of the fixture-loaded public types a node, and put the node in the
    `global` and `public` scopes. Every insert skips a row already there."""
    scope_nodes = """
        SELECT ve.id FROM virtual_entities ve
        JOIN global_entities ge ON ve.entity_type = 'global' AND ve.entity_id = ge.id
        WHERE ge.name IN ('global', 'public')
    """
    for entity_type, table, id_column in (
        ("runtime_variant", "runtime_variants", "id"),
        ("runtime_variant_preset", "runtime_variant_presets", "id"),
        ("prometheus_query_preset", "prometheus_query_presets", "id"),
        ("prometheus_query_preset_category", "prometheus_query_preset_categories", "id"),
        ("resource_slot_type", "resource_slot_types", "uuid"),
        ("login_client_type", "login_client_types", "id"),
    ):
        nodes = f"""
            SELECT ve.id FROM virtual_entities ve
            JOIN {table} t ON ve.entity_type = '{entity_type}' AND ve.entity_id = t.{id_column}
        """
        conn.execute(
            sa.text(f"""
                INSERT INTO virtual_entities (entity_type, entity_id)
                SELECT '{entity_type}', {id_column} FROM {table}
                ON CONFLICT (entity_type, entity_id) DO NOTHING
            """)
        )
        conn.execute(
            sa.text(f"""
                INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
                SELECT n.id, n.id, FALSE FROM ({nodes}) n
                UNION ALL
                SELECT s.id, n.id, FALSE FROM ({scope_nodes}) s, ({nodes}) n
                ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING
            """)
        )
        conn.execute(
            sa.text(f"""
                INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
                SELECT n.id, n.id, CAST(NULL AS smallint) FROM ({nodes}) n
                UNION ALL
                SELECT n.id, s.id, CAST(NULL AS smallint) FROM ({scope_nodes}) s, ({nodes}) n
                ON CONFLICT DO NOTHING
            """)
        )


def upgrade() -> None:
    register_public_types(op.get_bind())


def downgrade() -> None:
    # Nothing is removed: a row this revision added cannot be told apart from one an
    # entity creation wrote.
    pass
