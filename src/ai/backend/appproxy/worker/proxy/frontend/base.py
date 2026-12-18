from __future__ import annotations

import asyncio
import logging
from abc import ABCMeta, abstractmethod
from uuid import UUID

import jwt

from ai.backend.appproxy.common.config import ContentEncodingConfig
from ai.backend.appproxy.common.errors import InvalidCredentials
from ai.backend.appproxy.common.types import (
    RouteInfo,
)
from ai.backend.appproxy.common.utils import revoked_token_key
from ai.backend.appproxy.worker.proxy.backend.base import BaseBackend
from ai.backend.appproxy.worker.types import Circuit, RootContext
from ai.backend.logging import BraceStyleAdapter

log = BraceStyleAdapter(logging.getLogger(__spec__.name))


class BaseFrontend[TBackend: BaseBackend, TCircuitKeyType: (int, str)](metaclass=ABCMeta):
    root_context: RootContext
    circuits: dict[TCircuitKeyType, Circuit]
    backends: dict[TCircuitKeyType, TBackend]

    def __init__(self, root_context: RootContext) -> None:
        self.root_context = root_context
        self.circuits = {}
        self.backends = {}

    async def ensure_inference_token(self, auth_header: str | None, circuit_id: UUID) -> None:
        """Raise InvalidCredentials unless the header carries a live, unrevoked token of the circuit."""
        if not auth_header:
            raise InvalidCredentials("E20006: Authorization header not provided")
        auth_type, _, token = auth_header.partition(" ")
        if auth_type not in ("BackendAI", "Bearer"):
            raise InvalidCredentials(f"E20007: Unsupported authorization method {auth_type}")
        try:
            claims = jwt.decode(
                token, key=self.root_context.local_config.secrets.jwt_secret, algorithms=["HS256"]
            )
        except jwt.PyJWTError as e:
            raise InvalidCredentials(f"E20008: Invalid authorization token ({e})") from e
        if claims.get("id") != str(circuit_id):
            raise InvalidCredentials("E20009: Authorization token mismatch")
        # Checked only after the signature is verified, so the jti cannot be forged.
        if await self.root_context.valkey_live.exists([revoked_token_key(claims)]):
            raise InvalidCredentials("E20015: Authorization token revoked")

    async def register_circuit(self, circuit: Circuit, routes: list[RouteInfo]) -> bool:
        metrics = self.root_context.metrics

        key = self.get_circuit_key(circuit)
        self.circuits[key] = circuit
        self.backends[key] = await self.initialize_backend(circuit, routes)
        log.debug(
            "circuit {} (app:{}, mode: {}) registered", circuit.id, circuit.app, circuit.app_mode
        )
        metrics.circuit.observe_circuit_creation(protocol=circuit.protocol.name)
        return True

    async def update_circuit_route_info(
        self, circuit: Circuit, new_routes: list[RouteInfo]
    ) -> None:
        key = self.get_circuit_key(circuit)
        if key not in self.circuits:
            log.warning("Tried to update an inactive slot: {}", key)
            return
        await self.update_backend(self.backends[key], new_routes)
        self.circuits[key].route_info = new_routes

    async def break_circuit(self, circuit: Circuit) -> None:
        metrics = self.root_context.metrics
        key = self.get_circuit_key(circuit)
        if key not in self.circuits:
            log.warning("Tried to break an inactive slot: {}", key)
            return
        try:
            await self.terminate_backend(self.backends[key])
        except Exception:
            log.exception("Failed to terminate backend for circuit {}: {}", key)
        finally:
            del self.backends[key]
            del self.circuits[key]
            metrics.circuit.observe_circuit_removal(protocol=circuit.protocol.name)

    async def terminate_all_circuits(self) -> None:
        async with asyncio.TaskGroup() as tg:
            for circuit in list(self.circuits.values()):
                tg.create_task(self.break_circuit(circuit))

    @abstractmethod
    async def start(self) -> None:
        raise NotImplementedError

    @abstractmethod
    async def stop(self) -> None:
        raise NotImplementedError

    @abstractmethod
    async def initialize_backend(self, circuit: Circuit, routes: list[RouteInfo]) -> TBackend:
        raise NotImplementedError

    @abstractmethod
    async def update_backend(self, backend: TBackend, routes: list[RouteInfo]) -> TBackend:
        raise NotImplementedError

    @abstractmethod
    async def terminate_backend(self, backend: TBackend) -> None:
        raise NotImplementedError

    @abstractmethod
    async def list_inactive_circuits(self, threshold: int) -> list[Circuit]:
        raise NotImplementedError

    @abstractmethod
    def apply_content_encoding_config(self, config: ContentEncodingConfig) -> None:
        raise NotImplementedError

    @abstractmethod
    def get_circuit_key(self, circuit: Circuit) -> TCircuitKeyType:
        raise NotImplementedError
