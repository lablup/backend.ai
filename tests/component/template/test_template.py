from __future__ import annotations

import json
from typing import TYPE_CHECKING

import pytest

from ai.backend.client.v2.exceptions import NotFoundError, PermissionDeniedError
from ai.backend.client.v2.registry import BackendAIClientRegistry
from ai.backend.common.dto.manager.template import (
    CreateClusterTemplateRequest,
    CreateClusterTemplateResponse,
    CreateSessionTemplateRequest,
    CreateSessionTemplateResponse,
    DeleteClusterTemplateResponse,
    DeleteSessionTemplateResponse,
    GetClusterTemplateRequest,
    GetClusterTemplateResponse,
    GetSessionTemplateRequest,
    GetSessionTemplateResponse,
    ListClusterTemplatesRequest,
    ListSessionTemplatesRequest,
    UpdateClusterTemplateRequest,
    UpdateClusterTemplateResponse,
    UpdateSessionTemplateRequest,
    UpdateSessionTemplateResponse,
)
from ai.backend.testutils.fixtures import DomainFixtureData

if TYPE_CHECKING:
    from tests.component.conftest import UserFixtureData


def _session_template_payload(name: str = "test-template", **item_owner: str) -> str:
    return json.dumps([
        {
            "name": name,
            **item_owner,
            "template": {
                "apiVersion": "v1",
                "kind": "taskTemplate",
                "metadata": {"name": name},
                "spec": {
                    "kernel": {"image": "cr.backend.ai/testing/python:3.9"},
                },
            },
        }
    ])


def _cluster_template_payload(
    name: str,
    session_template_id: str,
) -> str:
    return json.dumps({
        "apiVersion": "v1",
        "kind": "clusterTemplate",
        "mode": "single-node",
        "metadata": {"name": name},
        "spec": {
            "nodes": [
                {
                    "role": "main",
                    "session_template": session_template_id,
                    "replicas": 1,
                },
            ],
        },
    })


# ====================================================================
# Session Template Tests
# ====================================================================


class TestCreateSessionTemplate:
    async def test_admin_creates_session_template(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("admin-tpl"),
            ),
        )
        assert isinstance(result, CreateSessionTemplateResponse)
        items = result.root
        assert len(items) == 1
        assert items[0].id != ""
        assert items[0].user != ""

    async def test_user_creates_session_template(
        self,
        user_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        result = await user_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("user-tpl"),
            ),
        )
        assert isinstance(result, CreateSessionTemplateResponse)
        items = result.root
        assert len(items) == 1
        assert items[0].id != ""

    async def test_user_may_not_create_a_template_of_another_user(
        self,
        user_registry: BackendAIClientRegistry,
        admin_user_fixture: UserFixtureData,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        with pytest.raises(PermissionDeniedError):
            await user_registry.template.create_session_template(
                CreateSessionTemplateRequest(
                    domain=domain_fixture.domain_name,
                    group=group_name_fixture,
                    payload=_session_template_payload(user_uuid=str(admin_user_fixture.user_uuid)),
                ),
            )


class TestGetSessionTemplate:
    async def test_admin_gets_session_template(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        create_result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("get-test"),
            ),
        )
        template_id = create_result.root[0].id

        result = await admin_registry.template.get_session_template(template_id)
        assert isinstance(result, GetSessionTemplateResponse)
        assert result.name == "get-test"
        assert result.template is not None

    async def test_user_gets_session_template(
        self,
        user_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        create_result = await user_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("user-get-test"),
            ),
        )
        template_id = create_result.root[0].id

        result = await user_registry.template.get_session_template(template_id)
        assert isinstance(result, GetSessionTemplateResponse)
        assert result.name == "user-get-test"

    async def test_get_with_format_param(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        create_result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("fmt-test"),
            ),
        )
        template_id = create_result.root[0].id

        result = await admin_registry.template.get_session_template(
            template_id,
            GetSessionTemplateRequest(format="json"),
        )
        assert isinstance(result, GetSessionTemplateResponse)


