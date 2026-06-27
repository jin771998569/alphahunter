"""股票元数据表。

Phase 1 范围：metadata only。Phase 2 起加 K 线 / 实时行情。
PK 用 ``Integer`` 而非 BigInteger：
- MySQL/PostgreSQL: ``INT`` 4 字节，21 亿自增上限，Phase 1 数据量足够
- SQLite: 渲染为 ``INTEGER PRIMARY KEY``，走 rowid 别名机制，INSERT...RETURNING 才能拿到自增 id
未来真要 8 字节自增：手写 alembic migration 改 ``sa.BigInteger()``，model 同步切。
"""
from __future__ import annotations

from datetime import date, datetime
from typing import Any

from sqlalchemy import JSON, Date, DateTime, Index, Integer, String
from sqlalchemy.orm import Mapped, mapped_column
from sqlalchemy.sql import func

from alphahunter.models import Base


class Stock(Base):
    """股票基础信息。"""

    __tablename__ = "stock"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    ts_code: Mapped[str] = mapped_column(
        String(16), unique=True, nullable=False, comment="Tushare 代码，如 600519.SH"
    )
    symbol: Mapped[str] = mapped_column(String(8), nullable=False, comment="数字代码")
    name: Mapped[str] = mapped_column(String(64), nullable=False, comment="股票名称")
    industry: Mapped[str | None] = mapped_column(String(64), nullable=True, comment="所属行业（申万/中信）")
    industry_code: Mapped[str | None] = mapped_column(String(32), nullable=True, comment="行业代码")
    market: Mapped[str] = mapped_column(
        String(8), nullable=False, comment="市场: SH/SZ/BJ/HK/US"
    )
    list_date: Mapped[date | None] = mapped_column(Date, nullable=True, comment="上市日期")
    delist_date: Mapped[date | None] = mapped_column(Date, nullable=True, comment="退市日期")
    is_active: Mapped[int] = mapped_column(Integer, default=1, comment="是否在市")
    extra: Mapped[dict[str, Any] | None] = mapped_column(
        JSON, nullable=True, comment="akshare 扩展字段"
    )
    created_at: Mapped[datetime] = mapped_column(
        DateTime(timezone=False), server_default=func.now()
    )
    updated_at: Mapped[datetime] = mapped_column(
        DateTime(timezone=False), server_default=func.now(), onupdate=func.now()
    )

    __table_args__ = (
        Index("idx_stock_industry", "industry_code"),
        Index("idx_stock_market", "market", "is_active"),
        {"comment": "股票元数据"},
    )

    def __repr__(self) -> str:
        return f"<Stock ts_code={self.ts_code!r} name={self.name!r}>"
