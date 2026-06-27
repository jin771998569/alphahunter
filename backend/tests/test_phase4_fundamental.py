"""Phase 4 测试：基本面 + 行业 API。"""
from __future__ import annotations

import os
import tempfile
from datetime import date
from decimal import Decimal

import pytest
import pytest_asyncio
from httpx import ASGITransport, AsyncClient

from alphahunter.config import settings
from alphahunter.services.fundamental.summary import (
    get_financial_history,
    get_industry_peers,
    get_latest_financial_summary,
)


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


async def _seed(app_client: AsyncClient):
    from alphahunter.core.db import get_session_factory
    from alphahunter.models import (
        FinancialBalance,
        FinancialIncome,
        FinancialIndicator,
        Stock,
    )

    factory = get_session_factory()
    async with factory() as session:
        session.add(
            Stock(
                ts_code="600519.SH",
                symbol="600519",
                name="贵州茅台",
                industry="白酒",
                market="SH",
            )
        )
        session.add(
            Stock(
                ts_code="000858.SZ",
                symbol="000858",
                name="五粮液",
                industry="白酒",
                market="SZ",
            )
        )
        session.add(
            Stock(
                ts_code="000001.SZ",
                symbol="000001",
                name="平安银行",
                industry="银行",
                market="SZ",
            )
        )
        await session.commit()
        # 600519 三表 + 指标
        session.add(
            FinancialIncome(
                ts_code="600519.SH",
                report_date=date(2023, 12, 31),
                total_revenue=Decimal("150.5e9"),
                net_profit=Decimal("74.0e9"),
                np_parent=Decimal("74.0e9"),
                eps=Decimal("58.95"),
            )
        )
        session.add(
            FinancialBalance(
                ts_code="600519.SH",
                report_date=date(2023, 12, 31),
                total_assets=Decimal("300e9"),
                total_liab=Decimal("80e9"),
                debt_ratio=Decimal("26.7"),
            )
        )
        session.add(
            FinancialIndicator(
                ts_code="600519.SH",
                report_date=date(2023, 12, 31),
                roe=Decimal("33.5"),
                pe_ttm=Decimal("28.6"),
            )
        )
        await session.commit()


# ---------- service 单元测试 ----------


async def test_get_latest_financial_summary(app_client: AsyncClient) -> None:
    await _seed(app_client)
    from alphahunter.core.db import get_session_factory

    factory = get_session_factory()
    async with factory() as session:
        s = await get_latest_financial_summary("600519.SH", session)
        assert s is not None
        assert s.ts_code == "600519.SH"
        assert s.income["net_profit"] == Decimal("74.0e9")
        assert s.indicator["roe"] == Decimal("33.5")
        assert s.balance["total_assets"] == Decimal("300e9")


async def test_get_latest_financial_summary_no_data(app_client: AsyncClient) -> None:
    from alphahunter.core.db import get_session_factory

    factory = get_session_factory()
    async with factory() as session:
        s = await get_latest_financial_summary("999999.SH", session)
        assert s is None


async def test_get_financial_history(app_client: AsyncClient) -> None:
    from alphahunter.core.db import get_session_factory
    from alphahunter.models import FinancialIncome

    factory = get_session_factory()
    async with factory() as session:
        for d in ["2023-03-31", "2023-06-30", "2023-09-30", "2023-12-31"]:
            session.add(
                FinancialIncome(
                    ts_code="600519.SH",
                    report_date=date.fromisoformat(d),
                    net_profit=Decimal("1e9"),
                )
            )
        await session.commit()

    async with factory() as session:
        rows = await get_financial_history("600519.SH", session, limit=10)
        assert len(rows) == 4
        # 按 report_date 倒序
        assert rows[0].report_date == date(2023, 12, 31)


async def test_get_industry_peers(app_client: AsyncClient) -> None:
    await _seed(app_client)
    from alphahunter.core.db import get_session_factory

    factory = get_session_factory()
    async with factory() as session:
        peers = await get_industry_peers("白酒", session)
        codes = {p.ts_code for p in peers}
        assert "600519.SH" in codes
        assert "000858.SZ" in codes
        assert "000001.SZ" not in codes


# ---------- API 端到端 ----------


async def test_financial_endpoint(app_client: AsyncClient) -> None:
    await _seed(app_client)
    resp = await app_client.get("/api/v1/stocks/600519.SH/financial")
    assert resp.status_code == 200
    data = resp.json()
    assert data["ts_code"] == "600519.SH"
    assert data["report_date"] == "2023-12-31"
    assert data["income"]["net_profit"] == pytest.approx(74.0e9)
    assert data["indicator"]["roe"] == pytest.approx(33.5)


async def test_financial_endpoint_404(app_client: AsyncClient) -> None:
    resp = await app_client.get("/api/v1/stocks/999999.SH/financial")
    assert resp.status_code == 404


async def test_financial_history_endpoint(app_client: AsyncClient) -> None:
    await _seed(app_client)
    resp = await app_client.get(
        "/api/v1/stocks/600519.SH/financial/history?limit=4"
    )
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 1
    assert data["items"][0]["report_date"] == "2023-12-31"


async def test_industry_stocks_endpoint(app_client: AsyncClient) -> None:
    await _seed(app_client)
    # 注意：URL 编码 白酒 -> %E7%99%BD%E9%85%92
    resp = await app_client.get("/api/v1/industry/白酒/stocks")
    assert resp.status_code == 200
    data = resp.json()
    assert data["industry"] == "白酒"
    assert len(data["items"]) == 2
    codes = {s["ts_code"] for s in data["items"]}
    assert codes == {"600519.SH", "000858.SZ"}
