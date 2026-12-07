from __future__ import annotations

import enum
import fnmatch
import itertools
import logging
import math
from abc import ABCMeta, abstractmethod
from collections import defaultdict
from collections.abc import Collection, Iterable, Mapping, MutableMapping, Sequence
from dataclasses import dataclass
from decimal import ROUND_DOWN, Decimal
from typing import (
    TYPE_CHECKING,
    Any,
    TypeVar,
    final,
    override,
)

import attr
import more_itertools

from ai.backend.common.exception import ConfigurationError
from ai.backend.common.types import DeviceId, DeviceName, SlotName, SlotTypes
from ai.backend.logging.structured import StructuredLogger

from .affinity_map import AffinityHint, AffinityPolicy
from .errors import (
    FractionalResourceFragmented,
    InsufficientResource,
    InvalidResourceArgument,
    InvalidResourceCombination,
    NotMultipleOfQuantum,
    ResourceAllocationError,
    ResourceError,
)

if TYPE_CHECKING:
    from .resources import AbstractComputeDevice

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]
log_alloc_map: bool = False
T = TypeVar("T")


class AllocationStrategy(enum.Enum):
    FILL = 0
    EVENLY = 1


@attr.define()
class DeviceSlotInfo:
    slot_type: SlotTypes
    slot_name: SlotName
    amount: Decimal


# A device paired with its current allocation for a single resource slot.
type DeviceAlloc = tuple[DeviceId, Decimal]

# The per-device allocation amounts of a single resource slot.
type SlotAllocation = dict[DeviceId, Decimal]


@dataclass(frozen=True)
class DeviceClusters:
    """
    The devices usable for a single resource slot, grouped by NUMA node: one primary
    set per node and one secondary set for the rest.  Each set holds the current
    allocation per device, sorted by the allocatable amount in descending order.
    """

    primary_sets: Sequence[Sequence[DeviceAlloc]]
    secondary_set: Sequence[DeviceAlloc]


@dataclass(frozen=True)
class AllocCandidate:
    """
    An allocation of a single resource slot, with the criteria used to rank it
    against the other candidates.
    """

    allocation: SlotAllocation
    evenness: Decimal
    n_devices: int
    fragmentation: int
    numa_local: int

    @property
    def rank(self) -> tuple[Decimal, int, int, int]:
        # every element is higher-is-better
        return (self.evenness, -self.n_devices, -self.fragmentation, self.numa_local)


def distribute[T](num_items: int, groups: Sequence[T]) -> Mapping[T, int]:
    base, extra = divmod(num_items, len(groups))
    return dict(
        zip(
            groups,
            ((base + (1 if i < extra else 0)) for i in range(len(groups))),
            strict=True,
        )
    )


def round_down(from_dec: Decimal, with_dec: Decimal) -> Decimal:
    remainder = from_dec.remainder_near(with_dec)
    if remainder < 0:
        remainder += with_dec
    return from_dec - remainder


