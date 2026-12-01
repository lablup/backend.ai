"""Remove the --port and --host runtime variant presets of vLLM and SGLang

The model service port and listen address are fixed by the runtime variant's model
definition, and the health check targets that port. A preset that moves either one
leaves the replica warming up until the health check times out.

Revision ID: b4c9d27e5a18
Revises: ae624fa26235
Create Date: 2026-12-01

"""

from __future__ import annotations

from alembic import op

# revision identifiers, used by Alembic.
revision = "b4c9d27e5a18"  # Part of: NEXT_RELEASE_VERSION
down_revision = "ae624fa26235"
branch_labels = None
depends_on = None


def upgrade() -> None:
    # Idempotent: a repeated run finds no row to delete.
    op.execute("""
        DELETE FROM runtime_variant_presets
        WHERE key IN ('--port', '--host')
          AND runtime_variant IN (
              SELECT id FROM runtime_variants WHERE name IN ('vllm', 'sglang')
          )
    """)


def downgrade() -> None:
    # The removed presets are not restored: they were the cause of the failure.
    pass
