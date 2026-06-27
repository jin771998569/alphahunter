"""形态识别 + 综合信号评分（ARCHITECTURE.md §6.2）。

形态识别：
- 金叉：MA5 上穿 MA10（短期均线上穿长期均线）
- 死叉：MA5 下穿 MA10
- 头肩顶 / 头肩底：复杂形态，简化用 RSI 极值 + 趋势判定
- 双底 / 双顶：最近 N 日低点 / 高点重复出现

综合信号评分（-100 ~ +100）：
- MACD 金叉: +20 / 死叉: -20
- KDJ 超卖（<20）: +15 / 超买（>80）: -15
- RSI 超卖（<30）: +15 / 超买（>70）: -15
- BOLL 突破上轨: +10 / 跌破下轨: -10
- MA 排列多头（MA5>MA10>MA20）: +20 / 空头: -20
- 合计后 clip 到 [-100, 100]
"""
from __future__ import annotations

from dataclasses import dataclass, field

import numpy as np
import pandas as pd


@dataclass(frozen=True)
class Pattern:
    """形态识别结果。"""

    name: str  # 'golden_cross' / 'death_cross' / 'double_bottom' / ...
    side: str  # 'bull' / 'bear' / 'neutral'
    confidence: float  # 0 ~ 1
    description: str


def detect_ma_cross(ma_fast: pd.Series, ma_slow: pd.Series) -> Pattern | None:
    """MA 金叉 / 死叉（最近一个 bar）。"""
    if len(ma_fast) < 2 or len(ma_slow) < 2:
        return None
    prev_diff = ma_fast.iloc[-2] - ma_slow.iloc[-2]
    cur_diff = ma_fast.iloc[-1] - ma_slow.iloc[-1]
    if prev_diff <= 0 < cur_diff:
        return Pattern(
            name="golden_cross",
            side="bull",
            confidence=0.7,
            description="MA 快线上穿慢线（金叉）",
        )
    if prev_diff >= 0 > cur_diff:
        return Pattern(
            name="death_cross",
            side="bear",
            confidence=0.7,
            description="MA 快线下穿慢线（死叉）",
        )
    return None


def detect_double_bottom(low: pd.Series, window: int = 20, tolerance: float = 0.03) -> Pattern | None:
    """双底：最近 window 根 bar 内出现两个近似低点（差 < tolerance）。"""
    if len(low) < window:
        return None
    recent = low.iloc[-window:]
    idx_min = recent.idxmin()
    # 取 idx_min 之前最低点
    pre = recent.loc[:idx_min]
    if pre.empty:
        return None
    idx_min2 = pre.idxmin()
    val1 = recent.loc[idx_min]
    val2 = pre.loc[idx_min2]
    if val1 == 0:
        return None
    if abs(val1 - val2) / val1 < tolerance:
        return Pattern(
            name="double_bottom",
            side="bull",
            confidence=0.5,
            description="近期出现双底形态",
        )
    return None


def detect_double_top(high: pd.Series, window: int = 20, tolerance: float = 0.03) -> Pattern | None:
    """双顶：与双底对称。"""
    if len(high) < window:
        return None
    recent = high.iloc[-window:]
    idx_max = recent.idxmax()
    pre = recent.loc[:idx_max]
    if pre.empty:
        return None
    idx_max2 = pre.idxmax()
    val1 = recent.loc[idx_max]
    val2 = pre.loc[idx_max2]
    if val2 == 0:
        return None
    if abs(val1 - val2) / val2 < tolerance:
        return Pattern(
            name="double_top",
            side="bear",
            confidence=0.5,
            description="近期出现双顶形态",
        )
    return None


def detect_all_patterns(df: pd.DataFrame) -> list[Pattern]:
    """一次性跑全部形态识别。

    df 期望 columns: open / high / low / close / MA5 / MA10 / MA20。
    """
    patterns: list[Pattern] = []
    if {"MA5", "MA10"}.issubset(df.columns):
        p = detect_ma_cross(df["MA5"], df["MA10"])
        if p is not None:
            patterns.append(p)
    if {"low"}.issubset(df.columns):
        p = detect_double_bottom(df["low"])
        if p is not None:
            patterns.append(p)
    if {"high"}.issubset(df.columns):
        p = detect_double_top(df["high"])
        if p is not None:
            patterns.append(p)
    return patterns


