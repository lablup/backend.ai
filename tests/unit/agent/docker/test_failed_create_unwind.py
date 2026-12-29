from __future__ import annotations

import asyncio
import functools
import uuid
from collections import defaultdict
from collections.abc import Iterator
from types import SimpleNamespace
from typing import Any, cast
from unittest.mock import AsyncMock, MagicMock, patch

import pytest

from ai.backend.agent.agent import AbstractAgent
from ai.backend.agent.errors.agent import (
    ContainerCreationFailedError,
    ContainerStartupCancelledError,
)
from ai.backend.agent.errors.resources import KernelCreationInProgress
from ai.backend.agent.types import ContainerLifecycleEvent, KernelLifecycleStatus, LifecycleEvent
from ai.backend.common.events.event_types.kernel.anycast import KernelTerminatedAnycastEvent
from ai.backend.common.events.event_types.kernel.types import KernelLifecycleEventReason
from ai.backend.common.types import DeviceName, KernelId, SessionId, SessionTypes, SlotName


class _CreatedKernel(dict[str, Any]):
    """The kernel object `prepare_container` returns, as `create_kernel` uses it."""

    def __init__(self) -> None:
        super().__init__(container_id=None)
        self.session_type: SessionTypes | None = None
        self.data: dict[str, Any] = {}
        self.state = KernelLifecycleStatus.PREPARING
        self.termination_reason: KernelLifecycleEventReason | None = None
        self.runner = None
        self.clean_event = None
        self.init = AsyncMock()
        self.check_status = AsyncMock()
        self.get_service_apps = AsyncMock(return_value={"status": "done", "data": []})

    def set_container_id(self, cid: str) -> None:
        self["container_id"] = cid


class _Kernel(dict[str, Any]):
    """A kernel object as the registry and the lifecycle handlers see it."""

    def __init__(self, container_id: str | None = None) -> None:
        super().__init__(container_id=container_id)
        self.termination_reason: KernelLifecycleEventReason | None = None
        self.state = KernelLifecycleStatus.PREPARING
        self.runner = None
        self.clean_event = None
        self.close = AsyncMock()

    @property
    def container_id(self) -> str | None:
        return cast(str | None, self["container_id"])

    def set_container_id(self, cid: str) -> None:
        self["container_id"] = cid


