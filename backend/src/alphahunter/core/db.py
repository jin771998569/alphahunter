"""SQLAlchemy 异步引擎与会话工厂。"""
from __future__ import annotations

from collections.abc import AsyncIterator
from typing import Any

from sqlalchemy.ext.asyncio import (
    AsyncEngine,
    AsyncSession,
    async_sessionmaker,
    create_async_engine,
)

from alphahunter.config import settings

_engine: AsyncEngine | None = None
_session_factory: async_sessionmaker[AsyncSession] | None = None


def _build_engine() -> AsyncEngine:
    url = settings.database_url
    if not url:
        # 开发 / 测试 fallback：本地 sqlite（异步用 aiosqlite）
        url = "sqlite+aiosqlite:///./alphahunter.db"
    kwargs: dict[str, Any] = {"echo": False, "future": True}
    # SQLite 不支持 pool_size 等连接池参数
    if not url.startswith("sqlite"):
        kwargs["pool_size"] = 10
        kwargs["max_overflow"] = 20
        kwargs["pool_recycle"] = 3600
        kwargs["pool_pre_ping"] = True
    return create_async_engine(url, **kwargs)


def get_engine() -> AsyncEngine:
    """全局共享一个 async engine（懒初始化）。"""
    global _engine
    if _engine is None:
        _engine = _build_engine()
    return _engine


def get_session_factory() -> async_sessionmaker[AsyncSession]:
    """全局共享一个 session factory。"""
    global _session_factory
    if _session_factory is None:
        _session_factory = async_sessionmaker(
            bind=get_engine(),
            expire_on_commit=False,
            autoflush=False,
        )
    return _session_factory


async def get_session() -> AsyncIterator[AsyncSession]:
    """FastAPI / APScheduler 用的依赖注入：每次调用拿一个 session。"""
    factory = get_session_factory()
    async with factory() as session:
        yield session


async def close_engine() -> None:
    """应用关闭时清理 engine 池。"""
    global _engine, _session_factory
    if _engine is not None:
        await _engine.dispose()
        _engine = None
        _session_factory = None


__all__ = [
    "get_engine",
    "get_session",
    "get_session_factory",
    "close_engine",
]
