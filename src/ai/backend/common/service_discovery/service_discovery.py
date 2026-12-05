import asyncio
import logging
import time
import uuid
import warnings
from abc import ABC, abstractmethod
from collections.abc import Sequence
from typing import Any, Final, Self, override

from pydantic import Field

from ai.backend.common.types import BackendAISchema, ServiceDiscoveryType
from ai.backend.logging.structured import StructuredLogger

_DEFAULT_HEARTBEAT_TIMEOUT = 60 * 5  # 5 minutes
_DEFAULT_SWEEP_INTERVAL = 60 * 10  # 10 minutes

# Public constants
MODEL_SERVICE_ROUTE_TTL: Final[int] = 60 * 5  # 5 minutes
MODEL_SERVICE_GROUP: Final[str] = "model-services"

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class ServiceEndpoint(BackendAISchema):
    """
    Service endpoint.
    """

    address: str
    port: int
    protocol: str
    prometheus_address: str


class ModelServiceMetadata(BackendAISchema):
    """
    Simplified metadata for model service routes.
    Used for Prometheus service discovery registration.
    """

    route_id: uuid.UUID = Field(..., description="Unique identifier for the route")
    model_service_name: str = Field(..., description="Model service name for the route")
    host: str = Field(..., description="Host/IP address of the route")
    port: int = Field(..., description="Port number of the route", ge=1, le=65535)
    metrics_path: str = Field(
        default="/metrics", description="Path to metrics endpoint (e.g., /metrics, /stats)"
    )
    labels: dict[str, str] = Field(
        default_factory=dict,
        description="Additional labels for Prometheus (e.g., deployment_name, runtime_variant)",
    )

    def to_service_metadata(self) -> "ServiceMetadata":
        """
        Convert to ServiceMetadata for service discovery backend storage.
        """
        # Build prometheus_address with host:port only (no path)
        prometheus_address = f"{self.host}:{self.port}"

        # Add route_id and model_service_name to labels
        labels = {
            **self.labels,
            "route_id": str(self.route_id),
            "model_service_name": self.model_service_name,
        }

        return ServiceMetadata(
            id=self.route_id,
            display_name=self.model_service_name,
            service_group=MODEL_SERVICE_GROUP,
            version="1.0",
            endpoint=ServiceEndpoint(
                address=self.host,
                port=self.port,
                protocol="http",
                prometheus_address=prometheus_address,
            ),
            labels=labels,
        )


class HealthStatus(BackendAISchema):
    """
    Health status of a service.
    """

    registration_time: float = Field(default_factory=time.time)
    last_heartbeat: float = Field(default_factory=time.time)

    def check_healthy(self, timeout: float = _DEFAULT_HEARTBEAT_TIMEOUT) -> bool:
        """
        Check if the service is healthy.
        :return: True if the service is healthy, False otherwise.
        """
        now = time.time()
        return (now - self.last_heartbeat) < timeout

    def update_heartbeat(self) -> None:
        """
        Update the last heartbeat time.
        """
        self.last_heartbeat = time.time()

    @override
    def __hash__(self) -> int:
        raise TypeError(f"unhashable type: {type(self).__name__!r}")

    @override
    def __eq__(self, value: object) -> bool:
        if not isinstance(value, HealthStatus):
            return False
        # Heartbeat time is not considered for equality check
        return self.registration_time == value.registration_time


class ServiceMetadata(BackendAISchema):
    """
    Metadata for a service.
    """

    id: uuid.UUID = Field(..., description="Identifier of the service")
    display_name: str = Field(..., description="Display name of the service")
    service_group: str = Field(..., description="Name of the service group (manager, agent, etc.)")
    version: str = Field(..., description="Version of the service")
    endpoint: ServiceEndpoint = Field(..., description="Endpoint of the service")
    health_status: HealthStatus = Field(
        default_factory=HealthStatus, description="Health status of the service"
    )
    labels: dict[str, str] = Field(
        default_factory=dict,
        description="Additional labels for service discovery and Prometheus",
    )

    @classmethod
    def for_endpoint(
        cls,
        *,
        display_name: str,
        service_group: str,
        version: str,
        endpoint: ServiceEndpoint,
        labels: dict[str, str] | None = None,
    ) -> Self:
        """Build metadata whose identity is the scrape address rather than the caller.

        A component's worker processes share one listening socket, so an identity per
        process registers that one endpoint once per worker. The address keyed here is
        ``prometheus_address``, the one this entry exists to be scraped at and the only
        one guaranteed to differ between hosts. See KNOWLEDGE.md.
        """
        return cls(
            id=uuid.uuid5(uuid.NAMESPACE_DNS, f"{service_group}/{endpoint.prometheus_address}"),
            display_name=display_name,
            service_group=service_group,
            version=version,
            endpoint=endpoint,
            labels=labels or {},
        )

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> Self:
        return cls(**data)

    def to_dict(self) -> dict[str, Any]:
        """
        Convert the service metadata to a dictionary.
        :return: Dictionary representation of the service metadata.
        """
        return self.model_dump(mode="json")