class TestListSessionTemplates:
    async def test_list_session_templates(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("list-test"),
            ),
        )

        result = await admin_registry.template.list_session_templates(
            ListSessionTemplatesRequest(),
        )
        assert isinstance(result.root, list)

    async def test_owner_sees_their_template(
        self,
        user_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        created = await user_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("owned-by-user"),
            ),
        )

        result = await user_registry.template.list_session_templates(
            ListSessionTemplatesRequest(),
        )

        assert created.root[0].id in [item.id for item in result.root]

    @pytest.mark.parametrize("list_all", [False, True], ids=["default", "asking-for-all"])
    async def test_user_does_not_see_a_project_they_are_not_in(
        self,
        user_registry: BackendAIClientRegistry,
        task_template_id_in_a_project_nobody_joined: str,
        list_all: bool,
    ) -> None:
        result = await user_registry.template.list_session_templates(
            ListSessionTemplatesRequest(all=list_all),
        )

        assert task_template_id_in_a_project_nobody_joined not in [item.id for item in result.root]

    async def test_superadmin_asking_for_all_sees_every_template(
        self,
        admin_registry: BackendAIClientRegistry,
        task_template_id_in_a_project_nobody_joined: str,
    ) -> None:
        result = await admin_registry.template.list_session_templates(
            ListSessionTemplatesRequest(all=True),
        )

        assert task_template_id_in_a_project_nobody_joined in [item.id for item in result.root]


class TestUpdateSessionTemplate:
    async def test_admin_updates_session_template(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        create_result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("update-before"),
            ),
        )
        template_id = create_result.root[0].id

        result = await admin_registry.template.update_session_template(
            template_id,
            UpdateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("update-after"),
            ),
        )
        assert isinstance(result, UpdateSessionTemplateResponse)
        assert result.success is True

        get_result = await admin_registry.template.get_session_template(template_id)
        assert get_result.name == "update-after"

    async def test_admin_hands_a_template_to_a_project_member(
        self,
        admin_registry: BackendAIClientRegistry,
        regular_user_fixture: UserFixtureData,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        create_result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload(),
            ),
        )
        template_id = create_result.root[0].id

        await admin_registry.template.update_session_template(
            template_id,
            UpdateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload(user_uuid=str(regular_user_fixture.user_uuid)),
            ),
        )

        get_result = await admin_registry.template.get_session_template(template_id)
        assert get_result.user_uuid == str(regular_user_fixture.user_uuid)

    async def test_user_may_not_hand_their_template_to_another_user(
        self,
        user_registry: BackendAIClientRegistry,
        regular_user_fixture: UserFixtureData,
        admin_user_fixture: UserFixtureData,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        create_result = await user_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload(),
            ),
        )
        template_id = create_result.root[0].id

        with pytest.raises(PermissionDeniedError):
            await user_registry.template.update_session_template(
                template_id,
                UpdateSessionTemplateRequest(
                    domain=domain_fixture.domain_name,
                    group=group_name_fixture,
                    payload=_session_template_payload(user_uuid=str(admin_user_fixture.user_uuid)),
                ),
            )

        get_result = await user_registry.template.get_session_template(template_id)
        assert get_result.user_uuid == str(regular_user_fixture.user_uuid)


class TestDeleteSessionTemplate:
    async def test_admin_deletes_session_template(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        create_result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("delete-test"),
            ),
        )
        template_id = create_result.root[0].id

        result = await admin_registry.template.delete_session_template(template_id)
        assert isinstance(result, DeleteSessionTemplateResponse)
        assert result.success is True

    async def test_get_deleted_template_returns_empty(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        create_result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("del-verify"),
            ),
        )
        template_id = create_result.root[0].id

        await admin_registry.template.delete_session_template(template_id)

        # The server returns 404 for soft-deleted templates.
        with pytest.raises(NotFoundError):
            await admin_registry.template.get_session_template(template_id)


