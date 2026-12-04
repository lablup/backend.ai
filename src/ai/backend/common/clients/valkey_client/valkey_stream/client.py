import logging
from collections.abc import Mapping
from dataclasses import dataclass
from typing import Self, cast

from glide import (
    Batch,
    ExpirySet,
    ExpiryType,
    StreamAddOptions,
    StreamGroupOptions,
    StreamReadGroupOptions,
    TEncodable,
    TrimByMaxLen,
)
from glide import TimeoutError as GlideTimeoutError

from ai.backend.common.clients.valkey_client.client import (
    AbstractValkeyClient,
    create_valkey_client,
)
from ai.backend.common.clients.valkey_client.sentinel_monitor.base import AbstractSentinelMonitor
from ai.backend.common.exception import BackendAIError
from ai.backend.common.message_queue.payload import (
    AnycastMessagePayload,
    BroadcastMessagePayload,
    CachedBroadcastMessagePayload,
)
from ai.backend.common.metrics.metric import DomainType, LayerType
from ai.backend.common.resilience import (
    BackoffStrategy,
    MetricArgs,
    MetricPolicy,
    Resilience,
    RetryArgs,
    RetryPolicy,
)
from ai.backend.common.types import ValkeyTarget
from ai.backend.logging.structured import StructuredLogger

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

# Resilience instance for valkey_stream layer
valkey_stream_resilience = Resilience(
    policies=[
        MetricPolicy(MetricArgs(domain=DomainType.VALKEY, layer=LayerType.VALKEY_STREAM)),
        RetryPolicy(
            RetryArgs(
                max_retries=3,
                retry_delay=0.1,
                backoff_strategy=BackoffStrategy.FIXED,
                non_retryable_exceptions=(BackendAIError,),
            )
        ),
    ]
)

_MAX_STREAM_LENGTH = 128
_DEFAULT_CACHE_EXPIRATION = 300  # 5 minutes
_DEFAULT_AUTOCLAIM_COUNT = 10


@dataclass
class StreamMessage:
    msg_id: bytes
    payload: Mapping[bytes, bytes]

    @classmethod
    def from_list(cls, msg_id: bytes, list_payload: list[list[bytes]]) -> Self:
        payload = {k: v for k, v in list_payload}
        return cls(msg_id=msg_id, payload=payload)


@dataclass
class AutoClaimMessage:
    next_start_id: bytes
    messages: list[StreamMessage]


