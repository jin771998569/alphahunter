"""Prediction / ModelTraining / IndustrySnapshot 模型。

ARCHITECTURE.md §5.4：
- prediction: 每次推理一条
- model_training: 训练记录
- industry_snapshot: 行业聚合
"""
from __future__ import annotations

from datetime import date, datetime
from typing import Any

from sqlalchemy import (
    JSON,
    BigInteger,
    Date,
    DateTime,
    Float,
    Index,
    Integer,
    SmallInteger,
    String,
)
from sqlalchemy.orm import Mapped, mapped_column
from sqlalchemy.sql import func

from alphahunter.models import Base


class Prediction(Base):
    """预测结果（每次推理一条）。"""

    __tablename__ = "prediction"

    id: Mapped[int] = mapped_column(BigInteger, primary_key=True, autoincrement=True)
    ts_code: Mapped[str] = mapped_column(String(16), nullable=False)
    model_name: Mapped[str] = mapped_column(
        String(64), nullable=False, comment="模型标识，如 rf_v1"
    )
    predict_date: Mapped[date] = mapped_column(Date, nullable=False, comment="预测生成日")
    target_date: Mapped[date] = mapped_column(Date, nullable=False, comment="预测目标日")
    horizon: Mapped[int] = mapped_column(
        SmallInteger, nullable=False, comment="预测周期 1=次日 5=5日 20=20日"
    )
    direction: Mapped[int] = mapped_column(
        SmallInteger, nullable=False, comment="1=涨 0=跌/平"
    )
    prob_up: Mapped[float | None] = mapped_column(Float, nullable=True, comment="上涨概率")
    prob_down: Mapped[float | None] = mapped_column(Float, nullable=True)
    predicted_return: Mapped[float | None] = mapped_column(
        Float, nullable=True, comment="预测涨跌幅"
    )
    confidence: Mapped[float | None] = mapped_column(Float, nullable=True)
    features: Mapped[dict[str, Any] | None] = mapped_column(
        JSON, nullable=True, comment="入参特征快照"
    )
    is_actual_filled: Mapped[int] = mapped_column(
        Integer, default=0, comment="实际值是否已回填"
    )
    actual_return: Mapped[float | None] = mapped_column(
        Float, nullable=True, comment="实际涨跌幅（回填）"
    )
    created_at: Mapped[datetime] = mapped_column(
        DateTime(timezone=False), server_default=func.now()
    )

    __table_args__ = (
        Index("idx_prediction_code_predict", "ts_code", "predict_date"),
        Index("idx_prediction_model_date", "model_name", "predict_date"),
        {"comment": "预测结果"},
    )

    def __repr__(self) -> str:
        return (
            f"<Prediction ts_code={self.ts_code!r} model={self.model_name!r} "
            f"horizon={self.horizon} dir={self.direction}>"
        )


class ModelTraining(Base):
    """模型训练记录。"""

    __tablename__ = "model_training"

    id: Mapped[int] = mapped_column(BigInteger, primary_key=True, autoincrement=True)
    model_name: Mapped[str] = mapped_column(String(64), nullable=False)
    version: Mapped[str] = mapped_column(String(32), nullable=False)
    train_start: Mapped[date | None] = mapped_column(Date, nullable=True)
    train_end: Mapped[date | None] = mapped_column(Date, nullable=True)
    metrics: Mapped[dict[str, Any] | None] = mapped_column(
        JSON, nullable=True, comment="训练指标 {acc, f1, mse, ...}"
    )
    params: Mapped[dict[str, Any] | None] = mapped_column(JSON, nullable=True)
    artifact_path: Mapped[str | None] = mapped_column(
        String(255), nullable=True, comment="模型文件路径"
    )
    status: Mapped[str] = mapped_column(
        String(16), default="training", comment="training/success/failed"
    )
    started_at: Mapped[datetime] = mapped_column(DateTime(timezone=False), nullable=False)
    finished_at: Mapped[datetime | None] = mapped_column(
        DateTime(timezone=False), nullable=True
    )

    __table_args__ = (
        Index("idx_model_training_model", "model_name", "version"),
        {"comment": "模型训练记录"},
    )

    def __repr__(self) -> str:
        return f"<ModelTraining {self.model_name!r} v{self.version!r} {self.status}>"


class IndustrySnapshot(Base):
    """行业聚合快照（每日 / 每周）。"""

    __tablename__ = "industry_snapshot"

    id: Mapped[int] = mapped_column(BigInteger, primary_key=True, autoincrement=True)
    industry_code: Mapped[str] = mapped_column(String(32), nullable=False)
    snapshot_date: Mapped[date] = mapped_column(Date, nullable=False)
    pe_avg: Mapped[float | None] = mapped_column(Float, nullable=True)
    pb_avg: Mapped[float | None] = mapped_column(Float, nullable=True)
    change_pct_1d: Mapped[float | None] = mapped_column(Float, nullable=True)
    change_pct_5d: Mapped[float | None] = mapped_column(Float, nullable=True)
    change_pct_20d: Mapped[float | None] = mapped_column(Float, nullable=True)
    net_inflow: Mapped[float | None] = mapped_column(
        Float, nullable=True, comment="主力净流入"
    )
    top_stocks: Mapped[dict[str, Any] | None] = mapped_column(
        JSON, nullable=True, comment="领涨股 [{ts_code, change_pct}, ...]"
    )

    __table_args__ = (
        Index(
            "uk_industry_snapshot",
            "industry_code",
            "snapshot_date",
            unique=True,
        ),
        {"comment": "行业聚合快照"},
    )
