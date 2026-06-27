"""技术面分析 API：/stocks/{ts_code}/indicators + /signals"""
from __future__ import annotations

from datetime import date, datetime
from typing import Annotated, Literal

import pandas as pd
from fastapi import APIRouter, Depends, HTTPException, Query
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from alphahunter.core.db import get_session
from alphahunter.models import KLine30m, KLineDaily, Stock
from alphahunter.schemas.analysis import (
    IndicatorPoint,
    IndicatorSeriesResp,
    PatternOut,
    SignalScoreOut,
)
from alphahunter.services.analysis import (
    compute_all_indicators,
    detect_all_patterns,
    score_signal,
)

router = APIRouter()


def _kline_to_df(rows: list, freq: str) -> pd.DataFrame:
    if freq == "daily":
        records = [
            {
                "trade_date": r.trade_date,
                "open": r.open,
                "high": r.high,
                "low": r.low,
                "close": r.close,
                "vol": r.vol,
            }
            for r in rows
        ]
    else:
        records = [
            {
                "trade_date": r.trade_time,
                "open": r.open,
                "high": r.high,
                "low": r.low,
                "close": r.close,
                "vol": r.vol,
            }
            for r in rows
        ]
    if not records:
        return pd.DataFrame()
    df = pd.DataFrame(records).set_index("trade_date").sort_index()
    return df.astype(
        {"open": "float64", "high": "float64", "low": "float64", "close": "float64"}
    )


@router.get(
    "/{ts_code}/indicators",
    response_model=IndicatorSeriesResp,
    summary="技术指标序列",
)
async def get_indicators(
    ts_code: str,
    session: Annotated[AsyncSession, Depends(get_session)],
    freq: Literal["daily", "30m"] = Query("daily"),
    limit: int = Query(120, ge=10, le=1000),
) -> IndicatorSeriesResp:
    """K 线 + 全部技术指标。返回最近 N 个 bar。"""
    stock = (
        await session.execute(select(Stock).where(Stock.ts_code == ts_code))
    ).scalar_one_or_none()
    if stock is None:
        raise HTTPException(status_code=404, detail=f"stock not found: {ts_code}")

    if freq == "daily":
        stmt = (
            select(KLineDaily)
            .where(KLineDaily.ts_code == ts_code)
            .order_by(KLineDaily.trade_date.desc())
            .limit(limit)
        )
        rows = (await session.execute(stmt)).scalars().all()
        df = _kline_to_df(rows, "daily")
    else:
        stmt = (
            select(KLine30m)
            .where(KLine30m.ts_code == ts_code)
            .order_by(KLine30m.trade_time.desc())
            .limit(limit)
        )
        rows = (await session.execute(stmt)).scalars().all()
        df = _kline_to_df(rows, "30m")

    if df.empty:
        return IndicatorSeriesResp(
            ts_code=ts_code, freq=freq, points=[], indicators={}
        )

    df_ind = compute_all_indicators(df)
    # 升序：旧 -> 新
    df_ind = df_ind.sort_index()

    points: list[IndicatorPoint] = []
    for ts_, row in df_ind.iterrows():
        ts_val: date | datetime
        ts_val = ts_ if isinstance(ts_, date) and not isinstance(ts_, datetime) else ts_  # type: ignore[assignment]
        points.append(
            IndicatorPoint(
                ts=ts_val.isoformat() if hasattr(ts_val, "isoformat") else str(ts_val),
                open=float(row["open"]) if pd.notna(row["open"]) else None,  # type: ignore[name-defined]
                high=float(row["high"]) if pd.notna(row["high"]) else None,
                low=float(row["low"]) if pd.notna(row["low"]) else None,
                close=float(row["close"]) if pd.notna(row["close"]) else None,
                vol=float(row["vol"]) if pd.notna(row["vol"]) else None,
            )
        )

    # 指标：每个 indicator 一列 list[float | null]
    indicator_cols = [
        "MA5",
        "MA10",
        "MA20",
        "MA60",
        "EMA12",
        "EMA26",
        "MACD_DIF",
        "MACD_DEA",
        "MACD_HIST",
        "RSI14",
        "KDJ_K",
        "KDJ_D",
        "KDJ_J",
        "BOLL_UPPER",
        "BOLL_MID",
        "BOLL_LOWER",
        "CCI20",
    ]
    indicators: dict[str, list[float | None]] = {}
    for col in indicator_cols:
        if col in df_ind.columns:
            indicators[col] = [
                float(v) if pd.notna(v) else None  # type: ignore[name-defined]
                for v in df_ind[col]
            ]

    return IndicatorSeriesResp(
        ts_code=ts_code, freq=freq, points=points, indicators=indicators
    )


@router.get(
    "/{ts_code}/signals",
    response_model=SignalScoreOut,
    summary="综合信号评分 + 形态",
)
async def get_signals(
    ts_code: str,
    session: Annotated[AsyncSession, Depends(get_session)],
    freq: Literal["daily", "30m"] = Query("daily"),
    limit: int = Query(120, ge=10, le=1000),
) -> SignalScoreOut:
    """综合信号评分（-100 ~ +100）+ 形态识别结果。"""
    stock = (
        await session.execute(select(Stock).where(Stock.ts_code == ts_code))
    ).scalar_one_or_none()
    if stock is None:
        raise HTTPException(status_code=404, detail=f"stock not found: {ts_code}")

    if freq == "daily":
        stmt = (
            select(KLineDaily)
            .where(KLineDaily.ts_code == ts_code)
            .order_by(KLineDaily.trade_date.desc())
            .limit(limit)
        )
        rows = (await session.execute(stmt)).scalars().all()
        df = _kline_to_df(rows, "daily")
    else:
        stmt = (
            select(KLine30m)
            .where(KLine30m.ts_code == ts_code)
            .order_by(KLine30m.trade_time.desc())
            .limit(limit)
        )
        rows = (await session.execute(stmt)).scalars().all()
        df = _kline_to_df(rows, "30m")

    if df.empty:
        return SignalScoreOut(
            ts_code=ts_code,
            freq=freq,
            score=0,
            action="hold",
            components={},
            patterns=[],
        )

    df_ind = compute_all_indicators(df)
    score = score_signal(df_ind)
    patterns = detect_all_patterns(df_ind)

    return SignalScoreOut(
        ts_code=ts_code,
        freq=freq,
        score=score.score,
        action=score.action,
        components=score.components,
        patterns=[
            PatternOut(name=p.name, side=p.side, confidence=p.confidence, description=p.description)
            for p in patterns
        ],
    )
