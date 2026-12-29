"""Tests for the deployment data read off the endpoint row."""

from __future__ import annotations

import uuid
from dataclasses import dataclass

import pytest

from ai.backend.common.data.endpoint.types import EndpointLifecycle, ScalingState
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.manager.models.endpoint.row import EndpointRow
from ai.backend.manager.models.endpoint.searchable_fields import DeploymentSearchableFields


@dataclass(frozen=True)
class _StoredTagCase:
    name: str
    stored_tag: str | None
    expected_tags: list[str]


class TestDeploymentSearchableFields:
    @pytest.fixture
    def endpoint_row(self, case: _StoredTagCase) -> EndpointRow:
        return EndpointRow(
            id=DeploymentID(uuid.uuid4()),
            name="test-deployment",
            created_user=uuid.uuid4(),
            session_owner=uuid.uuid4(),
            domain="default",
            project=uuid.uuid4(),
            resource_group="default",
            lifecycle_stage=EndpointLifecycle.CREATED,
            scaling_state=ScalingState.STABLE,
            replicas=1,
            tag=case.stored_tag,
        )

    @pytest.mark.parametrize(
        "case",
        [
            _StoredTagCase(name="no-tag", stored_tag=None, expected_tags=[]),
            _StoredTagCase(name="several-tags", stored_tag="a,b,c", expected_tags=["a", "b", "c"]),
        ],
        ids=lambda case: case.name,
    )
    def test_to_data_returns_each_tag(
        self, endpoint_row: EndpointRow, case: _StoredTagCase
    ) -> None:
        data = DeploymentSearchableFields.own.to_data(endpoint_row)

        assert data.metadata.tags == case.expected_tags
