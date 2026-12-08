"""Merge heads 6645c32eb3c9 b3c91d5e7a42

Revisions written against the same parent landed independently, leaving the
graph with more than one head. The merge carries no statements.

Revision ID: 8e7b251252a3
Revises: 6645c32eb3c9, b3c91d5e7a42
Create Date: 2026-12-07

"""

from __future__ import annotations

revision = "8e7b251252a3"  # Part of: NEXT_RELEASE_VERSION
down_revision = ("6645c32eb3c9", "b3c91d5e7a42")
branch_labels = None
depends_on = None


def upgrade() -> None:
    pass


def downgrade() -> None:
    pass
