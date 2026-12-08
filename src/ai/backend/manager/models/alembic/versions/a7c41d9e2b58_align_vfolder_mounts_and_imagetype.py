"""Align kernels.vfolder_mounts (json to jsonb) and the enum image_type (to imagetype) with the ORM

Revision ID: a7c41d9e2b58
Revises: 8e7b251252a3
Create Date: 2026-12-08

"""

from __future__ import annotations

from alembic import op

revision = "a7c41d9e2b58"  # Part of: NEXT_RELEASE_VERSION
down_revision = "8e7b251252a3"
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.execute(
        """
        DO $$
        BEGIN
            IF (
                SELECT data_type FROM information_schema.columns
                WHERE table_schema = current_schema()
                  AND table_name = 'kernels' AND column_name = 'vfolder_mounts'
            ) = 'json' THEN
                ALTER TABLE kernels
                    ALTER COLUMN vfolder_mounts TYPE jsonb USING vfolder_mounts::jsonb;
            END IF;
            IF to_regtype('image_type') IS NOT NULL THEN
                IF to_regtype('imagetype') IS NULL THEN
                    ALTER TYPE image_type RENAME TO imagetype;
                ELSIF (
                    SELECT udt_name FROM information_schema.columns
                    WHERE table_schema = current_schema()
                      AND table_name = 'images' AND column_name = 'type'
                ) = 'image_type' THEN
                    ALTER TABLE images
                        ALTER COLUMN type TYPE imagetype USING type::text::imagetype;
                    DROP TYPE image_type;
                END IF;
            END IF;
        END
        $$
        """
    )


def downgrade() -> None:
    pass
