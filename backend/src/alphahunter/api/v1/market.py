"""行情 API 路由（market 域）。

端点（ARCHITECTURE.md §7）：
- GET /api/v1/market/realtime?codes=...   实时行情（Redis 3s 缓存）
- GET /api/v1/market/indices              指数列表
- GET /api/v1/market/sectors              板块列表

K 线端点（/api/v1/stocks/{ts_code}/kline）挂在 stocks router 上，不在这里。
"""
from __future__ import annotations

import asyncio
from datetime import UTC, datetime
from typing import Annotated

from fastapi import APIRouter, Depends, HTTPException, Query
from loguru import logger
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from alphahunter.core.db import get_session
from alphahunter.core.redis import cache_quote, get_cached_quote
from alphahunter.models import IndexBasic, Industry
from alphahunter.schemas.market import (
    IndexInfo,
    IndexList,
    IndustryInfo,
    IndustryList,
    Quote,
    QuoteList,
    decimal_to_float,
)

router = APIRouter()


@router.get("/realtime", response_model=QuoteList, summary="实时行情")
async def get_realtime(
    codes: Annotated[str, Query(description="逗号分隔的 ts_code 列表")],
) -> QuoteList:
    """实时行情：先查 Redis 3s 缓存，缓存未命中从 akshare 拉后写回缓存。"""
    code_list = [c.strip() for c in codes.split(",") if c.strip()]
    if not code_list:
        raise HTTPException(status_code=400, detail="codes 不能为空")
    if len(code_list) > 100:
        raise HTTPException(status_code=400, detail="codes 数量上限 100")

    quotes: list[Quote] = []
    misses: list[str] = []
    for code in code_list:
        cached = await get_cached_quote(code)
        if cached is not None:
            quotes.append(Quote(ts_code=code, **cached, source="cache"))
        else:
            misses.append(code)

    if misses:
        try:
            import akshare as ak

            from alphahunter.services.ingest.akshare_client import (
                ts_code_from_symbol,
            )

            loop = asyncio.get_running_loop()
            df = await loop.run_in_executor(None, lambda: ak.stock_zh_a_spot_em())
            df["ts_code"] = df["代码"].apply(ts_code_from_symbol)
            df = df[df["ts_code"].isin(misses)]
            for _, row in df.iterrows():
                payload = {
                    "price": row.get("最新价"),
                    "open": row.get("今开"),
                    "high": row.get("最高"),
                    "low": row.get("最低"),
                    "pre_close": row.get("昨收"),
                    "vol": row.get("成交量"),
                    "amount": row.get("成交额"),
                    "snapshot_time": datetime.now(UTC).isoformat(),
                }
                payload = decimal_to_float(payload)
                await cache_quote(row["ts_code"], payload)
                quotes.append(
                    Quote(ts_code=row["ts_code"], **payload, source="akshare")
                )
        except Exception as e:  # noqa: BLE001
            logger.exception("akshare realtime failed: {}", e)

    return QuoteList(codes=code_list, quotes=quotes)


@router.get("/indices", response_model=IndexList, summary="指数列表")
async def list_indices(
    session: Annotated[AsyncSession, Depends(get_session)],
    market: str | None = Query(None, description="过滤 market: SH/SZ/BJ"),
    limit: int = Query(100, ge=1, le=500),
) -> IndexList:
    stmt = select(IndexBasic).order_by(IndexBasic.ts_code).limit(limit)
    if market is not None:
        stmt = stmt.where(IndexBasic.market == market)
    rows = (await session.execute(stmt)).scalars().all()
    return IndexList(items=[IndexInfo.model_validate(r) for r in rows])


@router.get("/sectors", response_model=IndustryList, summary="板块列表")
async def list_sectors(
    session: Annotated[AsyncSession, Depends(get_session)],
    level: int | None = Query(None, description="过滤 level: 1/2/3"),
    limit: int = Query(200, ge=1, le=1000),
) -> IndustryList:
    stmt = select(Industry).order_by(Industry.code).limit(limit)
    if level is not None:
        stmt = stmt.where(Industry.level == level)
    rows = (await session.execute(stmt)).scalars().all()
    return IndustryList(items=[IndustryInfo.model_validate(r) for r in rows])
