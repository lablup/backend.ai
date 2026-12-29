from __future__ import annotations

from collections.abc import Mapping
from typing import Any
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.configs.loader import AbstractConfigLoader, LoaderChain
from ai.backend.common.etcd import AsyncEtcd
from ai.backend.manager.config.loader.legacy_etcd_loader import LegacyEtcdLoader


def _etcd_with(values: Mapping[str, Any]) -> AsyncEtcd:
    etcd = MagicMock(spec=AsyncEtcd)
    etcd.get_prefix = AsyncMock(return_value=values)
    return etcd


def _static_loader(values: Mapping[str, Any]) -> AbstractConfigLoader:
    loader = MagicMock(spec=AbstractConfigLoader)
    loader.load = AsyncMock(return_value=values)
    return loader


class TestLegacyEtcdLoader:
    @pytest.mark.parametrize(
        ("etcd_config", "expected"),
        [
            pytest.param(
                {"redis": {"addr": "127.0.0.1:6379"}, "system": {"timezone": "UTC"}},
                {"system": {"timezone": "UTC"}},
                id="redis",
            ),
            pytest.param(
                {"system": {"timezone": "UTC"}},
                {"system": {"timezone": "UTC"}},
                id="no-redis",
            ),
        ],
    )
    async def test_ignores_redis(
        self, etcd_config: Mapping[str, Any], expected: Mapping[str, Any]
    ) -> None:
        loaded = await LegacyEtcdLoader(_etcd_with(etcd_config)).load()

        assert loaded == expected

    async def test_local_redis_survives_merge(self) -> None:
        local = _static_loader({"redis": {"addr": "10.0.0.1:6379", "password": "local"}})
        etcd = _etcd_with({"redis": {"addr": "10.0.0.2:6379", "password": "remote"}})

        loaded = await LoaderChain([local, LegacyEtcdLoader(etcd)]).load()

        assert loaded["redis"] == {"addr": "10.0.0.1:6379", "password": "local"}


class TestSftpResourceGroups:
    key = "volumes/proxies/local/sftp_scaling_groups"

    @pytest.fixture
    def store(self) -> dict[str, str]:
        return {}

    @pytest.fixture
    def etcd(self, store: dict[str, str]) -> MagicMock:
        async def get(key: str, **_: Any) -> str | None:
            return store.get(key)

        async def replace(key: str, initial_val: str, new_val: str, **_: Any) -> bool:
            if store.get(key) != initial_val:
                return False
            store[key] = new_val
            return True

        async def delete_if_value(key: str, expected: str, **_: Any) -> bool:
            if store.get(key) != expected:
                return False
            del store[key]
            return True

        etcd = MagicMock(spec=AsyncEtcd)
        etcd.get = AsyncMock(side_effect=get)
        etcd.replace = AsyncMock(side_effect=replace)
        etcd.delete_if_value = AsyncMock(side_effect=delete_if_value)
        return etcd

    @pytest.fixture
    def loader(self, etcd: MagicMock) -> LegacyEtcdLoader:
        return LegacyEtcdLoader(etcd)

    async def test_get_returns_the_names_of_the_proxy(
        self, loader: LegacyEtcdLoader, store: dict[str, str]
    ) -> None:
        store[self.key] = "rg-a,rg-b"

        assert await loader.get_sftp_resource_groups("local") == ["rg-a", "rg-b"]

    async def test_get_returns_empty_list_when_the_key_is_unset(
        self, loader: LegacyEtcdLoader
    ) -> None:
        assert await loader.get_sftp_resource_groups("local") == []

    async def test_remove_keeps_the_other_names(
        self, loader: LegacyEtcdLoader, store: dict[str, str]
    ) -> None:
        store[self.key] = "rg-a,rg-b,rg-c"

        await loader.remove_sftp_resource_group("rg-b", ["local"])

        assert store[self.key] == "rg-a,rg-c"

    async def test_remove_deletes_the_key_when_the_last_name_goes(
        self, loader: LegacyEtcdLoader, store: dict[str, str]
    ) -> None:
        store[self.key] = "rg-a"

        await loader.remove_sftp_resource_group("rg-a", ["local"])

        assert self.key not in store

    async def test_remove_leaves_a_proxy_that_does_not_list_the_name(
        self, loader: LegacyEtcdLoader, store: dict[str, str]
    ) -> None:
        store[self.key] = "rg-a"
        store["volumes/proxies/nas/sftp_scaling_groups"] = "rg-a,rg-b"

        await loader.remove_sftp_resource_group("rg-b", ["local", "nas", "unset"])

        assert store == {
            self.key: "rg-a",
            "volumes/proxies/nas/sftp_scaling_groups": "rg-a",
        }

    async def test_remove_reads_again_when_another_writer_got_in_first(
        self, loader: LegacyEtcdLoader, etcd: MagicMock, store: dict[str, str]
    ) -> None:
        store[self.key] = "rg-a,rg-b"
        replace = etcd.replace.side_effect

        async def replace_after_conflict(*args: Any, **kwargs: Any) -> bool:
            store[self.key] = "rg-a,rg-b,rg-c"
            etcd.replace.side_effect = replace
            return False

        etcd.replace.side_effect = replace_after_conflict

        await loader.remove_sftp_resource_group("rg-b", ["local"])

        assert store[self.key] == "rg-a,rg-c"

    async def test_remove_keeps_a_name_added_before_the_last_name_goes(
        self, loader: LegacyEtcdLoader, etcd: MagicMock, store: dict[str, str]
    ) -> None:
        store[self.key] = "rg-a"
        delete_if_value = etcd.delete_if_value.side_effect

        async def delete_after_conflict(*args: Any, **kwargs: Any) -> bool:
            store[self.key] = "rg-a,rg-b"
            etcd.delete_if_value.side_effect = delete_if_value
            return False

        etcd.delete_if_value.side_effect = delete_after_conflict

        await loader.remove_sftp_resource_group("rg-a", ["local"])

        assert store[self.key] == "rg-b"
