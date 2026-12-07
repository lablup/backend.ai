import pytest

from ai.backend.client.exceptions import BackendAPIError
from ai.backend.client.request import Request
from ai.backend.client.session import AsyncSession

pytestmark = pytest.mark.integration


async def test_connection() -> None:
    async with AsyncSession():
        request = Request("GET", "/")
        async with request.fetch() as resp:
            assert "version" in await resp.json()


async def test_not_found() -> None:
    async with AsyncSession():
        request = Request("GET", "/invalid-url-wow")
        with pytest.raises(BackendAPIError) as e:
            async with request.fetch():
                pass
        assert e.value.status == 404
        request = Request("GET", "/auth/uh-oh")
        with pytest.raises(BackendAPIError) as e:
            async with request.fetch():
                pass
        assert e.value.status == 404


async def test_async_connection() -> None:
    async with AsyncSession():
        request = Request("GET", "/")
        async with request.fetch() as resp:
            assert "version" in await resp.json()