class AbstractAllocMap(metaclass=ABCMeta):
    device_slots: Mapping[DeviceId, DeviceSlotInfo]
    device_mask: frozenset[DeviceId]
    exclusive_slot_types: Collection[SlotName]
    allocations: MutableMapping[SlotName, MutableMapping[DeviceId, Decimal]]

    def __init__(
        self,
        *,
        device_slots: Mapping[DeviceId, DeviceSlotInfo] | None = None,
        device_mask: Iterable[DeviceId] | None = None,
        exclusive_slot_types: Collection[SlotName] | None = None,
    ) -> None:
        self.exclusive_slot_types = exclusive_slot_types or {}
        self.device_slots = device_slots or {}
        self.slot_types = {info.slot_name: info.slot_type for info in self.device_slots.values()}
        self.device_mask = frozenset(device_mask) if device_mask is not None else frozenset()
        self.allocations = defaultdict(lambda: defaultdict(Decimal))
        for dev_id, dev_slot_info in self.device_slots.items():
            self.allocations[dev_slot_info.slot_name][dev_id] = Decimal(0)

    @final
    def clear(self) -> None:
        self.allocations.clear()
        for dev_id, dev_slot_info in self.device_slots.items():
            self.allocations[dev_slot_info.slot_name][dev_id] = Decimal(0)

    @final
    def check_exclusive(self, a: SlotName, b: SlotName) -> bool:
        if not self.exclusive_slot_types:
            return False
        if a == b:
            return False
        a_in_exclusive_set = a in self.exclusive_slot_types
        b_in_exclusive_set = b in self.exclusive_slot_types
        if a_in_exclusive_set and b_in_exclusive_set:
            # fast-path for exact match
            return True
        for t in self.exclusive_slot_types:
            if "*" in t:
                a_in_exclusive_set = a_in_exclusive_set or fnmatch.fnmatchcase(str(a), str(t))
                b_in_exclusive_set = b_in_exclusive_set or fnmatch.fnmatchcase(str(b), str(t))
        return a_in_exclusive_set and b_in_exclusive_set

    def format_current_allocations(self) -> str:
        bufs = []
        for slot_name, per_device_alloc in self.allocations.items():
            bufs.append(f"slot[{slot_name}]:")
            for device_id, alloc in per_device_alloc.items():
                bufs.append(f"  {device_id}: {alloc}")
        return "\n".join(bufs)

    def _get_allocatable(self, dev_alloc: DeviceAlloc) -> Decimal:
        dev_id, current_alloc = dev_alloc
        return self.device_slots[dev_id].amount - current_alloc

    def _sort_by_allocatable(
        self, slot_name: SlotName, device_set: Iterable[AbstractComputeDevice]
    ) -> list[DeviceAlloc]:
        device_ids = {d.device_id for d in device_set}
        return sorted(
            (
                (device_id, alloc)
                for device_id, alloc in self.allocations[slot_name].items()
                if device_id in device_ids
            ),
            key=self._get_allocatable,
            reverse=True,
        )

    @final
    def _get_device_clusters(
        self, affinity_hint: AffinityHint | None, slot_name: SlotName
    ) -> DeviceClusters:
        device_name = DeviceName(slot_name.partition(".")[0])

        if affinity_hint is None:  # for legacy
            legacy_dev_allocs = sorted(
                self.allocations[slot_name].items(),  # k: slot_name, v: per-device alloc
                key=self._get_allocatable,
                reverse=True,
            )
            return DeviceClusters(primary_sets=[legacy_dev_allocs], secondary_set=[])

        # Use the affinity hint to reorder the device sets to prioritize allocation.
        if not affinity_hint.devices:
            # In the first resource slot during allocation,
            # we extract the device clusters based on the logical distances between each pair.
            primary_sets = affinity_hint.affinity_map.get_device_clusters_with_lowest_distance(
                device_name
            )
            secondary_set: Sequence[AbstractComputeDevice] = []
        else:
            # In the subsequent resource slots during allocation,
            # we build the device clusters based on the device sets allocated for the previous resource slot.
            # This logic is particularly important to seamlessly support specific GDS solutions like WEKA,
            # as it requires alignment of CPU cores and GPU devices to have consistent NUMA nodes.
            primary_sets, secondary_set = affinity_hint.affinity_map.get_distance_ordered_neighbors(
                affinity_hint.devices, device_name
            )

        if not primary_sets:
            # In normal conditions, we should have at least one primary set.
            # The errorneous case may happen when:
            # - the device_name is not explicitly set, and
            # - auto-generated device_name differs from the reported resource slot name.
            #   (e.g., "NPUPlusDevice" -> "npuplus" while the slot name is "npu-plus.device")
            # Here, we report this failure explicitly so that we could check the
            # potentially missing explicit device_name in the accelerator plugins.
            detected_device_names = {
                device.device_name for device in affinity_hint.affinity_map.nodes.keys()
            }
            raise ConfigurationError({
                "AbstractAllocMap._get_device_clusters()": (
                    f"No suitable devices found "
                    f"(searched: {device_name}, found: {', '.join(detected_device_names)})"
                )
            })

        # Let it prefer the largest primary set based on the remaining capacity per NUMA node.
        # Note that each primary device set is already included within the same numa node.
        primary_sets = sorted(
            primary_sets,
            key=lambda device_set: sum(
                (self.allocations[slot_name][device.device_id] for device in device_set),
                start=Decimal(0),
            ),
        )

        # Inside each device cluster, let it prefer the devices with most remaining capacity.
        return DeviceClusters(
            primary_sets=[
                self._sort_by_allocatable(slot_name, primary_set) for primary_set in primary_sets
            ],
            secondary_set=self._sort_by_allocatable(slot_name, secondary_set),
        )

    @final
    def get_current_allocations(
        self, affinity_hint: AffinityHint | None, slot_name: SlotName
    ) -> Sequence[DeviceAlloc]:
        clusters = self._get_device_clusters(affinity_hint, slot_name)
        if affinity_hint is None:  # for legacy
            return [*itertools.chain(*clusters.primary_sets)]

        if not affinity_hint.devices:  # first-allocated device
            match affinity_hint.policy:
                case AffinityPolicy.PREFER_SINGLE_NODE:
                    return [*itertools.chain(*clusters.primary_sets)] + [*clusters.secondary_set]
                case AffinityPolicy.INTERLEAVED:
                    return [*more_itertools.interleave_longest(*clusters.primary_sets)] + [
                        *clusters.secondary_set
                    ]
        else:
            return [*more_itertools.interleave_longest(*clusters.primary_sets)] + [
                *clusters.secondary_set
            ]

    @final
    def update_affinity_hint(
        self,
        device_alloc: Mapping[DeviceId, Decimal],
        affinity_hint: AffinityHint | None = None,
    ) -> None:
        if affinity_hint is None:
            return
        hint_for_next_allocation: list[AbstractComputeDevice] = []
        for dev_id, alloc in device_alloc.items():
            if alloc == Decimal(0):
                continue
            for dev in affinity_hint.affinity_map.nodes:
                if dev.device_id == dev_id:
                    hint_for_next_allocation.append(dev)
        affinity_hint.devices = hint_for_next_allocation

    @abstractmethod
    def allocate(
        self,
        slots: Mapping[SlotName, Decimal],
        *,
        affinity_hint: AffinityHint | None = None,
        context_tag: str | None = None,
    ) -> Mapping[SlotName, Mapping[DeviceId, Decimal]]:
        """
        Allocate the given amount of resources.

        For a slot type, there may be multiple different devices which can allocate resources
        in the given slot type.  An implementation of alloc map finds suitable match from the
        remaining capacities of those devices.

        Returns a mapping from each requested slot to the allocations per device.
        """
        pass

    @abstractmethod
    def apply_allocation(
        self,
        existing_alloc: Mapping[SlotName, Mapping[DeviceId, Decimal]],
    ) -> None:
        """
        Apply the given allocation restored from disk or other persistent storages.
        """
        pass

    @abstractmethod
    def free(
        self,
        existing_alloc: Mapping[SlotName, Mapping[DeviceId, Decimal]],
    ) -> None:
        """
        Free the allocated resources using the token returned when the allocation
        occurred.
        """
        pass


