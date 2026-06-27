"""行情 / K 线 / 指数 / 板块 API schemas。"""
from __future__ import annotations

from datetime import date, datetime
from decimal import Decimal
from typing import Any

from pydantic import BaseModel, ConfigDict, Field


class Quote(BaseModel):
    """实时行情。"""

    model_config = ConfigDict(from_attributes=True)

    ts_code: str
    price: Decimal | None = None
    open: Decimal | None = None
    high: Decimal | None = None
    low: Decimal | None = None
    pre_close: Decimal | None = None
    vol: Decimal | None = None
    amount: Decimal | None = None
    bid1: Decimal | None = None
    ask1: Decimal | None = None
    bid1_vol: int | None = None
    ask1_vol: int | None = None
    snapshot_time: datetime | None = None
    source: str = Field(default="akshare", description="数据来源")


class QuoteList(BaseModel):
    codes: list[str]
    quotes: list[Quote]


class KLinePoint(BaseModel):
    """单条 K 线（不复用 ORM model，因为前端只关心这几个字段）。"""

    model_config = ConfigDict(from_attributes=True)

    ts_code: str
    trade_date: date | None = None
    trade_time: datetime | None = None
    open: Decimal | None = None
    high: Decimal | None = None
    low: Decimal | None = None
    close: Decimal | None = None
    pre_close: Decimal | None = None
    change_pct: Decimal | None = None
    vol: Decimal | None = None
    amount: Decimal | None = None
    turnover_rate: Decimal | None = None


class KLineList(BaseModel):
    ts_code: str
    freq: str
    adj: str
    points: list[KLinePoint]


class IndexInfo(BaseModel):
    """指数信息。"""

    model_config = ConfigDict(from_attributes=True)

    ts_code: str
    name: str
    market: str | None = None
    publisher: str | None = None
    category: str | None = None
    list_date: date | None = None


class IndustryInfo(BaseModel):
    """行业 / 板块。"""

    model_config = ConfigDict(from_attributes=True)

    code: str
    name: str
    level: int
    parent_code: str | None = None


class IndustryList(BaseModel):
    items: list[IndustryInfo]


class IndexList(BaseModel):
    items: list[IndexInfo]


def decimal_to_float(obj: Any) -> Any:
    """递归把 Decimal 转 float，便于 JSON 序列化。"""
    if isinstance(obj, Decimal):
        return float(obj)
    if isinstance(obj, dict):
        return {k: decimal_to_float(v) for k, v in obj.items()}
    if isinstance(obj, list):
        return [decimal_to_float(v) for v in obj]
    return obj
