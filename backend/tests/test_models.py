"""ORM 模型基础测试（CRUD + Unique 约束 + Index 存在性）。"""
from __future__ import annotations

from datetime import date, datetime
from decimal import Decimal

import pytest
from sqlalchemy import create_engine, inspect
from sqlalchemy.exc import IntegrityError
from sqlalchemy.orm import sessionmaker

from alphahunter.models import (
    Base,
    FinancialBalance,
    FinancialIndicator,
    IndexBasic,
    Industry,
    JobLog,
    KLineDaily,
    Stock,
)


@pytest.fixture
def engine():
    """In-memory sqlite + create_all，避免依赖 alembic 生成的 migration。"""
    eng = create_engine("sqlite:///:memory:", future=True)
    Base.metadata.create_all(eng)
    yield eng
    eng.dispose()


@pytest.fixture
def session(engine):
    session_local = sessionmaker(bind=engine, future=True)
    with session_local() as s:
        yield s


def test_all_phase1_tables_present(engine) -> None:
    """Phase 1 范围的 9 张表都建好。"""
    insp = inspect(engine)
    tables = set(insp.get_table_names())
    assert {
        "stock",
        "industry",
        "index_basic",
        "kline_daily",
        "financial_income",
        "financial_balance",
        "financial_cashflow",
        "financial_indicator",
        "job_log",
    } <= tables


def test_stock_crud(session) -> None:
    s = Stock(
        ts_code="600519.SH",
        symbol="600519",
        name="贵州茅台",
        industry="白酒",
        industry_code="BK0446",
        market="SH",
        list_date=date(2001, 8, 27),
        is_active=1,
    )
    session.add(s)
    session.commit()

    fetched = session.get(Stock, s.id)
    assert fetched is not None
    assert fetched.name == "贵州茅台"
    assert fetched.ts_code == "600519.SH"
    assert fetched.created_at is not None
    assert fetched.updated_at is not None


def test_stock_unique_ts_code(session) -> None:
    """ts_code 唯一。"""
    s1 = Stock(ts_code="000001.SZ", symbol="000001", name="平安银行", market="SZ")
    s2 = Stock(ts_code="000001.SZ", symbol="000002", name="另一个", market="SZ")
    session.add(s1)
    session.commit()
    session.add(s2)
    with pytest.raises(IntegrityError):
        session.commit()
    session.rollback()


def test_kline_daily_unique_code_date(session) -> None:
    """(ts_code, trade_date) 联合唯一。"""
    session.add(Stock(ts_code="600519.SH", symbol="600519", name="贵州茅台", market="SH"))
    session.commit()
    k1 = KLineDaily(ts_code="600519.SH", trade_date=date(2024, 1, 2), close=Decimal("1670.0"))
    k2 = KLineDaily(ts_code="600519.SH", trade_date=date(2024, 1, 2), close=Decimal("1680.0"))
    session.add(k1)
    session.commit()
    session.add(k2)
    with pytest.raises(IntegrityError):
        session.commit()
    session.rollback()


def test_industry_hierarchy(session) -> None:
    """行业支持 parent_code 层级。"""
    l1 = Industry(code="BK0001", name="信息技术", level=1)
    l2 = Industry(code="BK0002", name="半导体", level=2, parent_code="BK0001")
    session.add_all([l1, l2])
    session.commit()
    assert session.query(Industry).filter_by(level=2).one().parent_code == "BK0001"


def test_index_basic(session) -> None:
    idx = IndexBasic(ts_code="000300.SH", name="沪深300", market="SH", publisher="中证")
    session.add(idx)
    session.commit()
    assert session.get(IndexBasic, idx.id).name == "沪深300"


def test_financial_indicator(session) -> None:
    fi = FinancialIndicator(
        ts_code="600519.SH",
        report_date=date(2023, 12, 31),
        roe=Decimal("33.50"),
        pe_ttm=Decimal("28.6"),
    )
    session.add(fi)
    session.commit()
    fetched = session.get(FinancialIndicator, fi.id)
    assert fetched.roe == Decimal("33.50")


def test_job_log_running_then_success(session) -> None:
    """JobLog 状态机：running → success。"""
    started = datetime(2024, 1, 2, 15, 30, 0)
    log = JobLog(job_name="sync_stock_list", status="running", started_at=started)
    session.add(log)
    session.commit()

    log.status = "success"
    log.finished_at = datetime(2024, 1, 2, 15, 32, 0)
    log.records_affected = 5400
    session.commit()

    fetched = session.get(JobLog, log.id)
    assert fetched.status == "success"
    assert fetched.records_affected == 5400


def test_financial_balance_unique(session) -> None:
    session.add(Stock(ts_code="000001.SZ", symbol="000001", name="平安银行", market="SZ"))
    session.commit()
    b1 = FinancialBalance(ts_code="000001.SZ", report_date=date(2023, 12, 31))
    b2 = FinancialBalance(ts_code="000001.SZ", report_date=date(2023, 12, 31))
    session.add(b1)
    session.commit()
    session.add(b2)
    with pytest.raises(IntegrityError):
        session.commit()
    session.rollback()


def test_alembic_migration_matches_models() -> None:
    """alembic 生成的 migration 与 models 一致：表数 + 关键索引。"""
    import sqlite3 as _sqlite3

    con = _sqlite3.connect("alphahunter.db")
    cur = con.execute(
        "SELECT name FROM sqlite_master WHERE type='index' AND name NOT LIKE 'sqlite_%'"
    )
    index_names = {r[0] for r in cur.fetchall()}
    con.close()

    # models 声明的索引
    expected = {
        "idx_stock_industry",
        "idx_stock_market",
        "idx_industry_parent",
        "idx_industry_level",
        "idx_index_market",
        "idx_kline_daily_date",
        "idx_job_log_job_time",
    }
    assert expected <= index_names, f"missing: {expected - index_names}"
