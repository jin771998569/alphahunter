"""基本面分析 service。

财务数据已经通过 sync_tasks.sync_financial_income 写入 financial_* 表，
本 service 提供：
- compute_financial_ratios(ts_code, session) -> dict：杜邦/盈利能力/偿债能力/估值
- get_financial_summary(ts_code, session) -> dict：最新报告期 + 关键指标
- compare_with_industry(ts_code, industry, session) -> dict：行业对比（占位，Phase 5 补）
"""
from __future__ import annotations

from dataclasses import dataclass
from datetime import date
from decimal import Decimal

from sqlalchemy import desc, select
from sqlalchemy.ext.asyncio import AsyncSession

from alphahunter.models import (
    FinancialBalance,
    FinancialCashflow,
    FinancialIncome,
    FinancialIndicator,
    Stock,
)


@dataclass(frozen=True)
class FinancialSummary:
    ts_code: str
    report_date: date
    income: dict[str, Decimal | None]
    balance: dict[str, Decimal | None]
    cashflow: dict[str, Decimal | None]
    indicator: dict[str, Decimal | None]


def _to_dict(model_row: object | None) -> dict[str, Decimal | None]:
    """ORM row -> dict[str, Decimal | None]，跳过 None 值。"""
    if model_row is None:
        return {}
    return {
        col.name: getattr(model_row, col.name)
        for col in model_row.__table__.columns
        if col.name not in {"id", "ts_code", "report_date", "announce_date"}
    }


async def get_latest_financial_summary(
    ts_code: str, session: AsyncSession
) -> FinancialSummary | None:
    """拉最近一期财务快照（income / balance / cashflow / indicator）。"""
    income = (
        await session.execute(
            select(FinancialIncome)
            .where(FinancialIncome.ts_code == ts_code)
            .order_by(desc(FinancialIncome.report_date))
            .limit(1)
        )
    ).scalar_one_or_none()
    if income is None:
        return None

    balance = (
        await session.execute(
            select(FinancialBalance)
            .where(
                FinancialBalance.ts_code == ts_code,
                FinancialBalance.report_date == income.report_date,
            )
        )
    ).scalar_one_or_none()

    cashflow = (
        await session.execute(
            select(FinancialCashflow)
            .where(
                FinancialCashflow.ts_code == ts_code,
                FinancialCashflow.report_date == income.report_date,
            )
        )
    ).scalar_one_or_none()

    indicator = (
        await session.execute(
            select(FinancialIndicator)
            .where(
                FinancialIndicator.ts_code == ts_code,
                FinancialIndicator.report_date == income.report_date,
            )
        )
    ).scalar_one_or_none()

    return FinancialSummary(
        ts_code=ts_code,
        report_date=income.report_date,
        income=_to_dict(income),
        balance=_to_dict(balance) if balance else {},
        cashflow=_to_dict(cashflow) if cashflow else {},
        indicator=_to_dict(indicator) if indicator else {},
    )


async def get_financial_history(
    ts_code: str,
    session: AsyncSession,
    *,
    limit: int = 20,
) -> list[FinancialIncome]:
    """历史利润表（按报告期倒序）。"""
    rows = (
        await session.execute(
            select(FinancialIncome)
            .where(FinancialIncome.ts_code == ts_code)
            .order_by(desc(FinancialIncome.report_date))
            .limit(limit)
        )
    ).scalars().all()
    return list(rows)


async def get_industry_peers(
    industry: str, session: AsyncSession, *, limit: int = 20
) -> list[Stock]:
    """同行业股票列表（按 industry 字符串匹配）。"""
    rows = (
        await session.execute(
            select(Stock)
            .where(Stock.industry == industry, Stock.is_active == 1)
            .order_by(Stock.ts_code)
            .limit(limit)
        )
    ).scalars().all()
    return list(rows)


__all__ = [
    "FinancialSummary",
    "get_latest_financial_summary",
    "get_financial_history",
    "get_industry_peers",
]
