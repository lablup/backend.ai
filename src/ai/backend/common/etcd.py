"""
An asynchronous client wrapper for etcd v3 API.

It uses the etcd3 library using a thread pool executor.
We plan to migrate to aioetcd3 library but it requires more work to get maturity.
Fortunately, etcd3's watchers are not blocking because they are implemented
using callbacks in separate threads.
"""

from __future__ import annotations

import asyncio
import contextlib
import enum
import functools
import logging
from abc import ABC, abstractmethod
from collections import ChainMap, namedtuple
from collections.abc import (
    AsyncGenerator,
    Awaitable,
    Callable,
    Iterable,
    Mapping,
    MutableMapping,
    Sequence,
)
from types import TracebackType
from typing import (
    Any,
    ParamSpec,
    Self,
    TypeVar,
    cast,
    override,
)
from urllib.parse import quote as _quote
from urllib.parse import unquote

import trafaret as t
from etcd_client import (
    Client as EtcdClient,
)
from etcd_client import (
    ClientError as EtcdClientError,
)
from etcd_client import (
    Communicator as EtcdCommunicator,
)
from etcd_client import (
    Compare,
    CompareOp,
    CondVar,
    ConnectOptions,
    GRPCStatusCode,
    GRPCStatusError,
    TlsOptions,
    TxnOp,
    Watch,
)
from etcd_client import (
    Txn as EtcdTransactionAction,
)

from ai.backend.common.data.config.types import EtcdConfigData, EtcdTLSConfigData
from ai.backend.common.exception import InvalidConfigError
from ai.backend.logging.structured import StructuredLogger

from .types import HostPortPair, QueueSentinel

__all__ = (
    "AsyncEtcd",
    "quote",
    "unquote",
)

Event = namedtuple("Event", "key event value")

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

# An endpoint that refuses connections stays in the client's balancer, so a request that failed
# with a connect error can reach it again. The request never reached a server, so resend it longer.
_CONNECT_ERROR_MESSAGE = "tcp connect error"
_CONNECT_ERROR_RETRIES = 10
_MAX_BACKOFF_DOUBLINGS = 3


class ConfigScopes(enum.Enum):
    MERGED = 0
    GLOBAL = 1
    SGROUP = 2
    NODE = 3


quote = functools.partial(_quote, safe="")


def make_dict_from_pairs(
    key_prefix: str, pairs: Iterable[tuple[str, str]], path_sep: str = "/"
) -> dict[str, Any]:
    result: dict[str, Any] = {}
    len_prefix = len(key_prefix)
    if isinstance(pairs, dict):
        iterator: Iterable[tuple[str, str]] = pairs.items()  # ty: ignore[invalid-assignment]
    else:
        iterator = pairs
    for k, v in iterator:
        if not k.startswith(key_prefix):
            continue
        subkey = k[len_prefix:]
        if subkey.startswith(path_sep):
            subkey = subkey[1:]
        path_components = subkey.split("/")
        parent = result
        for p in path_components[:-1]:
            p = unquote(p)
            if p not in parent:
                parent[p] = {}
            if p in parent and not isinstance(parent[p], dict):
                root = parent[p]
                parent[p] = {"": root}
            parent = parent[p]
        parent[unquote(path_components[-1])] = v
    return result


def _slash(v: str) -> str:
    return v.rstrip("/") + "/" if len(v) > 0 else ""


def _flatten_nested_dict(
    key_prefix: str,
    dict_obj: NestedStrKeyedMapping,
    out: dict[str, str] | None = None,
) -> dict[str, str]:
    """Flatten a nested dict into ``{slash-joined quoted key: value}`` pairs.

    An empty-string key maps to the parent prefix itself (value-at-prefix).
    """
    if out is None:
        out = {}
    for k, v in dict_obj.items():
        flattened_key = key_prefix if k == "" else key_prefix + "/" + quote(k)
        if isinstance(v, Mapping):
            _flatten_nested_dict(flattened_key, v, out)
        else:
            out[flattened_key] = v
    return out


P = ParamSpec("P")
R = TypeVar("R")

type GetPrefixValue = "Mapping[str, GetPrefixValue | str | None]"
type NestedStrKeyedMapping = "Mapping[str, str | NestedStrKeyedMapping]"
type NestedStrKeyedDict = "dict[str, str | NestedStrKeyedDict]"


