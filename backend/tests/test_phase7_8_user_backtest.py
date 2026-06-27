"""Phase 7+8 测试：用户 / 自选 / 组合 / 回测。"""
from __future__ import annotations

import os
import tempfile
from datetime import date, timedelta
from decimal import Decimal

import numpy as np
import pandas as pd
import pytest
import pytest_asyncio
from httpx import ASGITransport, AsyncClient

from alphahunter.config import settings
from alphahunter.services.backtest.engine import (
    BacktestEngine,
    BuyHoldStrategy,
    SmaCrossStrategy,
)
from alphahunter.services.user.portfolio import (
    hash_password,
    verify_password,
)

# ---------- Password ----------


def test_hash_and_verify() -> None:
    h = hash_password("secret")
    assert verify_password("secret", h)
    assert not verify_password("wrong", h)


# ---------- 策略 / 引擎 ----------


def _make_kline_df(n: int = 120, seed: int = 0, monotone: bool = False) -> pd.DataFrame:
    np.random.seed(seed)
    base = 10.0
    closes = []
    price = base
    for _i in range(n):
        if monotone:
            price *= 1.005  # 持续上涨
        else:
            price *= 1 + np.random.normal(0.0005, 0.015)
        closes.append(price)
    dates = [date(2024, 1, 1) + timedelta(days=i) for i in range(n)]
    return pd.DataFrame(
        {
            "trade_date": dates,
            "open": [c * 0.998 for c in closes],
            "high": [c * 1.01 for c in closes],
            "low": [c * 0.99 for c in closes],
            "close": closes,
            "vol": np.random.uniform(1e4, 5e4, n),
        }
    )


def test_sma_cross_strategy_signals() -> None:
    strat = SmaCrossStrategy(fast=3, slow=7)

    class _Ctx:
        pass

    # MA3 上穿 MA7 之前的几次
    df = _make_kline_df(50, seed=2)
    ctx = type("C", (), {})()  # placeholder
    # 手动验证
    from alphahunter.services.backtest.engine import Bar, Context, Position

    ctx = Context(
        cash=Decimal("100000"),
        position=Position(),
        bar=Bar("X", df.iloc[5]["trade_date"], df.iloc[5]["open"], df.iloc[5]["high"], df.iloc[5]["low"], df.iloc[5]["close"]),
        history=df.iloc[:6],
    )
    sig = strat.on_bar(ctx)
    assert sig.value == "hold"


def test_buy_hold_strategy_buys_once() -> None:
    strat = BuyHoldStrategy()
    from alphahunter.services.backtest.engine import Bar, Context, Position

    df = _make_kline_df(50, seed=1)
    ctx = Context(
        cash=Decimal("100000"),
        position=Position(),
        bar=Bar("X", df.iloc[0]["trade_date"], df.iloc[0]["open"], df.iloc[0]["high"], df.iloc[0]["low"], df.iloc[0]["close"]),
        history=df.iloc[:1],
    )
    sig = strat.on_bar(ctx)
    assert sig.value == "buy"

    # 之后一直 hold
    ctx.position.shares = 100
    sig = strat.on_bar(ctx)
    assert sig.value == "hold"


def test_backtest_engine_buy_hold_profit() -> None:
    df = _make_kline_df(120, seed=10, monotone=True)
    engine = BacktestEngine(BuyHoldStrategy(), initial_cash=Decimal("100000"))
    result = engine.run(df, ts_code="TEST")
    assert result.n_trades == 1  # 一次性买入
    assert result.final_value > result.initial_cash
    assert result.total_return_pct > 0


def test_backtest_engine_sma_cross_random_walk() -> None:
    """随机游走数据：SMA cross 应该基本 0 收益（或略负，扣手续费）。"""
    df = _make_kline_df(200, seed=42, monotone=False)
    engine = BacktestEngine(
        SmaCrossStrategy(fast=5, slow=20),
        initial_cash=Decimal("100000"),
    )
    result = engine.run(df, ts_code="TEST")
    assert result.initial_cash == Decimal("100000")
    assert isinstance(result.sharpe_ratio, float)
    assert isinstance(result.max_drawdown_pct, float)


def test_backtest_engine_insufficient_data() -> None:
    df = _make_kline_df(20)
    engine = BacktestEngine(BuyHoldStrategy())
    with pytest.raises(ValueError, match="insufficient"):
        engine.run(df)


# ---------- API 端到端 ----------


