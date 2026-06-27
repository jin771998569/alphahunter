"""Phase 3 测试：技术指标 + 形态 + 评分 + API。"""
from __future__ import annotations

import os
import tempfile
from datetime import date
from decimal import Decimal

import numpy as np
import pandas as pd
import pytest
import pytest_asyncio
from httpx import ASGITransport, AsyncClient

from alphahunter.config import settings
from alphahunter.services.analysis import (
    compute_all_indicators,
    compute_boll,
    compute_ema,
    compute_kdj,
    compute_ma,
    compute_macd,
    compute_rsi,
    detect_all_patterns,
    detect_double_bottom,
    detect_double_top,
    detect_ma_cross,
    score_signal,
)

# ---------- 指标计算 ----------


def test_compute_ma_basic() -> None:
    s = pd.Series([1.0, 2.0, 3.0, 4.0, 5.0])
    ma3 = compute_ma(s, 3)
    # 第三行开始 = (1+2+3)/3=2, (2+3+4)/3=3, (3+4+5)/3=4
    assert ma3.iloc[0] != ma3.iloc[0]  # NaN
    assert ma3.iloc[2] == 2.0
    assert ma3.iloc[3] == 3.0
    assert ma3.iloc[4] == 4.0


def test_compute_ema_basic() -> None:
    s = pd.Series([1.0, 2.0, 3.0, 4.0, 5.0])
    ema3 = compute_ema(s, 3)
    # EMA 第一行 = series.iloc[0]
    assert ema3.iloc[0] == 1.0
    # 后续逐行加权
    assert ema3.iloc[1] > 1.0
    assert ema3.iloc[4] < 5.0  # 落后于 close


def test_compute_macd_columns() -> None:
    s = pd.Series([1.0, 2.0, 3.0, 4.0, 5.0, 6.0, 7.0, 8.0, 9.0, 10.0] * 3)
    macd = compute_macd(s)
    assert list(macd.columns) == ["DIF", "DEA", "Hist"]
    assert len(macd) == len(s)
    # Hist = (DIF - DEA) * 2
    np.testing.assert_array_almost_equal(
        (macd["DIF"] - macd["DEA"]).values * 2, macd["Hist"].values
    )


def test_compute_rsi_range() -> None:
    """RSI 应该在 0~100 之间（除初始 NaN）。"""
    np.random.seed(42)
    s = pd.Series(np.random.uniform(10, 20, 50))
    rsi = compute_rsi(s, 14)
    valid = rsi.dropna()
    assert (valid >= 0).all()
    assert (valid <= 100).all()


def test_compute_rsi_all_up_near_100() -> None:
    """持续上涨 RSI 趋近 100。"""
    s = pd.Series(range(1, 30))
    rsi = compute_rsi(s, 14)
    assert rsi.iloc[-1] > 90


def test_compute_kdj_columns() -> None:
    pd.date_range("2024-01-01", periods=20).to_series(index=range(20))
    df = pd.DataFrame(
        {
            "open": np.random.uniform(10, 11, 20),
            "high": np.random.uniform(11, 12, 20),
            "low": np.random.uniform(9, 10, 20),
            "close": np.random.uniform(10, 11, 20),
        }
    )
    kdj = compute_kdj(df["high"], df["low"], df["close"])
    assert list(kdj.columns) == ["K", "D", "J"]
    # J = 3K - 2D
    np.testing.assert_array_almost_equal(
        (3 * kdj["K"] - 2 * kdj["D"]).values, kdj["J"].values
    )


def test_compute_boll_bands_order() -> None:
    """upper > mid > lower。"""
    s = pd.Series(np.random.uniform(10, 20, 30))
    boll = compute_boll(s, 20, 2.0)
    valid = boll.dropna()
    assert (valid["upper"] >= valid["mid"]).all()
    assert (valid["mid"] >= valid["lower"]).all()


