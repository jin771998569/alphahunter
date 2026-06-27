"""用户 / 投资组合 / 回测 API。"""
from __future__ import annotations

from datetime import date
from decimal import Decimal
from typing import Annotated

import pandas as pd
from fastapi import APIRouter, Depends, HTTPException, Query
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from alphahunter.core.db import get_session
from alphahunter.models import KLineDaily, Stock
from alphahunter.services.backtest.engine import (
    BacktestEngine,
    BuyHoldStrategy,
    SmaCrossStrategy,
)
from alphahunter.services.user.portfolio import (
    UserCreate,
    add_position,
    add_to_watchlist,
    authenticate_user,
    create_portfolio,
    create_user,
    list_portfolios,
    list_positions,
    list_watchlist,
    remove_from_watchlist,
    remove_position,
)

router = APIRouter()


# ---------- 用户（Phase 7 简化版：单用户 demo，无 JWT 鉴权） ----------


@router.post("/auth/register", summary="注册用户")
async def register_user(
    payload: UserCreate,
    session: Annotated[AsyncSession, Depends(get_session)],
) -> dict:
    existing = (
        await session.execute(
            select(__import__("alphahunter.models", fromlist=["User"]).User).where(
                __import__("alphahunter.models", fromlist=["User"]).User.username
                == payload.username
            )
        )
    ).scalar_one_or_none()
    if existing is not None:
        raise HTTPException(status_code=409, detail="username taken")
    user = await create_user(payload, session)
    return {"id": user.id, "username": user.username, "email": user.email}


@router.post("/auth/login", summary="登录")
async def login(
    payload: UserCreate,
    session: Annotated[AsyncSession, Depends(get_session)],
) -> dict:
    user = await authenticate_user(payload.username, payload.password, session)
    if user is None:
        raise HTTPException(status_code=401, detail="invalid credentials")
    # Phase 7 demo：直接返回 user_id 当 token。生产用 JWT。
    return {"id": user.id, "username": user.username, "token": f"user_{user.id}"}


# ---------- 自选股 ----------


@router.get("/watchlist/{user_id}", summary="自选股列表")
async def get_watchlist(
    user_id: int,
    session: Annotated[AsyncSession, Depends(get_session)],
    group_name: str | None = Query(None),
) -> dict:
    items = await list_watchlist(user_id, session, group_name=group_name)
    return {
        "user_id": user_id,
        "items": [
            {
                "id": i.id,
                "ts_code": i.ts_code,
                "group_name": i.group_name,
                "note": i.note,
                "created_at": i.created_at.isoformat() if i.created_at else None,
            }
            for i in items
        ],
    }


@router.post("/watchlist/{user_id}", summary="添加自选")
async def post_watchlist(
    user_id: int,
    ts_code: str,
    session: Annotated[AsyncSession, Depends(get_session)],
    group_name: str = Query("default"),
    note: str | None = Query(None),
) -> dict:
    item = await add_to_watchlist(
        user_id, ts_code, session, group_name=group_name, note=note
    )
    return {"id": item.id, "ts_code": item.ts_code, "group_name": item.group_name}


@router.delete("/watchlist/{user_id}/{ts_code}", summary="删除自选")
async def delete_watchlist(
    user_id: int,
    ts_code: str,
    session: Annotated[AsyncSession, Depends(get_session)],
    group_name: str = Query("default"),
) -> dict:
    removed = await remove_from_watchlist(user_id, ts_code, session, group_name=group_name)
    return {"removed": removed}


# ---------- 投资组合 ----------


@router.get("/portfolio/{user_id}", summary="组合列表")
async def get_portfolios(
    user_id: int,
    session: Annotated[AsyncSession, Depends(get_session)],
) -> dict:
    items = await list_portfolios(user_id, session)
    return {
        "user_id": user_id,
        "items": [
            {
                "id": p.id,
                "name": p.name,
                "initial_cash": float(p.initial_cash) if p.initial_cash else 0,
                "created_at": p.created_at.isoformat() if p.created_at else None,
            }
            for p in items
        ],
    }


@router.post("/portfolio/{user_id}", summary="创建组合")
async def post_portfolio(
    user_id: int,
    name: str,
    session: Annotated[AsyncSession, Depends(get_session)],
    initial_cash: float = Query(0),
) -> dict:
    p = await create_portfolio(
        user_id, name, session, initial_cash=Decimal(str(initial_cash))
    )
    return {"id": p.id, "name": p.name}


