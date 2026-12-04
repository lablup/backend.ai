"""Backfill the project-registry relations of the global registries

Before 26.10.0a6, a registry with `is_global` set was open to every project without a
relation. Create the relation between each such registry and every existing project, so
no project loses access to a registry it could commit to.

Revision ID: 6645c32eb3c9
Revises: ae624fa26235
Create Date: 2026-12-04

"""

from __future__ import annotations

import sqlalchemy as sa
from alembic import op

# revision identifiers, used by Alembic.
revision = "6645c32eb3c9"  # Part of: NEXT_RELEASE_VERSION
down_revision = "ae624fa26235"
branch_labels = None
depends_on = None

_READ = 1

# The registry and the project it is related to, as the graph nodes of both.
_PAIRS = """
    SELECT DISTINCT node.id AS node, scope.id AS scope
    FROM association_container_registries_groups a
    JOIN virtual_entities node
      ON node.entity_type = 'container_registry' AND node.entity_id = a.registry_id
    JOIN virtual_entities scope
      ON scope.entity_type = 'project' AND scope.entity_id = a.project_id
"""


def create_relations(conn: sa.Connection) -> None:
    conn.execute(
        sa.text("""
            INSERT INTO association_container_registries_groups (registry_id, project_id)
            SELECT r.id, g.id
            FROM container_registries r
            CROSS JOIN groups g
            WHERE r.is_global
            ON CONFLICT (registry_id, project_id) DO NOTHING
        """)
    )


def add_graph_edges(conn: sa.Connection) -> None:
    """The project governs the registry under READ; the registry holds READ on the project."""
    conn.execute(
        sa.text(f"""
            INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
            SELECT n.node, n.scope, {_READ} FROM ({_PAIRS}) n
            ON CONFLICT DO NOTHING
        """)
    )
    conn.execute(
        sa.text(f"""
            INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
            SELECT n.node, n.scope, TRUE FROM ({_PAIRS}) n
            ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING
        """)
    )
    conn.execute(
        sa.text(f"""
            INSERT INTO entity_membership_caps (membership_id, permission, all_fields)
            SELECT m.id, {_READ}, TRUE
            FROM ({_PAIRS}) n
            JOIN entity_memberships m
              ON m.virtual_entity_id = n.node AND m.member_entity_id = n.scope
            WHERE m.capped
            ON CONFLICT (membership_id, permission) DO UPDATE SET all_fields = TRUE
        """)
    )


def upgrade() -> None:
    conn = op.get_bind()
    create_relations(conn)
    add_graph_edges(conn)


def downgrade() -> None:
    # Nothing is reverted: a relation this revision created cannot be told apart from one
    # the API created.
    pass