class DiscretePropertyAllocMap(AbstractAllocMap):
    """
    An allocation map using discrete property.
    The user must pass a "property function" which returns a desired resource
    property from the device object.

    e.g., 1.0 means 1 device, 2.0 means 2 devices, etc.
    (no fractions allowed)
    """

    def __init__(
        self,
        *args: Any,
        allocation_strategy: AllocationStrategy = AllocationStrategy.EVENLY,
        **kwargs: Any,
    ) -> None:
        self.allocation_strategy = allocation_strategy
        self._allocate_impl = {
            AllocationStrategy.FILL: self._allocate_by_filling,
            AllocationStrategy.EVENLY: self._allocate_evenly,
        }
        super().__init__(*args, **kwargs)

    @override
    def allocate(
        self,
        slots: Mapping[SlotName, Decimal],
        *,
        affinity_hint: AffinityHint | None = None,
        context_tag: str | None = None,
    ) -> Mapping[SlotName, Mapping[DeviceId, Decimal]]:
        # prune zero alloc slots
        requested_slots = {k: v for k, v in slots.items() if v > 0}

        # check exclusive
        for slot_name_a in requested_slots:
            for slot_name_b in requested_slots:
                if self.check_exclusive(slot_name_a, slot_name_b):
                    raise InvalidResourceCombination(
                        f"Slots {slot_name_a} and {slot_name_b} cannot be allocated at the same"
                        " time."
                    )

        # check unique
        for slot_name, alloc in requested_slots.items():
            slot_type = self.slot_types.get(slot_name, SlotTypes.COUNT)
            if slot_type in (SlotTypes.COUNT, SlotTypes.BYTES):
                pass
            elif slot_type == SlotTypes.UNIQUE:
                if alloc != Decimal(1):
                    raise InvalidResourceArgument(
                        f"You may allocate only 1 for the unique-type slot {slot_name}",
                    )

        return self._allocate_impl[self.allocation_strategy](
            requested_slots,
            affinity_hint=affinity_hint,
            context_tag=context_tag,
        )

    def _allocate_by_filling(
        self,
        requested_slots: Mapping[SlotName, Decimal],
        *,
        affinity_hint: AffinityHint | None = None,
        context_tag: str | None = None,
    ) -> Mapping[SlotName, Mapping[DeviceId, Decimal]]:
        allocation: dict[SlotName, SlotAllocation] = {}
        for slot_name, requested_alloc in requested_slots.items():
            slot_allocation: SlotAllocation = {}
            sorted_dev_allocs = self.get_current_allocations(affinity_hint, slot_name)
            if log_alloc_map:
                log.debug(
                    "discrete alloc map allocating",
                    allocation_strategy="fill",
                    slot_name=str(slot_name),
                    requested_alloc=requested_alloc,
                )
                log.debug(
                    "discrete alloc map current allocation",
                    allocation_strategy="fill",
                    current_alloc=str(sorted_dev_allocs),
                )

            total_allocatable = 0
            remaining_alloc = Decimal(requested_alloc).normalize()

            # fill up starting from the most free devices considering affinity hint
            for dev_id, current_alloc in sorted_dev_allocs:
                current_alloc = self.allocations[slot_name][dev_id]
                if slot_name != self.device_slots[dev_id].slot_name:
                    raise ResourceAllocationError(
                        f"Slot name mismatch: expected {slot_name}, "
                        f"got {self.device_slots[dev_id].slot_name} for device {dev_id}."
                    )
                total_allocatable += int(self.device_slots[dev_id].amount - current_alloc)
            if total_allocatable < requested_alloc:
                raise InsufficientResource(
                    "DiscretePropertyAllocMap: insufficient allocatable amount!",
                    context_tag=context_tag,
                    slot_name=slot_name,
                    requested_alloc=requested_alloc,
                    total_allocatable=total_allocatable,
                    allocation=allocation,
                )
            for dev_id, current_alloc in sorted_dev_allocs:
                current_alloc = self.allocations[slot_name][dev_id]
                allocatable = self.device_slots[dev_id].amount - current_alloc
                if allocatable > 0:
                    allocated = Decimal(min(remaining_alloc, allocatable))
                    slot_allocation[dev_id] = allocated
                    self.allocations[slot_name][dev_id] += allocated
                    remaining_alloc -= allocated
                if remaining_alloc == 0:
                    break
            allocation[slot_name] = slot_allocation
            self.update_affinity_hint(slot_allocation, affinity_hint)

        return allocation

    def _allocate_evenly(
        self,
        requested_slots: Mapping[SlotName, Decimal],
        *,
        affinity_hint: AffinityHint | None = None,
        context_tag: str | None = None,
    ) -> Mapping[SlotName, Mapping[DeviceId, Decimal]]:
        allocation: dict[SlotName, SlotAllocation] = {}

        for slot_name, requested_alloc in requested_slots.items():
            new_alloc: MutableMapping[DeviceId, Decimal] = defaultdict(Decimal)
            remaining_alloc = int(Decimal(requested_alloc))
            if log_alloc_map:
                log.debug(
                    "discrete alloc map allocating",
                    allocation_strategy="evenly",
                    slot_name=str(slot_name),
                    requested_alloc=requested_alloc,
                )

            repeats = 0
            while remaining_alloc > 0:
                # prevent infinite loop
                if repeats >= 100:
                    raise ResourceError("too many repeats until allocation")

                # sort the devices by the affinity hint
                sorted_dev_allocs = self.get_current_allocations(affinity_hint, slot_name)
                if log_alloc_map and repeats == 0:
                    log.debug(
                        "discrete alloc map current allocation",
                        allocation_strategy="evenly",
                        current_alloc=str(sorted_dev_allocs),
                    )

                # calculate remaining slots per device
                total_allocatable = int(
                    sum(
                        self.device_slots[dev_id].amount - current_alloc - new_alloc[dev_id]
                        for dev_id, current_alloc in self.allocations[slot_name].items()
                    )
                )
                # if the sum of remaining slot is less than the remaining alloc, fail.
                if total_allocatable < remaining_alloc:
                    raise InsufficientResource(
                        "DiscretePropertyAllocMap: insufficient allocatable amount!",
                        context_tag=context_tag,
                        slot_name=slot_name,
                        requested_alloc=requested_alloc,
                        total_allocatable=total_allocatable,
                        allocation=allocation,
                    )

                # calculate the amount to spread out
                nonzero_devs = [
                    dev_id
                    for dev_id, current_alloc in sorted_dev_allocs
                    if self.device_slots[dev_id].amount - current_alloc - new_alloc[dev_id] > 0
                ]
                if len(nonzero_devs) == 0:
                    raise InsufficientResource(
                        "DiscretePropertyAllocMap: insufficient allocatable candidate devices!",
                        context_tag=context_tag,
                        slot_name=slot_name,
                        requested_alloc=requested_alloc,
                        total_allocatable=total_allocatable,
                        allocation=allocation,
                    )
                initial_diffs = distribute(remaining_alloc, nonzero_devs)
                diffs = {
                    dev_id: min(
                        int(self.device_slots[dev_id].amount - current_alloc - new_alloc[dev_id]),
                        initial_diffs.get(dev_id, 0),
                    )
                    for dev_id, current_alloc in self.allocations[slot_name].items()
                }

                # distribute the remainig alloc to the remaining slots.
                for dev_id, current_alloc in sorted_dev_allocs:
                    diff = diffs[dev_id]
                    new_alloc[dev_id] += diff
                    remaining_alloc -= diff
                    if remaining_alloc == 0:
                        break

                repeats += 1

            for dev_id, allocated in new_alloc.items():
                self.allocations[slot_name][dev_id] += allocated
            allocation[slot_name] = {k: v for k, v in new_alloc.items() if v > 0}
            self.update_affinity_hint(new_alloc, affinity_hint)
            if log_alloc_map:
                log.debug(
                    "discrete alloc map allocated",
                    allocation_strategy="evenly",
                    new_alloc=str(dict(new_alloc)),
                )

        return allocation

    @override
    def apply_allocation(
        self,
        existing_alloc: Mapping[SlotName, Mapping[DeviceId, Decimal]],
    ) -> None:
        for slot_name, per_device_alloc in existing_alloc.items():
            for device_id, alloc in per_device_alloc.items():
                self.allocations[slot_name][device_id] += alloc

    @override
    def free(
        self,
        existing_alloc: Mapping[SlotName, Mapping[DeviceId, Decimal]],
    ) -> None:
        for slot_name, per_device_alloc in existing_alloc.items():
            for device_id, alloc in per_device_alloc.items():
                self.allocations[slot_name][device_id] -= alloc


