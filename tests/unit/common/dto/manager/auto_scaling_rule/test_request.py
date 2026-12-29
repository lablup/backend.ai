"""Tests for ai.backend.common.dto.manager.auto_scaling_rule.request module."""

from __future__ import annotations

import uuid

import pytest
from pydantic import ValidationError

from ai.backend.common.dto.manager.auto_scaling_rule.request import CreateAutoScalingRuleRequest
from ai.backend.common.exception import BackendAISchemaValidationFailed
from ai.backend.common.types import AutoScalingMetricSource


class TestCreateAutoScalingRuleRequest:
    def test_min_replicas_above_max_replicas_raises_error(self) -> None:
        with pytest.raises((BackendAISchemaValidationFailed, ValidationError)):
            CreateAutoScalingRuleRequest(
                model_deployment_id=uuid.uuid4(),
                metric_source=AutoScalingMetricSource.KERNEL,
                metric_name="cpu",
                step_size=1,
                time_window=60,
                min_replicas=3,
                max_replicas=2,
            )

    @pytest.mark.parametrize(
        ("min_replicas", "max_replicas"),
        [(2, 2), (1, 3), (None, 2), (3, None)],
        ids=["equal", "min-below-max", "no-min", "no-max"],
    )
    def test_replica_bounds_not_crossing_are_accepted(
        self, min_replicas: int | None, max_replicas: int | None
    ) -> None:
        req = CreateAutoScalingRuleRequest(
            model_deployment_id=uuid.uuid4(),
            metric_source=AutoScalingMetricSource.KERNEL,
            metric_name="cpu",
            step_size=1,
            time_window=60,
            min_replicas=min_replicas,
            max_replicas=max_replicas,
        )
        assert (req.min_replicas, req.max_replicas) == (min_replicas, max_replicas)
