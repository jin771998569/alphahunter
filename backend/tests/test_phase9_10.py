"""Phase 9+10 测试：报告 + 系统元信息。"""
from __future__ import annotations

import os
import tempfile
from datetime import date
from decimal import Decimal

import pytest
import pytest_asyncio
from httpx import ASGITransport, AsyncClient

from alphahunter.config import settings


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


async def _seed():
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
        await session.commit()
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


# ---------- 报告 ----------


async def test_report_endpoint_404(app_client: AsyncClient) -> None:
    r = await app_client.get("/api/v1/report/999999.SH")
    assert r.status_code == 404


async def test_report_endpoint_markdown(app_client: AsyncClient) -> None:
    await _seed()
    r = await app_client.get("/api/v1/report/600519.SH?format=markdown")
    assert r.status_code == 200
    data = r.json()
    assert data["ts_code"] == "600519.SH"
    assert "贵州茅台" in data["markdown"]
    assert "最近一期财务" in data["markdown"]
    assert "roe" in data["markdown"]  # 指标 key 是 lowercase
    assert "投资风险" in data["markdown"]


async def test_report_endpoint_json(app_client: AsyncClient) -> None:
    await _seed()
    r = await app_client.get("/api/v1/report/600519.SH?format=json")
    assert r.status_code == 200
    data = r.json()
    assert "公司概况" in data["sections"]
    assert "贵州茅台" in data["sections"]["公司概况"]


# ---------- 系统元信息 ----------


async def test_system_info(app_client: AsyncClient) -> None:
    r = await app_client.get("/api/v1/system/info")
    assert r.status_code == 200
    data = r.json()
    assert "version" in data
    assert "environment" in data
    assert data["version"] == "0.1.0"


async def test_system_health_detailed(app_client: AsyncClient) -> None:
    r = await app_client.get("/api/v1/system/health")
    assert r.status_code == 200
    data = r.json()
    assert data["status"] in {"ok", "degraded"}
    assert "checks" in data
    assert "database" in data["checks"]
