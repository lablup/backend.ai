import asyncio
import logging
from abc import ABC, abstractmethod
from typing import TypeVar, override

from ai.backend.logging.structured import StructuredLogger

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


TSpec = TypeVar("TSpec")


class SpecGenerator[TSpec](ABC):
    """
    Base class for all specs in the stage.

    This class is used to define the spec for the stage.
    When all fields in the spec is ready, provisioner can use the spec to setup the stage.
    """

    @abstractmethod
    async def wait_for_spec(self) -> TSpec:
        """
        Waits for the spec to be ready.
        """
        raise NotImplementedError


TResource = TypeVar("TResource")


class Provisioner[TSpec, TResource](ABC):
    """
    Base class for all provisioners in the stage.
    """

    @property
    @abstractmethod
    def name(self) -> str:
        """
        Returns the name of the provisioner.
        """
        raise NotImplementedError

    @abstractmethod
    async def setup(self, spec: TSpec) -> TResource:
        """
        Sets up the lifecycle stage.
        """
        raise NotImplementedError

    @abstractmethod
    async def teardown(self, resource: TResource) -> None:
        """
        Tears down the lifecycle stage.
        """
        raise NotImplementedError


class Stage[TSpec, TResource](ABC):
    @abstractmethod
    async def setup(self, spec_generator: SpecGenerator[TSpec]) -> None:
        """
        Sets up the lifecycle stage.
        """
        raise NotImplementedError

    @abstractmethod
    async def wait_for_resource(self) -> TResource:
        """
        Waits for the resource to be ready.
        """
        raise NotImplementedError

    @abstractmethod
    async def teardown(self) -> None:
        """
        Tears down the lifecycle stage.
        """
        raise NotImplementedError


class ProvisionStage(Stage[TSpec, TResource]):
    """
    A stage that provisions a resource.

    This stage is used to provision a resource using a provisioner.
    It waits for the spec to be ready and then uses the provisioner to set up the resource.
    """

    _provisioner: Provisioner  # ty: ignore[missing-type-argument]
    _resource: TResource | None
    _setup_completed: asyncio.Event

    def __init__(self, provisioner: Provisioner) -> None:  # ty: ignore[missing-type-argument]
        self._provisioner = provisioner
        self._resource = None
        self._setup_completed = asyncio.Event()

    @override
    async def setup(self, spec_generator: SpecGenerator[TSpec]) -> None:
        """
        Sets up the lifecycle stage.
        """
        spec = await spec_generator.wait_for_spec()
        try:
            resource = await self._provisioner.setup(spec)
            self._resource = resource
        except Exception:
            log.exception("stage resource setup failed")
        finally:
            self._setup_completed.set()

    @override
    async def wait_for_resource(self) -> TResource:
        await self._setup_completed.wait()
        if self._resource is None:
            raise RuntimeError("Resource setup failed")
        return self._resource

    @override
    async def teardown(self) -> None:
        """
        Tears down the lifecycle stage.
        """
        if self._resource is None:
            return
        await self._provisioner.teardown(self._resource)
        self._resource = None


class ArgsSpecGenerator(SpecGenerator[TSpec]):
    """
    A spec generator that uses the provided arguments as the spec.
    """

    _args: TSpec

    def __init__(self, args: TSpec) -> None:
        self._args = args

    @override
    async def wait_for_spec(self) -> TSpec:
        """
        Returns the provided arguments as the spec.
        """
        return self._args
