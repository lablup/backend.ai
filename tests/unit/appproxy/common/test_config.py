from __future__ import annotations

from dataclasses import dataclass

import pytest

from ai.backend.appproxy.common.config import ContentEncodingConfig, RedisConfig
from ai.backend.common.defs import RedisRole
from ai.backend.common.types import RedisProfileTarget


@dataclass(frozen=True)
class _RejectedEncodingsCase:
    configured: list[str]
    expected: list[str]


class TestContentEncodingConfig:
    @pytest.mark.parametrize(
        "case",
        [
            _RejectedEncodingsCase(configured=[], expected=[]),
            _RejectedEncodingsCase(configured=["br"], expected=["br"]),
            _RejectedEncodingsCase(configured=[" br ", "zstd "], expected=["br", "zstd"]),
            _RejectedEncodingsCase(configured=["BR", " Zstd "], expected=["br", "zstd"]),
        ],
        ids=lambda case: ",".join(case.configured) or "empty",
    )
    def test_strips_whitespace_and_lowercases_rejected_encodings(
        self, case: _RejectedEncodingsCase
    ) -> None:
        config = ContentEncodingConfig.model_validate({"rejected_encodings": case.configured})

        assert config.rejected_encodings == case.expected


@pytest.fixture
def redis_config_with_tls() -> RedisConfig:
    return RedisConfig.model_validate({
        "addr": {"host": "127.0.0.1", "port": 6379},
        "use_tls": True,
        "tls_skip_verify": True,
    })


@pytest.fixture
def redis_config_without_tls_settings() -> RedisConfig:
    return RedisConfig.model_validate({"addr": {"host": "127.0.0.1", "port": 6379}})


class TestRedisConfigTLS:
    """The coordinator and the worker build their target with RedisProfileTarget.from_dict()."""

    def test_tls_settings_reach_target(self, redis_config_with_tls: RedisConfig) -> None:
        profile_target = RedisProfileTarget.from_dict(redis_config_with_tls.to_dict())
        target = profile_target.profile_target(RedisRole.LIVE).to_valkey_target()

        assert target.use_tls is True
        assert target.tls_skip_verify is True

    def test_tls_is_off_by_default(self, redis_config_without_tls_settings: RedisConfig) -> None:
        profile_target = RedisProfileTarget.from_dict(redis_config_without_tls_settings.to_dict())
        target = profile_target.profile_target(RedisRole.LIVE).to_valkey_target()

        assert target.use_tls is False
        assert target.tls_skip_verify is False
