from typing import Any

from ai.backend.agent.resources import AbstractComputeDevice
from ai.backend.common.types import DeviceId

__all__ = ("ROCmDevice",)


class ROCmXCD(AbstractComputeDevice):
    render_minor: int

    def __init__(
        self,
        device_id: DeviceId,
        hw_location: str,
        memory_size: int,
        processing_units: int,
        render_minor: int,
        numa_node: int | None = None,
    ) -> None:
        super().__init__(device_id, hw_location, memory_size, processing_units, numa_node)
        self.render_minor = render_minor

    @property
    def render_node(self) -> str:
        return f"/dev/dri/renderD{self.render_minor}"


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
