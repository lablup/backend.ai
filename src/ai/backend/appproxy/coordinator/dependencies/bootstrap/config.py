from __future__ import annotations

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from dataclasses import dataclass
from pathlib import Path
from typing import override

from ai.backend.appproxy.coordinator.config import ServerConfig, load
from ai.backend.common.dependencies import NonMonitorableDependencyProvider


@dataclass
class ConfigInput:
    """Input for loading configuration."""

    config_path: Path | None


class ConfigProvider(NonMonitorableDependencyProvider[ConfigInput, ServerConfig]):
    """Provider for app proxy coordinator configuration."""

    @property
    @override
    def stage_name(self) -> str:
        return "config"

    @asynccontextmanager
    @override
    async def provide(self, setup_input: ConfigInput) -> AsyncGenerator[ServerConfig]:
        """Load and provide server configuration.

        Args:
            setup_input: Input containing config path

        Yields:
            Loaded ServerConfig
        """
        config = load(setup_input.config_path)
        yield config