@pytest_asyncio.fixture
async def app_client(monkeypatch: pytest.MonkeyPatch, tmp_path):
    os.chdir(tmp_path)
    with tempfile.NamedTemporaryFile(suffix=".db", delete=False) as f:
        db_path = f.name
    monkeypatch.setattr(settings, "database_url", f"sqlite+aiosqlite:///{db_path}")
    sync_url = f"sqlite:///{db_path}"
    monkeypatch.setattr(settings, "database_url", sync_url)
    from alembic.config import Config

    from alembic import command

    backend_dir = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    cfg = Config(os.path.join(backend_dir, "alembic.ini"))
    cfg.set_main_option("sqlalchemy.url", sync_url)
    cfg.set_main_option("script_location", os.path.join(backend_dir, "alembic"))
    command.upgrade(cfg, "head")

    monkeypatch.setattr(settings, "database_url", f"sqlite+aiosqlite:///{db_path}")
    import alphahunter.core.db as db_mod
    await db_mod.close_engine()
    db_mod._engine = None
    db_mod._session_factory = None

    from alphahunter.main import app

    transport = ASGITransport(app=app)
    async with AsyncClient(transport=transport, base_url="http://test") as ac:
        yield ac

    await db_mod.close_engine()
    os.unlink(db_path)


async def _seed_stock_and_kline(n: int = 100):
    from alphahunter.core.db import get_session_factory
    from alphahunter.models import KLineDaily, Stock

    factory = get_session_factory()
    async with factory() as session:
        session.add(Stock(ts_code="600519.SH", symbol="600519", name="贵州茅台", market="SH"))
        await session.commit()
        for i in range(n):
            d = date(2024, 1, 1) + timedelta(days=i)
            price = 10 + (i % 30) * 0.05  # 10 元起，1 手 1000 元买得起
            session.add(
                KLineDaily(
                    ts_code="600519.SH",
                    trade_date=d,
                    open=Decimal(str(price - 0.1)),
                    high=Decimal(str(price + 0.1)),
                    low=Decimal(str(price - 0.2)),
                    close=Decimal(str(price)),
                    vol=Decimal("10000"),
                )
            )
        await session.commit()


async def test_register_login(app_client: AsyncClient) -> None:
    r1 = await app_client.post(
        "/api/v1/auth/register", json={"username": "alice", "password": "p@ss"}
    )
    assert r1.status_code == 200
    r2 = await app_client.post(
        "/api/v1/auth/login", json={"username": "alice", "password": "p@ss"}
    )
    assert r2.status_code == 200
    data = r2.json()
    assert data["username"] == "alice"
    assert data["token"].startswith("user_")


async def test_register_duplicate(app_client: AsyncClient) -> None:
    payload = {"username": "bob", "password": "x"}
    await app_client.post("/api/v1/auth/register", json=payload)
    r = await app_client.post("/api/v1/auth/register", json=payload)
    assert r.status_code == 409


async def test_watchlist_crud(app_client: AsyncClient) -> None:
    r = await app_client.post("/api/v1/auth/register", json={"username": "u1", "password": "x"})
    user_id = r.json()["id"]

    # add
    r = await app_client.post(f"/api/v1/watchlist/{user_id}?ts_code=600519.SH")
    assert r.status_code == 200

    # list
    r = await app_client.get(f"/api/v1/watchlist/{user_id}")
    items = r.json()["items"]
    assert any(i["ts_code"] == "600519.SH" for i in items)

    # remove
    r = await app_client.delete(f"/api/v1/watchlist/{user_id}/600519.SH")
    assert r.status_code == 200
    assert r.json()["removed"] is True


async def test_portfolio_position_crud(app_client: AsyncClient) -> None:
    r = await app_client.post("/api/v1/auth/register", json={"username": "u2", "password": "x"})
    user_id = r.json()["id"]

    # create portfolio
    r = await app_client.post(
        f"/api/v1/portfolio/{user_id}",
        params={"name": "主力组合", "initial_cash": 200000},
    )
    assert r.status_code == 200
    pid = r.json()["id"]

    # add position
    r = await app_client.post(
        f"/api/v1/portfolio/{pid}/positions",
        params={"ts_code": "600519.SH", "shares": 100, "avg_cost": 1670.0},
    )
    assert r.status_code == 200

    # list
    r = await app_client.get(f"/api/v1/portfolio/{pid}/positions")
    items = r.json()["items"]
    assert any(i["ts_code"] == "600519.SH" and i["shares"] == 100 for i in items)


async def test_backtest_endpoint(app_client: AsyncClient) -> None:
    await _seed_stock_and_kline(100)
    r = await app_client.post(
        "/api/v1/backtest",
        params={
            "ts_code": "600519.SH",
            "strategy": "buy_hold",
            "initial_cash": 100000,
        },
    )
    assert r.status_code == 200
    data = r.json()
    assert data["strategy"] == "buy_hold"
    assert data["ts_code"] == "600519.SH"
    assert data["n_trades"] >= 1
    assert "sharpe_ratio" in data
    assert "max_drawdown_pct" in data


async def test_backtest_404(app_client: AsyncClient) -> None:
    r = await app_client.post(
        "/api/v1/backtest", params={"ts_code": "999999.SH", "strategy": "buy_hold"}
    )
    assert r.status_code == 404
