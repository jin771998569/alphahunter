"""基本面分析 + 行业 API endpoints。"""
from __future__ import annotations

from typing import Annotated

from fastapi import APIRouter, Depends, HTTPException, Query
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from alphahunter.core.db import get_session
from alphahunter.models import Stock
from alphahunter.services.fundamental.summary import (
    get_financial_history,
    get_industry_peers,
    get_latest_financial_summary,
)

fundamental_router = APIRouter()
industry_router = APIRouter()


@fundamental_router.get("/{ts_code}/financial", summary="最近一期财务快照")
async def get_financial(
    ts_code: str,
    session: Annotated[AsyncSession, Depends(get_session)],
) -> dict:
    """最近一期 income / balance / cashflow / indicator 四张表快照。"""
    stock = (
        await session.execute(select(Stock).where(Stock.ts_code == ts_code))
    ).scalar_one_or_none()
    if stock is None:
        raise HTTPException(status_code=404, detail=f"stock not found: {ts_code}")

    summary = await get_latest_financial_summary(ts_code, session)
    if summary is None:
        return {
            "ts_code": ts_code,
            "report_date": None,
            "income": {},
            "balance": {},
            "cashflow": {},
            "indicator": {},
        }

    def _jsonify(d: dict) -> dict:
        return {k: float(v) if v is not None else None for k, v in d.items()}

    return {
        "ts_code": summary.ts_code,
        "report_date": summary.report_date.isoformat(),
        "income": _jsonify(summary.income),
        "balance": _jsonify(summary.balance),
        "cashflow": _jsonify(summary.cashflow),
        "indicator": _jsonify(summary.indicator),
    }


@fundamental_router.get("/{ts_code}/financial/history", summary="历史利润表")
async def get_financial_history_endpoint(
    ts_code: str,
    session: Annotated[AsyncSession, Depends(get_session)],
    limit: int = Query(20, ge=1, le=100),
) -> dict:
    stock = (
        await session.execute(select(Stock).where(Stock.ts_code == ts_code))
    ).scalar_one_or_none()
    if stock is None:
        raise HTTPException(status_code=404, detail=f"stock not found: {ts_code}")

    rows = await get_financial_history(ts_code, session, limit=limit)
    return {
        "ts_code": ts_code,
        "items": [
            {
                "report_date": r.report_date.isoformat(),
                "announce_date": r.announce_date.isoformat() if r.announce_date else None,
                "total_revenue": float(r.total_revenue) if r.total_revenue else None,
                "revenue": float(r.revenue) if r.revenue else None,
                "op_profit": float(r.op_profit) if r.op_profit else None,
                "net_profit": float(r.net_profit) if r.net_profit else None,
                "np_parent": float(r.np_parent) if r.np_parent else None,
                "np_parent_yoy": float(r.np_parent_yoy) if r.np_parent_yoy else None,
                "eps": float(r.eps) if r.eps else None,
            }
            for r in rows
        ],
    }


@industry_router.get("/{industry}/stocks", summary="行业内股票")
async def get_industry_stocks(
    industry: str,
    session: Annotated[AsyncSession, Depends(get_session)],
    limit: int = Query(50, ge=1, le=500),
) -> dict:
    """同行业股票列表（按 industry 字符串匹配）。"""
    rows = await get_industry_peers(industry, session, limit=limit)
    return {
        "industry": industry,
        "items": [
            {
                "ts_code": r.ts_code,
                "name": r.name,
                "market": r.market,
                "industry": r.industry,
            }
            for r in rows
        ],
    }
