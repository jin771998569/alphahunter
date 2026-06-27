"""WebSocket 路由：市场行情订阅。

端点（ARCHITECTURE.md §6.6）：
- WS /ws/market?codes=600519.SH,000001.SZ
  客户端订阅一组 ts_code，服务端按 code 路由推送。

数据流：
1. 数据生产端（orchestrator / background task）调 publish_market(codes, payload)
   -> Redis PUBLISH alphahunter:market
2. 服务端 subscribe_market 收消息 -> 按 payload.codes 路由到本地订阅了该 code 的 WS 客户端
3. WS 客户端收到 {"ts_code": ..., "payload": ...}

容错：WS 断开、Redis 断开、akshare 失败都不应导致服务端崩溃。
"""
from __future__ import annotations

import asyncio
import contextlib
import json
import logging
from collections import defaultdict
from typing import Any

from fastapi import APIRouter, WebSocket, WebSocketDisconnect, status

from alphahunter.core.redis import subscribe_market

router = APIRouter()

# 模块级 registry：ts_code -> set of WebSocket（同一进程内跨端点共享）
# 实际生产应该用 Redis 跨进程广播，本进程 registry 简化 Phase 2 单机部署
_code_to_sockets: dict[str, set[WebSocket]] = defaultdict(set)
_registry_lock = asyncio.Lock()


async def _register(code: str, ws: WebSocket) -> None:
    async with _registry_lock:
        _code_to_sockets[code].add(ws)


async def _unregister(code: str, ws: WebSocket) -> None:
    async with _registry_lock:
        _code_to_sockets[code].discard(ws)
        if not _code_to_sockets[code]:
            del _code_to_sockets[code]


async def _unregister_all(ws: WebSocket, codes: set[str]) -> None:
    async with _registry_lock:
        for code in codes:
            _code_to_sockets[code].discard(ws)
            if not _code_to_sockets[code]:
                del _code_to_sockets[code]


async def _route_message(codes: list[str], payload: dict[str, Any]) -> None:
    """按 codes 路由 payload 到对应 WS 客户端。"""
    targets: set[WebSocket] = set()
    async with _registry_lock:
        for code in codes:
            targets.update(_code_to_sockets.get(code, ()))
    if not targets:
        return
    msg = json.dumps({"codes": codes, "data": payload}, default=str)
    dead: list[WebSocket] = []
    for ws in targets:
        try:
            await ws.send_text(msg)
        except Exception:  # noqa: BLE001
            dead.append(ws)
    for ws in dead:
        # 清理死连接（注意：unregister 由 WS handler 自己负责）
        async with _registry_lock:
            for code_set in _code_to_sockets.values():
                code_set.discard(ws)


async def _pubsub_loop() -> None:
    """后台 task：订阅 Redis market 频道，路由到 WS 客户端。"""
    try:
        async for msg in subscribe_market():
            codes = msg.get("codes") or []
            data = msg.get("data") or {}
            if not codes:
                continue
            await _route_message(codes, data)
    except asyncio.CancelledError:
        raise
    except Exception:  # noqa: BLE001
        logging.exception("pubsub loop crashed")


@router.websocket("/ws/market")
async def ws_market(websocket: WebSocket) -> None:
    """订阅一组 ts_code 的实时行情。

    URL：ws://host/ws/market?codes=600519.SH,000001.SZ
    接收：服务端推送 {"codes": [...], "data": {...}}
    发送：客户端可发送 {"action": "subscribe", "codes": [...]} 增量订阅
    """
    codes = websocket.query_params.get("codes", "")
    initial_codes = {c.strip() for c in codes.split(",") if c.strip()}
    if not initial_codes:
        await websocket.close(code=status.WS_1008_POLICY_VIOLATION)
        return

    await websocket.accept()

    for c in initial_codes:
        await _register(c, websocket)

    # 启动 pubsub 后台 task（每个 connection 一个）
    pubsub_task = asyncio.create_task(_pubsub_loop())

    try:
        # 启动时立刻发一个 hello
        await websocket.send_json(
            {"type": "subscribed", "codes": sorted(initial_codes)}
        )

        while True:
            raw = await websocket.receive_text()
            try:
                msg = json.loads(raw)
            except (TypeError, ValueError):
                await websocket.send_json({"error": "invalid json"})
                continue
            action = msg.get("action")
            if action == "subscribe":
                new_codes = {
                    str(c).strip() for c in (msg.get("codes") or []) if c
                }
                for c in new_codes:
                    await _register(c, websocket)
                initial_codes.update(new_codes)
                await websocket.send_json(
                    {"type": "subscribed", "codes": sorted(new_codes)}
                )
            elif action == "unsubscribe":
                drop_codes = {
                    str(c).strip() for c in (msg.get("codes") or []) if c
                }
                for c in drop_codes:
                    await _unregister(c, websocket)
                initial_codes -= drop_codes
                await websocket.send_json(
                    {"type": "unsubscribed", "codes": sorted(drop_codes)}
                )
            elif action == "ping":
                await websocket.send_json({"type": "pong"})
            else:
                await websocket.send_json({"error": f"unknown action: {action}"})
    except WebSocketDisconnect:
        pass
    except Exception:  # noqa: BLE001
        logging.exception("ws_market crashed")
    finally:
        pubsub_task.cancel()
        with contextlib.suppress(asyncio.CancelledError, Exception):
            await pubsub_task
        await _unregister_all(websocket, initial_codes)
