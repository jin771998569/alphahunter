"""WebSocket /ws/market 测试。

策略：FastAPI TestClient（同步）+ mock Redis pubsub。
- publish_market 直接调（触发路由）
- 用 monkeypatch 替换 subscribe_market 为可控 async generator
"""
from __future__ import annotations

import asyncio
import json
import os
import tempfile

import pytest
from fastapi.testclient import TestClient

from alphahunter.api.ws.market import (
    _code_to_sockets,
    _register,
    _route_message,
    _unregister,
    _unregister_all,
)
from alphahunter.config import settings


@pytest.fixture
def temp_db(monkeypatch: pytest.MonkeyPatch) -> str:
    """独立 sqlite（WS 测试不需要 DB，但 app 启动要 settings OK）。"""
    with tempfile.NamedTemporaryFile(suffix=".db", delete=False) as f:
        db_path = f.name
    monkeypatch.setattr(settings, "database_url", f"sqlite+aiosqlite:///{db_path}")
    yield db_path
    os.unlink(db_path)


@pytest.fixture
def mock_pubsub(monkeypatch: pytest.MonkeyPatch) -> asyncio.Queue:
    """替换 ws_market 模块的 subscribe_market 为可控 queue。"""
    from alphahunter.api.ws import market as ws_module

    queue: asyncio.Queue = asyncio.Queue()

    async def fake_subscribe():
        while True:
            yield await queue.get()

    monkeypatch.setattr(ws_module, "subscribe_market", fake_subscribe)
    return queue


# ---------- 路由逻辑单元测试（不需要 WS / Redis） ----------

class _FakeWebSocket:
    def __init__(self) -> None:
        self.sent: list[str] = []
        self.closed = False

    async def send_text(self, text: str) -> None:
        self.sent.append(text)

    async def close(self, code: int = 1000) -> None:  # noqa: ARG002
        self.closed = True


async def test_register_unregister() -> None:
    ws = _FakeWebSocket()
    await _register("600519.SH", ws)
    assert ws in _code_to_sockets.get("600519.SH", set())

    await _unregister("600519.SH", ws)
    assert "600519.SH" not in _code_to_sockets


async def test_route_message_to_subscribed_client() -> None:
    ws1 = _FakeWebSocket()
    ws2 = _FakeWebSocket()
    await _register("600519.SH", ws1)
    await _register("000001.SZ", ws2)
    await _register("600519.SH", ws2)  # ws2 也订阅 600519

    await _route_message(["600519.SH"], {"price": 1680.5})

    assert len(ws1.sent) == 1
    assert len(ws2.sent) == 1  # ws2 订阅了 600519
    payload = json.loads(ws1.sent[0])
    assert payload["codes"] == ["600519.SH"]
    assert payload["data"] == {"price": 1680.5}

    # 清理
    await _unregister_all(ws1, {"600519.SH"})
    await _unregister_all(ws2, {"000001.SZ", "600519.SH"})


async def test_route_message_no_subscribers() -> None:
    """没订阅的 codes 不应报错。"""
    await _route_message(["999999.SH"], {"price": 1.0})  # 不应抛


async def test_route_message_dead_socket_cleaned() -> None:
    """send_text 抛异常的 socket 应被自动清理。"""
    class _DeadWebSocket(_FakeWebSocket):
        async def send_text(self, text: str) -> None:  # type: ignore[override]
            raise RuntimeError("connection closed")

    dead = _DeadWebSocket()
    live = _FakeWebSocket()
    await _register("600519.SH", dead)
    await _register("600519.SH", live)

    await _route_message(["600519.SH"], {"price": 1.0})

    # dead 应被自动清理
    assert dead not in _code_to_sockets.get("600519.SH", set())
    assert live in _code_to_sockets["600519.SH"]
    assert len(live.sent) == 1

    # 清理
    await _unregister("600519.SH", live)


# ---------- 端到端 WebSocket 测试（用 FastAPI TestClient + mock pubsub） ----------

@pytest.fixture
def client(temp_db: str) -> TestClient:
    from alphahunter.main import app

    return TestClient(app)


def test_websocket_no_codes_rejected(client: TestClient, mock_pubsub) -> None:
    """不传 codes 应被立即关闭。"""
    from starlette.websockets import WebSocketDisconnect

    with (
        pytest.raises(WebSocketDisconnect),
        client.websocket_connect("/ws/market?codes=") as ws,
    ):
        ws.receive_json()


def test_websocket_subscribe_and_hello(client: TestClient, mock_pubsub) -> None:
    """连接后立即收到 subscribed 消息。"""
    with client.websocket_connect("/ws/market?codes=600519.SH") as ws:
        hello = ws.receive_json()
        assert hello["type"] == "subscribed"
        assert hello["codes"] == ["600519.SH"]


def test_websocket_subscribe_extra_codes(client: TestClient, mock_pubsub) -> None:
    """连接后发 subscribe 增量添加 codes。"""
    with client.websocket_connect("/ws/market?codes=600519.SH") as ws:
        ws.receive_json()  # 初始 subscribed
        ws.send_json({"action": "subscribe", "codes": ["000001.SZ"]})
        resp = ws.receive_json()
        assert resp["type"] == "subscribed"
        assert resp["codes"] == ["000001.SZ"]


def test_websocket_unsubscribe(client: TestClient, mock_pubsub) -> None:
    with client.websocket_connect("/ws/market?codes=600519.SH,000001.SZ") as ws:
        ws.receive_json()  # hello
        ws.send_json({"action": "unsubscribe", "codes": ["000001.SZ"]})
        resp = ws.receive_json()
        assert resp["type"] == "unsubscribed"
        assert resp["codes"] == ["000001.SZ"]


def test_websocket_ping(client: TestClient, mock_pubsub) -> None:
    with client.websocket_connect("/ws/market?codes=600519.SH") as ws:
        ws.receive_json()  # hello
        ws.send_json({"action": "ping"})
        resp = ws.receive_json()
        assert resp == {"type": "pong"}


def test_websocket_invalid_json(client: TestClient, mock_pubsub) -> None:
    with client.websocket_connect("/ws/market?codes=600519.SH") as ws:
        ws.receive_json()  # hello
        ws.send_text("not json")
        resp = ws.receive_json()
        assert "error" in resp


def test_websocket_unknown_action(client: TestClient, mock_pubsub) -> None:
    with client.websocket_connect("/ws/market?codes=600519.SH") as ws:
        ws.receive_json()  # hello
        ws.send_json({"action": "explode"})
        resp = ws.receive_json()
        assert "error" in resp
        assert "explode" in resp["error"]


# ---------- 端到端推送测试：mock subscribe_market 触发真实推送 ----------

def test_websocket_receives_published_message(
    client: TestClient, mock_pubsub: asyncio.Queue
) -> None:
    """连接 ws 后，publish_market 触发，应该收到推送。"""
    with client.websocket_connect("/ws/market?codes=600519.SH") as ws:
        ws.receive_json()  # hello
        # 模拟 publish_market
        mock_pubsub.put_nowait({"codes": ["600519.SH"], "data": {"price": 1680.5}})
        msg = ws.receive_json()
        assert msg["codes"] == ["600519.SH"]
        assert msg["data"] == {"price": 1680.5}
