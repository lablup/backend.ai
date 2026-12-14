"""Unit tests for EndpointUpdaterSpec.build_values()."""

from ai.backend.manager.repositories.model_serving.updaters import EndpointUpdaterSpec
from ai.backend.manager.types import OptionalState


def test_build_values_syncs_replicas_and_desired_replicas() -> None:
    spec = EndpointUpdaterSpec(replicas=OptionalState.update(5))

    assert spec.build_values() == {"replicas": 5, "desired_replicas": 5}


def test_build_values_omits_desired_replicas_without_replicas() -> None:
    spec = EndpointUpdaterSpec(resource_group=OptionalState.update("default"))

    assert spec.build_values() == {"resource_group": "default"}
