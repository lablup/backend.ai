import json
from typing import Any

from ai.backend.client.auth import encrypt_payload
from ai.backend.client.request import Request

from .base import BaseFunction, api_function

__all__ = ("Auth",)


def _put_secure_body(rqst: Request, data: Any) -> None:
    # Only the webserver decrypts an encoded body; the manager reads plain JSON.
    if rqst.config.endpoint.scheme == "https" or rqst.config.endpoint_type != "session":
        rqst.set_json(data)
    else:
        rqst.headers["X-BackendAI-Encoded"] = "true"
        raw_body = json.dumps(data).encode()
        encoded_body = encrypt_payload(str(rqst.config.endpoint), raw_body)
        rqst.set_content(encoded_body)


class Auth(BaseFunction):
    """
    Provides the function interface for login session management and authorization.
    """

    @api_function
    @classmethod
    async def login(cls, user_id: str, password: str, otp: str | None = None) -> dict[str, Any]:
        """
        Log-in into the endpoint with the given user ID and password.
        It creates a server-side web session and return
        a dictionary with ``"authenticated"`` boolean field and
        JSON-encoded raw cookie data.

        This SDK function works when env var BACKEND_ENDPOINT is endpoint of webserver, not manager.
        If you want to use SDK funcs that send requests to the Manager with login,
        update the cookie in the session context manager object and save the state with a file.
        See the example in `src/ai/backend/client/cli/config.py` login function.
        """
        rqst = Request("POST", "/server/login")
        body = {
            "username": user_id,
            "password": password,
        }
        if otp:
            body["otp"] = otp
        _put_secure_body(rqst, body)
        async with rqst.fetch(anonymous=True) as resp:
            data: dict[str, Any] = await resp.json()
            data["cookies"] = resp.raw_response.cookies
            data["config"] = {
                "username": user_id,
            }
            return data

    @api_function
    @classmethod
    async def logout(cls) -> None:
        """
        Log-out from the endpoint.
        It clears the server-side web session.

        This SDK function works when env var BACKEND_ENDPOINT is endpoint of webserver, not manager.
        """
        rqst = Request("POST", "/server/logout")
        async with rqst.fetch() as resp:
            resp.raw_response.raise_for_status()

    @api_function
    @classmethod
    async def update_password(
        cls, old_password: str, new_password: str, new_password2: str
    ) -> dict[str, Any]:
        """
        Update user's password. This API works only for account owner.
        """
        rqst = Request("POST", "/auth/update-password")
        body = {
            "old_password": old_password,
            "new_password": new_password,
            "new_password2": new_password2,
        }
        _put_secure_body(rqst, body)
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return result

    @api_function
    @classmethod
    async def update_password_no_auth(
        cls, domain: str, user_id: str, current_password: str, new_password: str
    ) -> dict[str, Any]:
        """
        Update user's password. This is used to update `EXPIRED` password only.
        This function fetch a request to manager.
        """

        rqst = Request("POST", "/auth/update-password-no-auth")
        body = {
            "domain": domain,
            "username": user_id,
            "current_password": current_password,
            "new_password": new_password,
        }
        _put_secure_body(rqst, body)
        async with rqst.fetch(anonymous=True) as resp:
            result: dict[str, Any] = await resp.json()

            return result

    @api_function
    @classmethod
    async def get_my_ip(cls) -> dict[str, Any]:
        """
        Return the client's IP address as seen by the server.
        Useful for configuring IP whitelists (allowed_client_ip).
        """
        rqst = Request("GET", "/auth/my-ip")
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()
            return result

    @api_function
    @classmethod
    async def update_password_no_auth_in_session(
        cls, user_id: str, current_password: str, new_password: str
    ) -> dict[str, Any]:
        """
        Update user's password. This is used to update `EXPIRED` password only.
        This function fetch a request to webserver.
        """

        rqst = Request("POST", "/server/update-password-no-auth")
        body = {
            "username": user_id,
            "current_password": current_password,
            "new_password": new_password,
        }
        _put_secure_body(rqst, body)
        async with rqst.fetch(anonymous=True) as resp:
            result: dict[str, Any] = await resp.json()

            return result
