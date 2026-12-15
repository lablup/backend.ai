from pathlib import Path
from typing import Any

from ai.backend.agent.resources import AbstractComputeDevice

__all__ = ("ROCmDevice",)

PCI_DEVICES_PATH = Path("/sys/bus/pci/devices")


class ROCmXCD(AbstractComputeDevice):
    @property
    def render_node(self) -> str:
        # Each GPU reserves render minors for its partitions, so minors are not contiguous.
        for node in (PCI_DEVICES_PATH / self.hw_location / "drm").glob("renderD*"):
            return f"/dev/dri/{node.name}"
        # Partitions other than the first have no PCI device of their own.
        return f"/dev/dri/renderD{128 + int(self.device_id)}"


class ROCmDevice(AbstractComputeDevice):
    model_name: str
    unique_id: str
    sku: str
    xcds: list[ROCmXCD]

    def __init__(
        self,
        model_name: str,
        unique_id: str,
        sku: str,
        xcds: list[ROCmXCD],
        *args: Any,
        **kwargs: Any,
    ) -> None:
        super().__init__(*args, **kwargs)
        self.model_name = model_name
        self.unique_id = unique_id
        self.sku = sku
        self.xcds = xcds

    def __str__(self) -> str:
        return (
            f"AMD {self.model_name} (SKU {self.sku}) <{self.hw_location}, Memory"
            f" {self.memory_size}, NUMA Node #{self.numa_node}>"
        )

    def __repr__(self) -> str:
        return self.__str__()
