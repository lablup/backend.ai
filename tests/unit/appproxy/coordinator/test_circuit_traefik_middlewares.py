"""The Go plugin config tells Traefik when to ask the worker whether an inference token is revoked."""

from __future__ import annotations

from datetime import UTC, datetime
from unittest.mock import MagicMock
from uuid import uuid4

import pytest

from ai.backend.appproxy.common.types import AppMode, FrontendMode, ProxyProtocol
from ai.backend.appproxy.coordinator.models.circuit import Circuit


def _circuit(*, app_mode: AppMode, open_to_public: bool) -> Circuit:
    circuit = Circuit()
    circuit.id = uuid4()
    circuit.app = "inference" if app_mode == AppMode.INFERENCE else "jupyter"
    circuit.protocol = ProxyProtocol.HTTP
    circuit.worker = uuid4()
    circuit.app_mode = app_mode
    circuit.frontend_mode = FrontendMode.PORT
    circuit.port = 10205
    circuit.subdomain = None
    circuit.envs = {}
    circuit.arguments = None
    circuit.open_to_public = open_to_public
    circuit.allowed_client_ips = None
    circuit.user_id = None if app_mode == AppMode.INFERENCE else uuid4()
    circuit.endpoint_id = uuid4() if app_mode == AppMode.INFERENCE else None
    circuit.runtime_variant = None
    circuit.session_ids = [uuid4()]
    circuit.route_info = []
    circuit.created_at = datetime.now(UTC)
    circuit.updated_at = datetime.now(UTC)
    circuit.worker_row = MagicMock(traefik_last_used_marker_path="/run/marker.socket")
    return circuit


@pytest.fixture
def local_config() -> MagicMock:
    config = MagicMock()
    config.permit_hash.secret = b"permit"
    config.secrets.jwt_secret = "a" * 32
    config.proxy_coordinator.content_encoding.rejected_encodings = []
    return config


class TestGoPluginTokenRevocationCheck:
    @pytest.mark.parametrize(
        ("app_mode", "open_to_public", "expected"),
        [
            (AppMode.INFERENCE, False, "true"),
            (AppMode.INFERENCE, True, "false"),
            (AppMode.INTERACTIVE, False, "false"),
        ],
        ids=["private inference", "public inference", "interactive"],
    )
    def test_check_is_on_only_for_private_inference(
        self, local_config: MagicMock, app_mode: AppMode, open_to_public: bool, expected: str
    ) -> None:
        circuit = _circuit(app_mode=app_mode, open_to_public=open_to_public)

        middlewares = circuit.get_traefik_middlewares(local_config)

        go_plugin = middlewares[f"bai_appproxy_plugin_{circuit.id}_go"]["plugin"]
        assert go_plugin["appproxy-traefik-plugin-go"]["checktokenrevocation"] == expected
