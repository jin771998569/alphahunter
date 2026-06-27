"""K 线 / 行情表。

- kline_daily: 日 K 线（Phase 1）
- kline_30m: 30 分钟 K 线（Phase 2 短线 / 预测用）
- quote_realtime: 实时行情快照（Phase 2 WebSocket 推送用，保留 1 天）
"""
from __future__ import annotations

from datetime import date, datetime
from decimal import Decimal

from sqlalchemy import Date, DateTime, Index, Integer, Numeric, String, UniqueConstraint
from sqlalchemy.orm import Mapped, mapped_column

from alphahunter.models import Base


class KLineDaily(Base):
    """日 K 线。"""

    __tablename__ = "kline_daily"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    ts_code: Mapped[str] = mapped_column(String(16), nullable=False)
    trade_date: Mapped[date] = mapped_column(Date, nullable=False)
    open: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    high: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    low: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    close: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    pre_close: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    change_pct: Mapped[Decimal | None] = mapped_column(Numeric(8, 4), nullable=True)
    vol: Mapped[Decimal | None] = mapped_column(
        Numeric(20, 4), nullable=True, comment="成交量（手）"
    )
    amount: Mapped[Decimal | None] = mapped_column(
        Numeric(20, 4), nullable=True, comment="成交额（元）"
    )
    turnover_rate: Mapped[Decimal | None] = mapped_column(
        Numeric(8, 4), nullable=True, comment="换手率 %"
    )
    adj_factor: Mapped[Decimal | None] = mapped_column(
        Numeric(12, 6), nullable=True, comment="复权因子"
    )

    __table_args__ = (
        UniqueConstraint("ts_code", "trade_date", name="uk_kline_daily_code_date"),
        Index("idx_kline_daily_date", "trade_date"),
        {"comment": "日 K 线"},
    )

    def __repr__(self) -> str:
        return f"<KLineDaily ts_code={self.ts_code!r} date={self.trade_date}>"


class KLine30m(Base):
    """30 分钟 K 线（短线 / 预测用）。"""

    __tablename__ = "kline_30m"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    ts_code: Mapped[str] = mapped_column(String(16), nullable=False)
    trade_time: Mapped[datetime] = mapped_column(DateTime(timezone=False), nullable=False)
    open: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    high: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    low: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    close: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    vol: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    amount: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)

    __table_args__ = (
        UniqueConstraint("ts_code", "trade_time", name="uk_kline_30m_code_time"),
        Index("idx_kline_30m_time", "trade_time"),
        {"comment": "30 分钟 K 线"},
    )

    def __repr__(self) -> str:
        return f"<KLine30m ts_code={self.ts_code!r} time={self.trade_time}>"


class QuoteRealtime(Base):
    """实时行情快照（保留 1 天，迁回 kline_daily 后可清）。

    数据源：akshare ``stock_zh_a_spot_em()``（交易时段每 3s 一次）。
    字段对照：price=当前价 / open=今开 / high=最高 / low=最低 / pre_close=昨收
    / vol=累计成交量 / amount=累计成交额 / bid1 / ask1 / bid1_vol / ask1_vol
    """

    __tablename__ = "quote_realtime"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    ts_code: Mapped[str] = mapped_column(String(16), nullable=False)
    snapshot_time: Mapped[datetime] = mapped_column(
        DateTime(timezone=False), nullable=False
    )
    price: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    open: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    high: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    low: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    pre_close: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    vol: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    amount: Mapped[Decimal | None] = mapped_column(Numeric(20, 4), nullable=True)
    bid1: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    ask1: Mapped[Decimal | None] = mapped_column(Numeric(12, 4), nullable=True)
    bid1_vol: Mapped[int | None] = mapped_column(Integer, nullable=True)
    ask1_vol: Mapped[int | None] = mapped_column(Integer, nullable=True)

    __table_args__ = (
        Index("idx_quote_realtime_code_time", "ts_code", "snapshot_time"),
        Index("idx_quote_realtime_time", "snapshot_time"),
        {"comment": "实时行情快照（短期保留）"},
    )

    def __repr__(self) -> str:
        return f"<QuoteRealtime ts_code={self.ts_code!r} time={self.snapshot_time}>"
