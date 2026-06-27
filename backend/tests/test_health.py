"""健康检查端点测试。"""
from __future__ import annotations


async def test_health_returns_ok(client) -> None:
    resp = await client.get("/api/v1/health")
    assert resp.status_code == 200
    data = resp.json()
    assert data["status"] == "ok"
    assert data["version"] == "0.1.0"
    assert data["environment"] in {"local", "dev", "prod"}


async def test_root_not_found(client) -> None:
    """Phase 0 阶段根路径尚未挂载页面，应返回 404。"""
    resp = await client.get("/")
    assert resp.status_code == 404
