"""Phase 2 API 端点测试：market / stocks / kline / realtime。"""
from __future__ import annotations

import os
import tempfile
from datetime import date
from decimal import Decimal
from typing import Any
from unittest.mock import patch

import pandas as pd
import pytest
import pytest_asyncio
from httpx import ASGITransport, AsyncClient

from alphahunter.config import settings
from alphahunter.core.db import close_engine


@pytest_asyncio.fixture
async def app_client(monkeypatch: pytest.MonkeyPatch):
    """独立 sqlite 文件 + 跑 alembic 建表 + AsyncClient 走 ASGI。"""
    with tempfile.NamedTemporaryFile(suffix=".db", delete=False) as f:
        db_path = f.name
    monkeypatch.setattr(settings, "database_url", f"sqlite+aiosqlite:///{db_path}")

    # 同步跑 alembic 建表
    sync_url = f"sqlite:///{db_path}"
    monkeypatch.setattr(settings, "database_url", sync_url)
    from alembic.config import Config

    from alembic import command

    cfg = Config("alembic.ini")
    cfg.set_main_option("sqlalchemy.url", sync_url)
    command.upgrade(cfg, "head")

    # 切回 aiosqlite
    monkeypatch.setattr(settings, "database_url", f"sqlite+aiosqlite:///{db_path}")
    import alphahunter.core.db as db_mod
    await db_mod.close_engine()
    db_mod._engine = None
    db_mod._session_factory = None

    from alphahunter.main import app

    transport = ASGITransport(app=app)
    async with AsyncClient(transport=transport, base_url="http://test") as ac:
        yield ac

    await close_engine()
    os.unlink(db_path)


# ---------- /api/v1/market/indices ----------

async def test_market_indices_empty(app_client: AsyncClient) -> None:
    resp = await app_client.get("/api/v1/market/indices")
    assert resp.status_code == 200
    data = resp.json()
    assert data["items"] == []


async def test_market_indices_with_filter(app_client: AsyncClient, monkeypatch) -> None:
    """插一条 index_basic 验证筛选。"""

    from alphahunter.core.db import get_session_factory
    from alphahunter.models import IndexBasic

    factory = get_session_factory()
    async with factory() as session:
        session.add(
            IndexBasic(ts_code="000300.SH", name="沪深300", market="SH", publisher="中证")
        )
        session.add(
            IndexBasic(ts_code="000905.SH", name="中证500", market="SH", publisher="中证")
        )
        await session.commit()

    resp = await app_client.get("/api/v1/market/indices?market=SH&limit=10")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 2
    assert data["items"][0]["ts_code"] == "000300.SH"


# ---------- /api/v1/market/sectors ----------

async def test_market_sectors(app_client: AsyncClient) -> None:
    from alphahunter.core.db import get_session_factory
    from alphahunter.models import Industry

    factory = get_session_factory()
    async with factory() as session:
        session.add(Industry(code="BK0446", name="白酒", level=2, parent_code="BK0400"))
        session.add(Industry(code="BK0481", name="半导体", level=2, parent_code="BK0400"))
        await session.commit()

    resp = await app_client.get("/api/v1/market/sectors?level=2")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 2
    assert data["items"][0]["code"] == "BK0446"


# ---------- /api/v1/stocks ----------

async def test_stocks_list_empty(app_client: AsyncClient) -> None:
    resp = await app_client.get("/api/v1/stocks")
    assert resp.status_code == 200
    data = resp.json()
    assert data["total"] == 0
    assert data["items"] == []


async def test_stocks_list_pagination(app_client: AsyncClient) -> None:
    from alphahunter.core.db import get_session_factory
    from alphahunter.models import Stock

    factory = get_session_factory()
    async with factory() as session:
        for i, code in enumerate(["600519", "000001", "688981"]):
            session.add(
                Stock(
                    ts_code=f"{code}.{'SH' if code.startswith('6') else 'SZ'}",
                    symbol=code,
                    name=f"stock-{i}",
                    market="SH" if code.startswith("6") else "SZ",
                )
            )
        await session.commit()

    resp = await app_client.get("/api/v1/stocks?page=1&page_size=2")
    data = resp.json()
    assert data["total"] == 3
    assert data["page"] == 1
    assert data["page_size"] == 2
    assert len(data["items"]) == 2

    resp = await app_client.get("/api/v1/stocks?page=2&page_size=2")
    data = resp.json()
    assert len(data["items"]) == 1


