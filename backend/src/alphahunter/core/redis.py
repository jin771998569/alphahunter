"""Redis 异步客户端 + 行情缓存 helper。

Phase 2 阶段：
- 实时行情缓存（3s TTL，ARCHITECTURE.md §8）
- WebSocket Pub/Sub 频道（market 推送）
- 限流计数（Phase 10 上线时启用）

依赖：redis>=5.2 自带 redis.asyncio。
"""
from __future__ import annotations

import json
from collections.abc import AsyncIterator
from typing import Any

from loguru import logger
from redis.asyncio import Redis, from_url

from alphahunter.config import settings

# 行情频道前缀（WebSocket 推送到这个 channel，前端订阅这个 channel）
MARKET_CHANNEL_PREFIX = "alphahunter:market"
# 行情缓存 key 前缀
QUOTE_CACHE_PREFIX = "alphahunter:quote"
# 默认缓存 TTL（秒）
DEFAULT_QUOTE_TTL = 3


_redis: Redis | None = None


def get_redis() -> Redis:
    """全局共享一个 Redis 异步 client（懒初始化）。

    decode_responses=True：所有 GET/Pub/Sub 收到 str 而不是 bytes。
    """
    global _redis
    if _redis is None:
        _redis = from_url(
            settings.redis_url,
            encoding="utf-8",
            decode_responses=True,
            socket_timeout=5,
            socket_connect_timeout=3,
        )
    return _redis


async def close_redis() -> None:
    """应用关闭时清理。"""
    global _redis
    if _redis is not None:
        try:
            await _redis.aclose()
        except Exception as e:  # noqa: BLE001
            logger.warning("redis close failed: {}", e)
        _redis = None


# ---------- 行情缓存 helper ----------

async def cache_get_json(key: str) -> Any | None:
    """读取 JSON 缓存（不存在返回 None）。"""
    try:
        raw = await get_redis().get(key)
    except Exception as e:  # noqa: BLE001
        logger.warning("redis GET failed key={} err={}", key, e)
        return None
    if raw is None:
        return None
    try:
        return json.loads(raw)
    except (TypeError, ValueError):
        return None


async def cache_set_json(key: str, value: Any, ttl: int = DEFAULT_QUOTE_TTL) -> None:
    """写 JSON 缓存。"""
    try:
        await get_redis().set(key, json.dumps(value, default=str), ex=ttl)
    except Exception as e:  # noqa: BLE001
        logger.warning("redis SET failed key={} err={}", key, e)


async def cache_quote(ts_code: str, payload: dict[str, Any]) -> None:
    """行情快照专用：key=alphahunter:quote:{ts_code}，3s TTL。"""
    await cache_set_json(f"{QUOTE_CACHE_PREFIX}:{ts_code}", payload, ttl=DEFAULT_QUOTE_TTL)


async def get_cached_quote(ts_code: str) -> dict[str, Any] | None:
    """读行情快照缓存。"""
    result = await cache_get_json(f"{QUOTE_CACHE_PREFIX}:{ts_code}")
    return result if isinstance(result, dict) else None


# ---------- Pub/Sub helper ----------

async def publish_market(codes: list[str], payload: dict[str, Any]) -> None:
    """发布行情到 Redis 频道。WebSocket 端订阅 ``alphahunter:market`` 频道。

    payload 内含 ``codes`` 列表（订阅的 ts_code），下游用 codes 路由到对应 client。
    """
    try:
        msg = json.dumps({"codes": codes, "data": payload}, default=str)
        await get_redis().publish(MARKET_CHANNEL_PREFIX, msg)
    except Exception as e:  # noqa: BLE001
        logger.warning("redis PUBLISH failed err={}", e)


async def subscribe_market() -> AsyncIterator[dict[str, Any]]:
    """订阅市场行情频道。返回 async iterator of decoded messages。"""
    import contextlib

    pubsub = get_redis().pubsub()
    await pubsub.subscribe(MARKET_CHANNEL_PREFIX)
    try:
        async for message in pubsub.listen():
            if message is None:
                continue
            if message.get("type") != "message":
                continue
            data = message.get("data")
            if data is None:
                continue
            try:
                yield json.loads(data)
            except (TypeError, ValueError):
                continue
    finally:
        with contextlib.suppress(Exception):
            await pubsub.unsubscribe(MARKET_CHANNEL_PREFIX)
        with contextlib.suppress(Exception):
            await pubsub.aclose()


__all__ = [
    "get_redis",
    "close_redis",
    "cache_quote",
    "get_cached_quote",
    "publish_market",
    "subscribe_market",
    "MARKET_CHANNEL_PREFIX",
    "QUOTE_CACHE_PREFIX",
    "DEFAULT_QUOTE_TTL",
]
