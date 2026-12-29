"""Enums of the model deployment API, whose values differ from the deployment API ones."""

from __future__ import annotations

from enum import StrEnum


class ModelClusterMode(StrEnum):
    SINGLE_NODE = "single_node"
    MULTI_NODE = "multi_node"


class ModelFolderMountPermission(StrEnum):
    NONE = "none"
    READ_ONLY = "read_only"
    READ_WRITE = "read_write"
