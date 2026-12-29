from __future__ import annotations

import ipaddress
import logging
import urllib.parse
from collections.abc import Iterable
from datetime import UTC, datetime, timedelta
from http import HTTPStatus
from typing import TYPE_CHECKING, Annotated, Final
from uuid import UUID, uuid4

import jwt
from aiohttp import hdrs, web
from pydantic import AnyUrl, Field, field_validator

from ai.backend.appproxy.common.defs import MEDIA_TYPE_HTML, MEDIA_TYPE_JSON
from ai.backend.appproxy.common.errors import (
    InvalidCredentials,
    ObjectNotFound,
)
from ai.backend.appproxy.common.types import (
    AppMode,
    CORSOptions,
    ProxyProtocol,
    PydanticResponse,
    RouteInfo,
    SessionConfig,
    WebMiddleware,
)
from ai.backend.appproxy.common.utils import mime_match, pydantic_api_handler
from ai.backend.appproxy.coordinator.api.types import ConfRequestModel
from ai.backend.appproxy.coordinator.models import Circuit, Token, Worker, add_circuit
from ai.backend.appproxy.coordinator.models.utils import execute_with_txn_retry
from ai.backend.appproxy.coordinator.types import RootContext
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.types import BackendAISchema
from ai.backend.logging.structured import StructuredLogger

if TYPE_CHECKING:
    from sqlalchemy.ext.asyncio import AsyncSession as SASession

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

_SETUP_TOKEN_LIFETIME: Final = timedelta(minutes=5)


class AddRequestModel(BackendAISchema):
    app: str
    protocol: ProxyProtocol
    envs: Annotated[dict[str, str | int | None], Field(default={})]
    args: Annotated[str | None, Field(default=None)]
    open_to_public: Annotated[bool, Field(default=False)]
    allowed_client_ips: Annotated[str | None, Field(default=None, max_length=255)]
    redirect: Annotated[str, Field(default="")]
    no_reuse: Annotated[bool, Field(default=False)]

    port: Annotated[int | None, Field(default=None)]
    subdomain: Annotated[str | None, Field(default=None)]

    @field_validator("allowed_client_ips")
    @classmethod
    def _check_allowed_client_ips(cls, value: str | None) -> str | None:
        if value is None:
            return None
        for raw in value.split(","):
            if entry := raw.strip():
                ipaddress.ip_network(entry, strict=False)
        return value


class ProxyRequestModel(AddRequestModel):
    token: str
    session_id: UUID


class AddResponseModel(BackendAISchema):
    code: int
    url: AnyUrl


class ProxyResponseModel(BackendAISchema):
    redirect_url: AnyUrl
    reuse: bool


class TokenBodyModel(ConfRequestModel):
    exp: int


def _sign_setup_token(token_id: UUID, circuit_id: UUID, redirect: str, jwt_secret: str) -> str:
    return jwt.encode(
        {
            "id": str(token_id),
            "version": "v2",  # TODO: add support for v1
            "redirect": redirect,
            "circuit": str(circuit_id),
            "jti": str(uuid4()),
            "exp": datetime.now(UTC) + _SETUP_TOKEN_LIFETIME,
        },
        jwt_secret,
        algorithm="HS256",
    )


@pydantic_api_handler(AddRequestModel, is_deprecated=True)
async def add(request: web.Request, params: AddRequestModel) -> PydanticResponse[AddResponseModel]:
    """
    Deprecated: only for legacy applications. Just call `proxy` API directly.
    Returns URL to AppProxy's `proxy` API handler.
    """
    root_ctx: RootContext = request.app["_root.context"]

    coordinator_config = root_ctx.local_config.proxy_coordinator
    base_url = coordinator_config.advertise_base_url
    qdict = {
        **params.model_dump(mode="json", exclude_defaults=True),
        "token": request.match_info["token"],
        "session_id": request.match_info["session_id"],
    }
    return PydanticResponse(
        AddResponseModel(
            code=200, url=AnyUrl(f"{base_url}/v2/proxy/auth?{urllib.parse.urlencode(qdict)}")
        ),
        headers={"Access-Control-Allow-Origin": "*", "Access-Control-Expose-Headers": "*"},
    )


