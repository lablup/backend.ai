from __future__ import annotations

import ctypes
from decimal import Decimal
from pathlib import Path
from typing import Any
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.accelerator.rocm import plugin as plugin_module
from ai.backend.accelerator.rocm import types as types_module
from ai.backend.accelerator.rocm.hip import libhip
from ai.backend.accelerator.rocm.plugin import ROCmPlugin
from ai.backend.accelerator.rocm.types import ROCmDevice, ROCmXCD
from ai.backend.common.types import DeviceId, SlotName

# Each GPU reserves 8 render minors for its partitions.
FIRST_GPU_PCI_ID = "0000:01:00.0"
SECOND_GPU_PCI_ID = "0000:02:00.0"


def _make_device(index: int, pci_id: str) -> ROCmDevice:
    xcd = ROCmXCD(DeviceId(str(index)), pci_id, 1024, 128, numa_node=0)
    return ROCmDevice(
        device_id=DeviceId(f"serial-{index}"),
        hw_location=pci_id,
        numa_node=0,
        xcds=[xcd],
        memory_size=1024,
        processing_units=128,
        model_name="AMD Instinct",
        unique_id=f"uid-{index}",
        sku="sku",
    )


@pytest.fixture
def pci_devices_path(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Path:
    """Two GPUs whose render nodes are not adjacent."""
    root = tmp_path / "pci"
    for pci_id, render_node in (
        (FIRST_GPU_PCI_ID, "renderD128"),
        (SECOND_GPU_PCI_ID, "renderD136"),
    ):
        (root / pci_id / "drm" / render_node).mkdir(parents=True)
        (root / pci_id / "drm" / "card0").mkdir()
    monkeypatch.setattr(types_module, "PCI_DEVICES_PATH", root)
    return root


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
def rocm_plugin(pci_devices_path: Path, device_nodes: list[Path]) -> ROCmPlugin:
    plugin = ROCmPlugin({}, {})
    plugin._seccomp_unconfined = True
    plugin._all_devices = [
        _make_device(0, FIRST_GPU_PCI_ID),
        _make_device(1, SECOND_GPU_PCI_ID),
    ]
    return plugin


class TestRenderNode:
    def test_follows_the_pci_device(self, pci_devices_path: Path) -> None:
        xcd = ROCmXCD(DeviceId("1"), SECOND_GPU_PCI_ID, 1024, 128, numa_node=0)

        assert xcd.render_node == "/dev/dri/renderD136"

    def test_falls_back_to_the_index_without_a_pci_device(self, pci_devices_path: Path) -> None:
        xcd = ROCmXCD(DeviceId("3"), "0000:01:00.3", 1024, 128, numa_node=0)

        assert xcd.render_node == "/dev/dri/renderD131"


class TestGenerateDockerArgs:
    async def test_attaches_the_render_node_of_the_allocated_gpu(
        self, rocm_plugin: ROCmPlugin
    ) -> None:
        device_alloc = {SlotName("rocm.device"): {DeviceId("serial-1"): Decimal(1)}}

        args = await rocm_plugin.generate_docker_args(MagicMock(), device_alloc)

        assert [device["PathOnHost"] for device in args["HostConfig"]["Devices"]] == [
            "/dev/dri/renderD136",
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
        smi = MagicMock()
        smi.get_memory_info.side_effect = lambda idx: (100 + idx, 1024)
        smi.get_gpu_utilization.side_effect = lambda idx: 10 + idx
        docker = MagicMock()
        docker.containers.get = AsyncMock(
            return_value={"HostConfig": {"Devices": [{"PathOnHost": "/dev/dri/renderD136"}]}}
        )
        docker_factory = MagicMock()
        docker_factory.return_value.__aenter__ = AsyncMock(return_value=docker)
        docker_factory.return_value.__aexit__ = AsyncMock(return_value=None)
        monkeypatch.setattr(plugin_module, "librocm_smi", smi)
        monkeypatch.setattr(plugin_module.aiodocker, "Docker", docker_factory)

        mem, util = await rocm_plugin.gather_container_measures(MagicMock(), ["cid"])

        assert mem.per_container["cid"].value == Decimal(101)
        assert util.per_container["cid"].value == Decimal(11)


class _FakeHIP:
    """HIP 6 or later: the unsuffixed symbol fills the older struct layout."""

    def hipGetDeviceProperties(self, props: Any, device_idx: int) -> int:
        props._obj.totalGlobalMem = 0
        return 0

    def hipGetDevicePropertiesR0600(self, props: Any, device_idx: int) -> int:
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