@router.get("/portfolio/{portfolio_id}/positions", summary="组合持仓")
async def get_positions(
    portfolio_id: int,
    session: Annotated[AsyncSession, Depends(get_session)],
) -> dict:
    items = await list_positions(portfolio_id, session)
    return {
        "portfolio_id": portfolio_id,
        "items": [
            {
                "id": i.id,
                "ts_code": i.ts_code,
                "shares": i.shares,
                "avg_cost": float(i.avg_cost) if i.avg_cost else 0,
                "open_date": i.open_date.isoformat() if i.open_date else None,
            }
            for i in items
        ],
    }


@router.post("/portfolio/{portfolio_id}/positions", summary="加仓")
async def post_position(
    portfolio_id: int,
    ts_code: str,
    shares: int,
    avg_cost: float,
    session: Annotated[AsyncSession, Depends(get_session)],
    open_date: str | None = Query(None),
) -> dict:
    p = await add_position(
        portfolio_id,
        ts_code,
        shares,
        Decimal(str(avg_cost)),
        session,
        open_date=date.fromisoformat(open_date) if open_date else None,
    )
    return {"id": p.id, "ts_code": p.ts_code, "shares": p.shares}


@router.delete(
    "/portfolio/{portfolio_id}/positions/{ts_code}", summary="清仓"
)
async def delete_position(
    portfolio_id: int,
    ts_code: str,
    session: Annotated[AsyncSession, Depends(get_session)],
) -> dict:
    removed = await remove_position(portfolio_id, ts_code, session)
    return {"removed": removed}


# ---------- 回测 ----------


@router.post("/backtest", summary="回测")
async def post_backtest(
    ts_code: str,
    session: Annotated[AsyncSession, Depends(get_session)],
    strategy: str = Query("sma_cross", description="sma_cross / buy_hold"),
    fast: int = Query(5, ge=2, le=60),
    slow: int = Query(10, ge=2, le=120),
    initial_cash: float = Query(100000, ge=1000),
    start: date | None = Query(None),
    end: date | None = Query(None),
    limit: int = Query(500, ge=30, le=2000),
) -> dict:
    """策略回测（daily 频）。"""
    stock = (
        await session.execute(select(Stock).where(Stock.ts_code == ts_code))
    ).scalar_one_or_none()
    if stock is None:
        raise HTTPException(status_code=404, detail=f"stock not found: {ts_code}")

    stmt = (
        select(KLineDaily)
        .where(KLineDaily.ts_code == ts_code)
        .order_by(KLineDaily.trade_date.desc())
        .limit(limit)
    )
    if start is not None:
        stmt = stmt.where(KLineDaily.trade_date >= start)
    if end is not None:
        stmt = stmt.where(KLineDaily.trade_date <= end)
    rows = (await session.execute(stmt)).scalars().all()
    if len(rows) < 30:
        raise HTTPException(
            status_code=400,
            detail=f"insufficient kline: {len(rows)} < 30",
        )

    df = pd.DataFrame(
        [
            {
                "trade_date": r.trade_date,
                "open": float(r.open),
                "high": float(r.high),
                "low": float(r.low),
                "close": float(r.close),
                "vol": float(r.vol) if r.vol else 0,
            }
            for r in reversed(rows)
        ]
    )

    if strategy == "sma_cross":
        strat = SmaCrossStrategy(fast=fast, slow=slow)
    elif strategy == "buy_hold":
        strat = BuyHoldStrategy()
    else:
        raise HTTPException(status_code=400, detail=f"unknown strategy: {strategy}")

    engine = BacktestEngine(strat, initial_cash=Decimal(str(initial_cash)))
    result = engine.run(df, ts_code=ts_code)

    return {
        "strategy": result.strategy,
        "ts_code": result.ts_code,
        "start_date": result.start_date.isoformat(),
        "end_date": result.end_date.isoformat(),
        "initial_cash": float(result.initial_cash),
        "final_value": float(result.final_value),
        "total_return_pct": result.total_return_pct,
        "annualized_return_pct": result.annualized_return_pct,
        "max_drawdown_pct": result.max_drawdown_pct,
        "sharpe_ratio": result.sharpe_ratio,
        "n_trades": result.n_trades,
        "win_rate": result.win_rate,
        "profit_loss_ratio": result.profit_loss_ratio,
    }