class TestCreateKernelWhoseKernelIsCleanedUp:
    """Drives `AbstractAgent.create_kernel` itself up to `start_container`."""

    @staticmethod
    def _context(kernel_id: KernelId) -> MagicMock:
        ctx = MagicMock()
        ctx.kernel_id = kernel_id
        ctx.kernel_features = frozenset()
        ctx.get_overriding_uid.return_value = None
        ctx.get_overriding_gid.return_value = None
        ctx.get_supplementary_gids.return_value = []
        ctx.get_extra_envs = AsyncMock(return_value={})
        ctx.image_ref.architecture = "x86_64"
        ctx.image_ref.is_local = True
        resource_spec = MagicMock(mounts=[], allocations={DeviceName("cpu"): {SlotName("cpu"): {}}})
        ctx.generate_resource_spec = AsyncMock(return_value=(resource_spec, {}))
        ctx.get_intrinsic_mounts = AsyncMock(return_value=[])
        for name in (
            "prepare_scratch",
            "apply_network",
            "prepare_ssh",
            "mount_vfolders",
            "mount_krunner",
            "inject_additional_device_env_vars",
            "process_mounts",
        ):
            setattr(ctx, name, AsyncMock())
        ctx.kernel_config = {
            "cluster_role": "main",
            "preopen_ports": None,
            "allocated_host_ports": [],
        }
        ctx.prepare_container = AsyncMock(return_value=_CreatedKernel())
        return ctx

    @staticmethod
    def _creating_agent(ctx: MagicMock) -> Any:
        local_config = MagicMock()
        local_config.debug.log_kernel_config = False
        local_config.resource.allocation_order = []
        agent = SimpleNamespace(
            _active_creates={},
            _deferred_destroys={},
            _ongoing_destruction_tasks={},
            local_config=local_config,
            kernel_registry={},
            restarting_kernels={},
            registry_lock=asyncio.Lock(),
            resource_lock=asyncio.Lock(),
            container_lifecycle_queue=asyncio.Queue(),
            computers={
                DeviceName("cpu"): MagicMock(
                    instance=MagicMock(get_attached_devices=AsyncMock(return_value=[]))
                )
            },
            affinity_map=MagicMock(),
            anycast_and_broadcast_event=AsyncMock(),
            init_kernel_context=AsyncMock(return_value=ctx),
            restart_kernel__store_config=AsyncMock(),
            reconstruct_resource_usage=AsyncMock(),
            clean_kernel=AsyncMock(),
            produce_error_event=AsyncMock(),
        )
        for name in (
            "track_create",
            "inject_container_lifecycle_event",
            "_handle_destroy_event",
            "_stop_if_destroyed",
            "_run_to_end",
            "_settle_held_destroys",
            "_settle_held_destroys_at_exit",
            "_discard_unregistered_create",
        ):
            setattr(agent, name, functools.partial(getattr(AbstractAgent, name), cast(Any, agent)))
        return agent

    @pytest.fixture
    def kernel_id(self) -> KernelId:
        return KernelId(uuid.uuid4())

    @pytest.fixture
    def agent_whose_kernel_is_cleaned_up_during_the_start(self, kernel_id: KernelId) -> Any:
        ctx = self._context(kernel_id)
        agent = self._creating_agent(ctx)

        async def _starts_while_cleaned_up(*args: Any, **kwargs: Any) -> dict[str, Any]:
            agent.kernel_registry.pop(kernel_id)
            return {"container_id": "cid-1"}

        ctx.start_container = AsyncMock(side_effect=_starts_while_cleaned_up)
        return agent

    async def test_a_kernel_cleaned_up_during_the_start_fails_the_create_and_gets_no_destroy(
        self, kernel_id: KernelId, agent_whose_kernel_is_cleaned_up_during_the_start: Any
    ) -> None:
        agent = agent_whose_kernel_is_cleaned_up_during_the_start
        kernel_config = {
            "environ": {},
            "image": {"labels": {}, "digest": "sha256:0", "registry": {}},
            "resource_opts": {},
            "mounts": [],
            "session_type": SessionTypes.INTERACTIVE,
        }

        with (
            patch("ai.backend.agent.agent.get_arch_name", return_value="x86_64"),
            patch("ai.backend.agent.agent.allocate"),
            pytest.raises(ContainerCreationFailedError, match="Kernel cleaned up"),
        ):
            await AbstractAgent.create_kernel(
                agent,
                cast(Any, SimpleNamespace(kernel_id=kernel_id, session_id=uuid.uuid4())),
                MagicMock(),
                cast(Any, kernel_config),
                cast(Any, {"replicas": {}}),
            )

        assert agent.container_lifecycle_queue.empty()


