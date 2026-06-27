"""调度任务执行日志。"""
from __future__ import annotations

from datetime import datetime

from sqlalchemy import DateTime, Index, Integer, String, Text
from sqlalchemy.orm import Mapped, mapped_column

from alphahunter.models import Base


class JobLog(Base):
    """APScheduler 任务执行记录。"""

    __tablename__ = "job_log"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    job_name: Mapped[str] = mapped_column(String(64), nullable=False)
    status: Mapped[str] = mapped_column(
        String(16), nullable=False, comment="running/success/failed"
    )
    started_at: Mapped[datetime] = mapped_column(DateTime(timezone=False), nullable=False)
    finished_at: Mapped[datetime | None] = mapped_column(
        DateTime(timezone=False), nullable=True
    )
    records_affected: Mapped[int] = mapped_column(Integer, default=0)
    error_message: Mapped[str | None] = mapped_column(Text, nullable=True)

    __table_args__ = (
        Index("idx_job_log_job_time", "job_name", "started_at"),
        {"comment": "调度任务日志"},
    )

    def __repr__(self) -> str:
        return f"<JobLog id={self.id} job={self.job_name!r} status={self.status!r}>"
