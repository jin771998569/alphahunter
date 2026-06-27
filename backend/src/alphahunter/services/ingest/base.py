"""数据源抽象层（Protocol + 跨数据源共享的 DTO）。

DTO 设计为 dataclass + frozen=True，理由：
- 与 ORM model 解耦（数据源只负责拉数据，ORM 写入在 sync_tasks 层做）
- 容易在 parse 函数里转换（DataFrame -> DTO）
- 容易 mock 测试（纯函数，输入 DataFrame，输出 DTO list）
"""
from __future__ import annotations

from dataclasses import dataclass
from datetime import date
from decimal import Decimal
from typing import Any, Protocol, runtime_checkable


@dataclass(frozen=True)
class StockMeta:
    ts_code: str
    symbol: str
    name: str
    market: str
    industry: str | None = None
    industry_code: str | None = None
    list_date: date | None = None
    is_active: int = 1
    extra: dict[str, Any] | None = None


@dataclass(frozen=True)
class IndexMeta:
    ts_code: str
    name: str
    market: str | None = None
    publisher: str | None = None
    category: str | None = None
    list_date: date | None = None
    is_active: int = 1


@dataclass(frozen=True)
class IndustryMeta:
    code: str
    name: str
    level: int
    parent_code: str | None = None


@dataclass(frozen=True)
class KLinePoint:
    ts_code: str
    trade_date: date
    open: Decimal | None = None
    high: Decimal | None = None
    low: Decimal | None = None
    close: Decimal | None = None
    pre_close: Decimal | None = None
    change_pct: Decimal | None = None
    vol: Decimal | None = None
    amount: Decimal | None = None
    turnover_rate: Decimal | None = None
    adj_factor: Decimal | None = None


@dataclass(frozen=True)
class FinancialIncomeRow:
    ts_code: str
    report_date: date
    announce_date: date | None = None
    total_revenue: Decimal | None = None
    revenue: Decimal | None = None
    op_cost: Decimal | None = None
    op_profit: Decimal | None = None
    total_profit: Decimal | None = None
    net_profit: Decimal | None = None
    np_parent: Decimal | None = None
    np_parent_yoy: Decimal | None = None
    eps: Decimal | None = None


@runtime_checkable
class DataSource(Protocol):
    """统一的数据源接口（akshare / tushare 都实现这个）。"""

    name: str

    async def get_stock_list(self) -> list[StockMeta]: ...
    async def get_index_list(self) -> list[IndexMeta]: ...
    async def get_industry(self) -> list[IndustryMeta]: ...
    async def get_kline_daily(
        self, ts_code: str, start: date, end: date, adj: str = "qfq"
    ) -> list[KLinePoint]: ...
    async def get_financial_income(self, ts_code: str) -> list[FinancialIncomeRow]: ...
