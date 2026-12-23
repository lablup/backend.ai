"""own personal vfolders by their personal projects

Marks the vfolders of the ``user`` ownership type that already sit in a personal project as
owned by that project. ``user`` stays, as it names the owner, and so does ``quota_scope_id``,
as it is part of the storage path.

Revision ID: c4f8a1d27e63
Revises: a7c41d9e2b58
Create Date: 2026-12-23

"""

import sqlalchemy as sa
from alembic import op

# revision identifiers, used by Alembic.
revision = "c4f8a1d27e63"
down_revision = "a7c41d9e2b58"
# Part of: NEXT_RELEASE_VERSION
branch_labels = None
depends_on = None


def own_by_personal_projects(conn: sa.Connection) -> None:
    conn.execute(
        sa.text("""
            UPDATE vfolders v
            SET ownership_type = 'group'
            FROM groups g
            WHERE g.id = v."group"
              AND g.type = 'personal'
              AND v.ownership_type = 'user'
        """)
    )


def own_by_users(conn: sa.Connection) -> None:
    # A vfolder created as a project folder in a personal project has no user.
    conn.execute(
        sa.text("""
            UPDATE vfolders v
            SET ownership_type = 'user'
            FROM groups g
            WHERE g.id = v."group"
              AND g.type = 'personal'
              AND v.ownership_type = 'group'
              AND v."user" IS NOT NULL
        """)
    )


def upgrade() -> None:
    own_by_personal_projects(op.get_bind())


def downgrade() -> None:
    own_by_users(op.get_bind())
