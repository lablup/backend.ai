import logging
import time
from typing import override

import aiohttp_jinja2
import jwt
from aiohttp import hdrs, web
from aiohttp_remotes import XForwardedStrict

from ai.backend.appproxy.common.config import ContentEncodingConfig
from ai.backend.appproxy.common.defs import (
    ERROR_TEMPLATE_NAME,
    MEDIA_TYPE_HTML,
    MEDIA_TYPE_JSON,
    PERMIT_COOKIE_NAME,
)
from ai.backend.appproxy.common.errors import ClientIPNotAllowed, InvalidCredentials
from ai.backend.appproxy.common.errors.http import ContentEncodingNotAllowed
from ai.backend.appproxy.common.types import WebRequestHandler
from ai.backend.appproxy.common.utils import (
    ensure_json_serializable,
    is_permit_valid,
    mime_match,
    revoked_token_key,
)
from ai.backend.appproxy.worker.proxy.backend.http import HTTPBackend, HTTPBackendArgs
from ai.backend.appproxy.worker.proxy.frontend.base import BaseFrontend
from ai.backend.appproxy.worker.types import (
    Circuit,
    InferenceAppInfo,
    InteractiveAppInfo,
    RootContext,
)
from ai.backend.common.dto.appproxy.v2.ingress.types import Ingress, IngressAccess
from ai.backend.common.exception import BackendAIError
from ai.backend.logging.structured import StructuredLogger

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class BaseHTTPFrontend(BaseFrontend[HTTPBackend]):
    root_context: RootContext
    _xff_strict: XForwardedStrict | None
    _content_encoding: ContentEncodingConfig

    def __init__(self, root_context: RootContext) -> None:
        super().__init__(root_context)
        self._content_encoding = ContentEncodingConfig(rejected_encodings=[])
        # With trusted proxies set, an XForwardedStrict middleware resolves request.remote from X-Forwarded-For.
        # Empty means directly exposed — no middleware.
        trusted_proxies = root_context.local_config.proxy_worker.trusted_proxies
        self._xff_strict = XForwardedStrict([list(trusted_proxies)]) if trusted_proxies else None

    def ensure_allowed_ip(self, request: web.Request, access: IngressAccess) -> None:
        client_ip = request.remote
        if not self._is_client_ip_allowed(client_ip, access):
            log.trace("rejecting client {} (not in allowed_client_ips)", client_ip)
            raise ClientIPNotAllowed("E20011: Client address not allowed")

    async def ensure_credential(
        self, request: web.Request, ingress: Ingress, backend: HTTPBackend
    ) -> None:
        match backend.circuit:
            case Circuit() as circuit:
                await self._ensure_circuit_credential(request, circuit)
            case None:
                self._ensure_ingress_credential(request, ingress.access)

    # TODO: Judge the credential by the ingress access once an ingress carries the id its tokens
    # name. Until then a backend registered without a circuit passes every request.
    def _ensure_ingress_credential(self, request: web.Request, access: IngressAccess) -> None:
        pass

    # TODO: Legacy credential check by the circuit's settings. Remove it once ensure_credential
    # judges the ingress access.
    async def _ensure_circuit_credential(self, request: web.Request, circuit: Circuit) -> None:
        if circuit.open_to_public or request.method == "OPTIONS":
            return

        match circuit.app_info:
            case InteractiveAppInfo():
                permit_hash = request.cookies.get(PERMIT_COOKIE_NAME)
                if not permit_hash:
                    raise InvalidCredentials("E20004: Authorization cookie not provided")
                if not is_permit_valid(
                    self.root_context.local_config.permit_hash,
                    circuit.app_info.user_id,
                    permit_hash,
                ):
                    raise InvalidCredentials("E20005: Invalid authorization cookie")
            case InferenceAppInfo():
                auth_header = request.headers.get("Authorization")
                if not auth_header:
                    raise InvalidCredentials("E20006: Authorization header not provided")
                auth_type, _, auth_key = auth_header.partition(" ")
                if auth_type in ("BackendAI", "Bearer"):
                    token = auth_key
                else:
                    raise InvalidCredentials(
                        f"E20007: Unsupported authorization method {auth_type}"
                    )

                try:
                    decoded = jwt.decode(
                        token,
                        key=self.root_context.local_config.secrets.jwt_secret,
                        algorithms=["HS256"],
                    )
                except jwt.PyJWTError as e:
                    raise InvalidCredentials(f"E20008: Invalid authorization token ({e})") from e

                if decoded.get("id") != str(circuit.id):
                    raise InvalidCredentials("E20009: Authorization token mismatch")
                # Checked only after the signature is verified, so the jti cannot be forged.
                if await self.root_context.valkey_live.exists([revoked_token_key(token, decoded)]):
                    raise InvalidCredentials("E20015: Authorization token revoked")

    @override
    async def initialize_backend(
        self, ingress: Ingress, circuit: Circuit | None = None
    ) -> HTTPBackend:
        return HTTPBackend(
            HTTPBackendArgs(
                last_used_time_mark_queue=self.root_context.last_used_time_mark_queue,
                request_counter_key_queue=self.root_context.request_counter_key_queue,
                worker_config=self.root_context.local_config.proxy_worker,
                metrics=self.root_context.metrics,
                ingress=ingress,
                circuit=circuit,
            )
        )

    @override
    async def terminate_backend(self, backend: HTTPBackend) -> None:
        await backend.close()

    def _is_websocket_request(self, request: web.Request) -> bool:
        return (
            "upgrade" in request.headers.get("connection", "").lower()
            and request.headers.get("upgrade", "").lower() == "websocket"
        )

    @override
    def apply_content_encoding_config(self, config: ContentEncodingConfig) -> None:
        self._content_encoding = config

    def _find_rejected_content_encoding(self, content_encoding_headers: list[str]) -> str | None:
        rejected_encodings = self._content_encoding.rejected_encodings
        # Each header line may list several codings, e.g. "gzip, br" (RFC 9110 section 8.4).
        # Codings are case-insensitive (RFC 9110 section 8.4.1), and some session apps decode
        # "BR" as brotli, so the header is lowercased like the configured codings.
        for header_value in content_encoding_headers:
            for coding in header_value.split(","):
                lowercased_coding = coding.strip().lower()
                if lowercased_coding in rejected_encodings:
                    return lowercased_coding
        return None

    async def proxy(self, request: web.Request) -> web.StreamResponse | web.WebSocketResponse:
        rejected_encoding = self._find_rejected_content_encoding(
            request.headers.getall(hdrs.CONTENT_ENCODING, [])
        )
        if rejected_encoding is not None:
            log.trace(
                "rejecting a request body encoded with {} from {}",
                rejected_encoding,
                request.remote,
            )
            raise ContentEncodingNotAllowed(
                f"Request bodies encoded with {rejected_encoding} are not accepted"
            )
        backend: HTTPBackend = request["backend"]

        if self._is_websocket_request(request):
            return await backend.proxy_ws(request)
        return await backend.proxy_http(request)

    async def exception_safe_handler_wrapper(
        self, request: web.Request, handler: WebRequestHandler
    ) -> web.StreamResponse:
        try:
            resp = await handler(request)
        except BackendAIError as ex:
            if ex.status_code == 500:
                log.exception("internal server error raised inside the proxy handler")
            accept = request.headers.get(hdrs.ACCEPT, MEDIA_TYPE_HTML)
            if mime_match(accept, MEDIA_TYPE_JSON, strict=True):
                return web.json_response(
                    ensure_json_serializable(ex.body_dict),
                    status=ex.status_code,
                    headers={"Access-Control-Allow-Origin": "*"},
                )
            return aiohttp_jinja2.render_template(
                ERROR_TEMPLATE_NAME,
                request,
                ex.body_dict,
                status=ex.status_code,
            )
        return resp

    @web.middleware
    async def exception_middleware(
        self, request: web.Request, handler: WebRequestHandler
    ) -> web.StreamResponse:
        return await self.exception_safe_handler_wrapper(request, handler)

    @web.middleware
    async def metric_collector_middleware(
        self, request: web.Request, handler: WebRequestHandler
    ) -> web.StreamResponse:
        metrics = self.root_context.metrics
        remote = request.remote or ""
        start = time.monotonic()
        try:
            if not self._is_websocket_request(request):
                metrics.proxy.observe_downstream_http_request(remote=remote)
            return await handler(request)
        finally:
            end = time.monotonic()
            if not self._is_websocket_request(request):
                metrics.proxy.observe_downstream_http_response(
                    remote=remote, duration=int(end - start)
                )

    async def append_cors_headers(
        self,
        request: web.Request,
        response: web.StreamResponse,
    ) -> None:
        response.headers["Access-Control-Allow-Origin"] = "*"
        allowed_headers = set()
        if _existing_headers := response.headers.get("Access-Control-Allow-Headers", ""):
            allowed_headers.update(_existing_headers.split(","))
        allowed_headers.add("authorization")
        response.headers["Access-Control-Allow-Headers"] = ",".join(allowed_headers)
