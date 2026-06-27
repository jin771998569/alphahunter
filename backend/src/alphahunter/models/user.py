"""User / Watchlist / Portfolio / Position 模型。

ARCHITECTURE.md §5.5。
"""
from __future__ import annotations

from datetime import date, datetime
from decimal import Decimal

from sqlalchemy import BigInteger, Date, DateTime, Index, Integer, Numeric, String
from sqlalchemy.orm import Mapped, mapped_column
from sqlalchemy.sql import func

from alphahunter.models import Base

# BigInteger PK 在 SQLite 上需要 with_variant(Integer) 才会走 rowid 别名
# （参考 models/stock.py 的注释）
BigIntPK = Integer().with_variant(BigInteger, "mysql", "postgresql")


class User(Base):
    __tablename__ = "user"

    id: Mapped[int] = mapped_column(BigIntPK, primary_key=True, autoincrement=True)
    username: Mapped[str] = mapped_column(String(32), unique=True, nullable=False)
    email: Mapped[str | None] = mapped_column(String(128), unique=True, nullable=True)
    password_hash: Mapped[str] = mapped_column(String(255), nullable=False)
    is_active: Mapped[int] = mapped_column(Integer, default=1)
    created_at: Mapped[datetime] = mapped_column(
        DateTime(timezone=False), server_default=func.now()
    )

    __table_args__ = ({"comment": "用户"},)

    def __repr__(self) -> str:
        return f"<User {self.username!r}>"


class Watchlist(Base):
    __tablename__ = "watchlist"

    id: Mapped[int] = mapped_column(BigIntPK, primary_key=True, autoincrement=True)
    user_id: Mapped[int] = mapped_column(BigInteger, nullable=False)
    ts_code: Mapped[str] = mapped_column(String(16), nullable=False)
    group_name: Mapped[str] = mapped_column(String(32), default="default")
    sort_order: Mapped[int] = mapped_column(Integer, default=0)
    note: Mapped[str | None] = mapped_column(String(255), nullable=True)
    created_at: Mapped[datetime] = mapped_column(
        DateTime(timezone=False), server_default=func.now()
    )

    __table_args__ = (
        Index("idx_watchlist_user", "user_id"),
        {"comment": "自选股"},
    )

    def __repr__(self) -> str:
        return f"<Watchlist user={self.user_id} ts={self.ts_code}>"


class Portfolio(Base):
    __tablename__ = "portfolio"

    id: Mapped[int] = mapped_column(BigIntPK, primary_key=True, autoincrement=True)
    user_id: Mapped[int] = mapped_column(BigInteger, nullable=False)
    name: Mapped[str] = mapped_column(String(64), nullable=False)
    initial_cash: Mapped[Decimal] = mapped_column(Numeric(20, 4), default=0)
    created_at: Mapped[datetime] = mapped_column(
        DateTime(timezone=False), server_default=func.now()
    )

    __table_args__ = ({"comment": "投资组合"},)

    def __repr__(self) -> str:
        return f"<Portfolio id={self.id} name={self.name!r}>"


class Position(Base):
    __tablename__ = "position"

    id: Mapped[int] = mapped_column(BigIntPK, primary_key=True, autoincrement=True)
    portfolio_id: Mapped[int] = mapped_column(BigInteger, nullable=False)
    ts_code: Mapped[str] = mapped_column(String(16), nullable=False)
    shares: Mapped[int] = mapped_column(Integer, nullable=False)
    avg_cost: Mapped[Decimal] = mapped_column(Numeric(12, 4), nullable=False)
    open_date: Mapped[date | None] = mapped_column(Date, nullable=True)

    __table_args__ = (
        Index("uk_position_port_code", "portfolio_id", "ts_code", unique=True),
        {"comment": "持仓"},
    )

    def __repr__(self) -> str:
        return f"<Position port={self.portfolio_id} ts={self.ts_code} shares={self.shares}>"
