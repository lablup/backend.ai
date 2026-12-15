"""Unit tests for the endpoint update specs' build_values()."""

import uuid

from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.manager.models.endpoint.updaters import (
    DeploymentUpdater,
    LegacyEndpointUpdater,
)
from ai.backend.manager.types import OptionalState


def _deployment_id() -> DeploymentID:
    return DeploymentID(uuid.uuid4())


def test_build_values_empty_when_no_fields_set() -> None:
    assert DeploymentUpdater(deployment_id=_deployment_id()).build_values() == {}


def test_build_values_syncs_replicas_and_desired_replicas() -> None:
    # A manual scale must write desired_replicas alongside replicas; the scaling
    # goal is COALESCE(desired_replicas, replicas), so a stale desired_replicas
    # would otherwise override the new count (BA-6542).
    updater = DeploymentUpdater(
        deployment_id=_deployment_id(),
        replica_count=OptionalState.update(5),
    )

    values = updater.build_values()

    assert values == {
        "replicas": 5,
        "desired_replicas": 5,
    }


def test_legacy_build_values_syncs_replicas_and_desired_replicas() -> None:
    updater = LegacyEndpointUpdater(
        deployment_id=_deployment_id(),
        replicas=OptionalState.update(5),
    )

    assert updater.build_values() == {"replicas": 5, "desired_replicas": 5}


def test_legacy_build_values_omits_desired_replicas_without_replicas() -> None:
    updater = LegacyEndpointUpdater(
        deployment_id=_deployment_id(),
        resource_group=OptionalState.update("default"),
    )

    assert updater.build_values() == {"resource_group": "default"}
