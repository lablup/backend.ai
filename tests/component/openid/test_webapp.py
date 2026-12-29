"""Component tests for OIDCWebAppPlugin, utility functions, and Valkey session."""

from __future__ import annotations

import base64
import hashlib
import urllib.parse
import uuid
from collections.abc import Callable
from typing import Any
from unittest.mock import AsyncMock, MagicMock, patch

import httpx
import jwt as pyjwt
import pytest
import sqlalchemy as sa
import yarl
from authlib.integrations.base_client.errors import OAuthError  # pants: no-infer-dep
from cryptography import x509
from cryptography.hazmat.primitives.asymmetric import rsa

from ai.backend.common.auth.password import PasswordInfo
from ai.backend.manager.models.keypair.row import keypairs
from ai.backend.manager.models.user.row import UserRole, UserRow, UserStatus
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.plugin.openid.exceptions import InvalidSession, OpenIDGroupNotAllowed
from ai.backend.manager.plugin.openid.valkey_client import ValkeyOpenIDClient
from ai.backend.manager.plugin.openid.webapp import (
    OIDCWebAppPlugin,
    create_user_if_not_exists,
    generate_user_data,
)
from ai.backend.manager.repositories.auth.repository import AuthRepository

from .conftest import IDP_ISSUER, ClientCertificate

# ===========================================================================
# TestGenerateUserData — pure function, no DB needed
# ===========================================================================


class TestGenerateUserData:
    @pytest.fixture
    def oidc_token(self) -> Any:
        def _make(groups: list[str]) -> dict[str, Any]:
            return {
                "email": "alice@example.com",
                "name": "Alice Example",
                "groups": groups,
            }

        return _make

    @pytest.fixture
    def multi_group_mapping(self) -> dict[str, Any]:
        return {
            "backend-ai-users": {
                "domain": "default",
                "project": "default",
                "user_resource_policy": "default",
                "keypair_resource_policy": "default",
            },
            "admins": {
                "domain": "admin-domain",
                "project": "admin-project",
                "user_resource_policy": "admin-rp",
                "keypair_resource_policy": "admin-kp",
            },
        }

    def test_valid_group_mapping(
        self, oidc_token: Any, multi_group_mapping: dict[str, Any]
    ) -> None:
        token = oidc_token(["backend-ai-users"])
        result = generate_user_data(token, multi_group_mapping, ["backend-ai-users"])

        assert result["user"]["username"] == "alice@example.com"
        assert result["user"]["email"] == "alice@example.com"
        assert result["user"]["full_name"] == "Alice Example"
        assert result["user"]["domain_name"] == "default"
        assert result["user"]["status"] == UserStatus.ACTIVE
        assert result["user"]["role"] == UserRole.USER
        assert result["project"] == "default"
        assert result["keypair_resource_policy"] == "default"
        assert result["user"]["password"]  # non-empty random string

    def test_no_matching_group_raises_error(
        self, oidc_token: Any, multi_group_mapping: dict[str, Any]
    ) -> None:
        token = oidc_token(["unknown-group"])
        with pytest.raises(OpenIDGroupNotAllowed):
            generate_user_data(token, multi_group_mapping, ["backend-ai-users"])

    def test_group_order_priority(
        self, oidc_token: Any, multi_group_mapping: dict[str, Any]
    ) -> None:
        token = oidc_token(["backend-ai-users", "admins"])
        # admins comes first in group_order -> picks admin mapping
        result = generate_user_data(token, multi_group_mapping, ["admins", "backend-ai-users"])
        assert result["user"]["domain_name"] == "admin-domain"
        assert result["project"] == "admin-project"

        # Reverse priority -> picks backend-ai-users mapping
        result2 = generate_user_data(token, multi_group_mapping, ["backend-ai-users", "admins"])
        assert result2["user"]["domain_name"] == "default"
        assert result2["project"] == "default"


# ===========================================================================
# TestCreateUserIfNotExists — real DB
# ===========================================================================


