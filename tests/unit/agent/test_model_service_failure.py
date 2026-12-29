import asyncio
import uuid
from unittest.mock import AsyncMock, MagicMock, patch

import pytest

from ai.backend.agent.agent import AbstractAgent
from ai.backend.agent.types import ContainerLifecycleEvent, LifecycleEvent
from ai.backend.common.events.event_types.kernel.anycast import KernelTerminatedAnycastEvent
from ai.backend.common.events.event_types.kernel.types import KernelLifecycleEventReason
from ai.backend.common.types import KernelId, SessionId


class TestModelServiceFailure:
    async def test_failure_survives_kernel_cleanup(self) -> None:
        kernel = MagicMock()
        kernel.model_service_error = None
        kernel.kernel_id = KernelId(uuid.uuid4())
        kernel.session_id = SessionId(uuid.uuid4())
        kernel.runner = None
        kernel.clean_event = None
        kernel.close = AsyncMock()
        error = "the model directory does not exist: /missing"
        kernel.start_model_service = AsyncMock(return_value={"status": "failed", "error": error})
        agent = MagicMock()
        agent.kernel_registry = {kernel.kernel_id: kernel}
        agent.registry_lock = asyncio.Lock()
        agent.inject_container_lifecycle_event = AsyncMock()
        agent.stat_ctx.remove_kernel_metric = AsyncMock()
        agent.clean_kernel = AsyncMock()
        agent.reconstruct_resource_usage = AsyncMock()
        agent.anycast_and_broadcast_event = AsyncMock()
        agent._ongoing_destruction_tasks = {}
        agent.restarting_kernels = {}

        await AbstractAgent.start_model_service_and_handle_failure(agent, kernel, MagicMock())
        reason = KernelLifecycleEventReason.FAILED_TO_START
        agent.inject_container_lifecycle_event.assert_awaited_once_with(
            kernel.kernel_id, kernel.session_id, LifecycleEvent.DESTROY, reason
        )
        await AbstractAgent._handle_clean_event(
            agent,
            ContainerLifecycleEvent(
                kernel.kernel_id, kernel.session_id, None, LifecycleEvent.CLEAN, reason
            ),
        )
        agent.anycast_and_broadcast_event.assert_awaited_once()
        event, _ = agent.anycast_and_broadcast_event.await_args.args
        received = KernelTerminatedAnycastEvent.from_message(event.to_message())
        assert received.reason == reason
        assert received.model_service_error == error

    @pytest.mark.parametrize("later_error", ["cancelled", "timeout"])
    async def test_concurrent_starts_keep_first_failure(self, later_error: str) -> None:
        kernel = MagicMock()
        kernel.model_service_error = None
        kernel.kernel_id = KernelId(uuid.uuid4())
        kernel.session_id = SessionId(uuid.uuid4())
        first_error = "missing model directory"
        kernel.start_model_service = AsyncMock(
            side_effect=[
                {"status": "failed", "error": first_error},
                {"status": "failed", "error": later_error},
            ]
        )
        agent = MagicMock()

        async def destroy(*args: object) -> None:
            # Let the other service finish while the first failure is being handled.
            await asyncio.sleep(0)

        agent.inject_container_lifecycle_event = AsyncMock(side_effect=destroy)
        first, second = MagicMock(), MagicMock()
        first.name, second.name = "primary", "secondary"

        with patch("ai.backend.agent.agent.log") as log:
            await asyncio.gather(
                AbstractAgent.start_model_service_and_handle_failure(agent, kernel, first),
                AbstractAgent.start_model_service_and_handle_failure(agent, kernel, second),
            )

        assert kernel.model_service_error == first_error
        log.warning.assert_not_called()
        log.trace.assert_called_with(
            "model service start failed",
            model_name=second.name,
            kernel_id=kernel.kernel_id,
            error=later_error,
        )
