"""AI 预测 API：/forecast/{ts_code} + /forecast/rank"""
from __future__ import annotations

from typing import Annotated

from fastapi import APIRouter, Depends, HTTPException, Query
from sqlalchemy import desc, select
from sqlalchemy.ext.asyncio import AsyncSession

from alphahunter.core.db import get_session
from alphahunter.models import KLineDaily, Stock
from alphahunter.services.forecast import build_features, predict

router = APIRouter()


@router.get("/{ts_code}", summary="单股预测")
async def get_forecast(
    ts_code: str,
    session: Annotated[AsyncSession, Depends(get_session)],
    horizon: int = Query(1, ge=1, le=20, description="预测周期 1=次日 5=5日 20=20日"),
    model_name: str = Query("rf_v1"),
    version: str = Query("1.0.0"),
) -> dict:
    """对一只股票生成预测：特征 -> 模型推理 -> 结果。

    数据要求：KLineDaily 至少 60 行（30 特征窗口 + 30+ 历史 buffer）。
    """
    stock = (
        await session.execute(select(Stock).where(Stock.ts_code == ts_code))
    ).scalar_one_or_none()
    if stock is None:
        raise HTTPException(status_code=404, detail=f"stock not found: {ts_code}")

    # 拉最近 200 个 bar
    rows = (
        await session.execute(
            select(KLineDaily)
            .where(KLineDaily.ts_code == ts_code)
            .order_by(desc(KLineDaily.trade_date))
            .limit(200)
        )
    ).scalars().all()
    if len(rows) < 30:
        raise HTTPException(
            status_code=400,
            detail=f"insufficient kline data: {len(rows)} < 30",
        )

    import pandas as pd

    df = pd.DataFrame(
        [
            {
                "trade_date": r.trade_date,
                "open": r.open,
                "high": r.high,
                "low": r.low,
                "close": r.close,
                "vol": r.vol,
            }
            for r in reversed(rows)
        ]
    )
    features = build_features(df)
    if not features:
        raise HTTPException(
            status_code=400,
            detail="feature extraction failed (insufficient data)",
        )

    try:
        result = predict(features, model_name=model_name, version=version)
    except FileNotFoundError as e:
        raise HTTPException(status_code=503, detail=str(e)) from e

    return {
        "ts_code": ts_code,
        "horizon": horizon,
        "model_name": model_name,
        "version": version,
        "features": features,
        "prediction": result,
        "feature_count": len(features),
    }


@router.get("/rank", summary="预测排行（按置信度）")
async def get_forecast_rank(
    session: Annotated[AsyncSession, Depends(get_session)],
    horizon: int = Query(1, ge=1, le=20),
    limit: int = Query(20, ge=1, le=100),
    model_name: str = Query("rf_v1"),
    version: str = Query("1.0.0"),
) -> dict:
    """对 stock 表所有 active 股票跑预测，按 confidence 排序。

    注意：批量预测成本较高（每只股票要拉 K 线 + 算特征 + 推理），
    实际生产用缓存（Phase 6 后段补）。
    """
    from alphahunter.services.forecast import build_features, predict

    # 取前 50 只活跃股票（避免单请求太慢）
    stocks = (
        await session.execute(
            select(Stock)
            .where(Stock.is_active == 1)
            .order_by(Stock.ts_code)
            .limit(50)
        )
    ).scalars().all()

    import pandas as pd

    rows_out: list[dict] = []
    for stock in stocks:
        rows = (
            await session.execute(
                select(KLineDaily)
                .where(KLineDaily.ts_code == stock.ts_code)
                .order_by(desc(KLineDaily.trade_date))
                .limit(200)
            )
        ).scalars().all()
        if len(rows) < 30:
            continue
        df = pd.DataFrame(
            [
                {
                    "open": r.open,
                    "high": r.high,
                    "low": r.low,
                    "close": r.close,
                    "vol": r.vol,
                }
                for r in reversed(rows)
            ]
        )
        feats = build_features(df)
        if not feats:
            continue
        try:
            res = predict(feats, model_name=model_name, version=version)
        except FileNotFoundError:
            continue
        rows_out.append(
            {
                "ts_code": stock.ts_code,
                "name": stock.name,
                "direction": res["direction"],
                "prob_up": res["prob_up"],
                "prob_down": res["prob_down"],
                "confidence": res["confidence"],
            }
        )

    rows_out.sort(key=lambda x: x["confidence"], reverse=True)
    return {
        "horizon": horizon,
        "model_name": model_name,
        "version": version,
        "items": rows_out[:limit],
    }
