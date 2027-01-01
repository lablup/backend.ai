import asyncio
import json
from pathlib import Path
from unittest.mock import AsyncMock, Mock

import pytest

from ai.backend.kernel.base import BaseRunner
from ai.backend.kernel.service import ServiceParser


class TestModelServiceResult:
    @pytest.fixture
    def runner(self) -> Mock:
        runner = Mock(spec=BaseRunner)
        runner.outsock = AsyncMock()
        runner.service_parser = ServiceParser({})
        runner._service_lock = asyncio.Lock()
        runner.services_running = {}
        runner._start_service = BaseRunner._start_service.__get__(runner)
        runner.child_env = {}
        return runner

    async def test_missing_model_directory(self, runner: Mock, tmp_path: Path) -> None:
        missing = tmp_path / "missing"
        await BaseRunner.start_model_service(
            runner,
            {
                "name": "example",
                "model_path": str(missing),
                "service": {
                    "port": 8080,
                    "start_command": "python model.py",
                    "shell": None,
                    "pre_start_actions": [],
                },
            },
        )
        runner.outsock.send_multipart.assert_awaited_once()
        topic, payload = runner.outsock.send_multipart.await_args.args[0]
        assert topic == b"model-service-result"
        assert json.loads(payload) == {
            "status": "failed",
            "error": f"the model directory does not exist: {missing}",
        }

    async def test_missing_service_info(self, runner: Mock) -> None:
        await BaseRunner.start_model_service(runner, {})
        runner.outsock.send_multipart.assert_awaited_once()
        assert json.loads(runner.outsock.send_multipart.await_args.args[0][1]) == {
            "status": "failed",
            "error": "service info not provided",
        }

    async def test_invalid_template_argument(self, runner: Mock, tmp_path: Path) -> None:
        await BaseRunner.start_model_service(
            runner,
            {
                "name": "example",
                "model_path": str(tmp_path),
                "service": {
                    "port": 8080,
                    "start_command": [
                        "vllm",
                        "--default-chat-template-kwargs",
                        '{"enable_thinking": false}',
                    ],
                    "shell": None,
                    "pre_start_actions": [],
                },
            },
        )
        runner.outsock.send_multipart.assert_awaited_once()
        result = json.loads(runner.outsock.send_multipart.await_args.args[0][1])
        assert result["status"] == "failed"
        assert "InvalidServiceDefinition" in result["error"]
        assert "Cannot interpolate service argument" in result["error"]