class TestCreateUserIfNotExists:
    async def test_creates_new_user_with_keypair(
        self,
        seed_data: ExtendedAsyncSAEngine,
        auth_repository: AuthRepository,
        openid_claims: dict[str, Any],
        group_mapping: dict[str, Any],
        password_info: PasswordInfo,
    ) -> None:
        user_id = await create_user_if_not_exists(
            openid_claims,
            group_mapping,
            ["backend-ai-users"],
            auth_repository,
            password_info,
        )

        async with seed_data.begin_readonly_session() as sess:
            user_row = await sess.scalar(sa.select(UserRow).where(UserRow.uuid == user_id))
            assert user_row is not None
            assert user_row.email == "newuser@example.com"
            assert user_row.full_name == "New User"

            # Verify keypair was created
            conn = await sess.connection()
            row = (
                await conn.execute(sa.select(keypairs).where(keypairs.c.user == user_id))
            ).fetchone()
            assert row is not None
            assert row.is_default is True

    async def test_returns_existing_user_without_duplicate(
        self,
        seed_data: ExtendedAsyncSAEngine,
        auth_repository: AuthRepository,
        openid_claims: dict[str, Any],
        group_mapping: dict[str, Any],
        password_info: PasswordInfo,
    ) -> None:
        user_id1 = await create_user_if_not_exists(
            openid_claims,
            group_mapping,
            ["backend-ai-users"],
            auth_repository,
            password_info,
        )
        user_id2 = await create_user_if_not_exists(
            openid_claims,
            group_mapping,
            ["backend-ai-users"],
            auth_repository,
            password_info,
        )

        assert user_id1 == user_id2

        # Verify only one keypair exists
        async with seed_data.begin_readonly_session() as sess:
            conn = await sess.connection()
            count = (
                await conn.execute(
                    sa
                    .select(sa.func.count())
                    .select_from(keypairs)
                    .where(keypairs.c.user == user_id1)
                )
            ).scalar()
            assert count == 1


# ===========================================================================
# TestValkeySession — real Valkey
# ===========================================================================


class TestValkeySession:
    async def test_set_and_get_code_verifier(self, valkey_client: ValkeyOpenIDClient) -> None:
        session_key = str(uuid.uuid4())
        verifier = "test-code-verifier-abc123"

        await valkey_client.set_openid_key(session_key, verifier)
        result = await valkey_client.get_openid_key(session_key)
        assert result == verifier

    async def test_get_nonexistent_session_raises(self, valkey_client: ValkeyOpenIDClient) -> None:
        with pytest.raises(InvalidSession):
            await valkey_client.get_openid_key("nonexistent-session-key")


# ===========================================================================
# TestWebAppLogin — real Valkey, mock OAuth2Client
# ===========================================================================


