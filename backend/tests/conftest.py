"""pytest 全局 fixture。"""
from __future__ import annotations

import pytest
from httpx import ASGITransport, AsyncClient

from alphahunter.main import app


@pytest.fixture
async def client() -> AsyncClient:
    """异步 HTTP 客户端，绑到 FastAPI ASGI app。"""
    transport = ASGITransport(app=app)
    async with AsyncClient(transport=transport, base_url="http://test") as ac:
        yield ac