class ValkeyStreamClient:
    """
    Client for interacting with Valkey Streams using GlideClient.
    """

    _client: AbstractValkeyClient
    _closed: bool

    def __init__(self, client: AbstractValkeyClient) -> None:
        self._client = client
        self._closed = False

    @classmethod
    async def create(
        cls,
        valkey_target: ValkeyTarget,
        *,
        db_id: int,
        human_readable_name: str,
        pubsub_channels: set[str] | None = None,
        sentinel_monitor: AbstractSentinelMonitor | None = None,
    ) -> Self:
        """
        Create a ValkeyStreamClient instance.

        :param redis_target: The target Redis server to connect to.
        :param name: The name of the client.
        :param db: The database index to use.
        :param pubsub_channels: Set of channels to subscribe to for pub/sub functionality.
        :return: An instance of ValkeyStreamClient.
        """
        client = create_valkey_client(
            valkey_target=valkey_target,
            db_id=db_id,
            human_readable_name=human_readable_name,
            pubsub_channels=pubsub_channels,
            sentinel_monitor=sentinel_monitor,
        )
        await client.connect()
        return cls(client=client)

    @valkey_stream_resilience.apply()
    async def close(self) -> None:
        """
        Close the ValkeyStreamClient connection.
        """
        if self._closed:
            log.debug("valkey stream client already closed")
            return
        self._closed = True
        await self._client.disconnect()

    async def ping(self) -> None:
        """
        Ping the Valkey server to check if the connection is alive.

        Raises:
            Exception: If the ping fails or connection is not available
        """
        await self._client.ping()

    async def make_consumer_group(
        self,
        stream_key: str,
        group_name: str,
    ) -> None:
        """
        Create a consumer group for the specified stream.
        If the stream does not exist, it will be created.

        :param stream_key: The key of the Valkey stream.
        :param group_name: The name of the consumer group to create.
        :raises: GlideClientError if the group already exists.
        """
        async with self._client.client() as conn:
            await conn.xgroup_create(
                stream_key, group_name, "$", StreamGroupOptions(make_stream=True)
            )

    @valkey_stream_resilience.apply()
    async def read_consumer_group(
        self,
        stream_key: str,
        group_name: str,
        consumer_name: str,
        count: int = 1,
        block_ms: int = 0,
    ) -> list[StreamMessage] | None:
        """
        Read messages from a consumer group.

        :param stream_key: The key of the Valkey stream.
        :param group_name: The name of the consumer group.
        :param consumer_name: The name of the consumer.
        :param count: Number of messages to read.
        :param block_ms: Time to block waiting for messages in milliseconds.
        :return: A list of messages, each represented as a mapping of bytes to bytes.
        :raises: GlideClientError if the group does not exist or other errors occur.
        """
        try:
            async with self._client.client() as conn:
                result = await conn.xreadgroup(
                    {stream_key: ">"},
                    group_name,
                    consumer_name,
                    StreamReadGroupOptions(block_ms=block_ms, count=count),
                )
        except GlideTimeoutError:
            return None
        if not result:
            return None
        messages: list[StreamMessage] = []
        for _, payload in result.items():
            for msg_id, msg_data in payload.items():
                if msg_data is None:
                    continue
                messages.append(StreamMessage.from_list(msg_id, msg_data))
        return messages

    @valkey_stream_resilience.apply()
    async def done_stream_message(
        self,
        stream_key: str,
        group_name: str,
        message_id: bytes,
    ) -> None:
        """
        Acknowledge a message in the consumer group.

        :param stream_key: The key of the Valkey stream.
        :param group_name: The name of the consumer group.
        :param message_id: The ID of the message to acknowledge.
        :raises: GlideClientError if the message cannot be acknowledged.
        """
        async with self._client.client() as conn:
            await conn.xack(stream_key, group_name, [message_id])

    @valkey_stream_resilience.apply()
    async def enqueue_stream_message(
        self,
        stream_key: str,
        payload: AnycastMessagePayload,
    ) -> None:
        """
        Enqueue a message to the Valkey stream.

        :param stream_key: The key of the Valkey stream.
        :param payload: The message payload to add to the stream.
        :raises: GlideClientError if the message cannot be added.
        """
        values = [(k, v) for k, v in payload.to_stream_fields().items()]
        async with self._client.client() as conn:
            await conn.xadd(
                stream_key,
                cast(list[tuple[TEncodable, TEncodable]], values),
                StreamAddOptions(
                    make_stream=True, trim=TrimByMaxLen(exact=False, threshold=_MAX_STREAM_LENGTH)
                ),
            )

    @valkey_stream_resilience.apply()
    async def reque_stream_message(
        self,
        stream_key: str,
        group_name: str,
        message_id: bytes,
        payload: AnycastMessagePayload,
    ) -> None:
        """
        Requeue a message in the consumer group.

        :param stream_key: The key of the Valkey stream.
        :param group_name: The name of the consumer group.
        :param message_id: The ID of the message to requeue.
        :param payload: The payload to re-add to the stream.
        :raises: GlideClientError if the message cannot be requeued.
        """
        tx = self._create_batch()
        tx.xack(stream_key, group_name, [message_id])
        values = [(k, v) for k, v in payload.to_stream_fields().items()]
        tx.xadd(
            stream_key,
            cast(list[tuple[TEncodable, TEncodable]], values),
            StreamAddOptions(
                make_stream=True, trim=TrimByMaxLen(exact=False, threshold=_MAX_STREAM_LENGTH)
            ),
        )
        async with self._client.client() as conn:
            await conn.exec(tx, raise_on_error=True)

    @valkey_stream_resilience.apply()
    async def auto_claim_stream_message(
        self,
        stream_key: str,
        group_name: str,
        consumer_name: str,
        start_id: str,
        min_idle_timeout: int,
        count: int = _DEFAULT_AUTOCLAIM_COUNT,
    ) -> AutoClaimMessage | None:
        """
        Auto claim messages from a stream for a consumer group.

        :param stream_key: The key of the Valkey stream.
        :param group_name: The name of the consumer group.
        :param consumer_name: The name of the consumer.
        :param start_id: The ID to start claiming from.
        :param min_idle_timeout: Minimum idle time in milliseconds to consider a message for claiming.
        :param count: Maximum number of messages to claim.
        :return: An AutoClaimMessage containing the next start ID and claimed messages, or None if no messages are available.
        :raises: GlideClientError if the group does not exist or other errors occur.
        """
        async with self._client.client() as conn:
            res = await conn.xautoclaim(
                key=stream_key,
                group_name=group_name,
                consumer_name=consumer_name,
                start=start_id,
                min_idle_time_ms=min_idle_timeout,
                count=count,
            )
        if len(res) < 2:
            return None
        next_start_id = cast(bytes, res[0])
        msgs = cast(Mapping[bytes, list[list[bytes]]], res[1])
        messages = [
            StreamMessage.from_list(msg_id=key, list_payload=msg) for key, msg in msgs.items()
        ]
        return AutoClaimMessage(
            next_start_id=next_start_id,
            messages=messages,
        )

    @valkey_stream_resilience.apply()
    async def broadcast(
        self,
        channel: str,
        payload: BroadcastMessagePayload,
    ) -> None:
        """
        Broadcast a message to a channel.

        :param channel: The channel to broadcast the message to.
        :param payload: The message payload to publish.
        :raises: GlideClientError if the message cannot be broadcasted.
        """
        async with self._client.client() as conn:
            await conn.publish(message=payload.to_json(), channel=channel)

    @valkey_stream_resilience.apply()
    async def broadcast_with_cache(
        self,
        channel: str,
        cache_id: str,
        payload: BroadcastMessagePayload,
        expiry_seconds: int = _DEFAULT_CACHE_EXPIRATION,
    ) -> None:
        """
        Broadcast a message to a channel with caching.

        :param channel: The channel to broadcast the message to.
        :param cache_id: The ID for caching the message.
        :param payload: The message payload to publish.
        :param expiry_seconds: The expiration time for the cached message in seconds.
        :raises: GlideClientError if the message cannot be broadcasted or cached.
        """
        message = payload.to_json()
        tx = self._create_batch()
        tx.set(key=cache_id, value=message, expiry=ExpirySet(ExpiryType.SEC, expiry_seconds))
        tx.publish(
            message=message,
            channel=channel,
        )
        async with self._client.client() as conn:
            await conn.exec(tx, raise_on_error=True)

    @valkey_stream_resilience.apply()
    async def fetch_cached_broadcast_message(
        self,
        cache_id: str,
    ) -> BroadcastMessagePayload | None:
        """
        Fetch a cached broadcast message by its ID.

        :param cache_id: The ID of the cached message.
        :return: The cached message payload or None if not found.
        :raises: InvalidMessagePayloadError if the cached message is malformed.
        """
        async with self._client.client() as conn:
            result = await conn.get(cache_id)
        if not result:
            return None
        return BroadcastMessagePayload.from_json(result)

    @valkey_stream_resilience.apply()
    async def broadcast_batch(
        self,
        channel: str,
        events: list[CachedBroadcastMessagePayload],
        expiry_seconds: int = _DEFAULT_CACHE_EXPIRATION,
    ) -> None:
        """
        Broadcast multiple messages to a channel in a batch with optional caching.

        :param channel: The channel to broadcast the messages to.
        :param events: List of payloads to publish, each with an optional cache_id.
        :param expiry_seconds: The expiration time for the cached messages in seconds.
        :raises: GlideClientError if the messages cannot be broadcasted or cached.
        """
        if not events:
            return

        tx = self._create_batch()
        for event in events:
            message = event.payload.to_json()
            # Only set cache if cache_id is provided
            if event.cache_id:
                tx.set(
                    key=event.cache_id,
                    value=message,
                    expiry=ExpirySet(ExpiryType.SEC, expiry_seconds),
                )
            tx.publish(
                message=message,
                channel=channel,
            )
        async with self._client.client() as conn:
            await conn.exec(tx, raise_on_error=True)

    @valkey_stream_resilience.apply()
    async def receive_broadcast_message(
        self,
    ) -> BroadcastMessagePayload:
        """
        Receive a broadcast message from a channel.
        This method blocks until a message is received.

        :return: The payload of the received message.
        :raises: InvalidMessagePayloadError if the received message is malformed.
        """
        async with self._client.client() as conn:
            message = await conn.get_pubsub_message()
        return BroadcastMessagePayload.from_json(cast(bytes | str, message.message))

    def _create_batch(self, is_atomic: bool = False) -> Batch:
        """
        Create a batch object for batch operations.

        :param is_atomic: Whether the batch should be atomic (transaction-like).
        :return: A Batch object.
        """
        return Batch(is_atomic=is_atomic)