@pydantic_api_handler(ProxyRequestModel)
async def proxy(
    request: web.Request, params: ProxyRequestModel
) -> PydanticResponse[ProxyResponseModel] | web.Response:
    """
    Assigns worker to host proxy app and starts proxy process.
    When `Accept` HTTP header is set to `application/json` access information to worker will be handed out inside response body;
    otherwise coordinator will try to automatically redirect callee via `Location: ` response header.
    """

    existing_circuit: Circuit | None = None
    reuse = False

    root_ctx: RootContext = request.app["_root.context"]
    session_id = params.session_id
    try:
        token_id = UUID(params.token)
    except ValueError:
        # A token that is not a UUID cannot exist, so it is rejected like a missing one.
        raise ObjectNotFound(object_name="token") from None

    async with root_ctx.db.begin_readonly_session() as sess:
        token = await Token.get(sess, token_id)

    if token.session_id != session_id:
        log.trace(
            "requested session does not match the token",
            session_id=session_id,
            token_session_id=token.session_id,
        )
        raise InvalidCredentials("E20007: Session ID mismatch")

    if not params.no_reuse:
        async with root_ctx.db.begin_readonly_session() as sess:
            try:
                existing_circuit = await Circuit.find(
                    sess,
                    token.session_id,
                    params.app,
                    params.open_to_public,
                    params.allowed_client_ips,
                )
            except ObjectNotFound:
                existing_circuit = None

    if existing_circuit:
        reuse = True
        routes = existing_circuit.route_info
        async with root_ctx.db.begin_readonly_session() as sess:
            worker = await Worker.get(sess, existing_circuit.worker)
        log.debug("reusing existing circuit {}", existing_circuit.id)
        circuit = existing_circuit
    else:
        routes = [
            RouteInfo(
                session_id=token.session_id,
                session_name=None,
                kernel_host=token.kernel_host,
                kernel_port=token.kernel_port,
                protocol=params.protocol,
                traffic_ratio=1.0,
                route_id=None,
            )
        ]

        log.debug("protocol: {} ({})", params.protocol, type(params.protocol))
        # Map application-level protocols to transport-level protocols for worker selection
        if params.protocol == ProxyProtocol.PREOPEN:
            log.debug("overriding PREOPEN to HTTP")
            params.protocol = ProxyProtocol.HTTP
        elif params.protocol in (ProxyProtocol.VNC, ProxyProtocol.RDP):
            log.debug("overriding {} to TCP", params.protocol)
            params.protocol = ProxyProtocol.TCP

        async def _update(sess: SASession) -> tuple[Circuit, Worker]:
            circuit, worker = await add_circuit(
                sess,
                SessionConfig(
                    id=SessionID(token.session_id),
                    user_uuid=UserID(token.user_uuid),
                    project_id=ProjectID(token.group_id),
                    access_key=token.access_key,
                    domain_name=token.domain_name,
                ),
                None,
                params.app,
                params.protocol,
                AppMode.INTERACTIVE,
                routes,
                envs=params.envs,
                args=params.args,
                open_to_public=params.open_to_public,
                allowed_client_ips=params.allowed_client_ips,
                preferred_port=params.port,
                preferred_subdomain=params.subdomain,
            )
            return circuit, worker

        async with root_ctx.db.connect() as db_conn:
            circuit, worker = await execute_with_txn_retry(
                _update, root_ctx.db.begin_session, db_conn
            )
        log.debug("created new circuit {}", circuit.id)

    await root_ctx.circuit_manager.initialize_circuits([circuit])
    log.debug("Circuit is set (id:{})", str(circuit.id))
    qdict = {
        "token": _sign_setup_token(
            token.id, circuit.id, params.redirect, root_ctx.local_config.secrets.jwt_secret
        ),
    }

    app_url = f"{worker.api_endpoint}/setup?{urllib.parse.urlencode(qdict)}"
    log.debug("Redirect URL created: {}", app_url)

    accept = request.headers.get(hdrs.ACCEPT, MEDIA_TYPE_HTML)
    if mime_match(accept, MEDIA_TYPE_JSON, strict=True):
        # Web browsers block redirect between cross-origins if Access-Control-Allow-Origin value is set to a concrete Origin instead of wildcard;
        # Hence we need to send "*" as allowed origin manually, instead of benefiting from aiohttp-cors
        return PydanticResponse(
            ProxyResponseModel(
                redirect_url=AnyUrl(app_url),
                # Current version of WebUI always expects this to be False for TCP protocols
                reuse=reuse if params.protocol != ProxyProtocol.TCP else False,
            ),
            headers={"Access-Control-Allow-Origin": "*", "Access-Control-Expose-Headers": "*"},
        )
    status = HTTPStatus.PERMANENT_REDIRECT
    return web.Response(
        status=status,
        headers={"Location": app_url},
        # Legacy body that aiohttp's HTTP*Redirect filled in.
        text=f"{status.value}: {status.phrase}",
    )


async def init(_app: web.Application) -> None:
    pass


async def shutdown(_app: web.Application) -> None:
    pass


def create_app(
    _default_cors_options: CORSOptions,
) -> tuple[web.Application, Iterable[WebMiddleware]]:
    app = web.Application()
    app["prefix"] = "v2/proxy"
    app.on_startup.append(init)
    app.on_shutdown.append(shutdown)
    app.router.add_route("GET", "/{token}/{session_id}/add", add)
    app.router.add_route("GET", "/auth", proxy)
    return app, []
