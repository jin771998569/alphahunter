"""APScheduler 异步调度器。

Phase 1 阶段先建框架（register_sync_jobs），不真起 scheduler loop
（避免在 FastAPI app 里既 uvicorn 又 scheduler 互相干扰）。
测试场景：通过 ``run_sync_*`` 装饰过的函数直接调即可，JobLog 自动写。
"""
from __future__ import annotations

from datetime import datetime
from typing import Any

from apscheduler.schedulers.asyncio import AsyncIOScheduler
from apscheduler.triggers.cron import CronTrigger
from loguru import logger


def build_scheduler(source: Any, *, timezone: str = "Asia/Shanghai") -> AsyncIOScheduler:
    """构造 AsyncIOScheduler，注册 Phase 1 的定时任务。

    任务表（ARCHITECTURE.md §6.1）：
    - 股票列表：每周日 00:00 全量
    - K 线：每个交易日 16:00 增量
    - 财务：每季度财报披露日后 7 天内（暂用每月 1 号）
    """
    sched = AsyncIOScheduler(timezone=timezone)

    from alphahunter.services.ingest.orchestrator import (
        run_sync_index_list,
        run_sync_industry,
        run_sync_kline_for_all_logged,
        run_sync_stock_list,
    )

    # 股票列表：每周日 00:00
    sched.add_job(
        run_sync_stock_list,
        CronTrigger(day_of_week="sun", hour=0, minute=0),
        kwargs={"source": source},
        id="sync_stock_list_weekly",
        replace_existing=True,
    )

    # 指数列表：每月 1 号 01:00
    sched.add_job(
        run_sync_index_list,
        CronTrigger(day=1, hour=1, minute=0),
        kwargs={"source": source},
        id="sync_index_list_monthly",
        replace_existing=True,
    )

    # 行业分类：每月 1 号 02:00
    sched.add_job(
        run_sync_industry,
        CronTrigger(day=1, hour=2, minute=0),
        kwargs={"source": source},
        id="sync_industry_monthly",
        replace_existing=True,
    )

    # K 线：每个交易日 16:00（实际生产需要交易日历判断，Phase 1 简化每天跑）
    sched.add_job(
        run_sync_kline_for_all_logged,
        CronTrigger(hour=16, minute=0),
        kwargs={"source": source, "trade_date": None},
        id="sync_kline_daily",
        replace_existing=True,
    )

    return sched


async def start_scheduler(source: Any) -> AsyncIOScheduler:
    """启动 scheduler（Phase 1 阶段不在 main.py 自动启，单独脚本调用）。"""
    sched = build_scheduler(source)
    sched.start()
    logger.info("scheduler started at {}", datetime.now())
    return sched


__all__ = ["build_scheduler", "start_scheduler"]
