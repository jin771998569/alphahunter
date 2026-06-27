"""股票 API：列表 / 详情 / K 线查询。"""
from __future__ import annotations

from datetime import date, datetime
from typing import Annotated, Literal

from fastapi import APIRouter, Depends, HTTPException, Query
from sqlalchemy import func, select
from sqlalchemy.ext.asyncio import AsyncSession

from alphahunter.core.db import get_session
from alphahunter.models import KLine30m, KLineDaily, Stock
from alphahunter.schemas.market import KLineList, KLinePoint

router = APIRouter()


@router.get("", summary="股票列表（分页 + 筛选）")
async def list_stocks(
    session: Annotated[AsyncSession, Depends(get_session)],
    market: str | None = Query(None),
    industry: str | None = Query(None),
    is_active: int | None = Query(1),
    page: int = Query(1, ge=1),
    page_size: int = Query(50, ge=1, le=200),
) -> dict:
    """股票列表分页。"""
    stmt = select(Stock)
    if market is not None:
        stmt = stmt.where(Stock.market == market)
    if industry is not None:
        stmt = stmt.where(Stock.industry == industry)
    if is_active is not None:
        stmt = stmt.where(Stock.is_active == is_active)

    total_stmt = select(func.count()).select_from(stmt.subquery())
    total = (await session.execute(total_stmt)).scalar_one()

    stmt = stmt.order_by(Stock.ts_code).offset((page - 1) * page_size).limit(page_size)
    rows = (await session.execute(stmt)).scalars().all()
    return {
        "total": total,
        "page": page,
        "page_size": page_size,
        "items": [
            {
                "ts_code": r.ts_code,
                "symbol": r.symbol,
                "name": r.name,
                "industry": r.industry,
                "industry_code": r.industry_code,
                "market": r.market,
                "list_date": r.list_date.isoformat() if r.list_date else None,
                "is_active": r.is_active,
            }
            for r in rows
        ],
    }


@router.get("/{ts_code}", summary="股票详情")
async def get_stock(
    ts_code: str,
    session: Annotated[AsyncSession, Depends(get_session)],
) -> dict:
    """按 ts_code 查股票详情。"""
    row = (
        await session.execute(select(Stock).where(Stock.ts_code == ts_code))
    ).scalar_one_or_none()
    if row is None:
        raise HTTPException(status_code=404, detail=f"stock not found: {ts_code}")
    return {
        "ts_code": row.ts_code,
        "symbol": row.symbol,
        "name": row.name,
        "industry": row.industry,
        "industry_code": row.industry_code,
        "market": row.market,
        "list_date": row.list_date.isoformat() if row.list_date else None,
        "is_active": row.is_active,
        "extra": row.extra,
    }


@router.get(
    "/{ts_code}/kline",
    response_model=KLineList,
    summary="K 线查询（日 / 30 分钟）",
)
async def get_kline(
    ts_code: str,
    session: Annotated[AsyncSession, Depends(get_session)],
    freq: Literal["daily", "30m"] = Query("daily"),
    start: date | None = Query(None),
    end: date | None = Query(None),
    adj: Literal["qfq", "hfq", "none"] = Query("qfq"),
    limit: int = Query(500, ge=1, le=2000),
) -> KLineList:
    """K 线查询：freq=daily（KLineDaily 表） / 30m（KLine30m 表）。

    - daily：trade_date 范围 + ts_code 唯一
    - 30m：trade_time 范围 + ts_code 唯一
    - adj：复权（Phase 3 实现，前端先展示 qfq）
    """
    stock = (
        await session.execute(select(Stock).where(Stock.ts_code == ts_code))
    ).scalar_one_or_none()
    if stock is None:
        raise HTTPException(status_code=404, detail=f"stock not found: {ts_code}")

    if freq == "daily":
        stmt = select(KLineDaily).where(KLineDaily.ts_code == ts_code)
        if start is not None:
            stmt = stmt.where(KLineDaily.trade_date >= start)
        if end is not None:
            stmt = stmt.where(KLineDaily.trade_date <= end)
        stmt = stmt.order_by(KLineDaily.trade_date.desc()).limit(limit)
        rows = (await session.execute(stmt)).scalars().all()
        points = [
            KLinePoint(
                ts_code=r.ts_code,
                trade_date=r.trade_date,
                open=r.open,
                high=r.high,
                low=r.low,
                close=r.close,
                pre_close=r.pre_close,
                change_pct=r.change_pct,
                vol=r.vol,
                amount=r.amount,
                turnover_rate=r.turnover_rate,
            )
            for r in rows
        ]
    else:  # 30m
        stmt = select(KLine30m).where(KLine30m.ts_code == ts_code)
        if start is not None:
            stmt = stmt.where(
                KLine30m.trade_time >= datetime.combine(start, datetime.min.time())
            )
        if end is not None:
            end_dt = datetime.combine(end, datetime.max.time())
            stmt = stmt.where(KLine30m.trade_time <= end_dt)
        stmt = stmt.order_by(KLine30m.trade_time.desc()).limit(limit)
        rows = (await session.execute(stmt)).scalars().all()
        points = [
            KLinePoint(
                ts_code=r.ts_code,
                trade_time=r.trade_time,
                open=r.open,
                high=r.high,
                low=r.low,
                close=r.close,
                vol=r.vol,
                amount=r.amount,
            )
            for r in rows
        ]

    return KLineList(ts_code=ts_code, freq=freq, adj=adj, points=list(reversed(points)))
