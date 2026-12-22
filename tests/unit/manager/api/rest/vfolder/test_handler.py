from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.api_handlers import BodyParam
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.dto.manager.field import VFolderPermissionField
from ai.backend.common.dto.manager.vfolder.request import UpdateVFolderSharingStatusReq
from ai.backend.common.types import VFolderMountPolicy
from ai.backend.manager.api.rest.vfolder.handler import VFolderHandler
from ai.backend.manager.dto.context import UserContext
from ai.backend.manager.errors.permission import NotEnoughPermission
from ai.backend.manager.models.user.row import UserRole
from ai.backend.manager.services.vfolder.actions.invite import RevokeInvitedVFolderAction
from ai.backend.manager.services.vfolder.actions.sharing import UpdateVFolderSharingStatusAction


@pytest.fixture
def mock_processors() -> MagicMock:
    mock_processors = MagicMock()
    mock_processors.vfolder_invite.revoke_invited_vfolder.run = AsyncMock()
    mock_processors.vfolder_sharing.update_sharing_status.run = AsyncMock()
    return mock_processors


@pytest.fixture
def handler(mock_processors: MagicMock) -> VFolderHandler:
    return VFolderHandler(
        auth=mock_processors.auth,
        user=mock_processors.user,
        vfolder=mock_processors.vfolder,
        vfolder_file=mock_processors.vfolder_file,
        vfolder_invite=mock_processors.vfolder_invite,
        vfolder_sharing=mock_processors.vfolder_sharing,
    )


@pytest.fixture
def user_ctx() -> UserContext:
    return UserContext(
        user_uuid=uuid.uuid4(),
        user_email="user@example.com",
        user_domain="default",
        user_role=UserRole.USER,
        access_key="AKTEST",
        is_admin=False,
        is_superadmin=False,
    )


@pytest.fixture
def refused_take_back(mock_processors: MagicMock) -> None:
    mock_processors.vfolder_invite.revoke_invited_vfolder.run.side_effect = NotEnoughPermission()


def _sharing_body(
    vfolder_id: uuid.UUID, perms: list[tuple[uuid.UUID, VFolderPermissionField | None]]
) -> BodyParam[UpdateVFolderSharingStatusReq]:
    body: BodyParam[UpdateVFolderSharingStatusReq] = BodyParam(UpdateVFolderSharingStatusReq)
    return body.from_body({
        "vfolder": str(vfolder_id),
        "user_perm": [
            {"user_id": str(user_id), "perm": None if perm is None else perm.value}
            for user_id, perm in perms
        ],
    })


class TestUpdateVFolderSharingStatus:
    async def test_a_take_back_runs_the_revoke_action(
        self,
        handler: VFolderHandler,
        mock_processors: MagicMock,
        user_ctx: UserContext,
    ) -> None:
        vfolder_id = uuid.uuid4()
        taken_back, restated = uuid.uuid4(), uuid.uuid4()

        await handler.update_vfolder_sharing_status(
            _sharing_body(
                vfolder_id,
                [(taken_back, None), (restated, VFolderPermissionField.READ_WRITE)],
            ),
            user_ctx,
        )

        mock_processors.vfolder_invite.revoke_invited_vfolder.run.assert_awaited_once_with(
            RevokeInvitedVFolderAction(
                vfolder_uuid=VFolderUUID(vfolder_id), shared_user_id=taken_back
            )
        )
        mock_processors.vfolder_sharing.update_sharing_status.run.assert_awaited_once_with(
            UpdateVFolderSharingStatusAction(
                vfolder_uuid=VFolderUUID(vfolder_id),
                to_update=[(restated, VFolderMountPolicy.READ_WRITE)],
            )
        )

    @pytest.mark.usefixtures("refused_take_back")
    async def test_a_refused_take_back_changes_no_share(
        self,
        handler: VFolderHandler,
        mock_processors: MagicMock,
        user_ctx: UserContext,
    ) -> None:
        with pytest.raises(NotEnoughPermission):
            await handler.update_vfolder_sharing_status(
                _sharing_body(
                    uuid.uuid4(),
                    [(uuid.uuid4(), None), (uuid.uuid4(), VFolderPermissionField.READ_WRITE)],
                ),
                user_ctx,
            )

        mock_processors.vfolder_sharing.update_sharing_status.run.assert_not_awaited()
