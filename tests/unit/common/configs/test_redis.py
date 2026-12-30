from __future__ import annotations

from dataclasses import dataclass

import pytest

from ai.backend.common.configs.redis import RedisConfig
from ai.backend.common.defs import RedisRole


@dataclass(frozen=True)
class _TLSCase:
    use_tls: bool
    tls_skip_verify: bool


@pytest.fixture(
    params=[
        _TLSCase(use_tls=True, tls_skip_verify=True),
        _TLSCase(use_tls=True, tls_skip_verify=False),
        _TLSCase(use_tls=False, tls_skip_verify=False),
    ],
    ids=["tls-skip-verify", "tls", "no-tls"],
)
def tls_case(request: pytest.FixtureRequest) -> _TLSCase:
    case: _TLSCase = request.param
    return case


@pytest.fixture
def redis_config(tls_case: _TLSCase) -> RedisConfig:
    return RedisConfig.model_validate({
        "addr": {"host": "127.0.0.1", "port": 6379},
        "use_tls": tls_case.use_tls,
        "tls_skip_verify": tls_case.tls_skip_verify,
    })


@pytest.fixture
def redis_config_with_override(tls_case: _TLSCase) -> RedisConfig:
    """Only the STREAM override carries the TLS settings of the case."""
    return RedisConfig.model_validate({
        "addr": {"host": "127.0.0.1", "port": 6379},
        "override_configs": {
            RedisRole.STREAM: {
                "addr": {"host": "127.0.0.1", "port": 6380},
                "use_tls": tls_case.use_tls,
                "tls_skip_verify": tls_case.tls_skip_verify,
            },
        },
    })


class TestRedisConfigTLS:
    """The TLS settings reach the target that the Valkey clients connect with."""

    def test_valkey_target(self, redis_config: RedisConfig, tls_case: _TLSCase) -> None:
        target = redis_config.to_valkey_target()

        assert target.use_tls is tls_case.use_tls
        assert target.tls_skip_verify is tls_case.tls_skip_verify

    def test_redis_target(self, redis_config: RedisConfig, tls_case: _TLSCase) -> None:
        target = redis_config.to_redis_target().to_valkey_target()

        assert target.use_tls is tls_case.use_tls
        assert target.tls_skip_verify is tls_case.tls_skip_verify

    def test_valkey_profile_target(self, redis_config: RedisConfig, tls_case: _TLSCase) -> None:
        target = redis_config.to_valkey_profile_target().profile_target(RedisRole.LIVE)

        assert target.use_tls is tls_case.use_tls
        assert target.tls_skip_verify is tls_case.tls_skip_verify

    def test_redis_profile_target(self, redis_config: RedisConfig, tls_case: _TLSCase) -> None:
        profile_target = redis_config.to_redis_profile_target()
        target = profile_target.profile_target(RedisRole.LIVE).to_valkey_target()

        assert target.use_tls is tls_case.use_tls
        assert target.tls_skip_verify is tls_case.tls_skip_verify

    def test_valkey_profile_target_override(
        self, redis_config_with_override: RedisConfig, tls_case: _TLSCase
    ) -> None:
        profile_target = redis_config_with_override.to_valkey_profile_target()

        override = profile_target.profile_target(RedisRole.STREAM)
        assert override.use_tls is tls_case.use_tls
        assert override.tls_skip_verify is tls_case.tls_skip_verify
        assert profile_target.profile_target(RedisRole.LIVE).use_tls is False

    def test_redis_profile_target_override(
        self, redis_config_with_override: RedisConfig, tls_case: _TLSCase
    ) -> None:
        profile_target = redis_config_with_override.to_redis_profile_target()

        override = profile_target.profile_target(RedisRole.STREAM).to_valkey_target()
        assert override.use_tls is tls_case.use_tls
        assert override.tls_skip_verify is tls_case.tls_skip_verify
        assert profile_target.profile_target(RedisRole.LIVE).use_tls is False
