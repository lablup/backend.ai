from __future__ import annotations

import json
import logging
import uuid
from collections.abc import Callable, Mapping
from typing import Any, override

from aiohttp import web

from ai.backend.common.clients.valkey_client.valkey_session.client import ValkeySessionClient
from ai.backend.logging import BraceStyleAdapter

from . import DEFAULT_SESSION_AGE, AbstractStorage, Session, extra_config_headers, get_time

log = BraceStyleAdapter(logging.getLogger("ai.backend.web.server"))


class RedisStorage(AbstractStorage):
    """Redis storage using ValkeySessionClient"""

    def __init__(
        self,
        valkey_session_client: ValkeySessionClient,
        *,
        cookie_name: str = "AIOHTTP_SESSION",
        domain: str | None = None,
        max_age: int | None = None,
        path: str = "/",
        secure: bool | None = None,
        httponly: bool = True,
        samesite: str | None = None,
        key_factory: Callable[[], str] = lambda: uuid.uuid4().hex,
        encoder: Callable[[object], str] = json.dumps,
        decoder: Callable[[str], Any] = json.loads,
    ) -> None:
        super().__init__(
            cookie_name=cookie_name,
            domain=domain,
            max_age=max_age,
            path=path,
            secure=secure,
            httponly=httponly,
            samesite=samesite,
            encoder=encoder,
            decoder=decoder,
        )
        self._key_factory = key_factory
        self._valkey_client = valkey_session_client

    async def get_redis_time(self) -> int:
        return await self._valkey_client.get_server_time_second()

    def _load_session_id(self, request: web.Request) -> str | None:
        # If X-BackendAI-SessionID exists in request, login will use the value as SessionID,
        # instead of Cookie value.
        request_headers = extra_config_headers.check(request.headers)
        session_id = request_headers.get("X-BackendAI-SessionID", None)
        if session_id is not None:
            return str(session_id)
        cookie = self.load_cookie(request)
        if cookie is None:
            return None
        return str(cookie)

    async def load_session(self, request: web.Request) -> Session:
        config = request.app["config"]
        lifespan = config.session.login_session_extension_sec
        key = self._load_session_id(request)
        if key is None:
            return Session(None, data=None, new=True, max_age=self.max_age, lifespan=lifespan)
        data_bytes = await self._valkey_client.get_session_data(self.cookie_name + "_" + key)
        if data_bytes is None:
            return Session(None, data=None, new=True, max_age=self.max_age, lifespan=lifespan)
        try:
            data = self._decoder(data_bytes.decode("utf-8"))
            if "expiration_dt" not in data:
                data["expiration_dt"] = get_time() + config.session.login_session_extension_sec
        except ValueError:
            data = None
        return Session(key, data=data, new=False, max_age=self.max_age, lifespan=lifespan)

    @override
    async def save_session(
        self,
        request: web.Request,
        response: web.StreamResponse,
        session: Session,
        session_extension: int | None = None,
    ) -> None:
        key = session.identity
        if session_extension is not None:
            session.expiration_dt = get_time() + session_extension
        if key is None:
            # New login case
            key = self._key_factory()
            response._headers["X-BackendAI-SessionID"] = key
            # session.set_new_identity(key)
            self.save_cookie(
                response=response,
                cookie_data=key,
                max_age=self.max_age,
                expiration_dt=session.expiration_dt,
            )
        else:
            if session.empty:
                # Logout or refresh
                self.save_cookie(
                    response=response,
                    cookie_data="",
                    max_age=self.max_age,
                    expiration_dt=session.expiration_dt,
                )
                # response.headers.set('X-BackendAI-SessionID', "")
            else:
                key = str(key)
                response._headers["X-BackendAI-SessionID"] = key
                self.save_cookie(
                    response=response,
                    cookie_data=key,
                    max_age=self.max_age,
                    expiration_dt=session.expiration_dt,
                )
                # response.headers.set('X-BackendAI-SessionID', key)

        data_str = self._encoder(self._get_session_data(session))
        await self._valkey_client.set_session_data(
            self.cookie_name + "_" + key,
            data_str,
            self.max_age or 3600,  # Default to 1 hour if max_age is not set
        )

    @override
    async def update_session(
        self,
        request: web.Request,
        response: web.StreamResponse,
        values: Mapping[str, Any],
        session_extension: int | None = None,
    ) -> None:
        key = self._load_session_id(request)
        if key is None:
            return
        storage_key = self.cookie_name + "_" + key
        data_bytes = await self._valkey_client.get_session_data(storage_key)
        if data_bytes is None:
            return
        try:
            data = self._decoder(data_bytes.decode("utf-8"))
        except ValueError:
            return
        config = request.app["config"]
        lifespan = config.session.login_session_extension_sec
        session = Session(key, data=data, new=False, max_age=self.max_age, lifespan=lifespan)
        if session.empty:
            return
        session.update(values)
        if session_extension is not None:
            session.expiration_dt = get_time() + session_extension
        # Skipped when the stored value changed after the read.
        await self._valkey_client.compare_and_set_session_data(
            storage_key,
            data_bytes,
            self._encoder(self._get_session_data(session)),
            self.max_age or DEFAULT_SESSION_AGE,
        )