class TestADestroyThatComesBeforeTheKernelIsRegistered:
    """The create stops, takes back what it made, and only then is the termination reported."""

    @pytest.fixture
    def kernel_id(self) -> KernelId:
        return KernelId(uuid.uuid4())

    @pytest.fixture
    def session_id(self) -> SessionId:
        return SessionId(uuid.uuid4())

    @pytest.fixture
    def ctx(self, kernel_id: KernelId) -> MagicMock:
        ctx = TestCreateKernelWhoseKernelIsCleanedUp._context(kernel_id)
        ctx.start_container = AsyncMock(return_value={"container_id": "cid-1"})
        return ctx

    @pytest.fixture
    def agent(self, ctx: MagicMock) -> Any:
        agent = TestCreateKernelWhoseKernelIsCleanedUp._creating_agent(ctx)
        agent._ongoing_destruction_tasks = {}
        agent.produce_error_event = AsyncMock()
        return agent

    @pytest.fixture(autouse=True)
    def host(self) -> Iterator[None]:
        with (
            patch("ai.backend.agent.agent.get_arch_name", return_value="x86_64"),
            patch("ai.backend.agent.agent.allocate"),
        ):
            yield

    async def _create(
        self,
        agent: Any,
        kernel_id: KernelId,
        session_id: SessionId,
        sema: asyncio.Semaphore | None = None,
        extra_config: dict[str, str] | None = None,
    ) -> None:
        kernel_config = {
            **(extra_config or {}),
            "environ": {},
            "image": {"labels": {}, "digest": "sha256:0", "registry": {}},
            "resource_opts": {},
            "mounts": [],
            "session_type": SessionTypes.INTERACTIVE,
        }
        await AbstractAgent.create_kernel(
            agent,
            cast(Any, SimpleNamespace(kernel_id=kernel_id, session_id=session_id)),
            MagicMock(),
            cast(Any, kernel_config),
            cast(Any, {"replicas": {}}),
            throttle_sema=sema,
        )

    async def _destroy(
        self,
        agent: Any,
        kernel_id: KernelId,
        session_id: SessionId,
        *,
        suppress_events: bool = False,
    ) -> asyncio.Future[Any]:
        """Injects a DESTROY and handles it, as `process_lifecycle_events` would."""
        done: asyncio.Future[Any] = asyncio.get_running_loop().create_future()
        await agent.inject_container_lifecycle_event(
            kernel_id,
            session_id,
            LifecycleEvent.DESTROY,
            KernelLifecycleEventReason.USER_REQUESTED,
            done_future=done,
            suppress_events=suppress_events,
        )
        ev = agent.container_lifecycle_queue.get_nowait()
        await asyncio.create_task(AbstractAgent._handle_destroy_event(agent, ev))
        return done

    def _assert_reported_once(self, agent: Any) -> None:
        reported = [
            call.args[0].reason
            for call in agent.anycast_and_broadcast_event.await_args_list
            if isinstance(call.args[0], KernelTerminatedAnycastEvent)
        ]
        assert reported == [KernelLifecycleEventReason.USER_REQUESTED]

    def _assert_nothing_left(self, agent: Any, ctx: MagicMock) -> None:
        ctx.start_container.assert_not_awaited()
        assert agent.kernel_registry == {}
        assert agent._deferred_destroys == {}
        assert agent._active_creates == {}
        assert agent.container_lifecycle_queue.empty()

    @pytest.mark.parametrize(
        "stage", ["get_extra_envs", "prepare_scratch", "mount_krunner", "prepare_container"]
    )
    async def test_the_create_stops_and_reports_after_its_cleanup(
        self, agent: Any, ctx: MagicMock, kernel_id: KernelId, session_id: SessionId, stage: str
    ) -> None:
        futures: list[asyncio.Future[Any]] = []
        result = getattr(ctx, stage).return_value

        async def _destroyed_meanwhile(*args: Any, **kwargs: Any) -> Any:
            futures.append(await self._destroy(agent, kernel_id, session_id))
            assert futures[0].done()
            return result

        async def _report(anycast: Any, broadcast: Any) -> None:
            if isinstance(anycast, KernelTerminatedAnycastEvent):
                assert agent.clean_kernel.await_count == ctx.prepare_scratch.await_count

        getattr(ctx, stage).side_effect = _destroyed_meanwhile
        agent.anycast_and_broadcast_event.side_effect = _report

        with pytest.raises(ContainerStartupCancelledError):
            await self._create(agent, kernel_id, session_id)

        assert futures[0].result() is None
        self._assert_reported_once(agent)
        self._assert_nothing_left(agent, ctx)

    async def test_a_create_waiting_for_its_turn_makes_nothing(
        self, agent: Any, ctx: MagicMock, kernel_id: KernelId, session_id: SessionId
    ) -> None:
        sema = asyncio.Semaphore(1)
        await sema.acquire()
        create = asyncio.create_task(self._create(agent, kernel_id, session_id, sema))
        await asyncio.sleep(0)

        done = await self._destroy(agent, kernel_id, session_id)

        assert done.done()
        assert not create.done()
        agent.anycast_and_broadcast_event.assert_not_awaited()
        sema.release()
        with pytest.raises(ContainerStartupCancelledError):
            await create
        agent.init_kernel_context.assert_not_awaited()
        self._assert_reported_once(agent)
        self._assert_nothing_left(agent, ctx)

    async def test_a_create_pulling_its_image_answers_at_once(
        self, agent: Any, ctx: MagicMock, kernel_id: KernelId, session_id: SessionId
    ) -> None:
        pulling, pulled = asyncio.Event(), asyncio.Event()

        async def _pull(*args: Any, **kwargs: Any) -> None:
            pulling.set()
            await pulled.wait()

        ctx.image_ref.is_local = False
        ctx.image_ref.canonical = "cr.backend.ai/stable/python:latest"
        agent.check_image = AsyncMock(return_value=True)
        agent.pull_image = _pull
        agent.local_config.api.pull_timeout = None
        create = asyncio.create_task(self._create(agent, kernel_id, session_id))
        await pulling.wait()

        done = await self._destroy(agent, kernel_id, session_id)

        assert done.done()
        assert not create.done()
        assert not any(
            isinstance(call.args[0], KernelTerminatedAnycastEvent)
            for call in agent.anycast_and_broadcast_event.await_args_list
        )
        pulled.set()
        with pytest.raises(ContainerStartupCancelledError):
            await create
        self._assert_reported_once(agent)
        self._assert_nothing_left(agent, ctx)

    @pytest.mark.parametrize(
        "suppressed",
        [(False, False, False), (True, True, False, False, True)],
        ids=["reported", "suppressed-first"],
    )
    async def test_every_destroy_is_answered_at_once_and_reported_once(
        self,
        agent: Any,
        ctx: MagicMock,
        kernel_id: KernelId,
        session_id: SessionId,
        suppressed: tuple[bool, ...],
    ) -> None:
        async def _destroyed_repeatedly(*args: Any, **kwargs: Any) -> None:
            for suppress_events in suppressed:
                done = await self._destroy(
                    agent, kernel_id, session_id, suppress_events=suppress_events
                )
                assert done.done()
            assert len(agent._deferred_destroys[kernel_id]) == len(set(suppressed))

        ctx.prepare_scratch.side_effect = _destroyed_repeatedly

        with pytest.raises(ContainerStartupCancelledError):
            await self._create(agent, kernel_id, session_id)

        self._assert_reported_once(agent)
        self._assert_nothing_left(agent, ctx)

    async def test_a_kernel_cleaned_up_before_the_create_ends_is_still_reported(
        self, agent: Any, ctx: MagicMock, kernel_id: KernelId, session_id: SessionId
    ) -> None:
        kernel = ctx.prepare_container.return_value
        kernel.update({
            "kernel_host": "127.0.0.1",
            "repl_in_port": 2000,
            "repl_out_port": 2001,
            "stdin_port": 2002,
            "stdout_port": 2003,
        })
        timeouts = agent.local_config.kernel_lifecycles
        timeouts.init_polling_attempt = 1
        timeouts.init_polling_timeout_sec = 60
        timeouts.init_timeout_sec = 60
        agent.event_producer = MagicMock()
        agent._pending_creation_tasks = defaultdict(set)
        agent.get_public_service_ports = lambda ports: ports
        futures: list[asyncio.Future[Any]] = []
        kernel_config = {"scaling_group": "default", "agent_addr": "tcp://127.0.0.1:6001"}

        async def _cleaned_then_destroyed(*args: Any) -> None:
            # As the CLEAN of a container that died does.
            agent.kernel_registry.pop(kernel_id)
            futures.append(await self._destroy(agent, kernel_id, session_id))

        kernel.init.side_effect = _cleaned_then_destroyed

        with patch("ai.backend.agent.agent.attrs.asdict", return_value={}):
            await self._create(agent, kernel_id, session_id, extra_config=kernel_config)

        assert futures[0].done()
        self._assert_reported_once(agent)
        assert agent._deferred_destroys == {}
        assert agent._active_creates == {}

    async def test_a_destroy_held_for_a_registered_kernel_is_queued_when_the_create_ends(
        self, agent: Any, kernel_id: KernelId, session_id: SessionId
    ) -> None:
        done: asyncio.Future[Any] = asyncio.get_running_loop().create_future()
        agent.kernel_registry[kernel_id] = _Kernel("cid-1")

        with agent.track_create(kernel_id, session_id):
            async with agent._settle_held_destroys_at_exit(kernel_id, session_id, False):
                agent._deferred_destroys[kernel_id] = [
                    ContainerLifecycleEvent(
                        kernel_id,
                        session_id,
                        None,
                        LifecycleEvent.DESTROY,
                        KernelLifecycleEventReason.USER_REQUESTED,
                        done_future=done,
                    )
                ]

        ev = agent.container_lifecycle_queue.get_nowait()
        assert (ev.event, ev.container_id, ev.done_future) == (
            LifecycleEvent.DESTROY,
            "cid-1",
            done,
        )
        assert agent._deferred_destroys == {}
        assert agent._active_creates == {}

    async def test_a_destroy_that_comes_during_the_report_is_answered(
        self, agent: Any, ctx: MagicMock, kernel_id: KernelId, session_id: SessionId
    ) -> None:
        futures: list[asyncio.Future[Any]] = []

        async def _destroyed(*args: Any, **kwargs: Any) -> None:
            futures.append(await self._destroy(agent, kernel_id, session_id))

        async def _report(anycast: Any, broadcast: Any) -> None:
            if isinstance(anycast, KernelTerminatedAnycastEvent):
                await _destroyed()

        ctx.prepare_scratch.side_effect = _destroyed
        agent.anycast_and_broadcast_event.side_effect = _report

        with pytest.raises(ContainerStartupCancelledError):
            await self._create(agent, kernel_id, session_id)

        assert [f.done() for f in futures] == [True, True]
        self._assert_reported_once(agent)
        self._assert_nothing_left(agent, ctx)

    async def test_a_suppressed_destroy_is_answered_without_an_event(
        self, agent: Any, ctx: MagicMock, kernel_id: KernelId, session_id: SessionId
    ) -> None:
        futures: list[asyncio.Future[Any]] = []

        async def _destroyed(*args: Any, **kwargs: Any) -> None:
            futures.append(await self._destroy(agent, kernel_id, session_id, suppress_events=True))

        ctx.prepare_scratch.side_effect = _destroyed

        with pytest.raises(ContainerStartupCancelledError):
            await self._create(agent, kernel_id, session_id)

        assert futures[0].done()
        assert not any(
            isinstance(call.args[0], KernelTerminatedAnycastEvent)
            for call in agent.anycast_and_broadcast_event.await_args_list
        )
        self._assert_nothing_left(agent, ctx)

    async def test_a_create_that_fails_for_another_reason_still_answers(
        self, agent: Any, ctx: MagicMock, kernel_id: KernelId, session_id: SessionId
    ) -> None:
        futures: list[asyncio.Future[Any]] = []

        async def _destroyed_then_fails(*args: Any, **kwargs: Any) -> None:
            futures.append(await self._destroy(agent, kernel_id, session_id))
            raise RuntimeError("no context")

        agent.init_kernel_context.side_effect = _destroyed_then_fails

        with pytest.raises(RuntimeError, match="no context"):
            await self._create(agent, kernel_id, session_id)

        assert futures[0].done()
        self._assert_reported_once(agent)
        self._assert_nothing_left(agent, ctx)

    async def test_a_create_cancelled_while_waiting_for_its_turn_still_answers(
        self, agent: Any, ctx: MagicMock, kernel_id: KernelId, session_id: SessionId
    ) -> None:
        sema = asyncio.Semaphore(1)
        await sema.acquire()
        create = asyncio.create_task(self._create(agent, kernel_id, session_id, sema))
        await asyncio.sleep(0)
        done = await self._destroy(agent, kernel_id, session_id)

        create.cancel()

        with pytest.raises(asyncio.CancelledError):
            await create
        assert done.done()
        self._assert_reported_once(agent)
        self._assert_nothing_left(agent, ctx)

    async def test_after_a_failed_report_the_next_destroy_is_already_terminated(
        self, agent: Any, ctx: MagicMock, kernel_id: KernelId, session_id: SessionId
    ) -> None:
        futures: list[asyncio.Future[Any]] = []

        async def _destroyed(*args: Any, **kwargs: Any) -> None:
            futures.append(await self._destroy(agent, kernel_id, session_id))

        async def _report(anycast: Any, broadcast: Any) -> None:
            if isinstance(anycast, KernelTerminatedAnycastEvent):
                raise ConnectionError("event bus is down")

        ctx.prepare_scratch.side_effect = _destroyed
        agent.anycast_and_broadcast_event.side_effect = _report

        with pytest.raises(ContainerStartupCancelledError):
            await self._create(agent, kernel_id, session_id)

        assert futures[0].result() is None
        self._assert_nothing_left(agent, ctx)
        agent.anycast_and_broadcast_event.side_effect = None
        done = await self._destroy(agent, kernel_id, session_id)
        assert done.done()
        anycast, _ = agent.anycast_and_broadcast_event.await_args.args
        assert anycast.reason == KernelLifecycleEventReason.ALREADY_TERMINATED

    async def _cancel_again(self, create: asyncio.Task[None]) -> None:
        create.cancel()
        # Long enough for a task that lets go of its cleanup to end.
        for _ in range(10):
            await asyncio.sleep(0)

    async def test_the_termination_waits_for_the_cleanup_of_a_create_cancelled_meanwhile(
        self, agent: Any, ctx: MagicMock, kernel_id: KernelId, session_id: SessionId
    ) -> None:
        cleaning, cleaned = asyncio.Event(), asyncio.Event()

        async def _destroyed(*args: Any, **kwargs: Any) -> None:
            await self._destroy(agent, kernel_id, session_id)

        async def _slow_cleanup(*args: Any) -> None:
            cleaning.set()
            await cleaned.wait()

        ctx.prepare_scratch.side_effect = _destroyed
        agent.clean_kernel.side_effect = _slow_cleanup
        create = asyncio.create_task(self._create(agent, kernel_id, session_id))
        await cleaning.wait()

        await self._cancel_again(create)

        assert not any(
            isinstance(call.args[0], KernelTerminatedAnycastEvent)
            for call in agent.anycast_and_broadcast_event.await_args_list
        ), "the manager would release the hold before the cleanup ended"
        cleaned.set()
        with pytest.raises(asyncio.CancelledError):
            await create
        self._assert_reported_once(agent)
        self._assert_nothing_left(agent, ctx)

    @pytest.mark.parametrize("busy_with", ["cleanup", "report"])
    async def test_no_new_create_starts_before_a_cancelled_one_has_cleaned_up(
        self,
        agent: Any,
        ctx: MagicMock,
        kernel_id: KernelId,
        session_id: SessionId,
        busy_with: str,
    ) -> None:
        busy, release = asyncio.Event(), asyncio.Event()

        async def _destroyed(*args: Any, **kwargs: Any) -> None:
            await self._destroy(agent, kernel_id, session_id)

        async def _slow(*args: Any) -> None:
            if busy_with == "report" and not isinstance(args[0], KernelTerminatedAnycastEvent):
                return
            busy.set()
            await release.wait()

        ctx.prepare_scratch.side_effect = _destroyed
        if busy_with == "cleanup":
            agent.clean_kernel.side_effect = _slow
        else:
            agent.anycast_and_broadcast_event.side_effect = _slow
        create = asyncio.create_task(self._create(agent, kernel_id, session_id))
        await busy.wait()
        await self._cancel_again(create)

        with pytest.raises(KernelCreationInProgress):
            await self._create(agent, kernel_id, session_id)
        done = await self._destroy(agent, kernel_id, session_id)

        assert done.done()
        release.set()
        with pytest.raises(asyncio.CancelledError):
            await create
        self._assert_reported_once(agent)
        self._assert_nothing_left(agent, ctx)

    async def test_a_kernel_neither_known_nor_being_created_is_already_terminated(
        self, agent: Any, kernel_id: KernelId, session_id: SessionId
    ) -> None:
        done = await self._destroy(agent, kernel_id, session_id)

        assert done.done()
        assert agent._deferred_destroys == {}
        anycast, _ = agent.anycast_and_broadcast_event.await_args.args
        assert anycast.reason == KernelLifecycleEventReason.ALREADY_TERMINATED