# ====================================================================
# Cluster Template Tests
# ====================================================================


class TestCreateClusterTemplate:
    async def test_admin_creates_cluster_template(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        # First, create a session template to reference.
        st_result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("cluster-dep"),
            ),
        )
        session_tpl_id = st_result.root[0].id

        result = await admin_registry.template.create_cluster_template(
            CreateClusterTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_cluster_template_payload("test-cluster", session_tpl_id),
            ),
        )
        assert isinstance(result, CreateClusterTemplateResponse)
        assert result.id != ""
        assert result.user != ""


class TestGetClusterTemplate:
    async def test_admin_gets_cluster_template(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        st_result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("ct-get-dep"),
            ),
        )
        session_tpl_id = st_result.root[0].id

        ct_result = await admin_registry.template.create_cluster_template(
            CreateClusterTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_cluster_template_payload("ct-get-test", session_tpl_id),
            ),
        )
        cluster_tpl_id = ct_result.id

        result = await admin_registry.template.get_cluster_template(
            cluster_tpl_id,
            GetClusterTemplateRequest(format="json"),
        )
        assert isinstance(result, GetClusterTemplateResponse)
        assert result.root is not None

    async def test_get_with_format_param(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        st_result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("ct-fmt-dep"),
            ),
        )
        session_tpl_id = st_result.root[0].id

        ct_result = await admin_registry.template.create_cluster_template(
            CreateClusterTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_cluster_template_payload("ct-fmt-test", session_tpl_id),
            ),
        )
        cluster_tpl_id = ct_result.id

        result = await admin_registry.template.get_cluster_template(
            cluster_tpl_id,
            GetClusterTemplateRequest(format="json"),
        )
        assert isinstance(result, GetClusterTemplateResponse)


class TestListClusterTemplates:
    async def test_list_cluster_templates(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        st_result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("ct-list-dep"),
            ),
        )
        session_tpl_id = st_result.root[0].id

        await admin_registry.template.create_cluster_template(
            CreateClusterTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_cluster_template_payload("ct-list-test", session_tpl_id),
            ),
        )

        result = await admin_registry.template.list_cluster_templates(
            ListClusterTemplatesRequest(),
        )
        assert isinstance(result.root, list)


class TestUpdateClusterTemplate:
    async def test_admin_updates_cluster_template(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        st_result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("ct-upd-dep"),
            ),
        )
        session_tpl_id = st_result.root[0].id

        ct_result = await admin_registry.template.create_cluster_template(
            CreateClusterTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_cluster_template_payload("ct-upd-before", session_tpl_id),
            ),
        )
        cluster_tpl_id = ct_result.id

        result = await admin_registry.template.update_cluster_template(
            cluster_tpl_id,
            UpdateClusterTemplateRequest(
                payload=_cluster_template_payload("ct-upd-after", session_tpl_id),
            ),
        )
        assert isinstance(result, UpdateClusterTemplateResponse)
        assert result.success is True


class TestDeleteClusterTemplate:
    async def test_admin_deletes_cluster_template(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        group_name_fixture: str,
    ) -> None:
        st_result = await admin_registry.template.create_session_template(
            CreateSessionTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_session_template_payload("ct-del-dep"),
            ),
        )
        session_tpl_id = st_result.root[0].id

        ct_result = await admin_registry.template.create_cluster_template(
            CreateClusterTemplateRequest(
                domain=domain_fixture.domain_name,
                group=group_name_fixture,
                payload=_cluster_template_payload("ct-del-test", session_tpl_id),
            ),
        )
        cluster_tpl_id = ct_result.id

        result = await admin_registry.template.delete_cluster_template(cluster_tpl_id)
        assert isinstance(result, DeleteClusterTemplateResponse)
        assert result.success is True
