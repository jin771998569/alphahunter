"""数据同步任务。

负责把 DataSource 拉到的 DTO 写入 ORM。失败重试 + JobLog 记录由 orchestrator 包裹。
"""
from __future__ import annotations

from datetime import UTC, date, datetime
from typing import Any

from loguru import logger
from sqlalchemy.dialects.mysql import insert as mysql_insert
from sqlalchemy.dialects.sqlite import insert as sqlite_insert
from sqlalchemy.ext.asyncio import AsyncSession

from alphahunter.models import (
    FinancialIncome,
    IndexBasic,
    Industry,
    KLineDaily,
    Stock,
)
from alphahunter.services.ingest.base import (
    DataSource,
    FinancialIncomeRow,
    IndexMeta,
    IndustryMeta,
    KLinePoint,
    StockMeta,
)

# ---------- 单条 DTO -> ORM 转换 ----------

def stock_meta_to_orm(d: StockMeta) -> Stock:
    now = datetime.now(UTC)
    return Stock(
        ts_code=d.ts_code,
        symbol=d.symbol,
        name=d.name,
        industry=d.industry,
        industry_code=d.industry_code,
        market=d.market,
        list_date=d.list_date,
        is_active=d.is_active,
        extra=d.extra,
        created_at=now,
        updated_at=now,
    )


def index_meta_to_orm(d: IndexMeta) -> IndexBasic:
    return IndexBasic(
        ts_code=d.ts_code,
        name=d.name,
        market=d.market,
        publisher=d.publisher,
        category=d.category,
        list_date=d.list_date,
        is_active=d.is_active,
    )


def industry_meta_to_orm(d: IndustryMeta) -> Industry:
    return Industry(code=d.code, name=d.name, level=d.level, parent_code=d.parent_code)


def kline_to_orm(d: KLinePoint) -> KLineDaily:
    return KLineDaily(
        ts_code=d.ts_code,
        trade_date=d.trade_date,
        open=d.open,
        high=d.high,
        low=d.low,
        close=d.close,
        pre_close=d.pre_close,
        change_pct=d.change_pct,
        vol=d.vol,
        amount=d.amount,
        turnover_rate=d.turnover_rate,
        adj_factor=d.adj_factor,
    )


def financial_income_to_orm(d: FinancialIncomeRow) -> FinancialIncome:
    return FinancialIncome(
        ts_code=d.ts_code,
        report_date=d.report_date,
        announce_date=d.announce_date,
        total_revenue=d.total_revenue,
        revenue=d.revenue,
        op_cost=d.op_cost,
        op_profit=d.op_profit,
        total_profit=d.total_profit,
        net_profit=d.net_profit,
        np_parent=d.np_parent,
        np_parent_yoy=d.np_parent_yoy,
        eps=d.eps,
    )


# ---------- Upsert（按 dialect 选 MySQL / SQLite 方言） ----------

def _dialect_insert(session: AsyncSession, model: type, rows: list[dict]) -> Any:
    """生成 upsert 语句（MySQL ON DUPLICATE KEY UPDATE / SQLite ON CONFLICT）。

    主键冲突 / unique 冲突时 update 字段，保证幂等。
    """
    from sqlalchemy import UniqueConstraint

    bind = session.get_bind()
    table = model.__table__

    if bind.dialect.name == "mysql":
        stmt = mysql_insert(table).values(rows)
        update_dict = {
            c.name: stmt.inserted[c.name]
            for c in table.columns
            if c.name != "id"
        }
        return stmt.on_duplicate_key_update(**update_dict)

    # SQLite / 其他：找第一个 UniqueConstraint 作为冲突键
    conflict_cols: list[str] = []
    for cons in table.constraints:
        if isinstance(cons, UniqueConstraint):
            conflict_cols = [c.name for c in cons.columns]
            break
    if not conflict_cols:
        conflict_cols = [c.name for c in table.primary_key.columns]

    stmt = sqlite_insert(table).values(rows)
    update_dict = {
        c.name: stmt.excluded[c.name]
        for c in table.columns
        if c.name not in conflict_cols and c.name != "id"
    }
    return stmt.on_conflict_do_update(index_elements=conflict_cols, set_=update_dict)


async def _upsert(session: AsyncSession, model: type, orm_objs: list) -> int:
    """批量 upsert，返回成功行数。"""
    if not orm_objs:
        return 0
    rows = []
    for obj in orm_objs:
        row = {}
        for col in model.__table__.columns:
            row[col.name] = getattr(obj, col.name)
        rows.append(row)
    stmt = _dialect_insert(session, model, rows)
    await session.execute(stmt)
    await session.commit()
    return len(orm_objs)


# ---------- 同步任务 ----------

async def sync_stock_list(source: DataSource, session: AsyncSession) -> int:
    """全量同步股票列表。"""
    logger.info("sync_stock_list starting, source={}", source.name)
    items = await source.get_stock_list()
    orm_objs = [stock_meta_to_orm(d) for d in items]
    n = await _upsert(session, Stock, orm_objs)
    logger.info("sync_stock_list done, rows={}", n)
    return n


async def sync_index_list(source: DataSource, session: AsyncSession) -> int:
    """全量同步指数列表。"""
    logger.info("sync_index_list starting, source={}", source.name)
    items = await source.get_index_list()
    orm_objs = [index_meta_to_orm(d) for d in items]
    n = await _upsert(session, IndexBasic, orm_objs)
    logger.info("sync_index_list done, rows={}", n)
    return n


async def sync_industry(source: DataSource, session: AsyncSession) -> int:
    """全量同步行业分类。"""
    logger.info("sync_industry starting, source={}", source.name)
    items = await source.get_industry()
    orm_objs = [industry_meta_to_orm(d) for d in items]
    n = await _upsert(session, Industry, orm_objs)
    logger.info("sync_industry done, rows={}", n)
    return n


async def sync_kline_daily(
    source: DataSource,
    session: AsyncSession,
    ts_code: str,
    start: date,
    end: date,
    adj: str = "qfq",
) -> int:
    """单只股票的日 K 线同步。"""
    logger.info(
        "sync_kline_daily ts_code={} start={} end={} source={}",
        ts_code, start, end, source.name,
    )
    items = await source.get_kline_daily(ts_code, start, end, adj=adj)
    orm_objs = [kline_to_orm(d) for d in items]
    n = await _upsert(session, KLineDaily, orm_objs)
    logger.info("sync_kline_daily ts_code={} rows={}", ts_code, n)
    return n


async def sync_financial_income(
    source: DataSource, session: AsyncSession, ts_code: str
) -> int:
    """单只股票的利润表同步。"""
    logger.info("sync_financial_income ts_code={} source={}", ts_code, source.name)
    items = await source.get_financial_income(ts_code)
    orm_objs = [financial_income_to_orm(d) for d in items]
    n = await _upsert(session, FinancialIncome, orm_objs)
    logger.info("sync_financial_income ts_code={} rows={}", ts_code, n)
    return n
