from __future__ import annotations

import uuid
from collections.abc import Iterator
from typing import Any, cast
from unittest.mock import AsyncMock, MagicMock, patch

import pytest

<<<<<<< HEAD
from ai.backend.common.contexts.user import with_user
from ai.backend.common.data.user.types import UserData, UserRole
=======
from ai.backend.common.contexts.client_ip import with_client_ip
from ai.backend.common.contexts.user import with_user_context
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.user.types import UserData
from ai.backend.common.tristate.unset import Unset
from ai.backend.manager.api.adapters.auth.adapter import AuthAdapter
>>>>>>> fe5e46352 (fix(BAI-1530): make bulk user delete atomic, check self allowed IP lockout, fill bulk purge successes (#17425))
from ai.backend.manager.api.gql.user.resolver.mutation import update_user_v2
from ai.backend.manager.api.gql.user.types.inputs import UpdateUserV2InputGQL
from ai.backend.manager.api.gql.user.types.payloads import UpdateUserPayloadGQL
<<<<<<< HEAD
=======
from ai.backend.manager.errors.api import InvalidAPIParameters
from ai.backend.manager.errors.auth import AuthorizationFailed, InsufficientPrivilege
>>>>>>> fe5e46352 (fix(BAI-1530): make bulk user delete atomic, check self allowed IP lockout, fill bulk purge successes (#17425))
from ai.backend.manager.errors.user import UserModificationBadRequest


def _user(role: UserRole) -> UserData:
    is_superadmin = role == UserRole.SUPERADMIN
    return UserData(
        user_id=uuid.uuid4(),
        is_authorized=True,
        is_admin=is_superadmin,
        is_superadmin=is_superadmin,
        role=role,
        domain_name="default",
    )


class TestUpdateUserV2:
    @pytest.fixture
    def mock_info(self) -> MagicMock:
        info = MagicMock()
        info.context.adapters.user.modify_user_by_id = AsyncMock()
        return info

    @pytest.fixture
    def stub_payload(self) -> Iterator[None]:
        with patch.object(UpdateUserPayloadGQL, "from_pydantic"):
            yield

    @pytest.mark.usefixtures("stub_payload")
    @pytest.mark.parametrize("role", [UserRole.USER, UserRole.SUPERADMIN])
    async def test_own_password_change_clears_need_password_change(
        self, mock_info: MagicMock, role: UserRole
    ) -> None:
        with with_user(_user(role)):
            await cast(Any, update_user_v2).base_resolver(
                mock_info, UpdateUserV2InputGQL(password="new-password")
            )
        _, dto = mock_info.context.adapters.user.modify_user_by_id.await_args.args
        assert dto.need_password_change is False

    @pytest.mark.usefixtures("stub_payload")
    async def test_update_without_password_leaves_need_password_change(
        self, mock_info: MagicMock
    ) -> None:
        with with_user(_user(UserRole.USER)):
            await cast(Any, update_user_v2).base_resolver(
                mock_info, UpdateUserV2InputGQL(full_name="New Name")
            )
        _, dto = mock_info.context.adapters.user.modify_user_by_id.await_args.args
        assert "need_password_change" not in dto.model_fields_set

    async def test_own_password_change_requiring_change_rejected(
        self, mock_info: MagicMock
    ) -> None:
        with (
            with_user(_user(UserRole.SUPERADMIN)),
            pytest.raises(UserModificationBadRequest),
        ):
            await cast(Any, update_user_v2).base_resolver(
                mock_info,
                UpdateUserV2InputGQL(password="new-password", need_password_change=True),
            )
<<<<<<< HEAD
        mock_info.context.adapters.user.modify_user_by_id.assert_not_awaited()
=======
        mock_info.context.adapters.user.update_user_by_id.assert_not_awaited()

    @pytest.mark.parametrize("role", [UserRole.USER, UserRole.SUPERADMIN])
    @pytest.mark.parametrize(
        "credentials",
        [
            {},
            {"old_password": None},
        ],
    )
    async def test_password_change_requires_credentials(
        self,
        mock_info: MagicMock,
        mock_auth: MagicMock,
        role: UserRole,
        credentials: dict[str, Any],
    ) -> None:
        with with_user_context(_user(role)), pytest.raises(UserModificationBadRequest):
            await cast(Any, update_user_v2).base_resolver(
                mock_info,
                UpdateUserV2InputGQL(password="new-password", **credentials),
            )
        mock_auth.update_password.run.assert_not_awaited()
        mock_info.context.adapters.user.update_user_by_id.assert_not_awaited()

    @pytest.mark.parametrize("role", [UserRole.USER, UserRole.SUPERADMIN])
    async def test_wrong_current_password_does_not_update_profile(
        self,
        mock_info: MagicMock,
        mock_auth: MagicMock,
        role: UserRole,
    ) -> None:
        mock_auth.update_password.run.side_effect = AuthorizationFailed("Old password mismatch")
        with with_user_context(_user(role)), pytest.raises(AuthorizationFailed):
            await cast(Any, update_user_v2).base_resolver(
                mock_info,
                UpdateUserV2InputGQL(
                    password="new-password",
                    old_password="wrong",
                    full_name="New Name",
                ),
            )
        mock_info.context.adapters.user.update_user_by_id.assert_not_awaited()


class TestUpdateUserV2AllowedClientIPLockout:
    @pytest.fixture
    def mock_info(self) -> MagicMock:
        info = MagicMock()
        info.context.adapters.user.update_user_by_id = AsyncMock()
        return info

    @pytest.mark.parametrize("role", [UserRole.USER, UserRole.SUPERADMIN])
    @pytest.mark.parametrize(
        "allowlist",
        [[], ["10.0.0.0/8"], ["not-an-ip"]],
        ids=["empty", "excludes-current-ip", "invalid-cidr"],
    )
    async def test_self_lockout_rejected(
        self, mock_info: MagicMock, role: UserRole, allowlist: list[str]
    ) -> None:
        with (
            with_user_context(_user(role)),
            with_client_ip("192.168.1.5"),
            pytest.raises(InvalidAPIParameters),
        ):
            await cast(Any, update_user_v2).base_resolver(
                mock_info, UpdateUserV2InputGQL(allowed_client_ip=allowlist)
            )
        mock_info.context.adapters.user.update_user_by_id.assert_not_awaited()

    async def test_allowlist_including_current_ip_accepted(self, mock_info: MagicMock) -> None:
        with (
            patch.object(UpdateUserPayloadGQL, "from_pydantic"),
            with_user_context(_user(UserRole.USER)),
            with_client_ip("192.168.1.5"),
        ):
            await cast(Any, update_user_v2).base_resolver(
                mock_info, UpdateUserV2InputGQL(allowed_client_ip=["192.168.0.0/16"])
            )
        mock_info.context.adapters.user.update_user_by_id.assert_awaited_once()

    async def test_self_lockout_message_does_not_offer_force(self, mock_info: MagicMock) -> None:
        with (
            with_user_context(_user(UserRole.USER)),
            with_client_ip("192.168.1.5"),
            pytest.raises(InvalidAPIParameters) as exc_info,
        ):
            await cast(Any, update_user_v2).base_resolver(
                mock_info, UpdateUserV2InputGQL(allowed_client_ip=[])
            )
        assert "force" not in str(exc_info.value)
>>>>>>> fe5e46352 (fix(BAI-1530): make bulk user delete atomic, check self allowed IP lockout, fill bulk purge successes (#17425))
