"""Drop the brace interpolation delimiter from default session options

Leaves `${{ }}` as the only delimiter in the `scaling_groups.default_session_options` of the
resource groups that still hold the former default pair, `${{ }}` and `{ }`. A resource group
with its own delimiters is not changed.

Revision ID: b3c91d5e7a42
Revises: ae624fa26235
Create Date: 2026-12-04

"""

from __future__ import annotations

from alembic import op

# revision identifiers, used by Alembic.
revision = "b3c91d5e7a42"  # Part of: NEXT_RELEASE_VERSION
down_revision = "ae624fa26235"
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.execute("""
        UPDATE scaling_groups
        SET default_session_options = jsonb_set(
            default_session_options,
            '{interpolation,delimiters}',
            '[{"start": "${{", "end": "}}"}]'::jsonb
        )
        WHERE default_session_options #> '{interpolation,delimiters}'
            = '[{"start": "${{", "end": "}}"}, {"start": "{", "end": "}"}]'::jsonb
    """)


def downgrade() -> None:
    # A resource group that held `${{ }}` only before the upgrade cannot be told apart from one
    # the upgrade rewrote, so nothing is widened back; `${{ }}` only is valid for the former code.
    pass
