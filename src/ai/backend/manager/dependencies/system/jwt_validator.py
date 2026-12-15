from __future__ import annotations

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from typing import override

from ai.backend.common.dependencies import NonMonitorableDependencyProvider
from ai.backend.common.jwt.validator import JWTValidator
from ai.backend.manager.config.unified import ManagerUnifiedConfig


class JWTValidatorDependency(NonMonitorableDependencyProvider[ManagerUnifiedConfig, JWTValidator]):
    """Provides JWTValidator instance from manager configuration."""

    @property
    @override
    def stage_name(self) -> str:
        return "jwt-validator"

    @asynccontextmanager
    @override
    async def provide(self, setup_input: ManagerUnifiedConfig) -> AsyncGenerator[JWTValidator]:
        jwt_config = setup_input.jwt.to_jwt_config()
        yield JWTValidator(jwt_config)