# ---------- 综合信号评分 ----------


@dataclass(frozen=True)
class SignalScore:
    """综合信号评分。"""

    score: int  # -100 ~ +100
    components: dict[str, int] = field(default_factory=dict)
    action: str = "hold"  # 'strong_buy' / 'buy' / 'hold' / 'sell' / 'strong_sell'

    def __post_init__(self) -> None:
        if self.score >= 60:
            object.__setattr__(self, "action", "strong_buy")
        elif self.score >= 10:
            object.__setattr__(self, "action", "buy")
        elif self.score > -10:
            object.__setattr__(self, "action", "hold")
        elif self.score > -60:
            object.__setattr__(self, "action", "sell")
        else:
            object.__setattr__(self, "action", "strong_sell")


def score_signal(df: pd.DataFrame) -> SignalScore:
    """综合评分：基于最近一个 bar 的指标值。

    df 期望至少包含 MA5/MA10/MA20 / MACD_DIF/MACD_DEA / RSI14 / KDJ_K/KDJ_D /
    BOLL_UPPER/BOLL_LOWER / close / low。
    """
    if df.empty:
        return SignalScore(score=0, action="hold")
    last = df.iloc[-1]
    score = 0
    components: dict[str, int] = {}

    # MACD 金叉 / 死叉
    if "MACD_DIF" in df.columns and "MACD_DEA" in df.columns and len(df) >= 2:
        prev = df.iloc[-2]
        if (
            prev["MACD_DIF"] <= prev["MACD_DEA"]
            and last["MACD_DIF"] > last["MACD_DEA"]
        ):
            score += 20
            components["macd_golden_cross"] = 20
        elif (
            prev["MACD_DIF"] >= prev["MACD_DEA"]
            and last["MACD_DIF"] < last["MACD_DEA"]
        ):
            score -= 20
            components["macd_death_cross"] = -20

    # KDJ
    if "KDJ_K" in df.columns and "KDJ_D" in df.columns and len(df) >= 2:
        prev = df.iloc[-2]
        # K 上穿 D：金叉
        if prev["KDJ_K"] <= prev["KDJ_D"] and last["KDJ_K"] > last["KDJ_D"]:
            score += 10
            components["kdj_golden_cross"] = 10
        elif prev["KDJ_K"] >= prev["KDJ_D"] and last["KDJ_K"] < last["KDJ_D"]:
            score -= 10
            components["kdj_death_cross"] = -10
        # J 极值
        if "KDJ_J" in df.columns and last["KDJ_J"] < 0:
            score += 15
            components["kdj_j_oversold"] = 15
        elif "KDJ_J" in df.columns and last["KDJ_J"] > 100:
            score -= 15
            components["kdj_j_overbought"] = -15

    # RSI
    if "RSI14" in df.columns:
        rsi = float(last["RSI14"])
        if rsi < 30:
            score += 15
            components["rsi_oversold"] = 15
        elif rsi > 70:
            score -= 15
            components["rsi_overbought"] = -15

    # BOLL 突破
    if {"BOLL_UPPER", "BOLL_LOWER", "close"}.issubset(df.columns):
        if pd.notna(last["BOLL_UPPER"]) and float(last["close"]) > float(last["BOLL_UPPER"]):
            score += 10
            components["boll_break_upper"] = 10
        elif pd.notna(last["BOLL_LOWER"]) and float(last["close"]) < float(last["BOLL_LOWER"]):
            score -= 10
            components["boll_break_lower"] = -10

    # MA 排列
    if {"MA5", "MA10", "MA20"}.issubset(df.columns):
        ma5, ma10, ma20 = last["MA5"], last["MA10"], last["MA20"]
        if pd.notna(ma5) and pd.notna(ma10) and pd.notna(ma20):
            if ma5 > ma10 > ma20:
                score += 20
                components["ma_bull_alignment"] = 20
            elif ma5 < ma10 < ma20:
                score -= 20
                components["ma_bear_alignment"] = -20

    score = int(np.clip(score, -100, 100))
    return SignalScore(score=score, components=components)


__all__ = [
    "Pattern",
    "SignalScore",
    "detect_ma_cross",
    "detect_double_bottom",
    "detect_double_top",
    "detect_all_patterns",
    "score_signal",
]
