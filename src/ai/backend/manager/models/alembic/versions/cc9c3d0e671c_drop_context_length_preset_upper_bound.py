"""Drop the 131072 upper bound of the context length runtime variant presets

Removes `ui_option.number.max` from the vLLM `max-model-len` and the SGLang `context-length` and
`max-total-tokens` presets where it is still the seeded 131072. A bound set to another value is kept.

Revision ID: cc9c3d0e671c
Revises: ae624fa26235
Create Date: 2026-12-07

"""

from __future__ import annotations

import sqlalchemy as sa
from alembic import op

# revision identifiers, used by Alembic.
revision = "cc9c3d0e671c"  # Part of: NEXT_RELEASE_VERSION
down_revision = "ae624fa26235"
branch_labels = None
depends_on = None

_CONTEXT_LENGTH_PRESET_CONDITION = """
    (rv.name = 'vllm' AND p.name = 'max-model-len')
    OR (rv.name = 'sglang' AND p.name IN ('context-length', 'max-total-tokens'))
"""


def upgrade() -> None:
    op.get_bind().execute(
        sa.text(f"""
            UPDATE runtime_variant_presets AS p
            SET ui_option = p.ui_option #- '{{number,max}}'
            FROM runtime_variants AS rv
            WHERE p.runtime_variant = rv.id
              AND ({_CONTEXT_LENGTH_PRESET_CONDITION})
              AND p.ui_option -> 'number' -> 'max' = CAST('131072' AS JSONB)
        """)
    )


def downgrade() -> None:
    op.get_bind().execute(
        sa.text(f"""
            UPDATE runtime_variant_presets AS p
            SET ui_option = jsonb_set(p.ui_option, '{{number,max}}', CAST('131072' AS JSONB))
            FROM runtime_variants AS rv
            WHERE p.runtime_variant = rv.id
              AND ({_CONTEXT_LENGTH_PRESET_CONDITION})
              AND jsonb_typeof(p.ui_option -> 'number') = 'object'
              AND COALESCE(p.ui_option -> 'number' -> 'max', CAST('null' AS JSONB))
                  = CAST('null' AS JSONB)
        """)
    )
