"""sync_tasks + orchestrator 端到端测试。

策略：
- 临时 sqlite 文件（aiosqlite + sqlite3 都能访问）
- conftest fixture 跑 alembic 建表
- async session 跑 sync_tasks
- 验证 DTO -> ORM 写入 + 幂等 upsert + JobLog 状态机
"""
from __future__ import annotations

import os
import tempfile
from datetime import date
from decimal import Decimal

import pytest
import pytest_asyncio
from sqlalchemy import select

from alphahunter.config import settings
from alphahunter.core.db import get_session_factory
from alphahunter.models import (
    Industry,
    JobLog,
    KLineDaily,
    Stock,
)
from alphahunter.services.ingest.base import (
    FinancialIncomeRow,
    IndustryMeta,
    KLinePoint,
    StockMeta,
)
from alphahunter.services.ingest.orchestrator import (
    run_sync_industry,
    run_sync_stock_list,
    with_retry,
)
from alphahunter.services.ingest.sync_tasks import (
    financial_income_to_orm,
    industry_meta_to_orm,
    kline_to_orm,
    stock_meta_to_orm,
    sync_kline_daily,
)


@pytest_asyncio.fixture
async def db_setup(monkeypatch: pytest.MonkeyPatch) -> str:
    """临时 sqlite 文件 + alembic 建表，patch settings.database_url。"""
    with tempfile.NamedTemporaryFile(suffix=".db", delete=False) as f:
        db_path = f.name
    monkeypatch.setattr(settings, "database_url", f"sqlite+aiosqlite:///{db_path}")
    # 重置全局 engine / factory
    import alphahunter.core.db as db_mod

    await db_mod.close_engine()
    db_mod._engine = None
    db_mod._session_factory = None

    # 用 alembic 在同步 sqlite 上建表
    sync_url = f"sqlite:///{db_path}"
    monkeypatch.setattr(settings, "database_url", sync_url)
    from alembic.config import Config

    from alembic import command

    # 用绝对路径（不依赖 cwd，避免与其他 test 套件冲突）
    backend_dir = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    cfg = Config(os.path.join(backend_dir, "alembic.ini"))
    cfg.set_main_option("sqlalchemy.url", sync_url)
    cfg.set_main_option("script_location", os.path.join(backend_dir, "alembic"))
    command.upgrade(cfg, "head")

    # 切回 aiosqlite
    monkeypatch.setattr(settings, "database_url", f"sqlite+aiosqlite:///{db_path}")
    await db_mod.close_engine()
    db_mod._engine = None
    db_mod._session_factory = None

    yield db_path
    await db_mod.close_engine()
    os.unlink(db_path)


# ---------- DTO -> ORM 转换 ----------

def test_stock_meta_to_orm() -> None:
    d = StockMeta(
        ts_code="600519.SH",
        symbol="600519",
        name="贵州茅台",
        industry="白酒",
        industry_code="BK0446",
        market="SH",
        list_date=date(2001, 8, 27),
    )
    o = stock_meta_to_orm(d)
    assert o.ts_code == "600519.SH"
    assert o.industry == "白酒"
    assert o.list_date == date(2001, 8, 27)


def test_industry_meta_to_orm() -> None:
    d = IndustryMeta(code="BK0446", name="白酒", level=2, parent_code="BK0400")
    o = industry_meta_to_orm(d)
    assert o.code == "BK0446"
    assert o.parent_code == "BK0400"


def test_kline_to_orm() -> None:
    d = KLinePoint(
        ts_code="600519.SH",
        trade_date=date(2024, 1, 2),
        open=Decimal("1670.0"),
        close=Decimal("1680.0"),
        change_pct=Decimal("0.6"),
    )
    o = kline_to_orm(d)
    assert o.trade_date == date(2024, 1, 2)
    assert o.close == Decimal("1680.0")


def test_financial_income_to_orm() -> None:
    d = FinancialIncomeRow(
        ts_code="600519.SH",
        report_date=date(2023, 9, 30),
        total_revenue=Decimal("105.2e9"),
        np_parent=Decimal("48.7e9"),
    )
    o = financial_income_to_orm(d)
    assert o.report_date == date(2023, 9, 30)
    assert o.np_parent == Decimal("48.7e9")


# ---------- sync_tasks 端到端 ----------

