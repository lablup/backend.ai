from __future__ import annotations

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from dataclasses import dataclass
from pathlib import Path
from typing import override

from ai.backend.common.dependencies import NonMonitorableDependencyProvider
from ai.backend.logging.types import LogLevel
from ai.backend.storage.config.loaders import load_local_config
from ai.backend.storage.config.unified import StorageProxyUnifiedConfig


@dataclass
class ConfigProviderInput:
    """Input for config provider."""

    config_path: Path | None
    log_level: LogLevel = LogLevel.NOTSET


class ConfigProvider(
    NonMonitorableDependencyProvider[ConfigProviderInput, StorageProxyUnifiedConfig]
):
    """Provider for storage proxy configuration."""

    @property
    @override
    def stage_name(self) -> str:
        return "config"

    @asynccontextmanager
    @override
    async def provide(
        self, setup_input: ConfigProviderInput
    ) -> AsyncGenerator[StorageProxyUnifiedConfig]:
        """Load and provide storage proxy configuration."""
        config = load_local_config(setup_input.config_path, log_level=setup_input.log_level)
        yield config
