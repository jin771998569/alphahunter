"""指数基础信息表。"""
from __future__ import annotations

from datetime import date

from sqlalchemy import Date, Index, Integer, String
from sqlalchemy.orm import Mapped, mapped_column

from alphahunter.models import Base


class IndexBasic(Base):
    __tablename__ = "index_basic"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    ts_code: Mapped[str] = mapped_column(String(16), unique=True, nullable=False)
    name: Mapped[str] = mapped_column(String(64), nullable=False)
    market: Mapped[str | None] = mapped_column(String(8), nullable=True)
    publisher: Mapped[str | None] = mapped_column(
        String(32), nullable=True, comment="发布方：中证/申万/国证"
    )
    category: Mapped[str | None] = mapped_column(String(32), nullable=True, comment="指数类别")
    list_date: Mapped[date | None] = mapped_column(Date, nullable=True)
    is_active: Mapped[int] = mapped_column(Integer, default=1)

    __table_args__ = (
        Index("idx_index_market", "market", "is_active"),
        {"comment": "指数基础信息"},
    )

    def __repr__(self) -> str:
        return f"<IndexBasic ts_code={self.ts_code!r} name={self.name!r}>"
