"""Align kernels.vfolder_mounts and the image type enum with the ORM

A DB built by migrations has ``kernels.vfolder_mounts`` as json (the ORM uses
jsonb) and the enum named ``image_type`` (the ORM uses ``imagetype``).
Each step runs only when the DB still differs from the ORM.

Revision ID: a7c41d9e2b58
Revises: 8e7b251252a3
Create Date: 2026-12-08

"""

from __future__ import annotations

import sqlalchemy as sa
from alembic import op

revision = "a7c41d9e2b58"  # Part of: NEXT_RELEASE_VERSION
down_revision = "8e7b251252a3"
branch_labels = None
depends_on = None


def upgrade() -> None:
    conn = op.get_bind()
    column_type = conn.execute(
        sa.text(
            "SELECT data_type FROM information_schema.columns"
            " WHERE table_schema = current_schema()"
            " AND table_name = 'kernels' AND column_name = 'vfolder_mounts'"
        )
    ).scalar()
    if column_type == "json":
        op.execute(
            "ALTER TABLE kernels ALTER COLUMN vfolder_mounts TYPE jsonb USING vfolder_mounts::jsonb"
        )

    type_names = set(
        conn.execute(
            sa.text("SELECT typname FROM pg_type WHERE typname IN ('image_type', 'imagetype')")
        ).scalars()
    )
    if "image_type" in type_names and "imagetype" not in type_names:
        op.execute("ALTER TYPE image_type RENAME TO imagetype")


def downgrade() -> None:
    pass
