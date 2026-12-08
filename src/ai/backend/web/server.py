from __future__ import annotations

import asyncio
import json
import logging.config
import os
import re
import signal
import socket
import ssl
import sys
import traceback
import uuid
from collections.abc import (
    AsyncGenerator,
    AsyncIterator,
    Callable,
    Mapping,
    MutableMapping,
    Sequence,
)
from contextlib import AsyncExitStack, asynccontextmanager
from datetime import UTC, datetime
from functools import partial
from http import HTTPStatus
from pathlib import Path
from pprint import pprint
from typing import Any, Final, cast

import aiohttp
import aiohttp_cors
import aiotools
import click
import jinja2
import jwt
import tomli
import uvloop
from aiohttp import web
from setproctitle import setproctitle
from yarl import URL

from ai.backend.client.config import APIConfig
from ai.backend.client.exceptions import BackendAPIError, BackendClientError
from ai.backend.client.request import Request
from ai.backend.client.session import AsyncSession as APISession
from ai.backend.client.v2.auth import NoAuth
from ai.backend.client.v2.config import ClientConfig as V2ClientConfig
from ai.backend.client.v2.registry import BackendAIClientRegistry
from ai.backend.common import config
from ai.backend.common.clients.http_client.client_pool import ClientPool
from ai.backend.common.clients.valkey_client.sentinel_monitor.monitor_set import SentinelMonitorSet
from ai.backend.common.clients.valkey_client.valkey_rate_limit.client import ValkeyRateLimitClient
from ai.backend.common.clients.valkey_client.valkey_session.client import ValkeySessionClient
from ai.backend.common.defs import REDIS_RATE_LIMIT_DB, RedisRole
from ai.backend.common.dto.internal.health import (
    ConnectivityCheckResponse,
    HealthResponse,
    HealthStatus,
)
from ai.backend.common.dto.manager.auth.request import UpdatePasswordNoAuthRequest
from ai.backend.common.dto.manager.auth.types import (
    AuthResponse,
    AuthSuccessResponse,
    RequireTwoFactorAuthResponse,
    RequireTwoFactorRegistrationResponse,
)
from ai.backend.common.endpoint_pool.exceptions import NoHealthyEndpointError
from ai.backend.common.endpoint_pool.pool import HealthyEndpointPool
from ai.backend.common.endpoint_pool.strategy import build_endpoint_selection_strategy
from ai.backend.common.endpoint_pool.types import AcquiredEndpoint, EndpointPoolSpec
from ai.backend.common.exception import MalformedRequestBody
from ai.backend.common.health_checker.checkers.valkey import ValkeyHealthChecker
from ai.backend.common.health_checker.probe import HealthProbe, HealthProbeOptions
from ai.backend.common.health_checker.types import ComponentId
from ai.backend.common.json import load_json
from ai.backend.common.middlewares.exception import general_exception_middleware
from ai.backend.common.middlewares.request_id import request_id_middleware
from ai.backend.common.msgpack import DEFAULT_PACK_OPTS, DEFAULT_UNPACK_OPTS
from ai.backend.common.networking import force_threaded_dns_resolver
from ai.backend.common.process.child_exit import ChildExitMonitor, ChildStatus
from ai.backend.common.types import ReadableCIDR
from ai.backend.common.web.session import (
    Session,
    extra_config_headers,
    get_session,
    get_time,
)
from ai.backend.common.web.session import setup as setup_session
from ai.backend.common.web.session.redis_storage import RedisStorage
from ai.backend.logging import Logger, LogLevel
from ai.backend.logging.otel import (
    LegacyOtelLogging,
    OpenTelemetrySpec,
    apply_otel_tracer,
    build_otel_server_middleware,
    instrument_aiohttp_client,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.logging.structured_otel import StructuredOtelLogging
from ai.backend.web.clients.apollo_router_pool import (
    ApolloRouterEndpointsHealthChecker,
    ApolloRouterPoolGateHealthChecker,
)
from ai.backend.web.clients.manager_pool import (
    ManagerEndpointsHealthChecker,
    ManagerPoolGateHealthChecker,
)
from ai.backend.web.config.unified import EventLoopType, ServiceMode, WebServerUnifiedConfig
from ai.backend.web.errors import ManagerConnectionUnavailable, UnauthenticatedError
from ai.backend.web.ratelimit import manager_proxy_rate_limited
from ai.backend.web.security import SecurityPolicy, csp_nonce_var, security_policy_middleware

from . import __version__, user_agent
from .auth import (
    TRUSTED_PROXY_NETWORKS_KEY,
    build_forwarding_headers,
    fill_forwarding_hdrs_to_api_session,
    get_api_session,
    get_client_ip,
)
from .errors import (
    AlreadyLoggedInError,
    InvalidAPIConfigurationError,
    LoginBlockedError,
    MissingAuthTokenError,
    MissingRequestParameterError,
    ProxyTargetUnreachableError,
    StaticFileNotFoundError,
    UnexpectedAuthResponseError,
)
from .proxy import (
    apollo_router_handler,
    decrypt_payload,
    web_handler,
    web_plugin_handler,
    websocket_handler,
)
from .proxy import (
    pipeline_handler as pipeline_request_handler,
)
from .template import build_template_environment

log = StructuredLogger(logging.getLogger(__spec__.name))

# The aiohttp graceful drain a worker may legitimately spend in `runner.cleanup()`.
RUNNER_SHUTDOWN_TIMEOUT: Final = 60.0
# Extra time the supervisor waits after the drain before it kills a worker.
SHUTDOWN_CLEANUP_MARGIN: Final = 5.0

PROXIED_HTTP_METHODS: Final = ("HEAD", "GET", "PUT", "POST", "PATCH", "DELETE")


cache_patterns = {
    r"\.(?:manifest|appcache|html?|xml|json|ini|toml)$": {
        "Cache-Control": "no-store",
    },
    r"(?:backend.ai-webui.js)$": {
        "Cache-Control": "no-store",
    },
    r"\.(?:jpg|jpeg|gif|png|ico|cur|gz|svg|svgz|mp4|ogg|ogv|webm|htc|woff|woff2)$": {
        "Cache-Control": "max-age=259200, public",
    },
    r"\.(?:css|js)$": {
        "Cache-Control": "max-age=86400, public, must-revalidate, proxy-revalidate",
    },
    r"\.(?:py|log?|txt)$": {
        "Cache-Control": "no-store",
    },
}
_cache_patterns = {re.compile(k): v for k, v in cache_patterns.items()}


def apply_cache_headers(response: web.StreamResponse, path: str) -> web.StreamResponse:
    for regex, headers in _cache_patterns.items():
        mo = regex.search(path)
        if mo is not None:
            response.headers.update(headers)
            break
    return response


async def static_handler(request: web.Request) -> web.StreamResponse:
    request_path = request.match_info["path"]
    config = cast(WebServerUnifiedConfig, request.app["config"])
    static_path = config.service.static_path
    file_path = (static_path / request_path).resolve()
    try:
        relative_path = file_path.relative_to(static_path)
    except (ValueError, FileNotFoundError) as e:
        raise StaticFileNotFoundError() from e
    if relative_path.as_posix() in {
        "stats",
        "config.ini",
        "version.json",
    } or file_path.name.endswith((
        ".js.map",
        ".css.map",
    )):
        raise StaticFileNotFoundError()
    if file_path.is_file():
        return apply_cache_headers(web.FileResponse(file_path), request_path)
    raise StaticFileNotFoundError()


async def config_toml_handler(request: web.Request) -> web.Response:
    """Serve the WebUI config. Before login only the fields the login screen reads are
    rendered; the rest appears once the session is authenticated."""
    session = await get_session(request)
    config = cast(WebServerUnifiedConfig, request.app["config"])
    force_protocol = config.service.force_endpoint_protocol
    if force_protocol is None:
        scheme = request.scheme
    else:
        scheme = str(force_protocol)
    j2env: jinja2.Environment = request.app["j2env"]
    tpl = j2env.get_template("config.toml.j2")
    config_content = tpl.render({
        "endpoint_url": f"{scheme}://{request.host}",  # must be absolute
        "config": config.model_dump(by_alias=True),
        "authenticated": bool(session.get("authenticated", False)),
    })
    response = web.Response(text=config_content, content_type="text/plain")
    # The body depends on the session, so a shared cache must not keep it.
    response.headers["Cache-Control"] = "no-store"
    return response


async def version_json_handler(request: web.Request) -> web.StreamResponse:
    session = await get_session(request)
    if not session.get("authenticated", False):
        raise UnauthenticatedError()
    config = cast(WebServerUnifiedConfig, request.app["config"])
    return apply_cache_headers(
        web.FileResponse(config.service.static_path / "version.json"), "version.json"
    )


async def console_handler(request: web.Request) -> web.StreamResponse:
    request_path = request.match_info["path"]
    config = cast(WebServerUnifiedConfig, request.app["config"])
    static_path = config.service.static_path
    file_path = (static_path / request_path).resolve()
    # SECURITY: only allow reading files under static_path
    try:
        relative_path = file_path.relative_to(static_path)
    except (ValueError, FileNotFoundError) as e:
        raise web.HTTPNotFound(
            text=json.dumps({
                "type": "https://api.backend.ai/probs/generic-not-found",
                "title": "Not Found",
            }),
            content_type="application/problem+json",
        ) from e
    if relative_path.as_posix() in {
        "stats",
        "config.ini",
        "version.json",
    } or file_path.name.endswith((
        ".js.map",
        ".css.map",
    )):
        raise StaticFileNotFoundError()
    index_path = (static_path / "index.html").resolve()
    if file_path.is_file() and file_path != index_path:
        return apply_cache_headers(web.FileResponse(file_path), request_path)
    # Serve index.html for both direct requests and the SPA URL-routing fallback.
    # Render the per-request CSP nonce into the template so it matches the nonce
    # advertised in the Content-Security-Policy header.
    index_template: str = request.app["webui_index_template"]
    rendered = index_template.replace("{{nonce}}", csp_nonce_var.get())
    response = web.Response(text=rendered, content_type="text/html")
    return apply_cache_headers(response, "index.html")


async def update_password_no_auth(request: web.Request) -> web.Response:
    config = cast(WebServerUnifiedConfig, request.app["config"])
    client_ip = get_client_ip(request)
    try:
        text = await request.text()
        creds = json.loads(text)
    except json.JSONDecodeError as e:
        log.trace("login request body is not valid JSON: {}", e)
        creds = {}

    for param in ("username", "current_password", "new_password"):
        if creds.get(param) is None:
            raise MissingRequestParameterError(param)

    result: dict[str, Any] = {
        "data": None,
        "password_changed_at": None,
    }

    manager_pool = cast(HealthyEndpointPool, request.app["manager_pool"])
    registries = cast(
        Mapping[str, BackendAIClientRegistry], request.app["no_auth_client_registries"]
    )
    try:
        # Pick a healthy endpoint from the pool and use its pre-built no-auth
        # registry, instead of pinning to endpoint[0].
        async with manager_pool.acquire() as acquired:
            resp = await registries[acquired.endpoint].auth.update_password_no_auth(
                UpdatePasswordNoAuthRequest(
                    domain=config.api.domain,
                    username=creds["username"],
                    current_password=creds["current_password"],
                    new_password=creds["new_password"],
                ),
                extra_headers=build_forwarding_headers(request),
            )
        result["password_changed_at"] = resp.password_changed_at
        log.trace(
            "password update succeeded (email: {}, ip: {})",
            creds["username"],
            client_ip,
        )
    except NoHealthyEndpointError as e:
        raise ManagerConnectionUnavailable(extra_msg=e.extra_msg) from e
    except BackendClientError as e:
        # This is error, not failed login, so we should not update login history.
        raise ProxyTargetUnreachableError() from e
    except BackendAPIError as e:
        log.trace(
            "password update failed (email: {}, ip: {}): {}",
            creds["username"],
            client_ip,
            e,
        )
        result["data"] = {
            "type": e.data.get("type"),
            "title": e.data.get("title"),
            "details": e.data.get("msg"),
        }
        return web.json_response(result, status=e.status)
    return web.json_response(result)


def _bind_session_to_manager_token(session: Session, session_token: str | None) -> None:
    # Use Manager's session_token as session identity so the aiohttp session cookie
    # matches the login_sessions row, allowing logout to delete the correct row.
    # Bypass set_new_identity() since the session may not be new (e.g., browser has
    # a cookie from a previous failed attempt).
    if not session_token:
        return
    session._identity = session_token
    session._new = True


async def _check_login_session_database(
    valkey_client: ValkeySessionClient, session_db: int, session_token: str | None
) -> None:
    # The manager has just written the login session to `auth.login-session-db`.
    if not session_token:
        return
    if await valkey_client.get_login_session(session_token) is None:
        log.error(
            "login session written by the manager is not in the session database; "
            "session.redis.db differs from the manager's auth.login-session-db",
            session_db=session_db,
        )


def build_cors_options(
    allowed_origins: Sequence[str], *, allow_all_origins: bool = False
) -> dict[str, aiohttp_cors.ResourceOptions]:
    origins: Sequence[str] = ["*"] if allow_all_origins else allowed_origins
    return {
        origin: aiohttp_cors.ResourceOptions(  # type: ignore[no-untyped-call]
            allow_credentials=True, allow_methods="*", expose_headers="*", allow_headers="*"
        )
        for origin in origins
    }


async def login_check_handler(request: web.Request) -> web.Response:
    session = await get_session(request)
    authenticated = bool(session.get("authenticated", False))
    public_data = None
    if authenticated:
        stored_token = session["token"]
        public_data = {
            "access_key": stored_token["access_key"],
            "role": stored_token["role"],
            "status": stored_token.get("status"),
        }
    return web.json_response({
        "authenticated": authenticated,
        "data": public_data,
        "session_id": session.identity,  # temporary wsproxy interop patch
    })


async def _authorize_via_anonymous_session(
    request: web.Request,
    acquired_endpoint: AcquiredEndpoint,
    config: WebServerUnifiedConfig,
    *,
    username: str,
    password: str,
    extra_args: Mapping[str, Any],
    forward_cookies: bool = False,
) -> AuthResponse:
    """Authorize anonymously against the given (pool-acquired) Manager endpoint.

    Endpoint selection stays with the caller, which acquires ``acquired_endpoint``
    from ``manager_pool`` and keeps this call inside the acquire context.
    """
    anon_api_config = APIConfig(
        domain=config.api.domain,
        endpoint=acquired_endpoint.endpoint,
        access_key="",
        secret_key="",  # anonymous session
        user_agent=user_agent,
        skip_sslcert_validation=not config.api.ssl_verify,
    )
    if not anon_api_config.is_anonymous:
        raise InvalidAPIConfigurationError(
            "Anonymous API configuration is not properly initialized."
        )
    async with APISession(config=anon_api_config) as api_session:
        fill_forwarding_hdrs_to_api_session(request, api_session)
        if forward_cookies:
            api_session.aiohttp_session.cookie_jar.update_cookies(request.cookies)
        return await api_session.User.authorize(username, password, extra_args=extra_args)


async def login_handler(request: web.Request) -> web.Response:
    config = cast(WebServerUnifiedConfig, request.app["config"])
    session = await get_session(request)
    if session.get("authenticated", False):
        raise web.HTTPBadRequest(
            text=json.dumps({
                "type": "https://api.backend.ai/probs/generic-bad-request",
                "title": "You have already logged in.",
            }),
            content_type="application/problem+json",
        )
    session.update_creation_time()
    request_headers = extra_config_headers.check(request.headers)
    secure_context = request_headers.get("X-BackendAI-Encoded", None)
    client_ip = get_client_ip(request)
    if not secure_context:
        # For non-encrypted requests, just read the body as-is.
        # Encrypted requests are handled by the `decrypt_payload` middleware.
        request["payload"] = await request.text()
    try:
        creds = json.loads(request["payload"])
    except json.JSONDecodeError as e:
        log.trace("login request body is not valid JSON: {}", e)
        creds = {}
    if "username" not in creds or not creds["username"]:
        raise web.HTTPBadRequest(
            text=json.dumps({
                "type": "https://api.backend.ai/probs/invalid-api-params",
                "title": "You must provide the username field.",
            }),
            content_type="application/problem+json",
        )
    if "password" not in creds or not creds["password"]:
        raise web.HTTPBadRequest(
            text=json.dumps({
                "type": "https://api.backend.ai/probs/invalid-api-params",
                "title": "You must provide the password field.",
            }),
            content_type="application/problem+json",
        )
    result: MutableMapping[str, Any] = {
        "authenticated": False,
        "data": None,
    }

    valkey_client: ValkeySessionClient = request.app["redis"]
    BLOCK_TIME = config.session.login_block_time

    # Block login after too many failures. The history key expires BLOCK_TIME
    # after the last counted failure, so an existing key is never stale.
    ALLOWED_FAIL_COUNT = config.session.login_allowed_fail_count
    login_history_bytes = await valkey_client.get_login_history(creds["username"])
    login_fail_count = 0
    if login_history_bytes:
        login_history = load_json(login_history_bytes)
        login_fail_count = login_history.get("login_fail_count", 0)
    if login_fail_count >= ALLOWED_FAIL_COUNT:
        log.trace(
            "login blocked after consecutive failures (email: {}, count: {}, ip: {})",
            creds["username"],
            login_fail_count,
            client_ip,
        )
        raise LoginBlockedError()

    manager_pool = cast(HealthyEndpointPool, request.app["manager_pool"])
    try:
        extra_args = {}
        extra_keys = set(creds.keys()) ^ {"username", "password"}
        for extra_key in extra_keys:
            extra_args[extra_key] = creds[extra_key]
        async with manager_pool.acquire() as acquired_endpoint:
            auth_result = await _authorize_via_anonymous_session(
                request,
                acquired_endpoint,
                config,
                username=creds["username"],
                password=creds["password"],
                extra_args=extra_args,
            )
        match auth_result:
            case AuthSuccessResponse():
                token = auth_result
                stored_token = {
                    "type": "keypair",
                    "access_key": token.access_key,
                    "secret_key": token.secret_key,
                    "role": token.role,
                    "status": token.status,
                    "user_id": str(token.user_id),
                }
                public_return = {
                    "access_key": token.access_key,
                    "role": token.role,
                    "status": token.status,
                }
                _bind_session_to_manager_token(session, token.session_token)
                await _check_login_session_database(
                    valkey_client, config.session.redis.db, token.session_token
                )
                session["authenticated"] = True
                session["token"] = stored_token  # store full token
                result["authenticated"] = True
                result["data"] = public_return  # store public info from token
                await valkey_client.clear_login_block(creds["username"])
                log.trace(
                    "login succeeded (email: {}, ip: {})",
                    creds["username"],
                    client_ip,
                )
            case RequireTwoFactorRegistrationResponse():
                result["authenticated"] = False
                result["data"] = {
                    "type": "https://api.backend.ai/probs/require-totp-registration",
                    "title": "Two-Factor Authentication registration required.",
                    "details": "You must register Two-Factor Authentication.",
                    "two_factor_registration_token": auth_result.token,
                }
                return web.json_response(result)
            case RequireTwoFactorAuthResponse():
                result["authenticated"] = False
                result["data"] = {
                    "type": "https://api.backend.ai/probs/require-totp-authentication",
                    "title": "Two-Factor Authentication needed.",
                    "details": "You must authenticate using Two-Factor Authentication.",
                }
                return web.json_response(result)
            case _:
                raise UnexpectedAuthResponseError(
                    f"Unexpected auth result type: {type(auth_result)}"
                )
    except NoHealthyEndpointError as e:
        raise ManagerConnectionUnavailable(extra_msg=e.extra_msg) from e
    except BackendClientError as e:
        # This is error, not failed login, so we should not update login history.
        raise ProxyTargetUnreachableError() from e
    except BackendAPIError as e:
        log.trace(
            "login failed (email: {}, ip: {}): {}",
            creds["username"],
            client_ip,
            e,
        )
        result["authenticated"] = False
        result["data"] = {
            "type": e.data.get("type"),
            "title": e.data.get("title"),
            "details": e.data.get("msg"),
        }
        session["authenticated"] = False
        if e.status == 401:
            await valkey_client.record_login_failure(
                creds["username"], BLOCK_TIME, ALLOWED_FAIL_COUNT
            )
        return web.json_response(result, status=e.status)
    return web.json_response(result)


async def logout_handler(request: web.Request) -> web.Response:
    session = await get_session(request)
    session_token = session.identity

    # The manager authenticates /auth/logout, so sign it with the session's keypair
    # before invalidating the session drops that keypair.
    if session_token and session.get("authenticated", False):
        manager_pool = cast(HealthyEndpointPool, request.app["manager_pool"])
        try:
            async with manager_pool.acquire() as acquired:
                api_session = await get_api_session(request, acquired)
                async with api_session:
                    fill_forwarding_hdrs_to_api_session(request, api_session)
                    rqst = Request("POST", "/auth/logout")
                    rqst.set_json({"session_token": session_token})
                    async with rqst.fetch():
                        pass
        except Exception:
            log.warning("failed to invalidate the login session on the manager", exc_info=True)

    session.invalidate()
    return web.Response()


async def extend_login_session(request: web.Request) -> web.Response:
    config = cast(WebServerUnifiedConfig, request.app["config"])
    login_session_extension_sec = cast(int, config.session.login_session_extension_sec)

    current = get_time()
    session = await get_session(request)
    if not session.get("authenticated", False):
        raise UnauthenticatedError()

    session.expiration_dt = current + login_session_extension_sec
    expires = datetime.fromtimestamp(session.expiration_dt, tz=UTC).isoformat()

    result = {"status": 201, "expires": expires}
    return web.json_response(result)


def _build_web_health_response(connectivity: ConnectivityCheckResponse) -> web.Response:
    """Detail /health — always 200; informational tier failures reported as
    DEGRADED in the body but not surfaced via HTTP status."""
    response = HealthResponse(
        status=HealthStatus.OK if connectivity.overall_healthy else HealthStatus.DEGRADED,
        component="webserver",
        connectivity=connectivity,
    )
    return web.json_response(response.model_dump(mode="json"))


def _build_web_probe_response(connectivity: ConnectivityCheckResponse) -> web.Response:
    """/livez, /readyz — 503 when any gating check fails so K8s probes trip."""
    is_healthy = connectivity.overall_healthy
    response = HealthResponse(
        status=HealthStatus.OK if is_healthy else HealthStatus.ERROR,
        component="webserver",
        connectivity=connectivity,
    )
    return web.json_response(
        response.model_dump(mode="json"),
        status=HTTPStatus.OK if is_healthy else HTTPStatus.SERVICE_UNAVAILABLE,
    )


async def check_health(request: web.Request) -> web.Response:
    """Aggregated health (union of liveness and readiness)."""
    request["do_not_print_access_log"] = True
    health_probe: HealthProbe = request.app["health_probe"]
    connectivity = await health_probe.get_connectivity_status()
    return _build_web_health_response(connectivity)


async def check_livez(request: web.Request) -> web.Response:
    """Liveness probe — only liveness-registered checkers."""
    request["do_not_print_access_log"] = True
    health_probe: HealthProbe = request.app["health_probe"]
    connectivity = await health_probe.get_liveness_status()
    return _build_web_probe_response(connectivity)


async def check_readyz(request: web.Request) -> web.Response:
    """Readiness probe — only readiness-registered checkers."""
    request["do_not_print_access_log"] = True
    health_probe: HealthProbe = request.app["health_probe"]
    connectivity = await health_probe.get_readiness_status()
    return _build_web_probe_response(connectivity)


async def webserver_healthcheck(_request: web.Request) -> web.Response:
    return web.json_response({"details": "Success"})


def _claimed_user_id(auth_token: str) -> uuid.UUID | None:
    try:
        # Skip signature verification only to read the claimed user ID for logging.
        payload = jwt.decode(auth_token, options={"verify_signature": False})
        return uuid.UUID(payload["user"])
    except (jwt.PyJWTError, KeyError, ValueError, TypeError, AttributeError):
        return None


async def token_login_handler(request: web.Request) -> web.Response:
    config = cast(WebServerUnifiedConfig, request.app["config"])

    # Check browser session exists.
    session = await get_session(request)
    if session.get("authenticated", False):
        raise AlreadyLoggedInError()

    # Check if auth token is delivered via request body or cookie.
    try:
        rqst_data: dict[str, Any] = await request.json()
    except json.JSONDecodeError as e:
        log.trace("token login request body is not valid JSON: {}", e)
        raise MalformedRequestBody() from e
    auth_token_name = config.api.auth_token_name
    auth_token = rqst_data.get(auth_token_name)
    if not auth_token:
        auth_token = request.cookies.get(auth_token_name)
    if not auth_token:
        raise MissingAuthTokenError()

    # Login with the token.
    # We do not pose consecutive login failure for this handler since
    # user may frequently click edu-api launcher button.
    result: MutableMapping[str, Any] = {
        "authenticated": False,
        "data": None,
    }
    manager_pool = cast(HealthyEndpointPool, request.app["manager_pool"])
    # Instead of email and password, token will be used for user auth.
    # The purpose of token login is to authenticate a client, typically a browser, using a
    # separate token referred to as `sToken`, rather than using user's email and password.
    # However, the `api_session.User.authorize` SDK requires email and password as
    # parameters, so we just pass fake (arbitrary) email and password which are placeholders
    # in token-based login. Each authorize hook plugin will deal with various type of
    # `sToken` and related parameters to authorize a user. In this process, email and
    # password do not play any role.
    extra_args = {**rqst_data, auth_token_name: auth_token}
    try:
        async with manager_pool.acquire() as acquired_endpoint:
            auth_result = await _authorize_via_anonymous_session(
                request,
                acquired_endpoint,
                config,
                username="fake-email",
                password="fake-pwd",
                extra_args=extra_args,
                forward_cookies=True,
            )
        match auth_result:
            case AuthSuccessResponse():
                token = auth_result
            case RequireTwoFactorRegistrationResponse():
                result["authenticated"] = False
                result["data"] = {
                    "type": "https://api.backend.ai/probs/require-totp-registration",
                    "title": "Two-Factor Authentication registration required.",
                    "details": "You must register Two-Factor Authentication.",
                    "two_factor_registration_token": auth_result.token,
                }
                return web.json_response(result)
            case RequireTwoFactorAuthResponse():
                result["authenticated"] = False
                result["data"] = {
                    "type": "https://api.backend.ai/probs/require-totp-authentication",
                    "title": "Two-Factor Authentication needed.",
                    "details": "You must authenticate using Two-Factor Authentication.",
                }
                return web.json_response(result)
            case _:
                raise UnexpectedAuthResponseError(
                    f"Unexpected auth result type: {type(auth_result)}"
                )
        stored_token = {
            "type": "keypair",
            "access_key": token.access_key,
            "secret_key": token.secret_key,
            "role": token.role,
            "status": token.status,
            "user_id": str(token.user_id),
        }
        public_return = {
            "access_key": token.access_key,
            "role": token.role,
            "status": token.status,
        }
        _bind_session_to_manager_token(session, token.session_token)
        await _check_login_session_database(
            request.app["redis"], config.session.redis.db, token.session_token
        )
        session["authenticated"] = True
        session["token"] = stored_token  # store full token
        result["authenticated"] = True
        result["data"] = public_return  # store public info from token
    except NoHealthyEndpointError as e:
        raise ManagerConnectionUnavailable(extra_msg=e.extra_msg) from e
    except BackendClientError as e:
        raise ProxyTargetUnreachableError() from e
    except BackendAPIError as e:
        log.trace(
            "token login failed", status=e.status, claimed_user_id=_claimed_user_id(auth_token)
        )
        result["authenticated"] = False
        result["data"] = {
            "type": e.data.get("type"),
            "title": e.data.get("title"),
            "details": e.data.get("msg"),
        }
        session["authenticated"] = False
    return web.json_response(result)


@aiotools.server_context
async def server_main_logwrapper(
    loop: asyncio.AbstractEventLoop,
    pidx: int,
    _args: Sequence[Any],
) -> AsyncGenerator[Any, signal.Signals]:
    setproctitle(f"backend.ai: webserver worker-{pidx}")
    child_status: ChildStatus = _args[2][pidx]
    child_status.publish_pid()
    config: WebServerUnifiedConfig = _args[0]
    log_endpoint = _args[1]
    logger = Logger(
        config.logging,
        is_master=False,
        log_endpoint=log_endpoint,
        msgpack_options={
            "pack_opts": DEFAULT_PACK_OPTS,
            "unpack_opts": DEFAULT_UNPACK_OPTS,
        },
    )
    try:
        with logger:
            async with server_main(loop, pidx, _args):
                yield
            child_status.mark_clean_shutdown()
    except Exception:
        traceback.print_exc(file=sys.stderr)


@asynccontextmanager
async def redis_ctx(
    config: WebServerUnifiedConfig,
    app: web.Application,
    pidx: int,
) -> AsyncGenerator[None]:
    # This is the desired keepalive configuration,
    # but valkey-glide does not provide explicit option to set them.
    keepalive_options = {}
    if (_TCP_KEEPIDLE := getattr(socket, "TCP_KEEPIDLE", None)) is not None:
        keepalive_options[_TCP_KEEPIDLE] = 20
    if (_TCP_KEEPINTVL := getattr(socket, "TCP_KEEPINTVL", None)) is not None:
        keepalive_options[_TCP_KEEPINTVL] = 5
    if (_TCP_KEEPCNT := getattr(socket, "TCP_KEEPCNT", None)) is not None:
        keepalive_options[_TCP_KEEPCNT] = 3

    valkey_profile_target = config.session.redis.to_valkey_profile_target()
    valkey_target = valkey_profile_target.profile_target(RedisRole.STATISTICS)
    rate_limit_valkey_target = valkey_profile_target.profile_target(RedisRole.RATE_LIMIT)
    sentinel_monitors = SentinelMonitorSet(valkey_profile_target.targets())
    await sentinel_monitors.start()
    try:
        # Create ValkeySessionClient for session management
        valkey_session_client = await ValkeySessionClient.create(
            valkey_target=valkey_target,
            db_id=config.session.redis.db,
            human_readable_name="web.session",
            sentinel_monitor=sentinel_monitors.monitor_for(valkey_target),
        )
        # Keep app["redis"] key for compatibility
        app["redis"] = valkey_session_client

        valkey_rate_limit_client = await ValkeyRateLimitClient.create(
            valkey_target=rate_limit_valkey_target,
            db_id=REDIS_RATE_LIMIT_DB,
            human_readable_name="web.ratelimit",
            sentinel_monitor=sentinel_monitors.monitor_for(rate_limit_valkey_target),
        )
        app["valkey_rate_limit"] = valkey_rate_limit_client

        if pidx == 0 and config.session.flush_on_startup:
            await valkey_session_client.flush_all_sessions()
            log.info("session storage flushed")

        if config.session.login_session_extension_sec is None:
            config.session.login_session_extension_sec = config.session.max_age
        redis_storage = RedisStorage(
            valkey_session_client,
            max_age=config.session.max_age,
            secure=config.security.cookie_secure,
            samesite=config.security.cookie_samesite.value,
        )
        setup_session(app, redis_storage)
        try:
            yield
        finally:
            await valkey_rate_limit_client.close()
            await valkey_session_client.close()
    finally:
        await sentinel_monitors.close()


@asynccontextmanager
async def client_ctx(
    config: WebServerUnifiedConfig,
    app: web.Application,
) -> AsyncGenerator[ClientPool]:
    client_pool = ClientPool(
        lambda key: aiohttp.ClientSession(
            connector=aiohttp.TCPConnector(
                ssl=config.api.ssl_verify,
                limit=config.api.connection_limit,
            ),
            base_url=key.endpoint,
            auto_decompress=False,
            cookie_jar=aiohttp.DummyCookieJar(),
        )
    )

    async def _shutdown(_app: web.Application) -> None:
        await client_pool.close()

    # NOTE: on_shutdown handlers are invoked before other cleanups.
    app.on_shutdown.append(_shutdown)
    yield client_pool


@asynccontextmanager
async def manager_pool_ctx(
    config: WebServerUnifiedConfig,
    app: web.Application,
) -> AsyncGenerator[HealthyEndpointPool]:
    def _probe_session_factory(endpoint: str) -> aiohttp.ClientSession:
        # Used only by the pool's background readiness probe. Per-user client
        # sessions (cookies, access keys) come from app["client_pool"] and
        # stay separate so user state never leaks across requests.
        return aiohttp.ClientSession(
            connector=aiohttp.TCPConnector(
                ssl=config.api.ssl_verify,
                limit=config.api.connection_limit,
            ),
            base_url=endpoint,
            auto_decompress=False,
        )

    pool = HealthyEndpointPool(
        endpoints=[str(endpoint) for endpoint in config.api.endpoint],
        spec=EndpointPoolSpec(
            probe_path=config.api.health_check_probe_path,
            health_check_interval=config.api.health_check_interval,
            failure_threshold=config.api.health_check_failure_threshold,
            recovery_timeout=config.api.health_check_recovery_timeout,
            probe_timeout=config.api.health_check_probe_timeout,
        ),
        strategy=build_endpoint_selection_strategy(config.api.endpoint_selection_policy),
        probe_session_factory=_probe_session_factory,
    )

    async def _shutdown(_app: web.Application) -> None:
        await pool.close()

    # NOTE: on_shutdown handlers are invoked before other cleanups.
    app.on_shutdown.append(_shutdown)
    yield pool


@asynccontextmanager
async def apollo_router_pool_ctx(
    config: WebServerUnifiedConfig,
    app: web.Application,
) -> AsyncGenerator[HealthyEndpointPool]:
    """Healthy-endpoint pool for the Apollo Router (a.k.a. Hive Router) upstream.

    Mirrors :func:`manager_pool_ctx` but targets ``config.apollo_router``. Only
    constructed when ``config.apollo_router.enabled`` is true; callers should
    guard registration accordingly.
    """

    def _probe_session_factory(endpoint: str) -> aiohttp.ClientSession:
        return aiohttp.ClientSession(
            connector=aiohttp.TCPConnector(
                ssl=config.api.ssl_verify,
                limit=config.api.connection_limit,
            ),
            base_url=endpoint,
            auto_decompress=False,
        )

    pool = HealthyEndpointPool(
        endpoints=list(config.apollo_router.endpoints),
        spec=EndpointPoolSpec(
            probe_path=config.apollo_router.health_check_probe_path,
            health_check_interval=config.apollo_router.health_check_interval,
            failure_threshold=config.apollo_router.health_check_failure_threshold,
            recovery_timeout=config.apollo_router.health_check_recovery_timeout,
            probe_timeout=config.apollo_router.health_check_probe_timeout,
        ),
        strategy=build_endpoint_selection_strategy(config.apollo_router.endpoint_selection_policy),
        probe_session_factory=_probe_session_factory,
    )

    async def _shutdown(_app: web.Application) -> None:
        await pool.close()

    app.on_shutdown.append(_shutdown)
    yield pool


@asynccontextmanager
async def no_auth_client_registries_ctx(
    manager_pool: HealthyEndpointPool,
    ssl_verify: bool,
) -> AsyncGenerator[Mapping[str, BackendAIClientRegistry]]:
    """Build one no-auth v2 client registry per Manager endpoint in the pool.

    Keyed by the same endpoint strings ``manager_pool`` hands out, so the
    no-auth password reset path can use the registry of a pool-selected
    healthy endpoint instead of pinning to ``config.api.endpoint[0]``.
    """
    registries: dict[str, BackendAIClientRegistry] = {}
    try:
        for endpoint in manager_pool.all_endpoints():
            registries[endpoint] = await BackendAIClientRegistry.create(
                V2ClientConfig(
                    endpoint=URL(endpoint),
                    skip_ssl_verification=not ssl_verify,
                ),
                NoAuth(),
            )
        yield registries
    finally:
        # Best-effort close so one failing registry does not leak the others.
        await asyncio.gather(
            *(registry.close() for registry in registries.values()),
            return_exceptions=True,
        )


@asynccontextmanager
async def webapp_ctx(
    config: WebServerUnifiedConfig,
    app: web.Application,
) -> AsyncGenerator[web.Application]:
    ssl_ctx = None
    if config.service.ssl_enabled:
        ssl_ctx = ssl.create_default_context(ssl.Purpose.CLIENT_AUTH)
        ssl_ctx.load_cert_chain(
            str(config.service.ssl_cert),
            str(config.service.ssl_privkey),
        )

    request_policy_config: list[str] = config.security.request_policies
    response_policy_config: list[str] = config.security.response_policies
    csp_policy_config: Mapping[str, list[str] | None] | None = (
        config.security.csp.model_dump(by_alias=True) if config.security.csp else None
    )
    app["security_policy"] = SecurityPolicy.from_config(
        request_policy_config, response_policy_config, csp_policy_config
    )
    app["j2env"] = build_template_environment()

    manager_pool = cast(HealthyEndpointPool, app["manager_pool"])

    manager_proxy_handler = partial(web_handler, endpoint_pool=manager_pool)
    manager_web_handler = manager_proxy_rate_limited(manager_proxy_handler)
    manager_websocket_handler = manager_proxy_rate_limited(
        partial(websocket_handler, endpoint_pool=manager_pool)
    )
    manager_web_plugin_handler = partial(web_plugin_handler, endpoint_pool=manager_pool)

    anon_web_handler = manager_proxy_rate_limited(partial(manager_proxy_handler, is_anonymous=True))
    anon_web_plugin_handler = manager_proxy_rate_limited(
        partial(manager_web_plugin_handler, is_anonymous=True)
    )

    # Pipeline is a separate upstream — no health-aware pool here. A follow-up
    # will introduce one alongside ApolloRouterClientPool.
    pipeline_api_endpoint = str(config.pipeline.endpoint)
    pipeline_handler = partial(
        pipeline_request_handler,
        is_anonymous=True,
        pipeline_endpoint=pipeline_api_endpoint,
    )
    pipeline_login_handler = partial(
        pipeline_request_handler,
        is_anonymous=False,
        pipeline_endpoint=pipeline_api_endpoint,
        http_headers_to_forward_extra={"X-BackendAI-SessionID"},
    )
    pipeline_websocket_handler = partial(
        websocket_handler,
        is_anonymous=True,
        static_endpoint=pipeline_api_endpoint,
    )

    if config.security.cors_allow_all_origins:
        log.warning(
            "CORS accepts all origins with credentials; development environments only, "
            "do not enable this in production"
        )
    cors = aiohttp_cors.setup(
        app,
        defaults=build_cors_options(
            config.security.cors_allowed_origins,
            allow_all_origins=config.security.cors_allow_all_origins,
        ),
    )
    app.router.add_route("HEAD", "/func/{path:folders/_/tus/upload/.*$}", anon_web_plugin_handler)
    app.router.add_route("PATCH", "/func/{path:folders/_/tus/upload/.*$}", anon_web_plugin_handler)
    app.router.add_route(
        "OPTIONS", "/func/{path:folders/_/tus/upload/.*$}", anon_web_plugin_handler
    )
    cors.add(app.router.add_route("POST", "/server/login", login_handler))
    cors.add(app.router.add_route("POST", "/server/token-login", token_login_handler))
    cors.add(app.router.add_route("POST", "/server/login-check", login_check_handler))
    cors.add(app.router.add_route("POST", "/server/logout", logout_handler))
    cors.add(
        app.router.add_route("POST", "/server/update-password-no-auth", update_password_no_auth)
    )
    cors.add(app.router.add_route("POST", "/server/extend-login-session", extend_login_session))
    cors.add(app.router.add_route("GET", "/health", check_health))
    cors.add(app.router.add_route("GET", "/livez", check_livez))
    cors.add(app.router.add_route("GET", "/readyz", check_readyz))
    cors.add(app.router.add_route("GET", "/func/ping", webserver_healthcheck))
    cors.add(app.router.add_route("GET", "/func/{path:cloud/.*$}", anon_web_plugin_handler))
    cors.add(app.router.add_route("POST", "/func/{path:cloud/.*$}", anon_web_plugin_handler))
    cors.add(app.router.add_route("POST", "/func/{path:custom-auth/.*$}", anon_web_plugin_handler))
    cors.add(app.router.add_route("GET", "/func/{path:custom-auth/.*$}", anon_web_plugin_handler))
    cors.add(app.router.add_route("GET", "/func/{path:openid/.*$}", anon_web_plugin_handler))
    cors.add(app.router.add_route("POST", "/func/{path:openid/.*$}", anon_web_plugin_handler))
    cors.add(app.router.add_route("POST", "/func/{path:saml/.*$}", anon_web_plugin_handler))
    cors.add(
        app.router.add_route("POST", "/func/{path:totp/anon(?:/.*)?$}", anon_web_plugin_handler)
    )
    cors.add(app.router.add_route("POST", "/func/{path:auth/signup}", anon_web_plugin_handler))
    cors.add(app.router.add_route("POST", "/func/{path:auth/signout}", manager_web_handler))
    # `public` is a reserved anonymous segment in v2 paths (manager `api/rest/v2/AGENTS.md`).
    for method in PROXIED_HTTP_METHODS:
        cors.add(
            app.router.add_route(method, "/func/{path:v2/[^/]+/public/[^/]+$}", anon_web_handler)
        )
    cors.add(
        app.router.add_route("GET", "/func/{path:stream/kernel/_/events}", manager_web_handler)
    )
    cors.add(
        app.router.add_route("GET", "/func/{path:stream/session/[^/]+/apps$}", manager_web_handler)
    )
    cors.add(app.router.add_route("GET", "/func/{path:stream/.*$}", manager_websocket_handler))
    cors.add(app.router.add_route("GET", "/func/health", anon_web_handler))

    # Feature flag for using Apollo Router(Graphql Federation)
    if config.apollo_router.enabled:
        supergraph_handler = manager_proxy_rate_limited(
            partial(
                apollo_router_handler,
                endpoint_pool=cast(HealthyEndpointPool, app["apollo_router_pool"]),
            )
        )
        cors.add(app.router.add_route("GET", "/func/admin/gql", supergraph_handler))
        cors.add(app.router.add_route("POST", "/func/admin/gql", supergraph_handler))

    for method in PROXIED_HTTP_METHODS:
        cors.add(app.router.add_route(method, "/func/{path:.*$}", manager_web_handler))
    cors.add(app.router.add_route("GET", "/pipeline/{path:stream/.*$}", pipeline_websocket_handler))
    cors.add(app.router.add_route("POST", "/pipeline/{path:.*login/$}", pipeline_login_handler))
    cors.add(app.router.add_route("GET", "/pipeline/{path:.*$}", pipeline_handler))
    cors.add(app.router.add_route("PUT", "/pipeline/{path:.*$}", pipeline_handler))
    cors.add(app.router.add_route("POST", "/pipeline/{path:.*$}", pipeline_handler))
    cors.add(app.router.add_route("PATCH", "/pipeline/{path:.*$}", pipeline_handler))
    cors.add(app.router.add_route("DELETE", "/pipeline/{path:.*$}", pipeline_handler))
    cors.add(app.router.add_route("GET", "/version.json", version_json_handler))
    if config.service.mode == ServiceMode.WEBUI:
        cors.add(app.router.add_route("GET", "/config.toml", config_toml_handler))
        app["webui_index_template"] = (config.service.static_path / "index.html").read_text()
        fallback_handler = console_handler
    elif config.service.mode == ServiceMode.STATIC:
        fallback_handler = static_handler
    else:
        raise ValueError("Unrecognized service.mode", config.service.mode)
    cors.add(app.router.add_route("GET", "/{path:.*$}", fallback_handler))

    async def on_prepare(_request: web.Request, response: web.StreamResponse) -> None:
        # Remove "Server" header for a security reason.
        response.headers.popall("Server", None)

    app.on_response_prepare.append(on_prepare)
    runner = web.AppRunner(app, shutdown_timeout=RUNNER_SHUTDOWN_TIMEOUT)
    await runner.setup()
    site = web.TCPSite(
        runner,
        str(config.service.ip),
        config.service.port,
        backlog=1024,
        reuse_port=True,
        ssl_context=ssl_ctx,
    )
    await site.start()
    try:
        yield app
    finally:
        await runner.cleanup()


@asynccontextmanager
async def service_discovery_ctx(config: WebServerUnifiedConfig) -> AsyncGenerator[None]:
    if config.otel.enabled:
        instance_name = f"webserver-{socket.gethostname()}"
        otel_spec = OpenTelemetrySpec(
            service_name="webserver",
            service_version=__version__,
            log_level=config.otel.log_level,
            endpoint=config.otel.endpoint,
            service_instance_id=uuid.uuid4(),
            service_instance_name=instance_name,
            max_queue_size=config.otel.max_queue_size,
            max_export_batch_size=config.otel.max_export_batch_size,
        )
        LegacyOtelLogging(otel_spec).attach()
        apply_otel_tracer(otel_spec)
        StructuredOtelLogging(otel_spec).attach(config.logging.pkg_ns.keys())
    yield


@asynccontextmanager
async def server_main(
    loop: asyncio.AbstractEventLoop,
    pidx: int,
    args: Sequence[Any],
) -> AsyncIterator[Any]:
    config: WebServerUnifiedConfig = args[0]
    web_init_stack = AsyncExitStack()
    init_error: Exception | None = None
    await web_init_stack.__aenter__()
    try:
        app = web.Application(
            middlewares=[
                request_id_middleware,
                decrypt_payload,
                security_policy_middleware,
                general_exception_middleware,
            ],
        )
        if config.otel.enabled:
            instrument_aiohttp_client()
            app.middlewares.insert(
                0, build_otel_server_middleware(untraced_handlers={console_handler, static_handler})
            )
        app["config"] = config
        app[TRUSTED_PROXY_NETWORKS_KEY] = [
            ReadableCIDR(raw) for raw in config.service.trusted_proxies
        ]
        if config.service.trusted_proxies:
            log.debug(
                "trusting the forwarding headers set by proxies",
                trusted_proxies=", ".join(config.service.trusted_proxies),
            )
        app["client_pool"] = await web_init_stack.enter_async_context(client_ctx(config, app))
        app["manager_pool"] = await web_init_stack.enter_async_context(
            manager_pool_ctx(config, app)
        )
        if config.apollo_router.enabled:
            app["apollo_router_pool"] = await web_init_stack.enter_async_context(
                apollo_router_pool_ctx(config, app)
            )
        app["no_auth_client_registries"] = await web_init_stack.enter_async_context(
            no_auth_client_registries_ctx(app["manager_pool"], config.api.ssl_verify)
        )
        await web_init_stack.enter_async_context(redis_ctx(config, app, pidx))

        # Initialize health probe
        health_probe = HealthProbe(options=HealthProbeOptions(check_interval=60))
        # Valkey: liveness — also surfaced in readiness.
        await health_probe.register_liveness(
            ValkeyHealthChecker(
                clients={
                    ComponentId("session"): app["redis"],
                }
            )
        )
        # Manager pool: any-healthy gate readers consult on /health/ready,
        # plus per-endpoint informational status surfaced on /health.
        await health_probe.register_readiness(
            ManagerPoolGateHealthChecker(app["manager_pool"]),
        )
        await health_probe.register_informational(
            ManagerEndpointsHealthChecker(app["manager_pool"]),
        )
        if config.apollo_router.enabled:
            # Apollo Router (Hive Gateway) is required for GraphQL federation:
            # /readyz should turn red when no upstream is alive even if
            # manager traffic is otherwise fine.
            await health_probe.register_readiness(
                ApolloRouterPoolGateHealthChecker(app["apollo_router_pool"]),
            )
            await health_probe.register_informational(
                ApolloRouterEndpointsHealthChecker(app["apollo_router_pool"]),
            )
        await health_probe.start()
        web_init_stack.push_async_callback(health_probe.stop)
        app["health_probe"] = health_probe

        await web_init_stack.enter_async_context(webapp_ctx(config, app))
        await web_init_stack.enter_async_context(service_discovery_ctx(config))
        log.info("started the web gateway service")
    except Exception as e:
        log.exception("server initialization failed; triggering shutdown")
        loop.call_later(0.2, os.kill, 0, signal.SIGINT)
        init_error = e
    try:
        yield
    finally:
        log.info("shutting down")
        await web_init_stack.__aexit__(None, None, None)
    if init_error is not None:
        raise init_error


@click.command()
@click.option(
    "-f",
    "--config",
    "config_path",
    type=click.Path(exists=True, dir_okay=False, path_type=Path),
    default="webserver.conf",
    help="The configuration file to use.",
)
@click.option(
    "--debug",
    is_flag=True,
    default=False,
    help="A shortcut to set `--log-level=DEBUG`",
)
@click.option(
    "--log-level",
    type=click.Choice([*LogLevel], case_sensitive=False),
    default=LogLevel.NOTSET,
    help="Set the logging verbosity level",
)
@click.pass_context
def main(
    ctx: click.Context,
    config_path: Path,
    log_level: LogLevel,
    debug: bool,
) -> None:
    """Start the webui host service as a foreground process."""
    force_threaded_dns_resolver()
    # Delete this part when you remove --debug option
    raw_cfg = tomli.loads(Path(config_path).read_text(encoding="utf-8"))

    if debug:
        log_level = LogLevel.DEBUG
    config.override_key(raw_cfg, ("debug", "enabled"), log_level == LogLevel.DEBUG)
    if log_level != LogLevel.NOTSET:
        config.override_key(raw_cfg, ("logging", "level"), log_level)
        config.override_key(raw_cfg, ("logging", "pkg-ns", "ai.backend"), log_level)

    server_config = WebServerUnifiedConfig.model_validate(raw_cfg)
    if server_config.pipeline.frontend_endpoint is None:
        server_config.pipeline.frontend_endpoint = str(server_config.pipeline.endpoint)

    if ctx.invoked_subcommand is None:
        server_config.webserver.pid_file.write_text(str(os.getpid()))
        ipc_base_path = server_config.webserver.ipc_base_path
        log_sockpath = ipc_base_path / f"webserver-logger-{os.getpid()}.sock"
        log_sockpath.parent.mkdir(parents=True, exist_ok=True)
        log_endpoint = f"ipc://{log_sockpath}"
        try:
            logger = Logger(
                server_config.logging,
                is_master=True,
                log_endpoint=log_endpoint,
                msgpack_options={
                    "pack_opts": DEFAULT_PACK_OPTS,
                    "unpack_opts": DEFAULT_UNPACK_OPTS,
                },
            )
            with logger:
                setproctitle(
                    f"backend.ai: webserver {server_config.service.ip}:{server_config.service.port}"
                )
                log.info("Backend.AI Web Server starting", version=__version__)
                log.info("runtime environment", runtime_path=sys.prefix)

                log_config = logging.getLogger("ai.backend.web.config")
                if log_level == LogLevel.DEBUG:
                    log_config.debug("debug mode enabled.")
                    print("== Web Server configuration ==")
                    pprint(server_config.model_dump())
                log.info(
                    "serving",
                    service_addr=f"{server_config.service.ip}:{server_config.service.port}",
                )
                runner: Callable[..., Any]
                match server_config.webserver.event_loop:
                    case EventLoopType.UVLOOP:
                        runner = uvloop.run
                        log.info("using uvloop as the event loop backend")
                    case EventLoopType.ASYNCIO:
                        runner = asyncio.run
                num_workers = min(4, os.cpu_count() or 1)
                child_statuses = tuple(ChildStatus() for _ in range(num_workers))
                child_exit_monitor = ChildExitMonitor(child_statuses)
                try:
                    aiotools.start_server(
                        server_main_logwrapper,
                        num_workers=num_workers,
                        main_ctxmgr=child_exit_monitor.main_context(),
                        args=(server_config, log_endpoint, child_statuses),
                        wait_timeout=RUNNER_SHUTDOWN_TIMEOUT + SHUTDOWN_CLEANUP_MARGIN,
                        runner=runner,
                    )
                    child_exit_monitor.raise_system_exit()
                finally:
                    log.info("terminated")
        finally:
            if server_config.webserver.pid_file.is_file():
                # check is_file() to prevent deleting /dev/null!
                server_config.webserver.pid_file.unlink()
    else:
        # Click is going to invoke a subcommand.
        pass


if __name__ == "__main__":
    main()
