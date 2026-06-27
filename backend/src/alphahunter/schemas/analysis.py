"""技术分析 API schemas。"""
from __future__ import annotations

from pydantic import BaseModel, ConfigDict, Field


class IndicatorPoint(BaseModel):
    """K 线 + 基础数据（每 bar 一个点）。"""

    ts: str = Field(..., description="trade_date (daily) 或 trade_time (30m) ISO 格式")
    open: float | None = None
    high: float | None = None
    low: float | None = None
    close: float | None = None
    vol: float | None = None


class IndicatorSeriesResp(BaseModel):
    ts_code: str
    freq: str
    points: list[IndicatorPoint]
    indicators: dict[str, list[float | None]] = Field(
        default_factory=dict,
        description="指标序列，key 为指标名（MA5/MA10/.../RSI14 等），value 与 points 同序",
    )


class PatternOut(BaseModel):
    model_config = ConfigDict(extra="forbid")

    name: str
    side: str
    confidence: float
    description: str


class SignalScoreOut(BaseModel):
    ts_code: str
    freq: str
    score: int = Field(..., ge=-100, le=100, description="-100 ~ +100")
    action: str = Field(..., description="strong_buy / buy / hold / sell / strong_sell")
    components: dict[str, int] = Field(
        default_factory=dict,
        description="每个指标对总分的贡献（key=指标名, value=分值）",
    )
    patterns: list[PatternOut] = Field(default_factory=list)
