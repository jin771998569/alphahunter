"""技术指标计算（纯函数，输入 pd.Series 输出 pd.Series）。

ARCHITECTURE.md §6.2 列出的指标：
- MA (simple moving average) / EMA (exponential moving average)
- MACD (Moving Average Convergence Divergence)
- RSI (Relative Strength Index)
- KDJ (随机指标: K / D / J)
- BOLL (布林带: upper / mid / lower)
- CCI (Commodity Channel Index)

实现策略：纯 numpy / pandas，**不依赖** pandas-ta（Python 3.14 wheel 暂未发）。
所有函数接受 pd.Series[float] 输入，返回 pd.Series[float]，便于拼接成 DataFrame。
"""
from __future__ import annotations

import numpy as np
import pandas as pd


def compute_ma(close: pd.Series, period: int = 20) -> pd.Series:
    """简单移动平均。"""
    return close.rolling(window=period, min_periods=period).mean()


def compute_ema(close: pd.Series, period: int = 12) -> pd.Series:
    """指数移动平均。"""
    return close.ewm(span=period, adjust=False).mean()


def compute_macd(
    close: pd.Series,
    fast: int = 12,
    slow: int = 26,
    signal: int = 9,
) -> pd.DataFrame:
    """MACD：DIF / DEA / Hist。

    返回 DataFrame columns=[DIF, DEA, Hist]。
    """
    ema_fast = compute_ema(close, fast)
    ema_slow = compute_ema(close, slow)
    dif = ema_fast - ema_slow
    dea = compute_ema(dif, signal)
    hist = (dif - dea) * 2
    return pd.DataFrame({"DIF": dif, "DEA": dea, "Hist": hist})


def compute_rsi(close: pd.Series, period: int = 14) -> pd.Series:
    """RSI（Relative Strength Index）。

    RSI = 100 - 100 / (1 + avg_gain / avg_loss)
    使用 Wilder 平滑（EMA 风格）。
    """
    delta = close.diff()
    gain = delta.clip(lower=0)
    loss = (-delta).clip(lower=0)
    # Wilder 平滑：相当于 span=period 的 ewm
    avg_gain = gain.ewm(alpha=1 / period, adjust=False).mean()
    avg_loss = loss.ewm(alpha=1 / period, adjust=False).mean()
    rs = avg_gain / avg_loss.replace(0, np.nan)
    rsi = 100 - 100 / (1 + rs)
    # 当 avg_loss = 0 时 rsi 是 NaN（被除零），应返回 100
    rsi = rsi.where(avg_loss > 0, 100.0)
    return rsi.fillna(50.0)


def compute_kdj(
    high: pd.Series,
    low: pd.Series,
    close: pd.Series,
    n: int = 9,
    k_period: int = 3,
    d_period: int = 3,
) -> pd.DataFrame:
    """KDJ 随机指标。

    RSV = (close - low_n) / (high_n - low_n) * 100
    K = SMA(RSV, k_period)
    D = SMA(K, d_period)
    J = 3K - 2D
    """
    low_n = low.rolling(window=n, min_periods=n).min()
    high_n = high.rolling(window=n, min_periods=n).max()
    rsv = (close - low_n) / (high_n - low_n).replace(0, np.nan) * 100
    rsv = rsv.fillna(50.0)
    k = rsv.ewm(alpha=1 / k_period, adjust=False).mean()
    d = k.ewm(alpha=1 / d_period, adjust=False).mean()
    j = 3 * k - 2 * d
    return pd.DataFrame({"K": k, "D": d, "J": j})


def compute_boll(
    close: pd.Series,
    period: int = 20,
    std_dev: float = 2.0,
) -> pd.DataFrame:
    """布林带（Bollinger Bands）。

    mid = MA(close, 20)
    upper = mid + 2 * std
    lower = mid - 2 * std
    """
    mid = compute_ma(close, period)
    std = close.rolling(window=period, min_periods=period).std()
    upper = mid + std_dev * std
    lower = mid - std_dev * std
    return pd.DataFrame({"mid": mid, "upper": upper, "lower": lower})


def compute_cci(
    high: pd.Series,
    low: pd.Series,
    close: pd.Series,
    period: int = 20,
) -> pd.Series:
    """CCI（Commodity Channel Index）。

    TP = (H + L + C) / 3
    CCI = (TP - MA(TP)) / (0.015 * mean deviation)
    """
    tp = (high + low + close) / 3
    ma = tp.rolling(window=period, min_periods=period).mean()
    md = tp.rolling(window=period, min_periods=period).apply(
        lambda x: np.abs(x - x.mean()).mean(), raw=True
    )
    cci = (tp - ma) / (0.015 * md.replace(0, np.nan))
    return cci


def compute_all_indicators(df: pd.DataFrame) -> pd.DataFrame:
    """一次性算全部指标，输出 DataFrame。

    期望 df columns: open / high / low / close / vol（trade_date 是 index 或普通列）。
    返回 df 包含原数据 + MA5/10/20/60 + EMA12/26 + MACD + RSI + KDJ + BOLL + CCI。
    """
    out = df.copy()
    out["MA5"] = compute_ma(out["close"], 5)
    out["MA10"] = compute_ma(out["close"], 10)
    out["MA20"] = compute_ma(out["close"], 20)
    out["MA60"] = compute_ma(out["close"], 60)
    out["EMA12"] = compute_ema(out["close"], 12)
    out["EMA26"] = compute_ema(out["close"], 26)

    macd = compute_macd(out["close"])
    out["MACD_DIF"] = macd["DIF"]
    out["MACD_DEA"] = macd["DEA"]
    out["MACD_HIST"] = macd["Hist"]

    out["RSI14"] = compute_rsi(out["close"], 14)

    kdj = compute_kdj(out["high"], out["low"], out["close"])
    out["KDJ_K"] = kdj["K"]
    out["KDJ_D"] = kdj["D"]
    out["KDJ_J"] = kdj["J"]

    boll = compute_boll(out["close"])
    out["BOLL_UPPER"] = boll["upper"]
    out["BOLL_MID"] = boll["mid"]
    out["BOLL_LOWER"] = boll["lower"]

    out["CCI20"] = compute_cci(out["high"], out["low"], out["close"], 20)
    return out


__all__ = [
    "compute_ma",
    "compute_ema",
    "compute_macd",
    "compute_rsi",
    "compute_kdj",
    "compute_boll",
    "compute_cci",
    "compute_all_indicators",
]
