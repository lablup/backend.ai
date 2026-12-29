from __future__ import annotations

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from typing import override

import pytest

from ai.backend.common.dependencies import (
    DependencyComposer,
    DependencyProvider,
    DependencyStack,
    NonMonitorableDependencyProvider,
)


class TestDependencyProviderInterface:
    """

    Test that DependencyProvider enforces its abstract interface.
    """

    def test_cannot_instantiate_abstract_provider(self) -> None:
        """

        DependencyProvider should not be instantiable directly.
        """
        with pytest.raises(TypeError):
            DependencyProvider()  # ty: ignore[abstract-class-instantiation]


class TestDependencyComposerInterface:
    """

    Test that DependencyComposer enforces its abstract interface.
    """

    def test_cannot_instantiate_abstract_composer(self) -> None:
        """

        DependencyComposer should not be instantiable directly.
        """
        with pytest.raises(TypeError):
            DependencyComposer()  # ty: ignore[abstract-class-instantiation]


class TestDependencyStackInterface:
    """

    Test that DependencyStack enforces its abstract interface.
    """

    def test_cannot_instantiate_abstract_stack(self) -> None:
        """

        DependencyStack should not be instantiable directly.
        """
        with pytest.raises(TypeError):
            DependencyStack()  # ty: ignore[abstract-class-instantiation]


class SimpleDependencyProvider(NonMonitorableDependencyProvider[str, str]):
    """

    Simple concrete provider for testing.
    """

    @property
    @override
    def stage_name(self) -> str:
        """

        Get the stage name.
        """
        return "simple"

    @asynccontextmanager
    @override
    async def provide(self, setup_input: str) -> AsyncGenerator[str]:
        """

        Provide a simple resource.
        """
        yield f"resource-{setup_input}"


class TestDependencyProviderConcrete:
    """

    Test concrete DependencyProvider implementations.
    """

    async def test_provider_lifecycle(self) -> None:
        """

        Provider should properly enter and exit its context.
        """
        provider = SimpleDependencyProvider()
        assert provider.stage_name == "simple"

        async with provider.provide("test") as resource:
            assert resource == "resource-test"

    async def test_provider_cleanup_on_exception(self) -> None:
        """

        Provider should cleanup even when exception occurs.
        """

        class CleanupTracker:
            cleaned_up: bool = False

        tracker = CleanupTracker()

        class ProviderWithCleanup(NonMonitorableDependencyProvider[str, str]):
            @property
            @override
            def stage_name(self) -> str:
                return "cleanup-test"

            @asynccontextmanager
            @override
            async def provide(self, setup_input: str) -> AsyncGenerator[str]:
                try:
                    yield "resource"
                finally:
                    tracker.cleaned_up = True

        provider = ProviderWithCleanup()

        with pytest.raises(RuntimeError):
            async with provider.provide("test") as resource:
                assert resource == "resource"
                raise RuntimeError("Test error")

        assert tracker.cleaned_up is True