def test_compute_all_indicators_columns() -> None:
    df = pd.DataFrame(
        {
            "open": np.random.uniform(10, 11, 30),
            "high": np.random.uniform(11, 12, 30),
            "low": np.random.uniform(9, 10, 30),
            "close": np.random.uniform(10, 11, 30),
            "vol": np.random.uniform(100, 200, 30),
        }
    )
    out = compute_all_indicators(df)
    expected = {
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
    }
    assert expected.issubset(out.columns)


# ---------- 形态识别 ----------


def test_detect_ma_cross_golden() -> None:
    """MA5 从下方穿越 MA10：golden cross。最后两点 diff 一个负一个正。"""
    # fast 上涨，slow 末尾反弹
    # diff: -2, -1, 0, 1, 2, -1, 1.5  最后两个 -1 -> 1.5 跨 0
    ma_fast = pd.Series([1.0, 1.5, 2.0, 2.5, 3.0, 2.0, 3.0])
    ma_slow = pd.Series([3.0, 2.5, 2.0, 1.5, 1.0, 3.0, 1.5])
    p = detect_ma_cross(ma_fast, ma_slow)
    assert p is not None
    assert p.name == "golden_cross"
    assert p.side == "bull"


def test_detect_ma_cross_death() -> None:
    # 反向：最后两个 diff 一个正一个负
    ma_fast = pd.Series([3.0, 2.5, 2.0, 1.5, 1.0, 3.0, 1.5])
    ma_slow = pd.Series([1.0, 1.5, 2.0, 2.5, 3.0, 2.0, 3.0])
    p = detect_ma_cross(ma_fast, ma_slow)
    assert p is not None
    assert p.name == "death_cross"
    assert p.side == "bear"


def test_detect_ma_cross_no_cross() -> None:
    ma_fast = pd.Series([1.0, 1.5, 2.0, 2.5])
    ma_slow = pd.Series([3.0, 3.0, 3.0, 3.0])
    assert detect_ma_cross(ma_fast, ma_slow) is None


def test_detect_double_bottom() -> None:
    """构造：10, 9, 8, 9, 7, 9, 11（两个 9 是双底，tolerance 3%）"""
    low = pd.Series([10.0, 9.0, 8.0, 9.0, 7.0, 9.05, 11.0])
    p = detect_double_bottom(low, window=7, tolerance=0.05)
    assert p is not None
    assert p.name == "double_bottom"
    assert p.side == "bull"


def test_detect_double_top() -> None:
    high = pd.Series([10.0, 12.0, 11.0, 12.5, 10.5, 12.4, 10.0])
    p = detect_double_top(high, window=7, tolerance=0.05)
    assert p is not None
    assert p.name == "double_top"
    assert p.side == "bear"


def test_detect_all_patterns() -> None:
    np.random.seed(0)
    df = pd.DataFrame(
        {
            "open": np.random.uniform(10, 11, 30),
            "high": np.random.uniform(11, 12, 30),
            "low": np.random.uniform(9, 10, 30),
            "close": np.random.uniform(10, 11, 30),
        }
    )
    out = compute_all_indicators(df)
    patterns = detect_all_patterns(out)
    # 随机数据不一定有 pattern，但返回 list
    assert isinstance(patterns, list)


# ---------- 综合信号评分 ----------


def test_score_signal_bull_alignment() -> None:
    """MA5 > MA10 > MA20 + MACD 金叉 → 高分。

    构造：先稳后加速（避免 RSI 超买，保留多头排列 +20 + MACD 金叉 +20 = 40）。
    """
    np.random.seed(7)
    # 前期平稳，最后 10 根快速上涨（让 MACD 在最后触发金叉）
    closes = np.concatenate(
        [np.linspace(10, 11, 20), np.linspace(11.1, 14, 10)]
    )
    df = pd.DataFrame(
        {
            "open": closes - 0.1,
            "high": closes + 0.1,
            "low": closes - 0.2,
            "close": closes,
            "vol": [1.0] * 30,
        }
    )
    out = compute_all_indicators(df)
    score = score_signal(out)
    assert score.score > 0
    assert score.action in {"buy", "strong_buy"}