class AbstractKVStore(ABC):
    """
    Abstract interface for Key-Value Store (KVS) operations
    Defines the basic operations that a KVS should support
    """

    @abstractmethod
    async def put(
        self,
        key: str,
        val: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        pass

    @abstractmethod
    async def put_prefix(
        self,
        key: str,
        dict_obj: NestedStrKeyedMapping,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        pass

    @abstractmethod
    async def put_dict(
        self,
        flattened_dict_obj: Mapping[str, str],
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        pass

    @abstractmethod
    async def get(
        self,
        key: str,
        *,
        scope: ConfigScopes = ConfigScopes.MERGED,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> str | None:
        pass

    @abstractmethod
    async def get_prefix(
        self,
        key_prefix: str,
        *,
        scope: ConfigScopes = ConfigScopes.MERGED,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> GetPrefixValue:
        pass

    @abstractmethod
    async def replace(
        self,
        key: str,
        initial_val: str,
        new_val: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> bool:
        pass

    @abstractmethod
    async def put_if_absent(
        self,
        key: str,
        val: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> bool:
        pass

    @abstractmethod
    async def compare_and_put(
        self,
        key: str,
        val: str,
        *,
        expected: str | None,
        guards: Mapping[str, str | None],
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> bool:
        pass

    @abstractmethod
    async def compare_and_delete(
        self,
        key: str,
        expected: str,
        *,
        guards: Mapping[str, str | None],
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> bool:
        pass

    @abstractmethod
    async def compare_and_replace_prefixes(
        self,
        replacements: Mapping[str, NestedStrKeyedMapping],
        *,
        guards: Mapping[str, str | None],
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> bool:
        pass

    @abstractmethod
    async def delete_if_value(
        self,
        key: str,
        expected: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> bool:
        pass

    @abstractmethod
    async def delete(
        self,
        key: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        pass

    @abstractmethod
    async def delete_multi(
        self,
        keys: Iterable[str],
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        pass

    @abstractmethod
    async def delete_prefix(
        self,
        key_prefix: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        pass

    @abstractmethod
    def watch(
        self,
        key: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
        once: bool = False,
        ready_event: CondVar | None = None,
        cleanup_event: CondVar | None = None,
        wait_timeout: float | None = None,
    ) -> AsyncGenerator[QueueSentinel | Event]:
        pass

    @abstractmethod
    def watch_prefix(
        self,
        key_prefix: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
        once: bool = False,
        ready_event: CondVar | None = None,
        cleanup_event: CondVar | None = None,
        wait_timeout: float | None = None,
    ) -> AsyncGenerator[QueueSentinel | Event]:
        pass


class AsyncEtcd(AbstractKVStore):
    etcd: EtcdClient
    _connect_options: ConnectOptions | None
    _request_options: ConnectOptions
    _connection: EtcdClient | None
    _communicator: EtcdCommunicator | None
    request_deadline: float

    def __init__(
        self,
        addrs: HostPortPair | Sequence[HostPortPair],
        namespace: str,
        scope_prefix_map: Mapping[ConfigScopes, str],
        *,
        credentials: dict[str, str] | None = None,
        tls: EtcdTLSConfigData | None = None,
        encoding: str = "utf-8",
        watch_reconnect_intvl: float = 0.5,
        watch_reconnect_max_intvl: float = 30.0,
        request_timeout: float = 5.0,
        request_retries: int = 3,
        request_retry_intvl: float = 0.05,
        request_deadline: float = 30.0,
        keep_alive_interval: float = 5.0,
        keep_alive_timeout: float = 3.0,
    ) -> None:
        self.scope_prefix_map = t.Dict({
            t.Key(ConfigScopes.GLOBAL): t.String(allow_blank=True),
            t.Key(ConfigScopes.SGROUP, optional=True): t.String,
            t.Key(ConfigScopes.NODE, optional=True): t.String,
        }).check(scope_prefix_map)

        if credentials is not None:
            self._connect_options = (
                ConnectOptions()
                .with_user(credentials["user"], credentials["password"])
                .with_auto_token_refresh(True)
            )
        else:
            self._connect_options = None
        scheme = "http"
        if tls is not None and tls.enabled:
            scheme = "https"
            tls_options = self._tls_options_from_cert_files(tls)
            connect_options = self._connect_options or ConnectOptions()
            self._connect_options = connect_options.with_tls(tls_options)
        self._request_options = (
            (self._connect_options or ConnectOptions())
            .with_timeout(request_timeout)
            .with_keep_alive(keep_alive_interval, keep_alive_timeout)
            .with_keep_alive_while_idle(False)
        )
        self._connection = None
        self._communicator = None

        self.ns = namespace
        if isinstance(addrs, HostPortPair):
            # Make it plural.
            addrs = [addrs]
        log.debug(
            "etcd cluster configured",
            etcd_addrs=", ".join(str(addr) for addr in addrs),
            namespace=namespace,
        )
        self.encoding = encoding
        self.watch_reconnect_intvl = watch_reconnect_intvl
        self.watch_reconnect_max_intvl = watch_reconnect_max_intvl
        self.request_retries = request_retries
        self.request_retry_intvl = request_retry_intvl
        self.request_deadline = request_deadline
        self.etcd = EtcdClient(
            [f"{scheme}://{addr.host}:{addr.port}" for addr in addrs],
            connect_options=self._connect_options,
        )

    @staticmethod
    def _tls_options_from_cert_files(tls: EtcdTLSConfigData) -> TlsOptions:
        tls_options = TlsOptions()
        if tls.ca_cert is not None:
            ca_cert_pem = tls.ca_cert.read_bytes()
            tls_options = tls_options.with_ca_certificate(ca_cert_pem)
        if tls.handshake_timeout is not None:
            tls_options = tls_options.with_handshake_timeout(tls.handshake_timeout)
        if tls.client_cert is None or tls.client_key is None:
            return tls_options
        client_cert_pem = tls.client_cert.read_bytes()
        client_key_pem = tls.client_key.read_bytes()
        return tls_options.with_identity(client_cert_pem, client_key_pem)

    def _should_rewatch(self, e: GRPCStatusError) -> bool:
        """A watch stream cut by a lost connection ends with ``UNAVAILABLE`` or ``UNKNOWN``."""
        return e.args[0]["code"] in (GRPCStatusCode.Unavailable, GRPCStatusCode.Unknown)

    def _calc_watch_reconnect_delay(self, attempt: int) -> float:
        """Calculate exponential backoff delay for watch reconnection.

        Args:
            attempt: 1-indexed retry count.

        Returns:
            Delay in seconds, capped at ``watch_reconnect_max_intvl``.
        """
        delay = self.watch_reconnect_intvl * (2 ** (attempt - 1))
        return min(delay, self.watch_reconnect_max_intvl)

    @classmethod
    def create_from_config(
        cls,
        etcd_config: EtcdConfigData,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> Self:
        if not etcd_config.user or not etcd_config.password:
            raise InvalidConfigError("etcd user and password are required")
        return cls(
            [addr.to_legacy() for addr in etcd_config.addrs],
            etcd_config.namespace,
            scope_prefix_map or {ConfigScopes.GLOBAL: ""},
            credentials={"user": etcd_config.user, "password": etcd_config.password},
            tls=etcd_config.tls,
            keep_alive_interval=etcd_config.keep_alive_interval,
            keep_alive_timeout=etcd_config.keep_alive_timeout,
        )

    async def open(self) -> None:
        self._connection = self.etcd.connect(self._request_options)
        self._communicator = await self._connection.__aenter__()

    async def close(self) -> None:
        await self.__aexit__(None, None, None)

    async def __aenter__(self) -> Self:
        await self.open()
        return self

    async def __aexit__(
        self,
        exc_type: type[BaseException] | None,
        exc_val: BaseException | None,
        exc_tb: TracebackType | None,
    ) -> bool | None:
        connection = self._connection
        if connection is None:
            return None
        self._connection = None
        self._communicator = None
        return cast(bool | None, await connection.__aexit__(exc_type, exc_val, exc_tb))

    @contextlib.asynccontextmanager
    async def _connect(self) -> AsyncGenerator[EtcdCommunicator]:
        """The connection opened by :meth:`open`, or a new one per call when not opened."""
        if self._communicator is not None:
            yield self._communicator
            return
        async with self.etcd.connect(self._request_options) as communicator:
            yield communicator

    def _should_retry(self, e: GRPCStatusError, *, conditional: bool, read: bool) -> bool:
        """A read is also retried on timeout. A conditional txn is retried only when it failed
        before reaching a server."""
        err_detail = e.args[0]
        if (
            read
            and err_detail["code"] == GRPCStatusCode.Cancelled
            and err_detail.get("message") == "Timeout expired"
        ):
            return True
        if err_detail["code"] != GRPCStatusCode.Unavailable:
            return False
        return not conditional or err_detail.get("message") == _CONNECT_ERROR_MESSAGE

    def _retry_limit(self, e: GRPCStatusError) -> int:
        if e.args[0].get("message") == _CONNECT_ERROR_MESSAGE:
            return max(self.request_retries, _CONNECT_ERROR_RETRIES)
        return self.request_retries

    def _retry_delay(self, attempt: int) -> float:
        return self.request_retry_intvl * (1 << min(attempt - 1, _MAX_BACKOFF_DOUBLINGS))

    async def _request(
        self,
        request: Callable[[EtcdCommunicator], Awaitable[R]],
        *,
        conditional: bool = False,
        read: bool = False,
    ) -> R:
        """Run ``request``, resending it up to ``request_retries`` times as ``_should_retry`` allows.

        Set ``conditional`` for a txn whose result changes once applied, ``read`` for a read."""
        attempt = 0
        while True:
            try:
                # A request on a lost channel can stay pending past ``request_timeout``;
                # the deadline bounds one attempt, connecting included.
                async with asyncio.timeout(self.request_deadline):
                    async with self._connect() as communicator:
                        return await request(communicator)
            except TimeoutError as e:
                if attempt >= self.request_retries or not read:
                    # A ClientError like any other etcd failure, so that callers handle it too.
                    raise EtcdClientError(
                        f"etcd request passed its deadline of {self.request_deadline}s"
                    ) from e
                attempt += 1
                log.warning("etcd request passed its deadline, retrying", retry_count=attempt)
                continue
            except GRPCStatusError as e:
                if attempt >= self._retry_limit(e) or not self._should_retry(
                    e, conditional=conditional, read=read
                ):
                    raise
                attempt += 1
                log.debug("etcd request failed, retrying", retry_count=attempt)
                await asyncio.sleep(self._retry_delay(attempt))

    async def ping(self) -> None:
        """
        Ping the etcd server to check if the connection is alive.

        Raises:
            Exception: If the ping fails or connection is not available
        """
        # Attempt a simple get operation to test the connection
        # Even if the key doesn't exist, a successful query means the connection works
        # Connection errors will raise exceptions
        await self.get("_")

    def _mangle_key(self, k: str) -> str:
        k = k.removeprefix("/")
        return f"/sorna/{self.ns}/{k}"

    def _demangle_key(self, k: bytes | str) -> str:
        if isinstance(k, bytes):
            k = k.decode(self.encoding)
        prefix = f"/sorna/{self.ns}/"
        return k.removeprefix(prefix)

    def _merge_scope_prefix_map(
        self,
        override: Mapping[ConfigScopes, str] | None = None,
    ) -> Mapping[ConfigScopes, str]:
        """
        This stub ensures immutable usage of the ChainMap because ChainMap does *not*
        have the immutable version in typeshed.
        (ref: https://github.com/python/typeshed/issues/6042)
        """
        return ChainMap(
            cast(MutableMapping[ConfigScopes, str], override) or {}, self.scope_prefix_map
        )

    @override
    async def put(
        self,
        key: str,
        val: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        """
        Put a single key-value pair to the etcd.

        :param key: The key. This must be quoted by the caller as needed.
        :param val: The value.
        :param scope: The config scope for putting the values.
        :param scope_prefix_map: The scope map used to mangle the prefix for the config scope.
        :return:
        """
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        mangled_key = self._mangle_key(f"{_slash(scope_prefix)}{key}")
        await self._request(
            lambda communicator: communicator.put(
                mangled_key.encode(self.encoding), str(val).encode(self.encoding)
            )
        )

    @override
    async def put_prefix(
        self,
        key: str,
        dict_obj: NestedStrKeyedMapping,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        """
        Put a nested dict object under the given key prefix.
        All keys in the dict object are automatically quoted to avoid conflicts with the path separator.

        :param key: Prefix to put the given data. This must be quoted by the caller as needed.
        :param dict_obj: Nested dictionary representing the data.
        :param scope: The config scope for putting the values.
        :param scope_prefix_map: The scope map used to mangle the prefix for the config scope.
        :return:
        """
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        flattened_dict = _flatten_nested_dict(key, dict_obj)

        actions = []
        for k, v in flattened_dict.items():
            actions.append(
                TxnOp.put(
                    self._mangle_key(f"{_slash(scope_prefix)}{k}").encode(self.encoding),
                    str(v).encode(self.encoding),
                )
            )

        await self._request(
            lambda communicator: communicator.txn(
                EtcdTransactionAction().and_then(actions).or_else([])
            )
        )

    @override
    async def put_dict(
        self,
        flattened_dict_obj: Mapping[str, str],
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        """
        Put a flattened key-value pairs into the etcd.
        Since the given dict must be a flattened one, its keys must be quoted as needed by the caller.
        For new codes, ``put_prefix()`` is recommended.

        :param flattened_dict_obj: Flattened key-value pairs to put.
        :param scope: The config scope for putting the values.
        :param scope_prefix_map: The scope map used to mangle the prefix for the config scope.
        :return:
        """
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]

        actions = []
        for k, v in flattened_dict_obj.items():
            actions.append(
                TxnOp.put(
                    self._mangle_key(f"{_slash(scope_prefix)}{k}").encode(self.encoding),
                    str(v).encode(self.encoding),
                )
            )

        await self._request(
            lambda communicator: communicator.txn(
                EtcdTransactionAction().and_then(actions).or_else([])
            )
        )

    async def atomic_replace_prefixes(
        self,
        replacements: Mapping[str, NestedStrKeyedMapping],
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        """Replace each subtree under the given prefixes in a single etcd transaction.

        For every ``(prefix, dict_obj)`` pair the subtree rooted at ``prefix`` is
        replaced by the flattened ``dict_obj``: keys present under the prefix but
        absent from the new contents are deleted, and every new key is put. The
        current-key reads and the delete/put operations are committed as one
        transaction so watchers (e.g. Traefik) never observe a partially-applied
        state where a router's backing service has briefly vanished.

        An empty ``dict_obj`` removes the whole subtree under its prefix. Prefixes
        are expected to be disjoint subtrees (one per logical object); sibling
        subtrees not listed in ``replacements`` are left untouched.

        :param replacements: Mapping of subtree prefix to its new nested contents.
            Both prefixes and dict keys must be quoted by the caller as needed.
        :param scope: The config scope for the operation.
        :param scope_prefix_map: The scope map used to mangle the prefix.
        """
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]

        actions = await self._replacement_ops(replacements, scope_prefix)
        if not actions:
            return

        async def _replace(communicator: EtcdCommunicator) -> None:
            await communicator.txn(EtcdTransactionAction().and_then(actions).or_else([]))

        await self._request(_replace)

    @override
    async def compare_and_replace_prefixes(
        self,
        replacements: Mapping[str, NestedStrKeyedMapping],
        *,
        guards: Mapping[str, str | None],
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> bool:
        """Replace the subtrees as :meth:`atomic_replace_prefixes` does, only if every guard key
        holds its given value (``None``: absent) when the transaction commits.

        :return: ``True`` if the replacement landed, ``False`` if any guard failed."""
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        conditions = [
            self._holds(self._mangle_key(f"{_slash(scope_prefix)}{guard_key}"), guard_val)
            for guard_key, guard_val in guards.items()
        ]

        actions = await self._replacement_ops(replacements, scope_prefix)

        async def _replace(communicator: EtcdCommunicator) -> bool:
            result = await communicator.txn(
                EtcdTransactionAction().when(conditions).and_then(actions).or_else([])
            )
            return cast(bool, result.succeeded())

        return await self._request(_replace, conditional=True)

    async def _read_prefix(self, mangled_prefix: str) -> list[tuple[bytes, bytes]]:
        async def _get_prefix(communicator: EtcdCommunicator) -> list[tuple[bytes, bytes]]:
            pairs = await communicator.get_prefix(mangled_prefix.encode(self.encoding))
            return cast(list[tuple[bytes, bytes]], pairs)

        return await self._request(_get_prefix)

    async def _replacement_ops(
        self,
        replacements: Mapping[str, NestedStrKeyedMapping],
        scope_prefix: str,
    ) -> list[TxnOp]:
        new_pairs: dict[str, str] = {}
        existing_keys: set[str] = set()
        for prefix, dict_obj in replacements.items():
            mangled_prefix = self._mangle_key(f"{_slash(scope_prefix)}{prefix}")
            pairs = await self._read_prefix(mangled_prefix)
            for raw_key, _ in pairs:
                existing_keys.add(bytes(raw_key).decode(self.encoding))
            for k, v in _flatten_nested_dict(prefix, dict_obj).items():
                new_pairs[self._mangle_key(f"{_slash(scope_prefix)}{k}")] = str(v)

        stale_keys = existing_keys - new_pairs.keys()
        actions = [TxnOp.delete(k.encode(self.encoding)) for k in stale_keys]
        actions.extend(
            TxnOp.put(k.encode(self.encoding), v.encode(self.encoding))
            for k, v in new_pairs.items()
        )
        return actions

    @override
    async def get(
        self,
        key: str,
        *,
        scope: ConfigScopes = ConfigScopes.MERGED,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> str | None:
        """
        Get a single key from the etcd.
        Returns ``None`` if the key does not exist.
        The returned value may be an empty string if the value is a zero-length string.

        :param key: The key. This must be quoted by the caller as needed.
        :param scope: The config scope to get the value.
        :param scope_prefix_map: The scope map used to mangle the prefix for the config scope.
        :return:
        """

        _scope_prefix_map = self._merge_scope_prefix_map(scope_prefix_map)
        if scope == ConfigScopes.MERGED or scope == ConfigScopes.NODE:
            scope_prefixes = [_scope_prefix_map[ConfigScopes.GLOBAL]]
            p = _scope_prefix_map.get(ConfigScopes.SGROUP)
            if p is not None:
                scope_prefixes.insert(0, p)
            p = _scope_prefix_map.get(ConfigScopes.NODE)
            if p is not None:
                scope_prefixes.insert(0, p)
        elif scope == ConfigScopes.SGROUP:
            scope_prefixes = [_scope_prefix_map[ConfigScopes.GLOBAL]]
            p = _scope_prefix_map.get(ConfigScopes.SGROUP)
            if p is not None:
                scope_prefixes.insert(0, p)
        elif scope == ConfigScopes.GLOBAL:
            scope_prefixes = [_scope_prefix_map[ConfigScopes.GLOBAL]]
        else:
            raise ValueError("Invalid scope prefix value")

        async def _get(communicator: EtcdCommunicator) -> str | None:
            for scope_prefix in scope_prefixes:
                value = await communicator.get(
                    self._mangle_key(f"{_slash(scope_prefix)}{key}").encode(self.encoding)
                )
                if value is not None:
                    return bytes(value).decode(self.encoding)
            return None

        return await self._request(_get, read=True)

    @override
    async def get_prefix(
        self,
        key_prefix: str,
        *,
        scope: ConfigScopes = ConfigScopes.MERGED,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> GetPrefixValue:
        """
        Retrieves all key-value pairs under the given key prefix as a nested dictionary.
        All dictionary keys are automatically unquoted.
        If a key has a value while it is also used as path prefix for other keys,
        the value directly referenced by the key itself is included as a value in a dictionary
        with the empty-string key.

        For instance, when the etcd database has the following key-value pairs:

        .. code-block::

           myprefix/mydata = abc
           myprefix/mydata/x = 1
           myprefix/mydata/y = 2
           myprefix/mykey = def

        ``get_prefix("myprefix")`` returns the following dictionary:

        .. code-block::

           {
             "mydata": {
               "": "abc",
               "x": "1",
               "y": "2",
             },
             "mykey": "def",
           }

        :param key_prefix: The key. This must be quoted by the caller as needed.
        :param scope: The config scope to get the value.
        :param scope_prefix_map: The scope map used to mangle the prefix for the config scope.
        :return:
        """

        _scope_prefix_map = self._merge_scope_prefix_map(scope_prefix_map)
        if scope == ConfigScopes.MERGED or scope == ConfigScopes.NODE:
            scope_prefixes = [_scope_prefix_map[ConfigScopes.GLOBAL]]
            p = _scope_prefix_map.get(ConfigScopes.SGROUP)
            if p is not None:
                scope_prefixes.insert(0, p)
            p = _scope_prefix_map.get(ConfigScopes.NODE)
            if p is not None:
                scope_prefixes.insert(0, p)
        elif scope == ConfigScopes.SGROUP:
            scope_prefixes = [_scope_prefix_map[ConfigScopes.GLOBAL]]
            p = _scope_prefix_map.get(ConfigScopes.SGROUP)
            if p is not None:
                scope_prefixes.insert(0, p)
        elif scope == ConfigScopes.GLOBAL:
            scope_prefixes = [_scope_prefix_map[ConfigScopes.GLOBAL]]
        else:
            raise ValueError("Invalid scope prefix value")

        async def _get_prefix(communicator: EtcdCommunicator) -> list[list[tuple[str, str]]]:
            pair_sets: list[list[tuple[str, str]]] = []
            for scope_prefix in scope_prefixes:
                mangled_key_prefix = self._mangle_key(f"{_slash(scope_prefix)}{key_prefix}")
                values = await communicator.get_prefix(mangled_key_prefix.encode(self.encoding))
                pair_sets.append([
                    (
                        self._demangle_key(bytes(k).decode(self.encoding)),
                        bytes(v).decode(self.encoding),
                    )
                    for k, v in values
                ])
            return pair_sets

        pair_sets = await self._request(_get_prefix, read=True)

        pair_sets = [sorted(pairs, key=lambda x: x[0]) for pairs in pair_sets]

        configs = [
            make_dict_from_pairs(f"{_slash(scope_prefix)}{key_prefix}", pairs, "/")
            for scope_prefix, pairs in zip(scope_prefixes, pair_sets, strict=True)
        ]
        return ChainMap(*configs)

    async def iter_prefix(
        self,
        key_prefix: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> AsyncGenerator[tuple[str, str]]:
        """Every key under one scope's prefix with its raw value, in key order, from one read."""
        scope_prefix = _slash(self._merge_scope_prefix_map(scope_prefix_map)[scope])
        mangled_prefix = self._mangle_key(f"{scope_prefix}{key_prefix}")
        values = await self._request(
            lambda communicator: communicator.get_prefix(mangled_prefix.encode(self.encoding)),
            read=True,
        )
        pairs = sorted(
            (self._demangle_key(bytes(k).decode(self.encoding)), bytes(v).decode(self.encoding))
            for k, v in values
        )
        for key, value in pairs:
            yield key.removeprefix(scope_prefix), value

    # for legacy
    get_prefix_dict = get_prefix

    @override
    async def replace(
        self,
        key: str,
        initial_val: str,
        new_val: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> bool:
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        mangled_key = self._mangle_key(f"{_slash(scope_prefix)}{key}")

        result = await self._request(
            lambda communicator: communicator.txn(
                EtcdTransactionAction()
                .when([
                    Compare.value(
                        mangled_key.encode(self.encoding),
                        CompareOp.EQUAL,
                        initial_val.encode(self.encoding),
                    ),
                ])
                .and_then([
                    TxnOp.put(mangled_key.encode(self.encoding), new_val.encode(self.encoding))
                ])
                .or_else([])
            ),
            conditional=True,
        )
        return cast(bool, result.succeeded())

    def _holds(self, mangled_key: str, value: str | None) -> Compare:
        """The condition that ``mangled_key`` holds ``value``; ``None`` means it is absent."""
        if value is None:
            return Compare.create_revision(mangled_key.encode(self.encoding), CompareOp.EQUAL, 0)
        return Compare.value(
            mangled_key.encode(self.encoding), CompareOp.EQUAL, value.encode(self.encoding)
        )

    @override
    async def put_if_absent(
        self,
        key: str,
        val: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> bool:
        """Atomically put a single key only if it does not exist yet.

        :return: ``True`` if this call created the key, ``False`` if it already existed."""
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        mangled_key = self._mangle_key(f"{_slash(scope_prefix)}{key}")

        result = await self._request(
            lambda communicator: communicator.txn(
                EtcdTransactionAction()
                .when([self._holds(mangled_key, None)])
                .and_then([TxnOp.put(mangled_key.encode(self.encoding), val.encode(self.encoding))])
                .or_else([])
            ),
            conditional=True,
        )
        return cast(bool, result.succeeded())

    @override
    async def compare_and_put(
        self,
        key: str,
        val: str,
        *,
        expected: str | None,
        guards: Mapping[str, str | None],
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> bool:
        """Atomically write ``key`` if it holds ``expected`` (``None``: absent) and every guard
        key holds its given bytes (``None``: absent). Guards are only read, e.g. the owning record.

        :return: ``True`` if the write landed, ``False`` if any condition failed."""
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        mangled_key = self._mangle_key(f"{_slash(scope_prefix)}{key}")

        conditions = [self._holds(mangled_key, expected)]
        conditions.extend(
            self._holds(self._mangle_key(f"{_slash(scope_prefix)}{guard_key}"), guard_val)
            for guard_key, guard_val in guards.items()
        )

        result = await self._request(
            lambda communicator: communicator.txn(
                EtcdTransactionAction()
                .when(conditions)
                .and_then([TxnOp.put(mangled_key.encode(self.encoding), val.encode(self.encoding))])
                .or_else([])
            ),
            conditional=True,
        )
        return cast(bool, result.succeeded())

    @override
    async def compare_and_delete(
        self,
        key: str,
        expected: str,
        *,
        guards: Mapping[str, str | None],
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> bool:
        """Atomically delete ``key`` if it holds ``expected`` and every guard key holds its given
        bytes (``None``: absent). The delete counterpart of :meth:`compare_and_put`.

        :return: ``True`` if this call deleted the key, ``False`` if any condition failed."""
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        mangled_key = self._mangle_key(f"{_slash(scope_prefix)}{key}")

        conditions = [self._holds(mangled_key, expected)]
        conditions.extend(
            self._holds(self._mangle_key(f"{_slash(scope_prefix)}{guard_key}"), guard_val)
            for guard_key, guard_val in guards.items()
        )

        result = await self._request(
            lambda communicator: communicator.txn(
                EtcdTransactionAction()
                .when(conditions)
                .and_then([TxnOp.delete(mangled_key.encode(self.encoding))])
                .or_else([])
            ),
            conditional=True,
        )
        return cast(bool, result.succeeded())

    @override
    async def delete_if_value(
        self,
        key: str,
        expected: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> bool:
        """Atomically delete a single key only if it still holds ``expected``.

        :return: ``True`` if this call deleted the key, ``False`` if it held something else
            (or nothing)."""
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        mangled_key = self._mangle_key(f"{_slash(scope_prefix)}{key}")

        result = await self._request(
            lambda communicator: communicator.txn(
                EtcdTransactionAction()
                .when([self._holds(mangled_key, expected)])
                .and_then([TxnOp.delete(mangled_key.encode(self.encoding))])
                .or_else([])
            ),
            conditional=True,
        )
        return cast(bool, result.succeeded())

    @override
    async def delete(
        self,
        key: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        mangled_key = self._mangle_key(f"{_slash(scope_prefix)}{key}")
        await self._request(
            lambda communicator: communicator.delete(mangled_key.encode(self.encoding))
        )

    @override
    async def delete_multi(
        self,
        keys: Iterable[str],
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        actions = [
            TxnOp.delete(self._mangle_key(f"{_slash(scope_prefix)}{k}").encode(self.encoding))
            for k in keys
        ]
        await self._request(
            lambda communicator: communicator.txn(
                EtcdTransactionAction().and_then(actions).or_else([])
            )
        )

    @override
    async def delete_prefix(
        self,
        key_prefix: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
    ) -> None:
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        mangled_key_prefix = self._mangle_key(f"{_slash(scope_prefix)}{key_prefix}")
        await self._request(
            lambda communicator: communicator.delete_prefix(
                mangled_key_prefix.encode(self.encoding)
            )
        )

    async def _watch_impl(
        self,
        iterator_factory: Callable[[EtcdCommunicator], Watch],
        scope_prefix_len: int,
        once: bool,
        cleanup_event: CondVar | None = None,
        wait_timeout: float | None = None,
    ) -> AsyncGenerator[QueueSentinel | Event]:
        try:
            async with self._connect() as communicator:
                iterator = iterator_factory(communicator)

                async for ev in iterator:
                    if wait_timeout is not None:
                        try:
                            ev = await asyncio.wait_for(iterator.__anext__(), wait_timeout)
                        except TimeoutError:
                            pass
                    yield Event(
                        bytes(ev.key).decode(self.encoding)[scope_prefix_len:],
                        ev.event,
                        bytes(ev.value).decode(self.encoding),
                    )
                    if once:
                        return
        finally:
            if cleanup_event:
                await cleanup_event.notify_waiters()

    @override
    async def watch(
        self,
        key: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
        once: bool = False,
        ready_event: CondVar | None = None,
        cleanup_event: CondVar | None = None,
        wait_timeout: float | None = None,
    ) -> AsyncGenerator[QueueSentinel | Event]:
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        scope_prefix_len = len(self._mangle_key(f"{_slash(scope_prefix)}"))
        mangled_key = self._mangle_key(f"{_slash(scope_prefix)}{key}")
        retry_count: int = 0
        ended_without_error = False

        while not ended_without_error:
            try:
                async for ev in self._watch_impl(
                    lambda communicator: communicator.watch(
                        mangled_key.encode(self.encoding),
                        ready_event=ready_event,
                    ),
                    scope_prefix_len,
                    once,
                    cleanup_event=cleanup_event,
                    wait_timeout=wait_timeout,
                ):
                    if retry_count > 0:
                        log.info(
                            "etcd watch reconnected",
                            watch_type="key",
                            retry_count=retry_count,
                        )
                        retry_count = 0
                    yield ev
                ended_without_error = True
            except GRPCStatusError as e:
                if self._should_rewatch(e):
                    retry_count += 1
                    delay = self._calc_watch_reconnect_delay(retry_count)
                    if retry_count == 1:
                        log.warning("etcd watch connection failed, retrying", watch_type="key")
                    else:
                        log.debug(
                            "etcd watch still unable to connect",
                            watch_type="key",
                            retry_count=retry_count,
                            delay_sec=delay,
                        )
                    await asyncio.sleep(delay)
                    ended_without_error = False
                else:
                    raise

    @override
    async def watch_prefix(
        self,
        key_prefix: str,
        *,
        scope: ConfigScopes = ConfigScopes.GLOBAL,
        scope_prefix_map: Mapping[ConfigScopes, str] | None = None,
        once: bool = False,
        ready_event: CondVar | None = None,
        cleanup_event: CondVar | None = None,
        wait_timeout: float | None = None,
    ) -> AsyncGenerator[QueueSentinel | Event]:
        scope_prefix = self._merge_scope_prefix_map(scope_prefix_map)[scope]
        scope_prefix_len = len(self._mangle_key(f"{_slash(scope_prefix)}"))
        mangled_key_prefix = self._mangle_key(f"{_slash(scope_prefix)}{key_prefix}")
        retry_count: int = 0
        ended_without_error = False

        while not ended_without_error:
            try:
                async for ev in self._watch_impl(
                    lambda communicator: communicator.watch_prefix(
                        mangled_key_prefix.encode(self.encoding),
                        ready_event=ready_event,
                    ),
                    scope_prefix_len,
                    once,
                    cleanup_event=cleanup_event,
                    wait_timeout=wait_timeout,
                ):
                    if retry_count > 0:
                        log.info(
                            "etcd watch reconnected",
                            watch_type="prefix",
                            retry_count=retry_count,
                        )
                        retry_count = 0
                    yield ev
                ended_without_error = True
            except GRPCStatusError as e:
                if self._should_rewatch(e):
                    retry_count += 1
                    delay = self._calc_watch_reconnect_delay(retry_count)
                    if retry_count == 1:
                        log.warning("etcd watch connection failed, retrying", watch_type="prefix")
                    else:
                        log.debug(
                            "etcd watch still unable to connect",
                            watch_type="prefix",
                            retry_count=retry_count,
                            delay_sec=delay,
                        )
                    await asyncio.sleep(delay)
                    ended_without_error = False
                else:
                    raise
