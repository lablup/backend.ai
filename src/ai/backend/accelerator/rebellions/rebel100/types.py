from typing import Any

from ai.backend.accelerator.rebellions.common.atom_api import ATOMDeviceStat
from ai.backend.accelerator.rebellions.common.types import AbstractATOMDevice
from ai.backend.common.types import DeviceId

__all__ = ("Rebel100Device",)


class Rebel100Device(AbstractATOMDevice):
    model_name: str
    serial: DeviceId
    device_number: int

    rbln_stat_info: ATOMDeviceStat

    def __init__(
        self,
        model_name: str,
        serial: DeviceId,
        device_number: int,
        rbln_stat_info: ATOMDeviceStat,
        *args: Any,
        **kwargs: Any,
    ) -> None:
        super().__init__(model_name, *args, **kwargs)
        self.serial = serial
        self.device_number = device_number
        self.rbln_stat_info = rbln_stat_info

    def __str__(self) -> str:
        return (
            f"Rebel100Device <{self.hw_location}, Memory {self.memory_size}, NUMA Node"
            f" #{self.numa_node}>"
        )

    def __repr__(self) -> str:
        return self.__str__()