class ServiceDiscovery(ABC):
    """
    Abstract class for service discovery.
    This class is used to discover services in a distributed system.
    """

    @abstractmethod
    async def register(self, service_meta: ServiceMetadata) -> None:
        """
        Register a service.
        :param service_meta: Service metadata.
        """
        raise NotImplementedError

    @abstractmethod
    async def unregister(self, service_group: str, service_id: uuid.UUID) -> None:
        """
        Unregister a service.
        :param service_group: Name of the service group.
        :param service_id: UUID of the service.
        """
        raise NotImplementedError

    @abstractmethod
    async def heartbeat(self, service_meta: ServiceMetadata) -> None:
        """
        Send a heartbeat to the service discovery.
        When a service is not ready in the service discovery, it registers it.
        :param service_meta: Service metadata.
        """
        raise NotImplementedError

    @abstractmethod
    async def discover(self) -> Sequence[ServiceMetadata]:
        """
        Discover services.
        :return: List of service metadata.
        """
        raise NotImplementedError

    @abstractmethod
    async def get_service_group(self, service_group: str) -> Sequence[ServiceMetadata]:
        """
        Get services by group.
        :param service_group: Name of the service group.
        :return: List of service metadata.
        """
        raise NotImplementedError

    @abstractmethod
    async def get_service(self, service_group: str, service_id: uuid.UUID) -> ServiceMetadata:
        """
        Get service address by name.
        :param service_group: Name of the service group.
        :param service_id: UUID of the service.
        :return: Service metadata.
        """
        raise NotImplementedError

    @abstractmethod
    async def sync_model_service_routes(
        self,
        routes: Sequence["ModelServiceMetadata"],
    ) -> None:
        """
        Synchronize model service routes for Prometheus service discovery.

        Routes are synced with TTL and will automatically expire if not refreshed.
        This method should be called periodically (every 30-60s) to maintain current state.

        :param routes: Sequence of ModelServiceMetadata representing current model service routes.
                      These will be converted to ServiceMetadata internally for storage.
        """
        raise NotImplementedError


class ServiceDiscoveryLoop:
    """Service discovery loop.

    This class is used to discover services in a distributed system.

    .. deprecated:: 26.3.0
        Use event-based service discovery
        (:class:`~ai.backend.common.service_discovery.event_publisher.ServiceDiscoveryEventPublisher`)
        instead. This class will be removed in a future release.
    """

    _type: ServiceDiscoveryType
    _service_discovery: ServiceDiscovery
    _metadata: ServiceMetadata
    _interval_seconds: int
    _closed: bool = False
    _run_service_task: asyncio.Task[None]
    _sweep_unhealthy_services_task: asyncio.Task[None] | None

    def __init__(
        self,
        sd_type: ServiceDiscoveryType,
        service_discovery: ServiceDiscovery,
        metadata: ServiceMetadata,
        interval_seconds: int = 60,
    ) -> None:
        warnings.warn(
            "ServiceDiscoveryLoop is deprecated. Use event-based service discovery"
            " (ServiceDiscoveryEventPublisher) instead.",
            DeprecationWarning,
            stacklevel=2,
        )
        self._type = sd_type
        self._service_discovery = service_discovery
        self._metadata = metadata
        self._interval_seconds = interval_seconds
        self._closed = False
        self._run_service_task = asyncio.create_task(self._run_service_loop())

        match self._type:
            case ServiceDiscoveryType.ETCD:
                self._sweep_unhealthy_services_task = asyncio.create_task(
                    self._sweep_unhealthy_services_loop()
                )
            case ServiceDiscoveryType.REDIS:
                # We can set expire time for Redis keys, so no need to sweep unhealthy services.
                self._sweep_unhealthy_services_task = None

    @property
    def metadata(self) -> ServiceMetadata:
        return self._metadata

    def close(self) -> None:
        """
        Close the service discovery loop.
        """
        if self._closed:
            return
        self._closed = True
        self._run_service_task.cancel()
        if self._sweep_unhealthy_services_task:
            self._sweep_unhealthy_services_task.cancel()

    async def _sweep_unhealthy_services_loop(self) -> None:
        """
        Sweep unhealthy services.
        This method is used to sweep unhealthy services in the service discovery.
        """
        while not self._closed:
            try:
                services = await self._service_discovery.discover()
                for service in services:
                    if not service.health_status.check_healthy():
                        await self._service_discovery.unregister(
                            service_group=service.service_group,
                            service_id=service.id,
                        )
                        log.info(
                            "unhealthy service unregistered",
                            service_group=service.service_group,
                            service_id=service.id,
                        )
            except Exception as e:
                log.warning("unhealthy service sweep failed", exc_info=e)
            await asyncio.sleep(_DEFAULT_SWEEP_INTERVAL)

    async def _run_service_loop(self) -> None:
        await self._register()
        try:
            while not self._closed:
                try:
                    await self._service_discovery.heartbeat(
                        service_meta=self._metadata,
                    )
                except Exception as e:
                    log.warning("service discovery heartbeat failed", exc_info=e)
                await asyncio.sleep(self._interval_seconds)
        finally:
            await self._unregister()

    async def _register(self) -> None:
        while not self._closed:
            try:
                await self._service_discovery.register(self._metadata)
            except Exception:
                log.exception(
                    "service discovery registration failed",
                    service_id=self._metadata.id,
                    service_group=self._metadata.service_group,
                )
                await asyncio.sleep(self._interval_seconds)
                continue
            log.info(
                "service discovery registered",
                service_display_name=self._metadata.display_name,
                service_id=self._metadata.id,
                service_group=self._metadata.service_group,
            )
            return

    async def _unregister(self) -> None:
        try:
            await self._service_discovery.unregister(
                service_group=self._metadata.service_group,
                service_id=self._metadata.id,
            )
        except Exception as e:
            log.warning(
                "service discovery unregistration failed",
                exc_info=e,
                service_id=self._metadata.id,
                service_group=self._metadata.service_group,
            )
            return
        log.info(
            "service discovery unregistered",
            service_id=self._metadata.id,
            service_group=self._metadata.service_group,
        )
