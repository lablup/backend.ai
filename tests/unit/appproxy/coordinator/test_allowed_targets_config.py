from __future__ import annotations

from dataclasses import dataclass
from ipaddress import ip_network

import pytest

from ai.backend.appproxy.common.errors import ConfigValidationError
from ai.backend.appproxy.coordinator.config import AllowedTargetsConfig
from ai.backend.appproxy.coordinator.errors.target import ProxyTargetNotAllowedError

_AGENT_NETWORK_AND_PORT_RANGE = AllowedTargetsConfig(
    networks=[ip_network("10.0.0.0/24")],
    port_range=(30000, 31000),
)


@dataclass(frozen=True)
class _TargetCase:
    name: str
    allowed_targets: AllowedTargetsConfig
    host: str
    port: int


class TestEnsureAllowed:
    @pytest.mark.parametrize(
        "case",
        [
            _TargetCase(
                name="no-restriction-accepts-a-hostname-and-any-port",
                allowed_targets=AllowedTargetsConfig(networks=[], port_range=None),
                host="kernel.internal",
                port=6001,
            ),
            _TargetCase(
                name="first-port-of-the-range",
                allowed_targets=_AGENT_NETWORK_AND_PORT_RANGE,
                host="10.0.0.5",
                port=30000,
            ),
            _TargetCase(
                name="last-port-of-the-range",
                allowed_targets=_AGENT_NETWORK_AND_PORT_RANGE,
                host="10.0.0.5",
                port=31000,
            ),
        ],
        ids=lambda case: case.name,
    )
    def test_accepts(self, case: _TargetCase) -> None:
        case.allowed_targets.ensure_allowed(case.host, case.port)

    @pytest.mark.parametrize(
        "case",
        [
            _TargetCase(
                name="host-outside-the-networks",
                allowed_targets=_AGENT_NETWORK_AND_PORT_RANGE,
                host="10.0.1.5",
                port=30000,
            ),
            _TargetCase(
                name="hostname-under-networks",
                allowed_targets=_AGENT_NETWORK_AND_PORT_RANGE,
                host="kernel.internal",
                port=30000,
            ),
            _TargetCase(
                name="port-below-the-range",
                allowed_targets=_AGENT_NETWORK_AND_PORT_RANGE,
                host="10.0.0.5",
                port=29999,
            ),
            _TargetCase(
                name="port-above-the-range",
                allowed_targets=_AGENT_NETWORK_AND_PORT_RANGE,
                host="10.0.0.5",
                port=31001,
            ),
        ],
        ids=lambda case: case.name,
    )
    def test_refuses(self, case: _TargetCase) -> None:
        with pytest.raises(ProxyTargetNotAllowedError):
            case.allowed_targets.ensure_allowed(case.host, case.port)


class TestPortRangeValidation:
    def test_start_greater_than_end_is_refused(self) -> None:
        with pytest.raises(ConfigValidationError):
            AllowedTargetsConfig(networks=[], port_range=(31000, 30000))