class FractionAllocMap(AbstractAllocMap):
    def __init__(
        self,
        *args: Any,
        allocation_strategy: AllocationStrategy = AllocationStrategy.EVENLY,
        quantum_size: Decimal = Decimal("0.01"),
        enforce_physical_continuity: bool = True,
        **kwargs: Any,
    ) -> None:
        self.allocation_strategy = allocation_strategy
        self.quantum_size = quantum_size
        self.enforce_physical_continuity = enforce_physical_continuity
        self._allocate_impl = {
            AllocationStrategy.FILL: self._allocate_by_filling,
            AllocationStrategy.EVENLY: self._allocate_evenly,
        }
        super().__init__(*args, **kwargs)
        self.digits = Decimal(10) ** -2  # decimal points that is supported by agent
        self.powers = Decimal(100)  # reciprocal of self.digits

    @override
    def allocate(
        self,
        slots: Mapping[SlotName, Decimal],
        *,
        affinity_hint: AffinityHint | None = None,
        context_tag: str | None = None,
        min_memory: Decimal = Decimal("0.01"),
        allow_resource_fragmentation: bool = True,
    ) -> Mapping[SlotName, Mapping[DeviceId, Decimal]]:
        # prune zero alloc slots
        requested_slots = {k: v for k, v in slots.items() if v > 0}

        # check exclusive
        for slot_name_a in requested_slots:
            for slot_name_b in requested_slots:
                if self.check_exclusive(slot_name_a, slot_name_b):
                    raise InvalidResourceCombination(
                        f"Slots {slot_name_a} and {slot_name_b} cannot be allocated at the same"
                        " time.",
                    )

        calculated_alloc_map = self._allocate_impl[self.allocation_strategy](
            requested_slots,
            affinity_hint=affinity_hint,
            context_tag=context_tag,
            min_memory=min_memory,
            allow_slot_fragmentation=allow_resource_fragmentation,
        )
        actual_alloc_map: dict[SlotName, SlotAllocation] = {}
        for slot_name, alloc in calculated_alloc_map.items():
            actual_alloc: SlotAllocation = {}
            for dev_id, val in alloc.items():
                self.allocations[slot_name][dev_id] = round_down(
                    self.allocations[slot_name][dev_id], self.quantum_size
                )
                actual_alloc[dev_id] = round_down(val, self.quantum_size)
            if sum(actual_alloc.values()) == 0 and requested_slots[slot_name] > 0:
                raise NotMultipleOfQuantum(
                    f"Requested resource amount for {slot_name} is"
                    f" {requested_slots[slot_name]} but actual calculated amount is zero. This"
                    " can happen if user requests resource amount smaller than target device's"
                    " quantum size.",
                )
            actual_alloc_map[slot_name] = actual_alloc

        return actual_alloc_map

    def ensure_slot_not_fragmented(
        self,
        slot_name: SlotName,
        sorted_dev_allocs: Sequence[tuple[DeviceId, Decimal]],
        alloc: Decimal,
        *,
        context_tag: str | None = None,
    ) -> None:
        if len(sorted_dev_allocs) == 0:
            raise FractionalResourceFragmented(
                "FractionAllocMap: no device left for allocation!",
                context_tag=context_tag,
                slot_name=slot_name,
                requested_alloc=alloc,
                dev_allocs=sorted_dev_allocs,
            )

        if alloc <= 0:
            raise InvalidResourceArgument("Allocation amount must be positive.")

        # NOTE: This logic assumes a single node with homogeneous devices (same capacity).
        # Heterogeneous device mixes or multi-node setups require a separate strategy.
        device_capacity = self.device_slots[sorted_dev_allocs[0][0]].amount
        quantum = self.quantum_size
        min_n = math.ceil(alloc / device_capacity)
        total_devices = len(sorted_dev_allocs)

        # Pre-compute free capacity for each device (sorted by free desc).
        dev_free = [
            self.device_slots[dev_id].amount - current_alloc
            for dev_id, current_alloc in sorted_dev_allocs
        ]

        # - Single-device requests (alloc <= capacity): must fit on 1 device, no splitting.
        # - Multi-device requests (alloc > capacity): try N = min_n, min_n+1, ..., total_devices.
        #   For each N, compute per-device share D = round_down(alloc / N, quantum).
        #   Some devices receive D + quantum (to cover the shortfall from rounding).
        #   Accept if enough devices can hold their respective share.
        max_n = min_n if alloc <= device_capacity else total_devices
        for n in range(min_n, max_n + 1):
            per_device_share = round_down(alloc / Decimal(n), quantum)
            shortfall = alloc - per_device_share * n
            extra_devices = math.ceil(shortfall / quantum) if shortfall > 0 else 0
            high_share = per_device_share + quantum
            high_count = 0
            low_count = 0
            for free in dev_free:
                if free >= high_share:
                    high_count += 1
                elif free >= per_device_share:
                    low_count += 1
            if high_count >= extra_devices and (high_count + low_count) >= n:
                return

        raise FractionalResourceFragmented(
            "FractionAllocMap: refusing to create kernel with fractional resource fragmented!",
            context_tag=context_tag,
            slot_name=slot_name,
            requested_alloc=alloc,
            dev_allocs=sorted_dev_allocs,
        )

    def _allocate_by_filling(
        self,
        requested_slots: Mapping[SlotName, Decimal],
        *,
        affinity_hint: AffinityHint | None = None,
        context_tag: str | None = None,
        min_memory: Decimal = Decimal(0.01),
        allow_slot_fragmentation: bool = True,
    ) -> Mapping[SlotName, Mapping[DeviceId, Decimal]]:
        allocation: dict[SlotName, SlotAllocation] = {}
        for slot_name, alloc in requested_slots.items():
            slot_allocation: SlotAllocation = {}

            # fill up starting from the most free devices
            sorted_dev_allocs = self.get_current_allocations(affinity_hint, slot_name)
            if not allow_slot_fragmentation:
                self.ensure_slot_not_fragmented(
                    slot_name,
                    sorted_dev_allocs,
                    alloc,
                    context_tag=context_tag,
                )

            if log_alloc_map:
                log.debug(
                    "fraction alloc map allocating",
                    allocation_strategy="fill",
                    slot_name=str(slot_name),
                    requested_alloc=alloc,
                )
                log.debug(
                    "fraction alloc map current allocation",
                    allocation_strategy="fill",
                    current_alloc=str(sorted_dev_allocs),
                )

            slot_type = self.slot_types.get(slot_name, SlotTypes.COUNT)
            if slot_type in (SlotTypes.COUNT, SlotTypes.BYTES):
                pass
            elif slot_type == SlotTypes.UNIQUE:
                if alloc != Decimal(1):
                    raise InvalidResourceArgument(
                        f"You may allocate only 1 for the unique-type slot {slot_name}",
                    )
            total_allocatable = Decimal(0)
            remaining_alloc = Decimal(alloc).normalize()

            for dev_id, current_alloc in sorted_dev_allocs:
                current_alloc = self.allocations[slot_name][dev_id]
                if slot_name != self.device_slots[dev_id].slot_name:
                    raise ResourceAllocationError(
                        f"Slot name mismatch: expected {slot_name}, "
                        f"got {self.device_slots[dev_id].slot_name} for device {dev_id}."
                    )
                total_allocatable += self.device_slots[dev_id].amount - current_alloc
            if total_allocatable < alloc:
                raise InsufficientResource(
                    "FractionAllocMap: insufficient allocatable amount!",
                    context_tag=context_tag,
                    slot_name=slot_name,
                    requested_alloc=alloc,
                    total_allocatable=total_allocatable,
                    allocation=allocation,
                )
            for dev_id, current_alloc in sorted_dev_allocs:
                current_alloc = self.allocations[slot_name][dev_id]
                allocatable = self.device_slots[dev_id].amount - current_alloc
                if allocatable > 0:
                    allocated = min(remaining_alloc, allocatable)
                    slot_allocation[dev_id] = allocated
                    self.allocations[slot_name][dev_id] += allocated
                    remaining_alloc -= allocated
                if remaining_alloc <= 0:
                    break

            allocation[slot_name] = slot_allocation
            self.update_affinity_hint(slot_allocation, affinity_hint)
        return allocation

    def _measure_evenness(self, allocation: SlotAllocation) -> Decimal:
        # higher value means more even with 0 being the highest value
        alloc_arr = sorted([allocation[dev_id] for dev_id in allocation])
        evenness_score = Decimal(0).quantize(self.digits)
        for idx in range(len(alloc_arr) - 1):
            evenness_score += abs(alloc_arr[idx + 1] - alloc_arr[idx])
        return -evenness_score

    def _measure_fragmentation(
        self,
        allocation: SlotAllocation,
        min_memory: Decimal,
    ) -> int:
        # higher value means more fragmented
        # i.e. the number of unusable resources is higher
        fragmentation_arr = [
            self.device_slots[dev_id].amount - allocation[dev_id] for dev_id in allocation
        ]
        return sum(
            self.digits < v.quantize(self.digits) < min_memory.quantize(self.digits)
            for v in fragmentation_arr
        )

    def _make_alloc_candidate(
        self,
        allocation: SlotAllocation,
        min_memory: Decimal,
        numa_local: int,
    ) -> AllocCandidate:
        return AllocCandidate(
            allocation=allocation,
            evenness=self._measure_evenness(allocation),
            n_devices=len(allocation),
            fragmentation=self._measure_fragmentation(allocation, min_memory),
            numa_local=numa_local,
        )

    def _distribute_evenly(
        self,
        dev_allocs: Sequence[DeviceAlloc],
        remaining_alloc: Decimal,
        allocation: SlotAllocation,
    ) -> None:
        # evenly distributes remaining_alloc across dev_allocs
        n_devices = len(dev_allocs)
        if n_devices == 0:
            return
        dev_allocation = (remaining_alloc / n_devices).quantize(self.digits, rounding=ROUND_DOWN)
        for dev_id, _ in dev_allocs:
            allocation[dev_id] = dev_allocation

        # need to take care of decimals
        remainder = round(remaining_alloc * self.powers - dev_allocation * n_devices * self.powers)
        for idx in range(remainder):
            dev_id, _ = dev_allocs[idx]
            allocation[dev_id] += self.digits

    def _allocate_across_devices(
        self,
        dev_allocs: Sequence[DeviceAlloc],
        remaining_alloc: Decimal,
    ) -> SlotAllocation:
        # allocates remaining_alloc across multiple devices i.e. dev_allocs
        # all devices in dev_allocs are being used
        slot_allocation: SlotAllocation = {}
        # A device that cannot hold an even share takes its whole allocatable amount,
        # and the shortage is redistributed over the remaining devices.
        # Never hand a device more than it can hold, regardless of the input order.
        pending = list(dev_allocs)
        while pending:
            dev_alloc = min(pending, key=self._get_allocatable)
            allocatable = self._get_allocatable(dev_alloc)
            # if the remaining_alloc can be allocated to evenly among remaining devices
            if allocatable >= remaining_alloc / len(pending):
                break
            dev_id = dev_alloc[0]
            slot_allocation[dev_id] = allocatable.quantize(self.digits)
            remaining_alloc -= allocatable
            pending = [pair for pair in pending if pair[0] != dev_id]

        self._distribute_evenly(pending, remaining_alloc, slot_allocation)

        return slot_allocation

    def _sort_usable_devices(
        self, dev_allocs: Sequence[DeviceAlloc], min_memory: Decimal
    ) -> list[DeviceAlloc]:
        """
        Drop the devices whose remaining resource is under min_memory and order the rest
        by the allocatable amount in descending order, which the allocation search requires.
        The incoming order, which reflects the affinity hint, is kept among the devices
        having the same allocatable amount.
        """
        return sorted(
            (pair for pair in dev_allocs if self._get_allocatable(pair) >= min_memory),
            key=self._get_allocatable,
            reverse=True,
        )

    def _fit_in_one_device(
        self, sorted_dev_allocs: Sequence[DeviceAlloc], remaining_alloc: Decimal
    ) -> SlotAllocation | None:
        """
        Allocate remaining_alloc on the single device with the tightest fit,
        or None when no single device can hold it.
        """
        for dev_alloc in sorted_dev_allocs[::-1]:
            if remaining_alloc <= self._get_allocatable(dev_alloc):
                return {dev_alloc[0]: remaining_alloc.quantize(self.digits)}
        return None

    def _search_best_allocation(
        self,
        dev_allocs: Sequence[DeviceAlloc],
        remaining_alloc: Decimal,
        min_memory: Decimal,
        numa_local: int,
    ) -> AllocCandidate | None:
        """
        Find the best way to distribute remaining_alloc across the given device set,
        or None when the device set cannot hold it.
        """
        sorted_dev_allocs = self._sort_usable_devices(dev_allocs, min_memory)
        if not sorted_dev_allocs:
            return None
        total_allocatable = sum(map(self._get_allocatable, sorted_dev_allocs), start=Decimal(0))
        if total_allocatable.quantize(self.digits) < remaining_alloc.quantize(self.digits):
            return None

        # calculate the minimum number of required devices
        n_devices, allocated = 0, Decimal(0)
        for dev_alloc in sorted_dev_allocs:
            n_devices += 1
            allocated += self._get_allocatable(dev_alloc)
            if allocated.quantize(self.digits) >= remaining_alloc.quantize(self.digits):
                break
        # need to check from using minimum number of devices to using all devices
        # evenness must be non-decreasing with the increase of window size
        best_alloc_candidate_arr: list[AllocCandidate] = []
        for n_dev in range(n_devices, len(sorted_dev_allocs) + 1):
            allocatable = sum(
                map(self._get_allocatable, sorted_dev_allocs[:n_dev]),
                start=Decimal(0),
            )
            # choose the best allocation from all possible allocation candidates
            alloc_candidate = self._make_alloc_candidate(
                self._allocate_across_devices(sorted_dev_allocs[:n_dev], remaining_alloc),
                min_memory,
                numa_local,
            )
            max_evenness = alloc_candidate.evenness
            # three criteria to decide allocation are
            # eveness, number of resources used, and amount of fragmentatino
            alloc_candidate_arr = [alloc_candidate]
            for idx in range(1, len(sorted_dev_allocs) - n_dev + 1):
                # update amount of allocatable space
                allocatable -= self._get_allocatable(sorted_dev_allocs[idx - 1])
                allocatable += self._get_allocatable(sorted_dev_allocs[idx + n_dev - 1])
                # break if not enough resource
                if allocatable.quantize(self.digits) < remaining_alloc.quantize(self.digits):
                    break
                alloc_candidate = self._make_alloc_candidate(
                    self._allocate_across_devices(
                        sorted_dev_allocs[idx : idx + n_dev], remaining_alloc
                    ),
                    min_memory,
                    numa_local,
                )
                # evenness gets worse (or same at best) as the allocatable gets smaller
                if alloc_candidate.evenness < max_evenness:
                    break
                alloc_candidate_arr.append(alloc_candidate)
            # since evenness is the same, sort by fragmentation (low is good)
            best_alloc_candidate_arr.append(
                sorted(alloc_candidate_arr, key=lambda candidate: -candidate.n_devices)[-1],
            )
            # there is no need to look at more devices if the desired evenness is achieved
            if max_evenness.quantize(self.digits) == self.digits:
                best_alloc_candidate_arr = best_alloc_candidate_arr[-1:]
                break
        # choose the best allocation with the three criteria
        return sorted(best_alloc_candidate_arr, key=lambda candidate: candidate.rank)[-1]

    def _allocate_evenly(
        self,
        requested_slots: Mapping[SlotName, Decimal],
        *,
        affinity_hint: AffinityHint | None = None,
        context_tag: str | None = None,
        min_memory: Decimal = Decimal(0.01),
        allow_slot_fragmentation: bool = True,
    ) -> Mapping[SlotName, Mapping[DeviceId, Decimal]]:
        min_memory = min_memory.quantize(self.digits)
        allocation: dict[SlotName, SlotAllocation] = {}
        for slot_name, alloc in requested_slots.items():
            remaining_alloc = Decimal(alloc).normalize()
            clusters = self._get_device_clusters(affinity_hint, slot_name)
            sorted_dev_allocs = self.get_current_allocations(affinity_hint, slot_name)
            if not allow_slot_fragmentation:
                self.ensure_slot_not_fragmented(
                    slot_name,
                    sorted_dev_allocs,
                    alloc,
                    context_tag=context_tag,
                )

            if log_alloc_map:
                log.debug(
                    "fraction alloc map allocating",
                    allocation_strategy="evenly",
                    slot_name=str(slot_name),
                    requested_alloc=alloc,
                )
                log.debug(
                    "fraction alloc map current allocation",
                    allocation_strategy="evenly",
                    current_alloc=str(sorted_dev_allocs),
                )

            usable_dev_allocs = self._sort_usable_devices(sorted_dev_allocs, min_memory)
            slot_allocation = self._fit_in_one_device(usable_dev_allocs, remaining_alloc)
            if slot_allocation is None:
                # The allocation has to span devices.  Prefer the one confined to a single
                # device cluster (NUMA node), and let it span the clusters only when that is
                # the better packing.  The numa_local rank also keeps the preference order
                # between the clusters.
                n_clusters = len(clusters.primary_sets)
                alloc_candidates = [
                    candidate
                    for candidate in (
                        *(
                            self._search_best_allocation(
                                primary_set, remaining_alloc, min_memory, n_clusters - idx
                            )
                            for idx, primary_set in enumerate(clusters.primary_sets)
                        ),
                        self._search_best_allocation(
                            usable_dev_allocs, remaining_alloc, min_memory, 0
                        ),
                    )
                    if candidate is not None
                ]
                if not alloc_candidates:
                    total_allocatable = sum(
                        map(self._get_allocatable, usable_dev_allocs), start=Decimal(0)
                    )
                    raise InsufficientResource(
                        "FractionAllocMap: insufficient allocatable amount!",
                        context_tag=context_tag,
                        slot_name=slot_name,
                        requested_alloc=alloc,
                        total_allocatable=total_allocatable,
                        allocation=allocation,
                    )
                # choose the best allocation, breaking the tie with the NUMA locality
                slot_allocation = max(
                    alloc_candidates, key=lambda candidate: candidate.rank
                ).allocation

            allocation[slot_name] = slot_allocation
            for dev_id, value in slot_allocation.items():
                self.allocations[slot_name][dev_id] += value
            self.update_affinity_hint(slot_allocation, affinity_hint)
        return allocation

    @override
    def apply_allocation(
        self,
        existing_alloc: Mapping[SlotName, Mapping[DeviceId, Decimal]],
    ) -> None:
        for slot_name, per_device_alloc in existing_alloc.items():
            for device_id, alloc in per_device_alloc.items():
                self.allocations[slot_name][device_id] += alloc

    @override
    def free(
        self,
        existing_alloc: Mapping[SlotName, Mapping[DeviceId, Decimal]],
    ) -> None:
        for slot_name, per_device_alloc in existing_alloc.items():
            for device_id, alloc in per_device_alloc.items():
                self.allocations[slot_name][device_id] -= alloc
