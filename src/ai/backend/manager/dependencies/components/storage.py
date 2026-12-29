from __future__ import annotations

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from typing import override

from ai.backend.manager.clients.storage_proxy.session_manager import StorageSessionManager
from ai.backend.manager.config.unified import ManagerUnifiedConfig

from .base import ComponentDependency


class StorageManagerDependency(ComponentDependency[StorageSessionManager]):
    """Provides StorageSessionManager lifecycle management."""

    @property
    @override
    def stage_name(self) -> str:
        return "storage-manager"

    @asynccontextmanager
    @override
    async def provide(
        self, setup_input: ManagerUnifiedConfig
    ) -> AsyncGenerator[StorageSessionManager]:
        """Initialize and provide a storage session manager.

        Args:
            setup_input: Configuration containing volume settings

        Yields:
            Initialized StorageSessionManager
        """
        storage_manager = StorageSessionManager(setup_input.volumes)
        try:
            yield storage_manager
        finally:
            await storage_manager.aclose()
