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


_COLUMN_INFO = sa.text(
    "SELECT data_type, udt_name, column_default FROM information_schema.columns"
    " WHERE table_schema = current_schema() AND table_name = :t AND column_name = :c"
)
_TYPE_EXISTS = sa.text(
    "SELECT EXISTS (SELECT 1 FROM pg_type WHERE typname = 'imagetype'"
    " AND typnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema()))"
)
_TYPE_USERS = sa.text(
    "SELECT count(*) FROM information_schema.columns"
    " WHERE table_schema = current_schema() AND udt_name = 'image_type'"
)


def align_vfolder_mounts_and_imagetype(conn: sa.Connection) -> None:
    mounts = conn.execute(_COLUMN_INFO, {"t": "kernels", "c": "vfolder_mounts"}).first()
    if mounts is not None and mounts.data_type == "json":
        conn.execute(
            sa.text(
                "ALTER TABLE kernels ALTER COLUMN vfolder_mounts TYPE jsonb"
                " USING vfolder_mounts::jsonb"
            )
        )

    # Decide by the type images.type uses, not by which type names exist.
    image_type = conn.execute(_COLUMN_INFO, {"t": "images", "c": "type"}).first()
    if image_type is None or image_type.udt_name != "image_type":
        return
    if not conn.execute(_TYPE_EXISTS).scalar():
        conn.execute(sa.text("ALTER TYPE image_type RENAME TO imagetype"))
        return
    # create_all ran on a migrated DB: both types exist and the column uses the old one.
    if image_type.column_default is not None:
        conn.execute(sa.text("ALTER TABLE images ALTER COLUMN type DROP DEFAULT"))
    conn.execute(
        sa.text("ALTER TABLE images ALTER COLUMN type TYPE imagetype USING type::text::imagetype")
    )
    if conn.execute(_TYPE_USERS).scalar() == 0:
        conn.execute(sa.text("DROP TYPE image_type"))


def upgrade() -> None:
    align_vfolder_mounts_and_imagetype(op.get_bind())


def downgrade() -> None:
    pass