class FakeSource:
    """可控的 DataSource mock。"""

    def __init__(self) -> None:
        self.name = "fake"
        self.stock_calls = 0
        self.kline_calls = 0
        self.industry_calls = 0
        self.fail_stocks = False
        self.fail_klines = False

    async def get_stock_list(self) -> list[StockMeta]:
        self.stock_calls += 1
        if self.fail_stocks:
            raise ConnectionError("fake stock list failure")
        return [
            StockMeta(
                ts_code="600519.SH",
                symbol="600519",
                name="贵州茅台",
                industry="白酒",
                market="SH",
                list_date=date(2001, 8, 27),
            ),
            StockMeta(
                ts_code="000001.SZ",
                symbol="000001",
                name="平安银行",
                industry="银行",
                market="SZ",
            ),
        ]

    async def get_index_list(self) -> list:
        return []

    async def get_industry(self) -> list[IndustryMeta]:
        self.industry_calls += 1
        if self.fail_klines:
            raise ConnectionError("fake industry failure")
        return [
            IndustryMeta(code="BK0446", name="白酒", level=2, parent_code="BK0400"),
        ]

    async def get_kline_daily(self, ts_code: str, start, end, adj: str = "qfq") -> list[KLinePoint]:
        self.kline_calls += 1
        if self.fail_klines:
            raise ConnectionError("fake kline failure")
        return [
            KLinePoint(
                ts_code=ts_code,
                trade_date=date(2024, 1, 2),
                open=Decimal("1670.0"),
                close=Decimal("1680.0"),
                high=Decimal("1690.0"),
                low=Decimal("1665.0"),
            ),
        ]

    async def get_financial_income(self, ts_code: str) -> list[FinancialIncomeRow]:
        return []


async def test_sync_stock_list_writes_to_db(db_setup: str) -> None:
    factory = get_session_factory()
    source = FakeSource()

    n = await run_sync_stock_list(source=source)
    assert n == 2

    async with factory() as session:
        rows = (await session.execute(select(Stock))).scalars().all()
        assert len(rows) == 2
        by_code = {r.ts_code: r for r in rows}
        assert by_code["600519.SH"].name == "贵州茅台"
        assert by_code["000001.SZ"].industry == "银行"


async def test_sync_stock_list_idempotent(db_setup: str) -> None:
    """第二次跑应该更新不新增（upsert）。"""
    factory = get_session_factory()
    source = FakeSource()

    await run_sync_stock_list(source=source)
    await run_sync_stock_list(source=source)

    async with factory() as session:
        rows = (await session.execute(select(Stock))).scalars().all()
        assert len(rows) == 2  # 不重复


async def test_sync_stock_list_writes_job_log(db_setup: str) -> None:
    factory = get_session_factory()
    source = FakeSource()

    await run_sync_stock_list(source=source)

    async with factory() as session:
        logs = (await session.execute(select(JobLog))).scalars().all()
        assert len(logs) == 1
        log = logs[0]
        assert log.job_name == "sync_stock_list"
        assert log.status == "success"
        assert log.records_affected == 2
        assert log.started_at is not None
        assert log.finished_at is not None
        assert log.finished_at >= log.started_at


async def test_sync_stock_list_failure_writes_failed_log(db_setup: str) -> None:
    factory = get_session_factory()
    source = FakeSource()
    source.fail_stocks = True

    with pytest.raises(RuntimeError, match="sync_stock_list failed"):
        await run_sync_stock_list(source=source)

    async with factory() as session:
        log = (await session.execute(select(JobLog))).scalars().one()
        assert log.status == "failed"
        assert log.error_message is not None
        assert "fake stock list failure" in log.error_message


async def test_sync_industry_writes_to_db(db_setup: str) -> None:
    factory = get_session_factory()
    source = FakeSource()

    n = await run_sync_industry(source=source)
    assert n == 1

    async with factory() as session:
        rows = (await session.execute(select(Industry))).scalars().all()
        assert len(rows) == 1
        assert rows[0].name == "白酒"
        assert rows[0].parent_code == "BK0400"


async def test_sync_kline_daily_writes_to_db(db_setup: str) -> None:
    factory = get_session_factory()
    source = FakeSource()

    # 先插入 stock
    async with factory() as session:
        s = Stock(ts_code="600519.SH", symbol="600519", name="贵州茅台", market="SH")
        session.add(s)
        await session.commit()

    # 跑 K 线
    async with factory() as session:
        n = await sync_kline_daily(
            source, session, "600519.SH", date(2024, 1, 1), date(2024, 1, 31)
        )
    assert n == 1

    async with factory() as session:
        rows = (await session.execute(select(KLineDaily))).scalars().all()
        assert len(rows) == 1
        assert rows[0].ts_code == "600519.SH"


# ---------- with_retry（orchestrator 版） ----------

async def test_with_retry_eventual_success() -> None:
    calls = {"n": 0}

    async def flaky() -> str:
        calls["n"] += 1
        if calls["n"] < 2:
            raise ConnectionError("transient")
        return "ok"

    result = await with_retry(flaky, retries=3, base_delay=0.01)
    assert result == "ok"
    assert calls["n"] == 2


async def test_with_retry_exhausts() -> None:
    calls = {"n": 0}

    async def always_fail() -> None:
        calls["n"] += 1
        raise RuntimeError("persistent")

    with pytest.raises(RuntimeError, match="persistent"):
        await with_retry(always_fail, retries=2, base_delay=0.01)
    assert calls["n"] == 3