async def test_stocks_filter_by_market(app_client: AsyncClient) -> None:
    from alphahunter.core.db import get_session_factory
    from alphahunter.models import Stock

    factory = get_session_factory()
    async with factory() as session:
        session.add(Stock(ts_code="600519.SH", symbol="600519", name="贵州茅台", market="SH"))
        session.add(Stock(ts_code="000001.SZ", symbol="000001", name="平安银行", market="SZ"))
        await session.commit()

    resp = await app_client.get("/api/v1/stocks?market=SZ")
    data = resp.json()
    assert data["total"] == 1
    assert data["items"][0]["ts_code"] == "000001.SZ"


async def test_stock_detail_404(app_client: AsyncClient) -> None:
    resp = await app_client.get("/api/v1/stocks/999999.SH")
    assert resp.status_code == 404


async def test_stock_detail_ok(app_client: AsyncClient) -> None:
    from alphahunter.core.db import get_session_factory
    from alphahunter.models import Stock

    factory = get_session_factory()
    async with factory() as session:
        session.add(
            Stock(
                ts_code="600519.SH",
                symbol="600519",
                name="贵州茅台",
                industry="白酒",
                market="SH",
                list_date=date(2001, 8, 27),
            )
        )
        await session.commit()

    resp = await app_client.get("/api/v1/stocks/600519.SH")
    assert resp.status_code == 200
    data = resp.json()
    assert data["name"] == "贵州茅台"
    assert data["industry"] == "白酒"


# ---------- /api/v1/stocks/{ts_code}/kline ----------

async def test_kline_daily_empty(app_client: AsyncClient) -> None:
    from alphahunter.core.db import get_session_factory
    from alphahunter.models import Stock

    factory = get_session_factory()
    async with factory() as session:
        session.add(Stock(ts_code="600519.SH", symbol="600519", name="贵州茅台", market="SH"))
        await session.commit()

    resp = await app_client.get("/api/v1/stocks/600519.SH/kline?freq=daily")
    data = resp.json()
    assert data["ts_code"] == "600519.SH"
    assert data["freq"] == "daily"
    assert data["points"] == []


async def test_kline_daily_with_data(app_client: AsyncClient) -> None:
    from alphahunter.core.db import get_session_factory
    from alphahunter.models import KLineDaily, Stock

    factory = get_session_factory()
    async with factory() as session:
        session.add(Stock(ts_code="600519.SH", symbol="600519", name="贵州茅台", market="SH"))
        await session.commit()
        session.add(
            KLineDaily(
                ts_code="600519.SH",
                trade_date=date(2024, 1, 2),
                open=Decimal("1670"),
                close=Decimal("1680"),
                high=Decimal("1690"),
                low=Decimal("1665"),
                change_pct=Decimal("0.6"),
            )
        )
        session.add(
            KLineDaily(
                ts_code="600519.SH",
                trade_date=date(2024, 1, 3),
                open=Decimal("1680"),
                close=Decimal("1650"),
                high=Decimal("1685"),
                low=Decimal("1645"),
                change_pct=Decimal("-1.8"),
            )
        )
        await session.commit()

    resp = await app_client.get("/api/v1/stocks/600519.SH/kline?freq=daily")
    data = resp.json()
    assert len(data["points"]) == 2
    # 升序：旧 -> 新
    assert data["points"][0]["trade_date"] == "2024-01-02"
    assert float(data["points"][0]["close"]) == 1680.0
    assert data["points"][1]["trade_date"] == "2024-01-03"


