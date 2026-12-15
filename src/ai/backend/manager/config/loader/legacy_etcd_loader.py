from __future__ import annotations

import logging
import urllib
import urllib.parse
from collections.abc import AsyncGenerator, Iterable, Mapping, Sequence
from contextvars import ContextVar
from typing import Any, cast, override

import aiotools
import yarl

from ai.backend.common.configs.loader.types import AbstractConfigLoader
from ai.backend.common.etcd import AsyncEtcd, ConfigScopes, Event, GetPrefixValue
from ai.backend.common.identity import get_instance_id
from ai.backend.common.types import QueueSentinel, SlotName, SlotTypes, current_resource_slots
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.data.manager_status.types import ManagerStatus
from ai.backend.manager.defs import INTRINSIC_SLOTS
from ai.backend.manager.errors.common import ServerMisconfiguredError

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

current_vfolder_types: ContextVar[list[str]] = ContextVar("current_vfolder_types")

type NestedStrKeyedDict = dict[str, Any | NestedStrKeyedDict]


class LegacyEtcdLoader(AbstractConfigLoader):
    """
    A configuration loader from an AsyncEtcd instance.

    The responsibility to keep the etcd client's lifecycle longer than the loader
    is on the user of this class.
    """

    _etcd: AsyncEtcd
    _config_prefix: str = "config"

    def __init__(self, etcd: AsyncEtcd, config_prefix: str | None = None) -> None:
        super().__init__()
        self._etcd = etcd
        if config_prefix:
            self._config_prefix = config_prefix

    @override
    async def load(self) -> Mapping[str, Any]:
        config = dict(await self._etcd.get_prefix(self._config_prefix))
        # The Redis config is read only from manager.toml.
        if config.pop("redis", None) is not None:
            log.warning("config keys in etcd are ignored", config_keys="redis")
        return config

    @override
    def __hash__(self) -> int:
        # When used as a key in dicts, we don't care our contents.
        # Just treat it like an opaque object.
        return hash(id(self))

    @classmethod
    def flatten(cls, key_prefix: str, inner_dict: NestedStrKeyedDict) -> dict[str, str]:
        flattened_dict: dict[str, str] = {}
        for k, v in inner_dict.items():
            if k == "":
                flattened_key = key_prefix
            else:
                flattened_key = key_prefix + "/" + urllib.parse.quote(k, safe="")
            match v:
                case Mapping():
                    flattened_dict.update(cls.flatten(flattened_key, cast(NestedStrKeyedDict, v)))
                case str():
                    flattened_dict[flattened_key] = v
                case int() | float() | yarl.URL():
                    flattened_dict[flattened_key] = str(v)
                case _:
                    raise ValueError(
                        f"The value {v!r} must be serialized before storing to the etcd"
                    )
        return flattened_dict

    async def get_raw(self, key: str, allow_null: bool = True) -> str | None:
        value = await self._etcd.get(key)
        if not allow_null and value is None:
            raise ServerMisconfiguredError("A required etcd config is missing.", key)
        return value

    async def register_myself(self) -> None:
        instance_id = await get_instance_id()
        manager_info = {
            f"nodes/manager/{instance_id}": "up",
        }
        await self._etcd.put_dict(manager_info)

    async def deregister_myself(self) -> None:
        instance_id = await get_instance_id()
        await self._etcd.delete_prefix(f"nodes/manager/{instance_id}")

    async def update_resource_slots(
        self,
        slot_key_and_units: Mapping[SlotName, SlotTypes],
    ) -> None:
        updates = {}
        known_slots = await self.get_resource_slots()
        for k, v in slot_key_and_units.items():
            if k not in known_slots or v != known_slots[k]:
                updates[f"config/resource_slots/{k}"] = v.value
        if updates:
            await self._etcd.put_dict(updates)

    async def update_manager_status(self, status: ManagerStatus) -> None:
        await self._etcd.put("manager/status", status.value)
        self.get_manager_status.cache_clear()

    @aiotools.lru_cache(maxsize=1, expire_after=2.0)
    async def _get_resource_slots(self) -> Mapping[SlotName, SlotTypes]:
        raw_data = await self._etcd.get_prefix_dict("config/resource_slots")
        return {SlotName(k): SlotTypes(str(v)) for k, v in raw_data.items()}

    async def get_resource_slots(self) -> Mapping[SlotName, SlotTypes]:
        """
        Returns the system-wide known resource slots and their units.
        """
        try:
            ret = current_resource_slots.get()
        except LookupError:
            configured_slots = await self._get_resource_slots()
            ret = {**INTRINSIC_SLOTS, **configured_slots}
            current_resource_slots.set(ret)
        return ret

    @aiotools.lru_cache(maxsize=1, expire_after=2.0)
    async def _get_vfolder_types(self) -> GetPrefixValue:
        return await self._etcd.get_prefix("volumes/_types")

    async def get_vfolder_types(self) -> Sequence[str]:
        """
        Returns the vfolder types currently set. One of "user" and/or "group".
        If none is specified, "user" type is implicitly assumed.
        """
        try:
            ret = current_vfolder_types.get()
        except LookupError:
            vf_types = await self._get_vfolder_types()
            ret = list(vf_types.keys())
            current_vfolder_types.set(ret)
        return ret

    @staticmethod
    def _sftp_resource_groups_key(proxy_name: str) -> str:
        return f"volumes/proxies/{proxy_name}/sftp_scaling_groups"

    async def get_sftp_resource_groups(self, proxy_name: str) -> list[str]:
        """Returns the resource groups the storage proxy serves SFTP sessions for."""
        value = await self._etcd.get(
            self._sftp_resource_groups_key(proxy_name), scope=ConfigScopes.GLOBAL
        )
        return value.split(",") if value else []

    async def remove_sftp_resource_group(
        self, resource_group_name: str, proxy_names: Iterable[str]
    ) -> None:
        """Drops the name from each storage proxy's SFTP resource groups.

        Replaces or deletes against the value just read, and reads again
        when another writer got in first.
        """
        for proxy_name in proxy_names:
            key = self._sftp_resource_groups_key(proxy_name)
            while True:
                value = await self._etcd.get(key, scope=ConfigScopes.GLOBAL)
                names = value.split(",") if value else []
                if value is None or resource_group_name not in names:
                    break
                remaining = [name for name in names if name != resource_group_name]
                if remaining:
                    written = await self._etcd.replace(key, value, ",".join(remaining))
                else:
                    written = await self._etcd.delete_if_value(key, value)
                if written:
                    break

    @aiotools.lru_cache(maxsize=1, expire_after=5.0)
    async def get_manager_nodes_info(self) -> GetPrefixValue:
        return await self._etcd.get_prefix_dict("nodes/manager")

    @aiotools.lru_cache(maxsize=1, expire_after=2.0)
    async def get_manager_status(self) -> ManagerStatus:
        status = await self._etcd.get("manager/status")
        if status is None:
            return ManagerStatus.TERMINATED
        return ManagerStatus(status)

    async def watch_manager_status(self) -> AsyncGenerator[QueueSentinel | Event]:
        async with aiotools.aclosing(self._etcd.watch("manager/status")) as agen:
            async for ev in agen:
                yield ev

    # TODO: refactor using contextvars in Python 3.7 so that the result is cached
    #       in a per-request basis.
    @aiotools.lru_cache(maxsize=1, expire_after=2.0)
    async def get_allowed_origins(self) -> str | None:
        return await self._etcd.get("config/api/allow-origins")


class LegacyEtcdVolumesLoader(AbstractConfigLoader):
    _etcd: AsyncEtcd
    _config_prefix: str = "volumes"

    def __init__(self, etcd: AsyncEtcd) -> None:
        super().__init__()
        self._etcd = etcd

    @override
    async def load(self) -> Mapping[str, Any]:
        raw_cfg = await self._etcd.get_prefix(self._config_prefix)
        return {"volumes": raw_cfg}
