"""SQLAlchemy ORM 模型。

Phase 1 范围（ARCHITECTURE.md §5）：
- 元数据：Stock / Industry / IndexBasic
- K 线：KLineDaily
- 财务：FinancialIncome / FinancialBalance / FinancialCashflow / FinancialIndicator
- 任务日志：JobLog

Phase 2 补：KLine30m / QuoteRealtime（行情 API + WebSocket 推送）。
后续阶段补：prediction / model_training / industry_snapshot（Phase 5/6）、
user / watchlist / portfolio / position（Phase 7）。
"""
from __future__ import annotations

from sqlalchemy.orm import DeclarativeBase


class Base(DeclarativeBase):
    """SQLAlchemy 2.0 声明式基类。所有 ORM 模型继承此类。"""

    pass


from alphahunter.models.financial import (  # noqa: E402, F401
    FinancialBalance,
    FinancialCashflow,
    FinancialIncome,
    FinancialIndicator,
)
from alphahunter.models.forecast import (  # noqa: E402, F401
    IndustrySnapshot,
    ModelTraining,
    Prediction,
)
from alphahunter.models.index_basic import IndexBasic  # noqa: E402, F401
from alphahunter.models.industry import Industry  # noqa: E402, F401
from alphahunter.models.job_log import JobLog  # noqa: E402, F401
from alphahunter.models.kline import KLine30m, KLineDaily, QuoteRealtime  # noqa: E402, F401
from alphahunter.models.stock import Stock  # noqa: E402, F401
from alphahunter.models.user import Portfolio, Position, User, Watchlist  # noqa: E402, F401

__all__ = [
    "Base",
    "Stock",
    "Industry",
    "IndexBasic",
    "KLineDaily",
    "KLine30m",
    "QuoteRealtime",
    "FinancialIncome",
    "FinancialBalance",
    "FinancialCashflow",
    "FinancialIndicator",
    "JobLog",
    "Prediction",
    "ModelTraining",
    "IndustrySnapshot",
    "User",
    "Watchlist",
    "Portfolio",
    "Position",
]