def test_score_signal_bear_alignment() -> None:
    """MA5 < MA10 < MA20 + 死叉 + BOLL 跌破 → 低分。"""
    np.random.seed(11)
    # 前期平稳，最后 10 根快速下跌
    closes = np.concatenate(
        [np.linspace(15, 14, 20), np.linspace(13.9, 11, 10)]
    )
    df = pd.DataFrame(
        {
            "open": closes + 0.1,
            "high": closes + 0.2,
            "low": closes - 0.1,
            "close": closes,
            "vol": [1.0] * 30,
        }
    )
    out = compute_all_indicators(df)
    score = score_signal(out)
    assert score.score < 0
    assert score.action in {"sell", "strong_sell"}


def test_score_signal_clipped() -> None:
    """score 应 clip 到 [-100, 100]。"""
    df = pd.DataFrame(
        {
            "open": [1.0] * 30,
            "high": [1.0] * 30,
            "low": [1.0] * 30,
            "close": [1.0] * 30,
        }
    )
    score = score_signal(df)
    assert -100 <= score.score <= 100


def test_score_signal_empty() -> None:
    score = score_signal(pd.DataFrame())
    assert score.score == 0
    assert score.action == "hold"


# ---------- API 端到端 ----------


@pytest_asyncio.fixture
async def app_client(monkeypatch: pytest.MonkeyPatch):
    with tempfile.NamedTemporaryFile(suffix=".db", delete=False) as f:
        db_path = f.name
    monkeypatch.setattr(settings, "database_url", f"sqlite+aiosqlite:///{db_path}")

    sync_url = f"sqlite:///{db_path}"
    monkeypatch.setattr(settings, "database_url", sync_url)
    from alembic.config import Config

    from alembic import command

    cfg = Config("alembic.ini")
    cfg.set_main_option("sqlalchemy.url", sync_url)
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


async def _seed_stock_and_kline(session_factory, ts_code: str = "600519.SH", n: int = 60):
    from alphahunter.models import KLineDaily, Stock

    async with session_factory() as session:
        session.add(Stock(ts_code=ts_code, symbol=ts_code[:6], name="贵州茅台", market="SH"))
        await session.commit()
        for i in range(n):
            d = date(2024, 1, 1) + pd.Timedelta(days=i).to_pytimedelta()
            price = 1670 + i * 0.5
            session.add(
                KLineDaily(
                    ts_code=ts_code,
                    trade_date=d,
                    open=Decimal(str(price - 1)),
                    high=Decimal(str(price + 1)),
                    low=Decimal(str(price - 2)),
                    close=Decimal(str(price)),
                    vol=Decimal("10000"),
                )
            )
        await session.commit()


async def test_api_indicators_empty_stock(app_client: AsyncClient) -> None:
    resp = await app_client.get("/api/v1/stocks/999999.SH/indicators")
    assert resp.status_code == 404


async def test_api_indicators_with_data(app_client: AsyncClient) -> None:
    from alphahunter.core.db import get_session_factory

    factory = get_session_factory()
    await _seed_stock_and_kline(factory, "600519.SH", 60)

    resp = await app_client.get("/api/v1/stocks/600519.SH/indicators?limit=30")
    assert resp.status_code == 200
    data = resp.json()
    assert data["ts_code"] == "600519.SH"
    assert data["freq"] == "daily"
    assert len(data["points"]) == 30
    # 关键指标都在
    for key in ["MA5", "MA20", "MACD_DIF", "RSI14", "BOLL_UPPER"]:
        assert key in data["indicators"]
        assert len(data["indicators"][key]) == 30


async def test_api_signals_with_data(app_client: AsyncClient) -> None:
    from alphahunter.core.db import get_session_factory

    factory = get_session_factory()
    await _seed_stock_and_kline(factory, "600519.SH", 60)

    resp = await app_client.get("/api/v1/stocks/600519.SH/signals?limit=30")
    assert resp.status_code == 200
    data = resp.json()
    assert data["ts_code"] == "600519.SH"
    assert -100 <= data["score"] <= 100
    assert data["action"] in {"strong_buy", "buy", "hold", "sell", "strong_sell"}
    assert isinstance(data["components"], dict)
    assert isinstance(data["patterns"], list)
