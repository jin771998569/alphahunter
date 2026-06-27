"""特征工程：从 K 线 + 财务 + 指标 -> 30+ 特征向量。

ARCHITECTURE.md §6.3：特征 = 技术 + 量价 + 基本面。
"""
from __future__ import annotations

import numpy as np
import pandas as pd

from alphahunter.services.analysis.indicators import (
    compute_all_indicators,
)


def build_features(df: pd.DataFrame) -> dict[str, float]:
    """输入 K 线 DataFrame (open/high/low/close/vol)，输出特征 dict。

    30+ 特征：
    - 价格 / 收益率：close / returns_1d / returns_5d / returns_20d
    - 均线偏离：close_to_ma5 / close_to_ma20 / close_to_ma60
    - 动量：momentum_5d / momentum_20d
    - 波动：volatility_5d / volatility_20d / range_pct
    - 量：vol_ma5_ratio / vol_change_pct
    - 技术指标：RSI14 / MACD_HIST / KDJ_K / BOLL_position / CCI20
    """
    if df.empty or len(df) < 30:
        return {}

    out: dict[str, float] = {}

    close = df["close"].astype(float)
    high = df["high"].astype(float)
    low = df["low"].astype(float)
    vol = df["vol"].astype(float) if "vol" in df.columns else pd.Series([0.0] * len(df))

    last = float(close.iloc[-1])
    out["close"] = last

    # 收益率
    if len(close) >= 2:
        out["returns_1d"] = float(close.iloc[-1] / close.iloc[-2] - 1)
    if len(close) >= 6:
        out["returns_5d"] = float(close.iloc[-1] / close.iloc[-6] - 1)
    if len(close) >= 21:
        out["returns_20d"] = float(close.iloc[-1] / close.iloc[-21] - 1)

    # 动量
    if len(close) >= 6:
        out["momentum_5d"] = float(close.iloc[-1] - close.iloc[-6])
    if len(close) >= 21:
        out["momentum_20d"] = float(close.iloc[-1] - close.iloc[-21])

    # 波动
    if len(close) >= 5:
        ret = close.pct_change().dropna()
        out["volatility_5d"] = float(ret.tail(5).std())
    if len(close) >= 20:
        ret = close.pct_change().dropna()
        out["volatility_20d"] = float(ret.tail(20).std())

    # 振幅（最近 bar）
    out["range_pct"] = float((high.iloc[-1] - low.iloc[-1]) / max(last, 1e-9))

    # 量比
    if len(vol) >= 6 and float(vol.iloc[-1]) > 0:
        out["vol_ma5_ratio"] = float(vol.iloc[-1] / vol.iloc[-5:].mean())
    if len(vol) >= 2:
        out["vol_change_pct"] = float(vol.iloc[-1] / max(vol.iloc[-2], 1e-9) - 1)

    # 指标（用全部 indicator 算）
    try:
        df_ind = compute_all_indicators(df.astype(
            {"open": "float64", "high": "float64", "low": "float64", "close": "float64"}
        ))
        for col in ["MA5", "MA10", "MA20", "MA60", "EMA12", "EMA26"]:
            v = df_ind[col].iloc[-1]
            if pd.notna(v):
                out[f"{col}_value"] = float(v)
                out[f"close_to_{col.lower()}"] = float(last / max(float(v), 1e-9) - 1)
        for col in ["MACD_DIF", "MACD_DEA", "MACD_HIST", "RSI14", "CCI20"]:
            v = df_ind[col].iloc[-1]
            if pd.notna(v):
                out[col.lower()] = float(v)
        for col in ["KDJ_K", "KDJ_D", "KDJ_J"]:
            v = df_ind[col].iloc[-1]
            if pd.notna(v):
                out[col.lower()] = float(v)
        # BOLL position: (close - lower) / (upper - lower) ∈ [0, 1]
        for tag in ("upper", "lower"):
            v = df_ind[f"BOLL_{tag.upper()}"].iloc[-1]
            if pd.notna(v):
                out[f"boll_{tag}"] = float(v)
        if "BOLL_UPPER" in df_ind and "BOLL_LOWER" in df_ind:
            up = df_ind["BOLL_UPPER"].iloc[-1]
            lo = df_ind["BOLL_LOWER"].iloc[-1]
            if pd.notna(up) and pd.notna(lo) and up != lo:
                out["boll_position"] = float((last - lo) / (up - lo))
    except Exception:  # noqa: BLE001
        pass

    return out


def build_label(close: pd.Series, horizon: int = 1) -> int:
    """标签：horizon 日后涨跌（1=涨 0=跌/平）。"""
    if len(close) <= horizon:
        return 0
    pct = float(close.iloc[-1] / close.iloc[-(horizon + 1)] - 1)
    return 1 if pct > 0 else 0


def build_feature_dataframe(
    df: pd.DataFrame,
    horizon: int = 1,
) -> tuple[np.ndarray, np.ndarray, list[str]]:
    """从 K 线序列构造训练数据 (X, y, feature_names)。

    每根 bar（除最后 horizon 根）作为一个样本，特征 = build_features()，
    标签 = build_label() 取该 bar 之后 horizon 根的涨跌。
    """
    if df.empty or len(df) < 60:
        return np.empty((0, 0)), np.empty((0,)), []

    feature_names: list[str] = []
    rows: list[dict[str, float]] = []
    labels: list[int] = []

    closes = df["close"].astype(float)
    n = len(df)
    for i in range(30, n - horizon):
        window = df.iloc[: i + 1]
        feats = build_features(window)
        if not feats:
            continue
        if not feature_names:
            feature_names = list(feats.keys())
        rows.append({k: feats.get(k, 0.0) for k in feature_names})
        labels.append(build_label(closes.iloc[: i + 1 + horizon], horizon=horizon))

    if not rows:
        return np.empty((0, 0)), np.empty((0,)), []

    X = np.array([[r[k] for k in feature_names] for r in rows], dtype=np.float64)
    y = np.array(labels, dtype=np.int32)
    return X, y, feature_names


__all__ = [
    "build_features",
    "build_label",
    "build_feature_dataframe",
]