async def test_kline_daily_date_range(app_client: AsyncClient) -> None:
    from alphahunter.core.db import get_session_factory
    from alphahunter.models import KLineDaily, Stock

    factory = get_session_factory()
    async with factory() as session:
        session.add(Stock(ts_code="600519.SH", symbol="600519", name="贵州茅台", market="SH"))
        await session.commit()
        for d in ["2024-01-02", "2024-01-03", "2024-01-04", "2024-01-05"]:
            session.add(KLineDaily(ts_code="600519.SH", trade_date=date.fromisoformat(d)))
        await session.commit()

    resp = await app_client.get(
        "/api/v1/stocks/600519.SH/kline?freq=daily&start=2024-01-03&end=2024-01-04"
    )
    data = resp.json()
    assert len(data["points"]) == 2
    assert data["points"][0]["trade_date"] == "2024-01-03"
    assert data["points"][1]["trade_date"] == "2024-01-04"


async def test_kline_404_for_unknown_stock(app_client: AsyncClient) -> None:
    resp = await app_client.get("/api/v1/stocks/999999.SH/kline")
    assert resp.status_code == 404


# ---------- /api/v1/market/realtime ----------

async def test_realtime_empty_codes_rejected(app_client: AsyncClient) -> None:
    resp = await app_client.get("/api/v1/market/realtime?codes=")
    assert resp.status_code == 400


async def test_realtime_too_many_codes_rejected(app_client: AsyncClient) -> None:
    codes = ",".join(f"{i:06d}.SH" for i in range(101))
    resp = await app_client.get(f"/api/v1/market/realtime?codes={codes}")
    assert resp.status_code == 400


async def test_realtime_all_cache_hit(
    app_client: AsyncClient, monkeypatch: pytest.MonkeyPatch
) -> None:
    """所有 codes 命中缓存，不调 akshare。"""
    from alphahunter.api.v1 import market as market_module

    async def fake_cached_quote(code: str) -> dict[str, Any] | None:
        return {
            "price": 1680.5,
            "open": 1670.0,
            "snapshot_time": "2024-01-02T00:00:00+00:00",
        }

    monkeypatch.setattr(market_module, "get_cached_quote", fake_cached_quote)

    resp = await app_client.get("/api/v1/market/realtime?codes=600519.SH")
    assert resp.status_code == 200
    data = resp.json()
    assert data["codes"] == ["600519.SH"]
    assert len(data["quotes"]) == 1
    assert data["quotes"][0]["source"] == "cache"
    assert data["quotes"][0]["ts_code"] == "600519.SH"


async def test_realtime_cache_miss_falls_back_to_akshare(
    app_client: AsyncClient, monkeypatch: pytest.MonkeyPatch
) -> None:
    """缓存未命中 → akshare → 写缓存。"""
    from alphahunter.api.v1 import market as market_module

    # 缓存总是 miss
    async def miss(_code: str) -> None:
        return None

    monkeypatch.setattr(market_module, "get_cached_quote", miss)

    # cache_quote 验证调用
    cache_calls: list[Any] = []

    async def fake_cache_quote(code: str, payload: dict) -> None:
        cache_calls.append((code, payload))

    monkeypatch.setattr(market_module, "cache_quote", fake_cache_quote)

    # mock akshare.stock_zh_a_spot_em
    fake_df = pd.DataFrame(
        {
            "代码": ["600519", "000001"],
            "最新价": [1680.5, 12.3],
            "今开": [1670.0, 12.0],
            "最高": [1690.0, 12.5],
            "最低": [1665.0, 11.8],
            "昨收": [1668.0, 12.1],
            "成交量": [10000.0, 20000.0],
            "成交额": [1.68e9, 2.4e7],
        }
    )
    with patch("akshare.stock_zh_a_spot_em", return_value=fake_df):
        resp = await app_client.get("/api/v1/market/realtime?codes=600519.SH,000001.SZ")

    assert resp.status_code == 200
    data = resp.json()
    assert data["codes"] == ["600519.SH", "000001.SZ"]
    assert len(data["quotes"]) == 2
    for q in data["quotes"]:
        assert q["source"] == "akshare"
        assert q["price"] is not None
    # cache_quote 应被调用 2 次
    assert len(cache_calls) == 2
    assert cache_calls[0][0] == "600519.SH"
    assert cache_calls[1][0] == "000001.SZ"
