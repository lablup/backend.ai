from __future__ import annotations

import ctypes
from decimal import Decimal
from pathlib import Path
from typing import Protocol
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.accelerator.rocm import plugin as plugin_module
from ai.backend.accelerator.rocm.hip import hipDeviceProp, libhip, librocm_smi
from ai.backend.accelerator.rocm.plugin import ROCmPlugin
from ai.backend.common.types import DeviceId, SlotName

# Two GPUs split into two partitions each. A GPU reserves 8 render minors.
RENDER_MINORS = [128, 129, 136, 137]


@pytest.fixture
def device_nodes(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> list[Path]:
    dri_path = tmp_path / "dri"
    dri_path.mkdir()
    nodes = [tmp_path / "kfd", dri_path / "renderD128", dri_path / "renderD136"]
    for node in nodes:
        node.touch()
    monkeypatch.setattr(plugin_module, "KFD_PATH", nodes[0])
    monkeypatch.setattr(plugin_module, "DRI_PATH", dri_path)
    return nodes


@pytest.fixture
def rocm_smi(monkeypatch: pytest.MonkeyPatch) -> MagicMock:
    smi = MagicMock()
    smi.get_version.return_value = (7, 0, 0)
    smi.get_serial_number.side_effect = lambda idx: f"serial-{idx // 2}"
    smi.get_render_minor.side_effect = RENDER_MINORS.__getitem__
    smi.get_memory_info.side_effect = lambda idx: (100 + idx, 1024)
    smi.get_gpu_utilization.side_effect = lambda idx: 10 + idx
    monkeypatch.setattr(plugin_module, "librocm_smi", smi)
    return smi


@pytest.fixture
async def rocm_plugin(
    rocm_smi: MagicMock, device_nodes: list[Path], monkeypatch: pytest.MonkeyPatch
) -> ROCmPlugin:
    hip = MagicMock()
    hip.get_device_count.return_value = len(RENDER_MINORS)
    hip.get_device_props.side_effect = lambda idx: {
        "name": "AMD Instinct",
        "pciBusID_str": f"ffff:{idx // 2:02x}:00.{idx % 2}",
        "totalGlobalMem": 1024,
        "multiProcessorCount": 128,
    }
    monkeypatch.setattr(plugin_module, "libhip", hip)
    plugin = ROCmPlugin({}, {})
    await plugin.init()
    return plugin


class TestGenerateDockerArgs:
    async def test_attaches_the_render_nodes_of_every_partition(
        self, rocm_plugin: ROCmPlugin
    ) -> None:
        device_alloc = {SlotName("rocm.device"): {DeviceId("serial-1"): Decimal(1)}}

        args = await rocm_plugin.generate_docker_args(MagicMock(), device_alloc)

        assert [device["PathOnHost"] for device in args["HostConfig"]["Devices"]] == [
            "/dev/dri/renderD136",
            "/dev/dri/renderD137",
            "/dev/kfd",
        ]

    async def test_adds_groups_by_number(
        self, rocm_plugin: ROCmPlugin, device_nodes: list[Path]
    ) -> None:
        """Docker resolves a group name in the image, which may lack it."""
        device_alloc = {SlotName("rocm.device"): {DeviceId("serial-0"): Decimal(1)}}

        args = await rocm_plugin.generate_docker_args(MagicMock(), device_alloc)

        assert args["HostConfig"]["GroupAdd"] == [str(device_nodes[0].stat().st_gid)]


class TestGetAdditionalGids:
    def test_returns_the_owner_groups_of_the_device_nodes(
        self, rocm_plugin: ROCmPlugin, device_nodes: list[Path]
    ) -> None:
        assert rocm_plugin.get_additional_gids() == [device_nodes[0].stat().st_gid]


class TestGatherContainerMeasures:
    async def test_matches_stats_to_the_render_node(
        self, rocm_plugin: ROCmPlugin, monkeypatch: pytest.MonkeyPatch
    ) -> None:
        docker = MagicMock()
        docker.containers.get = AsyncMock(
            return_value={"HostConfig": {"Devices": [{"PathOnHost": "/dev/dri/renderD137"}]}}
        )
        docker_factory = MagicMock()
        docker_factory.return_value.__aenter__ = AsyncMock(return_value=docker)
        docker_factory.return_value.__aexit__ = AsyncMock(return_value=None)
        monkeypatch.setattr(plugin_module.aiodocker, "Docker", docker_factory)

        mem, util = await rocm_plugin.gather_container_measures(MagicMock(), ["cid"])

        assert mem.per_container["cid"].value == Decimal(103)
        assert util.per_container["cid"].value == Decimal(13)


class _PropsRef(Protocol):
    _obj: hipDeviceProp


class _FakeHIP:
    """HIP 6 or later: the unsuffixed symbol fills the older struct layout."""

    def hipGetDeviceProperties(self, props: _PropsRef, device_idx: int) -> int:
        props._obj.totalGlobalMem = 0
        return 0

    def hipGetDevicePropertiesR0600(self, props: _PropsRef, device_idx: int) -> int:
        props._obj.name = b"AMD Instinct"
        props._obj.totalGlobalMem = 4096
        props._obj.multiProcessorCount = 128
        return 0

    def hipDeviceGetPCIBusId(self, buf: ctypes.c_char_p, length: int, device_idx: int) -> int:
        return 0


class TestGetDeviceProps:
    def test_reads_the_r0600_layout(self, monkeypatch: pytest.MonkeyPatch) -> None:
        monkeypatch.setattr(libhip, "_lib", _FakeHIP())

        props = libhip.get_device_props(0)

        assert props["name"] == "AMD Instinct"
        assert props["totalGlobalMem"] == 4096
        assert props["multiProcessorCount"] == 128


class TestGetRenderMinor:
    def test_returns_the_minor_of_the_device(self, monkeypatch: pytest.MonkeyPatch) -> None:
        monkeypatch.setattr(librocm_smi, "_lib", _FakeSMI())

        assert librocm_smi.get_render_minor(2) == 136


class _MinorRef(Protocol):
    _obj: ctypes.c_uint32


class _FakeSMI:
    def rsmi_dev_drm_render_minor_get(self, device_idx: int, minor: _MinorRef) -> int:
        minor._obj.value = RENDER_MINORS[device_idx]
        return 0
