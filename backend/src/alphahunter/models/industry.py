"""行业分类表（申万二级）。"""
from __future__ import annotations

from sqlalchemy import Index, Integer, SmallInteger, String
from sqlalchemy.orm import Mapped, mapped_column

from alphahunter.models import Base


class Industry(Base):
    __tablename__ = "industry"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    code: Mapped[str] = mapped_column(String(32), unique=True, nullable=False)
    name: Mapped[str] = mapped_column(String(64), nullable=False)
    level: Mapped[int] = mapped_column(
        SmallInteger, nullable=False, comment="1=一级 2=二级 3=三级"
    )
    parent_code: Mapped[str | None] = mapped_column(
        String(32), nullable=True, comment="父级行业"
    )

    __table_args__ = (
        Index("idx_industry_parent", "parent_code"),
        Index("idx_industry_level", "level"),
        {"comment": "行业分类"},
    )

    def __repr__(self) -> str:
        return f"<Industry code={self.code!r} name={self.name!r}>"
