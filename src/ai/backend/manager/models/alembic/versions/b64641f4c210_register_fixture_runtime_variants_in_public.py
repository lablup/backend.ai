"""Register fixture-written runtime variants in public

An install loads runtime variants as fixture rows after the migrations have run, so
the graph backfills saw an empty table: the rows have no node and are in neither the
`global` nor the `public` scope, and a non-superadmin lookup of one fails. Put each
row in the graph and in both scopes, the rows a runtime variant creation writes.

Revision ID: b64641f4c210
Revises: a582c2dd9d36
Create Date: 2026-12-11

"""

from __future__ import annotations

from typing import Final

import sqlalchemy as sa
from alembic import op

# revision identifiers, used by Alembic.
revision = "b64641f4c210"  # Part of: 26.9.9
down_revision = "a582c2dd9d36"
branch_labels = None
depends_on = None

_VARIANT_NODES: Final[str] = """
    SELECT ve.id FROM virtual_entities ve
    JOIN runtime_variants rv ON ve.entity_type = 'runtime_variant' AND ve.entity_id = rv.id
"""

_SCOPE_NODES: Final[str] = """
    SELECT ve.id FROM virtual_entities ve
    JOIN global_entities ge ON ve.entity_type = 'global' AND ve.entity_id = ge.id
    WHERE ge.name IN ('global', 'public')
"""

_ADD_NODES: Final = sa.text("""
    INSERT INTO virtual_entities (entity_type, entity_id)
    SELECT 'runtime_variant', id FROM runtime_variants
    ON CONFLICT (entity_type, entity_id) DO NOTHING
""")

_ADD_SELF_MEMBERSHIPS: Final = sa.text(f"""
    INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
    SELECT n.id, n.id, FALSE FROM ({_VARIANT_NODES}) n
    ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING
""")

_ADD_SELF_BINDINGS: Final = sa.text(f"""
    INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
    SELECT n.id, n.id, NULL FROM ({_VARIANT_NODES}) n
    ON CONFLICT DO NOTHING
""")

_ADD_SCOPE_MEMBERSHIPS: Final = sa.text(f"""
    INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
    SELECT s.id, n.id, FALSE FROM ({_SCOPE_NODES}) s, ({_VARIANT_NODES}) n
    ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING
""")

_ADD_SCOPE_BINDINGS: Final = sa.text(f"""
    INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
    SELECT n.id, s.id, NULL FROM ({_SCOPE_NODES}) s, ({_VARIANT_NODES}) n
    ON CONFLICT DO NOTHING
""")


def upgrade() -> None:
    conn = op.get_bind()
    for statement in (
        _ADD_NODES,
        _ADD_SELF_MEMBERSHIPS,
        _ADD_SELF_BINDINGS,
        _ADD_SCOPE_MEMBERSHIPS,
        _ADD_SCOPE_BINDINGS,
    ):
        conn.execute(statement)


def downgrade() -> None:
    # Nothing is removed: a row this revision added cannot be told apart from one a
    # runtime variant creation wrote.
    pass