class TestWebAppLogin:
    @pytest.fixture
    def login_request(self, valkey_client: ValkeyOpenIDClient) -> MagicMock:
        request = MagicMock()
        post_data = {"redirect_to": "https://app.example.com/dashboard"}
        request.post = AsyncMock(return_value=post_data)
        request.app = {
            "openid.authorization_endpoint": "https://idp.example.com/authorize",
            "openid.token_endpoint": "https://idp.example.com/token",
            "valkey_client": valkey_client,
        }
        return request

    async def test_login_stores_verifier_and_redirects(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        login_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        with patch(
            "ai.backend.manager.plugin.openid.webapp.AsyncOAuth2Client",
            return_value=mock_oauth2_client,
        ):
            response = await webapp_plugin.login(login_request)

        assert response.status == 302
        redirect_url = response.headers["Location"]
        assert "idp.example.com/authorize" in redirect_url
        assert "client_id=test-client-id" in redirect_url

        mock_oauth2_client.create_authorization_url.assert_called_once()

    async def _login_kwargs(
        self, plugin: OIDCWebAppPlugin, request: MagicMock, client: MagicMock
    ) -> dict[str, Any]:
        with patch(
            "ai.backend.manager.plugin.openid.webapp.AsyncOAuth2Client",
            return_value=client,
        ):
            await plugin.login(request)
        return dict(client.create_authorization_url.call_args.kwargs)

    async def _login_state(
        self, plugin: OIDCWebAppPlugin, request: MagicMock, client: MagicMock
    ) -> dict[str, str]:
        kwargs = await self._login_kwargs(plugin, request, client)
        return dict(urllib.parse.parse_qsl(kwargs["state"]))

    async def test_login_calls_back_on_allowed_redirect_host(
        self,
        plugin_config: dict[str, Any],
        login_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        plugin = OIDCWebAppPlugin(
            {**plugin_config, "allowed_redirect_hosts": "guest.example.com"}, local_config={}
        )
        login_request.post = AsyncMock(
            return_value={"redirect_to": "https://guest.example.com/dashboard"}
        )

        kwargs = await self._login_kwargs(plugin, login_request, mock_oauth2_client)

        assert kwargs["redirect_uri"] == "https://guest.example.com/func/openid/redirect"

    async def test_login_calls_back_on_login_uri_without_allowed_hosts(
        self,
        plugin_config: dict[str, Any],
        login_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        plugin = OIDCWebAppPlugin(plugin_config, local_config={})
        login_request.post = AsyncMock(
            return_value={"redirect_to": "https://coredev.example.com/dashboard"}
        )

        kwargs = await self._login_kwargs(plugin, login_request, mock_oauth2_client)

        assert kwargs["redirect_uri"] == "https://app.example.com/func/openid/redirect"

    async def test_login_calls_back_on_login_uri_from_disallowed_host(
        self,
        plugin_config: dict[str, Any],
        login_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        plugin = OIDCWebAppPlugin(
            {**plugin_config, "allowed_redirect_hosts": "guest.example.com"}, local_config={}
        )
        login_request.post = AsyncMock(
            return_value={"redirect_to": "https://evil.example.com/dashboard"}
        )

        kwargs = await self._login_kwargs(plugin, login_request, mock_oauth2_client)

        assert kwargs["redirect_uri"] == "https://app.example.com/func/openid/redirect"

    async def test_login_calls_back_on_login_uri_without_redirect_to(
        self,
        plugin_config: dict[str, Any],
        login_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        plugin = OIDCWebAppPlugin(
            {**plugin_config, "allowed_redirect_hosts": "guest.example.com"}, local_config={}
        )
        login_request.post = AsyncMock(return_value={})

        kwargs = await self._login_kwargs(plugin, login_request, mock_oauth2_client)

        assert kwargs["redirect_uri"] == "https://app.example.com/func/openid/redirect"

    async def test_login_keeps_allowed_redirect_host(
        self,
        plugin_config: dict[str, Any],
        login_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        plugin = OIDCWebAppPlugin(
            {**plugin_config, "allowed_redirect_hosts": "other.example.com, guest.example.com"},
            local_config={},
        )
        login_request.post = AsyncMock(
            return_value={"redirect_to": "https://guest.example.com/dashboard"}
        )

        state = await self._login_state(plugin, login_request, mock_oauth2_client)

        assert state["redirect"] == "https://guest.example.com/dashboard"

    async def test_login_without_allowed_hosts_keeps_any_redirect(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        login_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        login_request.post = AsyncMock(
            return_value={"redirect_to": "https://coredev.example.com/dashboard"}
        )

        state = await self._login_state(webapp_plugin, login_request, mock_oauth2_client)

        assert state["redirect"] == "https://coredev.example.com/dashboard"

    @pytest.mark.parametrize(
        "redirect_to",
        ["https://evil.example.com/dashboard", "/dashboard", "javascript:alert(1)", None],
    )
    async def test_login_replaces_disallowed_redirect_with_login_uri(
        self,
        plugin_config: dict[str, Any],
        login_request: MagicMock,
        mock_oauth2_client: MagicMock,
        redirect_to: str | None,
    ) -> None:
        plugin = OIDCWebAppPlugin(
            {**plugin_config, "allowed_redirect_hosts": "guest.example.com"}, local_config={}
        )
        post_data = {} if redirect_to is None else {"redirect_to": redirect_to}
        login_request.post = AsyncMock(return_value=post_data)

        state = await self._login_state(plugin, login_request, mock_oauth2_client)

        assert state["redirect"] == "https://app.example.com/login"

    async def test_login_binds_session_to_browser_cookie(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        login_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        with patch(
            "ai.backend.manager.plugin.openid.webapp.AsyncOAuth2Client",
            return_value=mock_oauth2_client,
        ):
            response = await webapp_plugin.login(login_request)

        state = dict(
            urllib.parse.parse_qsl(
                mock_oauth2_client.create_authorization_url.call_args.kwargs["state"]
            )
        )
        cookie = response.cookies[f"bai_openid_session_{state['session']}"]
        assert cookie.value == state["session"]
        assert cookie["path"] == "/func/openid"
        assert cookie["httponly"]
        assert cookie["samesite"] == "Lax"


# ===========================================================================
# TestWebAppRedirect — real DB + Valkey, mock OAuth2Client
# ===========================================================================


class TestWebAppRedirect:
    @pytest.fixture
    async def redirect_request(
        self,
        mock_root_app: dict[str, Any],
        valkey_client: ValkeyOpenIDClient,
        oidc_jwks: dict[str, Any],
    ) -> MagicMock:
        session_key = str(uuid.uuid4())
        await valkey_client.set_openid_key(session_key, "test-verifier")

        state = urllib.parse.urlencode({
            "redirect": "https://app.example.com/dashboard",
            "session": session_key,
        })

        request = MagicMock()
        request.query = {"state": state, "code": "auth-code-123"}
        request.cookies = {f"bai_openid_session_{session_key}": session_key}
        request.url = (
            f"https://app.example.com/func/openid/redirect"
            f"?state={urllib.parse.quote(state)}&code=auth-code-123"
        )
        request.app = {
            "_root_app": mock_root_app,
            "openid.issuer": IDP_ISSUER,
            "openid.token_endpoint": "https://idp.example.com/token",
            "openid.jwks": oidc_jwks,
            "valkey_client": valkey_client,
        }
        return request

    async def test_redirect_creates_user_and_returns_stoken(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        mock_root_app: dict[str, Any],
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        with patch(
            "ai.backend.manager.plugin.openid.webapp.AsyncOAuth2Client",
            return_value=mock_oauth2_client,
        ):
            response = await webapp_plugin.redirect(redirect_request)

        assert response.status == 302
        location = response.headers["Location"]
        assert "sToken=" in location
        assert "app.example.com/dashboard" in location

        state = urllib.parse.parse_qs(redirect_request.query["state"])
        cookie = response.cookies[f"bai_openid_session_{state['session'][0]}"]
        assert cookie["max-age"] == "0"
        assert cookie["path"] == "/func/openid"

        # Verify user was created in DB
        db = mock_root_app["_db"]
        async with db.begin_readonly_session() as sess:
            result = await sess.execute(
                sa.select(UserRow).where(UserRow.email == "alice@example.com")
            )
            user = result.scalars().one_or_none()
            assert user is not None
            assert user.full_name == "Alice Example"

    def _set_return_uri(self, request: MagicMock, return_uri: str) -> None:
        state = urllib.parse.parse_qs(request.query["state"])
        request.query = {
            **request.query,
            "state": urllib.parse.urlencode({
                "redirect": return_uri,
                "session": state["session"][0],
            }),
        }

    async def test_redirect_returns_to_allowed_host_through_its_own_callback(
        self,
        plugin_config: dict[str, Any],
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        plugin = OIDCWebAppPlugin(
            {**plugin_config, "allowed_redirect_hosts": "guest.example.com"}, local_config={}
        )
        self._set_return_uri(redirect_request, "https://guest.example.com/dashboard")

        location = await self._redirect(plugin, redirect_request, mock_oauth2_client)

        assert str(location.with_query(None)) == "https://guest.example.com/dashboard"
        assert "sToken" in location.query
        fetch_kwargs = mock_oauth2_client.fetch_token.call_args.kwargs
        assert fetch_kwargs["redirect_uri"] == "https://guest.example.com/func/openid/redirect"

    async def test_redirect_without_allowed_hosts_returns_to_any_host(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        self._set_return_uri(redirect_request, "https://coredev.example.com/dashboard")

        location = await self._redirect(webapp_plugin, redirect_request, mock_oauth2_client)

        assert str(location.with_query(None)) == "https://coredev.example.com/dashboard"
        assert "sToken" in location.query

    async def test_redirect_disallowed_host_returns_to_login_uri(
        self,
        plugin_config: dict[str, Any],
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        plugin = OIDCWebAppPlugin(
            {**plugin_config, "allowed_redirect_hosts": "guest.example.com"}, local_config={}
        )
        self._set_return_uri(redirect_request, "https://evil.example.com/dashboard")

        location = await self._redirect(plugin, redirect_request, mock_oauth2_client)

        assert str(location.with_query(None)) == "https://app.example.com/login"
        assert "sToken" in location.query

    async def test_redirect_replaces_previous_result_query(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        self._set_return_uri(
            redirect_request,
            "https://app.example.com/dashboard?tab=1&bai_error=openid-access-denied&sToken=old",
        )

        location = await self._redirect(webapp_plugin, redirect_request, mock_oauth2_client)

        assert location.query["tab"] == "1"
        assert "bai_error" not in location.query
        assert location.query.getall("sToken") != ["old"]
        assert len(location.query.getall("sToken")) == 1

    async def _redirect(
        self, plugin: OIDCWebAppPlugin, request: MagicMock, client: MagicMock
    ) -> yarl.URL:
        with patch(
            "ai.backend.manager.plugin.openid.webapp.AsyncOAuth2Client",
            return_value=client,
        ):
            response = await plugin.redirect(request)
        assert response.status == 302
        return yarl.URL(response.headers["Location"])

    @pytest.mark.parametrize(
        ("provider_error", "bai_error"),
        [
            ("access_denied", "openid-access-denied"),
            ("consent_required", "openid-access-denied"),
            ("temporarily_unavailable", "openid-provider-unavailable"),
            ("invalid_scope", "openid-provider-misconfigured"),
            ("unknown_error", "openid-not-authenticated"),
        ],
    )
    async def test_redirect_callback_error_returns_with_error(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
        provider_error: str,
        bai_error: str,
    ) -> None:
        redirect_request.query = {
            "state": redirect_request.query["state"],
            "error": provider_error,
            "error_description": "AADSTS00000: provider detail",
        }

        location = await self._redirect(webapp_plugin, redirect_request, mock_oauth2_client)

        assert location.host == "app.example.com"
        assert location.query["bai_error"] == bai_error
        assert "sToken" not in location.query
        assert "provider detail" not in str(location)
        mock_oauth2_client.fetch_token.assert_not_called()

    @pytest.mark.parametrize(
        ("token_error", "bai_error"),
        [
            (OAuthError(error="invalid_client"), "openid-provider-misconfigured"),
            (OAuthError(error="invalid_grant"), "invalid-openid-session"),
            (OAuthError(error="server_error"), "openid-provider-unavailable"),
            (httpx.ConnectError("connection refused"), "openid-provider-unavailable"),
            (RuntimeError("unexpected"), "internal-server-error"),
        ],
    )
    async def test_redirect_token_exchange_error_returns_with_error(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
        token_error: Exception,
        bai_error: str,
    ) -> None:
        mock_oauth2_client.fetch_token = AsyncMock(side_effect=token_error)

        location = await self._redirect(webapp_plugin, redirect_request, mock_oauth2_client)

        assert location.query["bai_error"] == bai_error
        assert "sToken" not in location.query

    async def test_redirect_group_not_allowed_returns_with_error(
        self,
        plugin_config: dict[str, Any],
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        openid = {**plugin_config["openid"], "group_order": "other-group"}
        openid["group_mapping"] = {"other-group": {"domain": "default"}}
        plugin = OIDCWebAppPlugin({**plugin_config, "openid": openid}, local_config={})

        location = await self._redirect(plugin, redirect_request, mock_oauth2_client)

        assert location.query["bai_error"] == "openid-group-not-allowed"
        assert "sToken" not in location.query

    async def test_redirect_expired_session_returns_with_error(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        expired_session = str(uuid.uuid4())
        redirect_request.query = {
            "state": urllib.parse.urlencode({
                "redirect": "https://app.example.com/dashboard",
                "session": expired_session,
            }),
            "code": "auth-code-123",
        }
        redirect_request.cookies = {f"bai_openid_session_{expired_session}": expired_session}

        location = await self._redirect(webapp_plugin, redirect_request, mock_oauth2_client)

        assert location.query["bai_error"] == "invalid-openid-session"
        mock_oauth2_client.fetch_token.assert_not_called()

    @pytest.mark.parametrize("session_key", ["foo bar", "foo;bar", "not-a-uuid"])
    async def test_redirect_rejects_malformed_session_without_deleting_cookie(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
        session_key: str,
    ) -> None:
        redirect_request.query = {
            "state": urllib.parse.urlencode({"session": session_key}),
            "code": "auth-code-123",
        }
        with patch(
            "ai.backend.manager.plugin.openid.webapp.AsyncOAuth2Client",
            return_value=mock_oauth2_client,
        ):
            response = await webapp_plugin.redirect(redirect_request)

        assert response.status == 302
        location = yarl.URL(response.headers["Location"])
        assert location.query["bai_error"] == "invalid-openid-session"
        assert "sToken" not in location.query
        assert not response.cookies
        mock_oauth2_client.fetch_token.assert_not_called()

    async def test_redirect_without_state_returns_to_login_uri(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        redirect_request.query = {"code": "auth-code-123"}

        location = await self._redirect(webapp_plugin, redirect_request, mock_oauth2_client)

        assert str(location.with_query(None)) == "https://app.example.com/login"
        assert location.query["bai_error"] == "invalid-openid-session"
        mock_oauth2_client.fetch_token.assert_not_called()

    @pytest.mark.parametrize(
        "cookies",
        [{}, {"bai_openid_session_another-sign-in": "another-sign-in"}],
        ids=["missing", "another-sign-in-only"],
    )
    async def test_redirect_rejects_state_not_issued_to_browser(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
        cookies: dict[str, str],
    ) -> None:
        redirect_request.cookies = cookies

        location = await self._redirect(webapp_plugin, redirect_request, mock_oauth2_client)

        assert location.query["bai_error"] == "invalid-openid-session"
        assert "sToken" not in location.query
        mock_oauth2_client.fetch_token.assert_not_called()

    async def test_redirect_accepts_sign_in_alongside_a_later_one(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
    ) -> None:
        redirect_request.cookies = {
            **redirect_request.cookies,
            "bai_openid_session_later-sign-in": "later-sign-in",
        }

        location = await self._redirect(webapp_plugin, redirect_request, mock_oauth2_client)

        assert "sToken" in location.query

    @pytest.fixture
    def respond_with_id_token(
        self,
        mock_oauth2_client: MagicMock,
        oidc_token_response: dict[str, Any],
        oidc_id_token_claims: dict[str, Any],
        sign_id_token: Callable[..., str],
    ) -> Callable[[dict[str, Any]], None]:
        """Make the token endpoint return an id_token with ``overrides`` applied to its claims."""

        def _respond(overrides: dict[str, Any]) -> None:
            claims = {**oidc_id_token_claims, **overrides}
            mock_oauth2_client.fetch_token = AsyncMock(
                return_value={**oidc_token_response, "id_token": sign_id_token(claims)}
            )

        return _respond

    @pytest.mark.parametrize(
        "overrides",
        [{"iss": "https://other-idp.example.com"}, {"aud": "other-client-id"}],
        ids=["iss", "aud"],
    )
    async def test_redirect_rejects_id_token_for_other_issuer_or_client(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
        respond_with_id_token: Callable[[dict[str, Any]], None],
        overrides: dict[str, Any],
    ) -> None:
        respond_with_id_token(overrides)

        location = await self._redirect(webapp_plugin, redirect_request, mock_oauth2_client)

        assert location.query["bai_error"] == "openid-not-authenticated"
        assert "sToken" not in location.query

    @pytest.mark.parametrize(
        ("overrides", "accepted"),
        [
            (
                {"iss": "https://login.microsoftonline.com/tenant-a/v2.0", "tid": "tenant-a"},
                True,
            ),
            (
                {"iss": "https://login.microsoftonline.com/tenant-b/v2.0", "tid": "tenant-a"},
                False,
            ),
            ({"iss": "https://login.microsoftonline.com/tenant-a/v2.0"}, False),
        ],
        ids=["tid-matches-iss", "tid-differs-from-iss", "no-tid"],
    )
    async def test_redirect_fills_azure_tenant_placeholder_from_tid(
        self,
        webapp_plugin: OIDCWebAppPlugin,
        redirect_request: MagicMock,
        mock_oauth2_client: MagicMock,
        respond_with_id_token: Callable[[dict[str, Any]], None],
        overrides: dict[str, Any],
        accepted: bool,
    ) -> None:
        redirect_request.app["openid.issuer"] = "https://login.microsoftonline.com/{tenantid}/v2.0"
        respond_with_id_token(overrides)

        location = await self._redirect(webapp_plugin, redirect_request, mock_oauth2_client)

        assert ("sToken" in location.query) is accepted


# ===========================================================================
# TestOAuth2ClientAuthentication — token request client authentication
# ===========================================================================


class TestOAuth2ClientAuthentication:
    TOKEN_ENDPOINT = "https://idp.example.com/token"

    def _prepare_token_request(self, plugin: OIDCWebAppPlugin) -> dict[str, str]:
        client = plugin._create_oauth2_client(self.TOKEN_ENDPOINT)
        auth = client.client_auth(client.token_endpoint_auth_method)
        _, _, body = auth.prepare("POST", self.TOKEN_ENDPOINT, {}, "grant_type=authorization_code")
        return dict(urllib.parse.parse_qsl(body))

    def test_private_key_signs_client_assertion(
        self,
        private_key_plugin_config: dict[str, Any],
        client_certificate: ClientCertificate,
    ) -> None:
        plugin = OIDCWebAppPlugin(private_key_plugin_config, local_config={})

        form = self._prepare_token_request(plugin)

        assert form["client_assertion_type"] == (
            "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
        )
        assertion = form["client_assertion"]
        header = pyjwt.get_unverified_header(assertion)
        thumbprint = hashlib.sha256(client_certificate.certificate_der).digest()
        assert header["alg"] == "PS256"
        assert header["typ"] == "JWT"
        assert header["x5t#S256"] == base64.urlsafe_b64encode(thumbprint).rstrip(b"=").decode()
        public_key = x509.load_pem_x509_certificate(
            client_certificate.certificate.encode()
        ).public_key()
        assert isinstance(public_key, rsa.RSAPublicKey)
        claims = pyjwt.decode(
            assertion, public_key, algorithms=["PS256"], audience=self.TOKEN_ENDPOINT
        )
        assert claims["iss"] == "test-client-id"
        assert claims["sub"] == "test-client-id"
        assert claims["jti"]
        assert claims["nbf"] <= claims["exp"] <= claims["nbf"] + 300

    def test_client_secret_keeps_basic_authentication(
        self, webapp_plugin: OIDCWebAppPlugin
    ) -> None:
        client = webapp_plugin._create_oauth2_client(self.TOKEN_ENDPOINT)

        assert client.token_endpoint_auth_method == "client_secret_basic"
        assert client.client_secret == "test-client-secret"
