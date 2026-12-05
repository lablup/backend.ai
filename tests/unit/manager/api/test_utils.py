from __future__ import annotations

import asyncio

import pytest

from ai.backend.manager.api.utils import call_non_bursty, mask_sensitive_keys


async def test_call_non_bursty() -> None:
    key = "x"
    execution_count = 0

    async def execute() -> None:
        nonlocal execution_count
        await asyncio.sleep(0)
        execution_count += 1

    # ensure reset
    await asyncio.sleep(0.11)

    # check run as coroutine
    execution_count = 0
    with pytest.raises(TypeError):
        await call_non_bursty(key, execute())  # ty: ignore[invalid-argument-type]

    # check run as coroutinefunction
    execution_count = 0
    await call_non_bursty(key, execute)
    assert execution_count == 1
    await asyncio.sleep(0.11)

    # check burstiness control
    execution_count = 0
    for _ in range(129):
        await call_non_bursty(key, execute)
    assert execution_count == 3
    await asyncio.sleep(0.01)
    await call_non_bursty(key, execute)
    assert execution_count == 3
    await asyncio.sleep(0.11)
    await call_non_bursty(key, execute)
    assert execution_count == 4
    for _ in range(64):
        await call_non_bursty(key, execute)
    assert execution_count == 5


def test_mask_sensitive_keys() -> None:
    a = {"a": 123, "my-Secret": "hello"}
    b = mask_sensitive_keys(a)
    # original is untouched
    assert a["a"] == 123
    assert a["my-Secret"] == "hello"
    # cloned has masked fields
    assert b["a"] == 123
    assert b["my-Secret"] == "***"
