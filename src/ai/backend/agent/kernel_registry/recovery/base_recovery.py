from __future__ import annotations

import logging
from collections.abc import MutableMapping

from ai.backend.agent.kernel import AbstractKernel
from ai.backend.agent.kernel_registry.loader.abc import AbstractKernelRegistryLoader
from ai.backend.agent.kernel_registry.writer.abc import AbstractKernelRegistryWriter
from ai.backend.common.types import KernelId
from ai.backend.logging.structured import StructuredLogger

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class BaseKernelRegistryRecovery:
    def __init__(
        self,
        loader: AbstractKernelRegistryLoader,
        writers: list[AbstractKernelRegistryWriter],
    ) -> None:
        self._loader = loader
        self._writers = writers

    async def save_kernel(self, kernel: AbstractKernel) -> None:
        for writer in self._writers:
            await writer.save_kernel(kernel)

    async def load_kernel_registry(self) -> MutableMapping[KernelId, AbstractKernel]:
        return await self._loader.load_kernel_registry()
