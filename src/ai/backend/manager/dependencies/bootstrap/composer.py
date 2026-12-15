from __future__ import annotations

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from dataclasses import dataclass
from pathlib import Path
from typing import override

from ai.backend.common.dependencies import DependencyComposer, DependencyStack
from ai.backend.common.etcd import AsyncEtcd
from ai.backend.logging.types import LogLevel
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.dependencies.config.provider import (
    ConfigProviderDependency,
    ConfigProviderInput,
)
from ai.backend.manager.secret.pool import KeyProviderPool

from .config import BootstrapConfigDependency, BootstrapConfigInput
from .etcd import EtcdDependency
from .secret import KeyProviderPoolDependency


@dataclass
class BootstrapInput:
    """Input required for bootstrap stage.

    Contains the essential parameters: config file path and log level.
    """

    config_path: Path
    log_level: LogLevel = LogLevel.NOTSET


@dataclass
class BootstrapResources:
    """Container for bootstrap stage resources.

    Holds etcd, the config provider, and the key provider pool initialized from
    bootstrap configuration.
    """

    etcd: AsyncEtcd
    config_provider: ManagerConfigProvider
    key_provider_pool: KeyProviderPool


class BootstrapComposer(DependencyComposer[BootstrapInput, BootstrapResources]):
    """Composes bootstrap dependencies.

    Composes the four-stage bootstrap initialization:
    1. Bootstrap config: Load bootstrap configuration from file
    2. Etcd: Initialize etcd with bootstrap config
    3. Config provider: Create config provider with etcd
    4. Key provider pool: Build the secret column key providers from the config
    """

    @property
    @override
    def stage_name(self) -> str:
        return "bootstrap"

    @asynccontextmanager
    @override
    async def compose(
        self,
        stack: DependencyStack,
        setup_input: BootstrapInput,
    ) -> AsyncGenerator[BootstrapResources]:
        """Compose bootstrap dependencies in order.

        Args:
            stack: The dependency stack to use for composition
            setup_input: Bootstrap input containing config path and log level

        Yields:
            BootstrapResources containing etcd, the config provider, and the key
            provider pool
        """
        # Stage 1: Load bootstrap config
        bootstrap_config_dep = BootstrapConfigDependency()
        bootstrap_config_input = BootstrapConfigInput(
            config_path=setup_input.config_path,
            log_level=setup_input.log_level,
        )
        bootstrap_config = await stack.enter_dependency(
            bootstrap_config_dep,
            bootstrap_config_input,
        )

        # Stage 2: Initialize etcd
        etcd_dep = EtcdDependency()
        etcd = await stack.enter_dependency(
            etcd_dep,
            bootstrap_config,
        )

        # Stage 3: Create config provider
        config_dep = ConfigProviderDependency()
        config_provider_input = ConfigProviderInput(
            etcd=etcd,
            config_path=setup_input.config_path,
            log_level=setup_input.log_level,
        )
        config_provider = await stack.enter_dependency(
            config_dep,
            config_provider_input,
        )

        # Stage 4: Build the key provider pool for secret columns
        key_provider_pool = await stack.enter_dependency(
            KeyProviderPoolDependency(),
            config_provider.config,
        )

        # Yield bootstrap resources
        yield BootstrapResources(
            etcd=etcd,
            config_provider=config_provider,
            key_provider_pool=key_provider_pool,
        )
