"""数据采集编排：把 sync 任务包成 JobLog 记录 + 重试，调度入口。

设计：
- ``run_with_log`` 是 sync 任务的标准执行入口：写 JobLog(running) -> 跑任务 ->
  写 JobLog(success/failed) + records_affected
- ``with_retry`` 包外层失败重试（指数退避）
- APScheduler 通过 ``schedule_sync_*`` 注册定时任务
"""
from __future__ import annotations

import asyncio
import functools
from collections.abc import Awaitable, Callable
from datetime import UTC, date, datetime
from typing import Any, TypeVar

from loguru import logger
from sqlalchemy.ext.asyncio import AsyncSession

from alphahunter.core.db import get_session_factory
from alphahunter.models import JobLog

T = TypeVar("T")


def _utcnow() -> datetime:
    return datetime.now(UTC)


# ---------- JobLog 装饰器 ----------

def with_job_log(job_name: str) -> Callable[[Callable[..., Awaitable[int]]], Callable[..., Awaitable[int]]]:
    """给 sync 任务包一层 JobLog 记录：写 running -> 跑 -> 写 success/failed。

    业务函数接受 ``session`` kwarg（由装饰器注入），调用方不用关心。
    """

    def decorator(fn: Callable[..., Awaitable[int]]) -> Callable[..., Awaitable[int]]:
        @functools.wraps(fn)
        async def wrapper(*args: Any, **kwargs: Any) -> int:
            factory = get_session_factory()
            async with factory() as log_session:
                log = JobLog(
                    job_name=job_name,
                    status="running",
                    started_at=_utcnow(),
                )
                log_session.add(log)
                await log_session.commit()
                log_id = log.id

            records = 0
            error_msg: str | None = None
            try:
                async with factory() as session:
                    records = await fn(*args, session=session, **kwargs)
            except Exception as e:  # noqa: BLE001
                error_msg = f"{type(e).__name__}: {e}"
                logger.exception("job={} failed", job_name)
            finally:
                async with factory() as log_session:
                    log = await log_session.get(JobLog, log_id)
                    if log is not None:
                        log.finished_at = _utcnow()
                        if error_msg is None:
                            log.status = "success"
                            log.records_affected = records
                        else:
                            log.status = "failed"
                            log.error_message = error_msg
                        await log_session.commit()

            if error_msg:
                raise RuntimeError(f"job={job_name} failed: {error_msg}")
            return records

        return wrapper

    return decorator


# ---------- 重试包装 ----------

async def with_retry[T](
    fn: Callable[[], Awaitable[T]],
    *,
    retries: int = 3,
    base_delay: float = 2.0,
    max_delay: float = 60.0,
) -> T:
    """指数退避重试（带 jitter）。"""
    import random

    last_exc: Exception | None = None
    for attempt in range(retries + 1):
        try:
            return await fn()
        except Exception as e:  # noqa: BLE001
            last_exc = e
            if attempt >= retries:
                break
            delay = min(base_delay * (2**attempt), max_delay) + random.uniform(0, 1)
            logger.warning(
                "retry attempt={} delay={:.1f}s err={}", attempt + 1, delay, e
            )
            await asyncio.sleep(delay)
    assert last_exc is not None
    raise last_exc


# ---------- 编排函数（被 APScheduler 调度） ----------

@with_job_log("sync_stock_list")
async def run_sync_stock_list(*, session: AsyncSession, source: Any) -> int:
    """每日全量同步股票列表（~5000 行）。"""
    from alphahunter.services.ingest.sync_tasks import sync_stock_list

    return await sync_stock_list(source, session)


@with_job_log("sync_index_list")
async def run_sync_index_list(*, session: AsyncSession, source: Any) -> int:
    from alphahunter.services.ingest.sync_tasks import sync_index_list

    return await sync_index_list(source, session)


@with_job_log("sync_industry")
async def run_sync_industry(*, session: AsyncSession, source: Any) -> int:
    from alphahunter.services.ingest.sync_tasks import sync_industry

    return await sync_industry(source, session)


async def run_sync_kline_for_all(
    *,
    session: AsyncSession,
    source: Any,
    trade_date: date | None = None,
) -> int:
    """遍历 stock 表所有 active 股票拉最近 N 天 K 线。"""
    from sqlalchemy import select

    from alphahunter.models import Stock
    from alphahunter.services.ingest.sync_tasks import sync_kline_daily

    if trade_date is None:
        trade_date = date.today()

    start = date(trade_date.year, trade_date.month, 1)  # 当月 1 日
    # 一次拉当月到 trade_date 的数据
    stmt = select(Stock.ts_code).where(Stock.is_active == 1).limit(50)  # Phase 1 限制 50 只
    rows = (await session.execute(stmt)).scalars().all()

    total = 0
    for ts_code in rows:
        try:
            n = await with_retry(
                lambda tc=ts_code: sync_kline_daily(source, session, tc, start, trade_date)
            )
            total += n
        except Exception as e:  # noqa: BLE001
            logger.error("sync_kline_daily failed ts_code={}: {}", ts_code, e)
    return total


@with_job_log("sync_kline_for_all")
async def run_sync_kline_for_all_logged(
    *, session: AsyncSession, source: Any, trade_date: date | None = None
) -> int:
    return await run_sync_kline_for_all(session=session, source=source, trade_date=trade_date)


__all__ = [
    "with_job_log",
    "with_retry",
    "run_sync_stock_list",
    "run_sync_index_list",
    "run_sync_industry",
    "run_sync_kline_for_all_logged",
]
