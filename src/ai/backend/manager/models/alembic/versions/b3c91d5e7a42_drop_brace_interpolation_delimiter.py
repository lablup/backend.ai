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

_OLD = """[{"start": "${{", "end": "}}"}, {"start": "{", "end": "}"}]"""
_NEW = """[{"start": "${{", "end": "}}"}]"""


def _replace_delimiters(current: str, target: str) -> None:
    op.execute(f"""
        UPDATE scaling_groups
        SET default_session_options = jsonb_set(
            default_session_options, '{{interpolation,delimiters}}', '{target}'::jsonb
        )
        WHERE default_session_options #> '{{interpolation,delimiters}}' = '{current}'::jsonb
    """)


def upgrade() -> None:
    _replace_delimiters(_OLD, _NEW)


def downgrade() -> None:
    _replace_delimiters(_NEW, _OLD)
