"""财务 / 基本面表。"""
from __future__ import annotations

from datetime import date
from decimal import Decimal

from sqlalchemy import Date, Integer, Numeric, String, UniqueConstraint
from sqlalchemy.orm import Mapped, mapped_column

from alphahunter.models import Base


class FinancialIncome(Base):
    """利润表（按股票 + 报告期）。"""

    __tablename__ = "financial_income"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    ts_code: Mapped[str] = mapped_column(String(16), nullable=False)
    report_date: Mapped[date] = mapped_column(Date, nullable=False, comment="报告期")
    announce_date: Mapped[date | None] = mapped_column(Date, nullable=True, comment="公告日")
    total_revenue: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    revenue: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    op_cost: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    op_profit: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    total_profit: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    net_profit: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    np_parent: Mapped[Decimal | None] = mapped_column(
        Numeric(20, 4), nullable=True, comment="归母净利润"
    )
    np_parent_yoy: Mapped[Decimal | None] = mapped_column(Numeric(8, 4), nullable=True)
    eps: Mapped[Decimal | None] = mapped_column(Numeric(10, 4), nullable=True)

    __table_args__ = (
        UniqueConstraint("ts_code", "report_date", name="uk_financial_income_code_report"),
        {"comment": "利润表"},
    )


class FinancialBalance(Base):
    """资产负债表。"""

    __tablename__ = "financial_balance"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    ts_code: Mapped[str] = mapped_column(String(16), nullable=False)
    report_date: Mapped[date] = mapped_column(Date, nullable=False)
    total_assets: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    total_liab: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    total_equity: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    equity_parent: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    debt_ratio: Mapped[Decimal | None] = mapped_column(Numeric(8, 4), nullable=True)

    __table_args__ = (
        UniqueConstraint("ts_code", "report_date", name="uk_financial_balance_code_report"),
        {"comment": "资产负债表"},
    )


class FinancialCashflow(Base):
    """现金流量表。"""

    __tablename__ = "financial_cashflow"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    ts_code: Mapped[str] = mapped_column(String(16), nullable=False)
    report_date: Mapped[date] = mapped_column(Date, nullable=False)
    cfo: Mapped[Decimal | None] = mapped_column(
        Numeric(20, 4), nullable=True, comment="经营活动现金流净额"
    )
    cfi: Mapped[Decimal | None] = mapped_column(
        Numeric(20, 4), nullable=True, comment="投资活动现金流净额"
    )
    cff: Mapped[Decimal | None] = mapped_column(
        Numeric(20, 4), nullable=True, comment="筹资活动现金流净额"
    )

    __table_args__ = (
        UniqueConstraint("ts_code", "report_date", name="uk_financial_cashflow_code_report"),
        {"comment": "现金流量表"},
    )


class FinancialIndicator(Base):
    """关键财务指标（汇总）。"""

    __tablename__ = "financial_indicator"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    ts_code: Mapped[str] = mapped_column(String(16), nullable=False)
    report_date: Mapped[date] = mapped_column(Date, nullable=False)
    roe: Mapped[Decimal | None] = mapped_column(Numeric(8, 4), nullable=True)
    roa: Mapped[Decimal | None] = mapped_column(Numeric(8, 4), nullable=True)
    gross_margin: Mapped[Decimal | None] = mapped_column(Numeric(8, 4), nullable=True)
    net_margin: Mapped[Decimal | None] = mapped_column(Numeric(8, 4), nullable=True)
    debt_ratio: Mapped[Decimal | None] = mapped_column(Numeric(8, 4), nullable=True)
    current_ratio: Mapped[Decimal | None] = mapped_column(Numeric(8, 4), nullable=True)
    pe_ttm: Mapped[Decimal | None] = mapped_column(Numeric(10, 4), nullable=True)
    pb: Mapped[Decimal | None] = mapped_column(Numeric(8, 4), nullable=True)
    ps_ttm: Mapped[Decimal | None] = mapped_column(Numeric(10, 4), nullable=True)
    dividend_yield: Mapped[Decimal | None] = mapped_column(Numeric(8, 4), nullable=True)

    __table_args__ = (
        UniqueConstraint("ts_code", "report_date", name="uk_financial_indicator_code_report"),
        {"comment": "关键财务指标"},
    )
