"""回测引擎（事件驱动）。

ARCHITECTURE.md §6.5。

简化版：日频回测，支持双均线 / MACD 策略。
每个交易日（按 K 线顺序）调用 strategy.on_bar(context, bar) -> Signal。
position 维护：买入时扣现金 + 加仓；卖出时加现金 + 减仓。
最终输出：年化收益、最大回撤、夏普、胜率、盈亏比。
"""
from __future__ import annotations

from dataclasses import dataclass, field
from datetime import date
from decimal import Decimal
from enum import StrEnum
from typing import Protocol

import numpy as np
import pandas as pd


class SignalKind(StrEnum):
    """交易信号。"""

    HOLD = "hold"
    BUY = "buy"
    SELL = "sell"


@dataclass(frozen=True)
class Bar:
    ts_code: str
    trade_date: date
    open: Decimal
    high: Decimal
    low: Decimal
    close: Decimal
    vol: Decimal | None = None


@dataclass
class Position:
    shares: int = 0
    avg_cost: Decimal = Decimal("0")
    last_price: Decimal = Decimal("0")

    def market_value(self) -> Decimal:
        return self.last_price * self.shares

    def unrealized_pnl(self) -> Decimal:
        if self.shares == 0:
            return Decimal("0")
        return (self.last_price - self.avg_cost) * self.shares


@dataclass
class Context:
    """策略运行时上下文。"""

    cash: Decimal
    position: Position
    bar: Bar
    history: pd.DataFrame  # 截止当前 bar 的所有历史（含当前）


class Strategy(Protocol):
    name: str

    def on_bar(self, ctx: Context) -> SignalKind: ...


# ---------- 内置策略 ----------


class SmaCrossStrategy:
    """双均线交叉策略：MA5 上穿 MA10 买入，下穿卖出。"""

    name = "sma_cross"

    def __init__(self, fast: int = 5, slow: int = 10) -> None:
        self.fast = fast
        self.slow = slow

    def on_bar(self, ctx: Context) -> SignalKind:
        if len(ctx.history) < self.slow + 1:
            return SignalKind.HOLD
        close = ctx.history["close"].astype(float)
        ma_fast = close.rolling(window=self.fast).mean()
        ma_slow = close.rolling(window=self.slow).mean()
        if pd.isna(ma_fast.iloc[-1]) or pd.isna(ma_slow.iloc[-1]):
            return SignalKind.HOLD
        if pd.isna(ma_fast.iloc[-2]) or pd.isna(ma_slow.iloc[-2]):
            return SignalKind.HOLD
        cur_diff = float(ma_fast.iloc[-1] - ma_slow.iloc[-1])
        prev_diff = float(ma_fast.iloc[-2] - ma_slow.iloc[-2])
        if prev_diff <= 0 < cur_diff:
            return SignalKind.BUY
        if prev_diff >= 0 > cur_diff:
            return SignalKind.SELL
        return SignalKind.HOLD


class BuyHoldStrategy:
    """买入持有基准（永持有）。"""

    name = "buy_hold"

    def on_bar(self, ctx: Context) -> SignalKind:
        if ctx.position.shares == 0:
            return SignalKind.BUY
        return SignalKind.HOLD


# ---------- 回测结果 ----------


@dataclass
class BacktestResult:
    strategy: str
    ts_code: str
    start_date: date
    end_date: date
    initial_cash: Decimal
    final_value: Decimal
    total_return_pct: float
    annualized_return_pct: float
    max_drawdown_pct: float
    sharpe_ratio: float
    n_trades: int
    win_rate: float  # 已平仓交易的胜率
    profit_loss_ratio: float  # 盈亏比（平均盈利 / 平均亏损）
    daily_values: list[float] = field(default_factory=list)


# ---------- 引擎 ----------


class BacktestEngine:
    """事件驱动回测引擎（daily 频）。"""

    def __init__(
        self,
        strategy: Strategy,
        initial_cash: Decimal = Decimal("100000"),
        commission_rate: float = 0.0003,  # 万三
    ) -> None:
        self.strategy = strategy
        self.initial_cash = initial_cash
        self.commission_rate = commission_rate

    def run(self, df: pd.DataFrame, ts_code: str = "TEST") -> BacktestResult:
        """df 必须有 columns: open / high / low / close / vol / trade_date。"""
        if df.empty or len(df) < 30:
            raise ValueError(f"insufficient data: {len(df)} < 30")

        cash = self.initial_cash
        position = Position()
        n_trades = 0
        wins = 0
        losses = 0
        total_win = 0.0
        total_loss = 0.0
        daily_values: list[float] = []

        history = pd.DataFrame()
        for _, row in df.iterrows():
            bar = Bar(
                ts_code=ts_code,
                trade_date=row["trade_date"],
                open=Decimal(str(row["open"])),
                high=Decimal(str(row["high"])),
                low=Decimal(str(row["low"])),
                close=Decimal(str(row["close"])),
                vol=Decimal(str(row.get("vol", 0))),
            )
            history = pd.concat([history, pd.DataFrame([{
                "open": float(bar.open),
                "high": float(bar.high),
                "low": float(bar.low),
                "close": float(bar.close),
            }])], ignore_index=True)
            position.last_price = bar.close
            ctx = Context(cash=cash, position=position, bar=bar, history=history)
            signal = self.strategy.on_bar(ctx)
            if signal == SignalKind.BUY and cash > 0:
                # 全仓买入
                cost = cash * Decimal(1 - self.commission_rate)
                shares = int(cost / bar.close / Decimal(100)) * 100  # 整百股
                if shares > 0:
                    actual_cost = bar.close * shares
                    commission = actual_cost * Decimal(str(self.commission_rate))
                    cash -= actual_cost + commission
                    position.shares = shares
                    position.avg_cost = bar.close
                    n_trades += 1
            elif signal == SignalKind.SELL and position.shares > 0:
                proceeds = position.shares * bar.close
                commission = proceeds * Decimal(str(self.commission_rate))
                pnl = float(proceeds - position.avg_cost * position.shares - commission)
                cash += proceeds - commission
                if pnl > 0:
                    wins += 1
                    total_win += pnl
                else:
                    losses += 1
                    total_loss += abs(pnl)
                position.shares = 0
                position.avg_cost = Decimal("0")
            daily_values.append(float(cash + position.market_value()))

        final_value = cash + position.market_value()
        total_return_pct = float(
            (final_value - self.initial_cash) / self.initial_cash * 100
        )
        n_days = len(daily_values)
        annualized = (
            (float(final_value) / float(self.initial_cash)) ** (252 / max(n_days, 1)) - 1
        ) * 100 if n_days > 0 else 0.0
        max_dd = self._max_drawdown(daily_values)
        sharpe = self._sharpe(daily_values)
        total_trades_closed = wins + losses
        win_rate = wins / total_trades_closed if total_trades_closed > 0 else 0.0
        avg_win = total_win / wins if wins > 0 else 0.0
        avg_loss = total_loss / losses if losses > 0 else 0.0
        pl_ratio = avg_win / avg_loss if avg_loss > 0 else float("inf")

        return BacktestResult(
            strategy=self.strategy.name,
            ts_code=ts_code,
            start_date=df.iloc[0]["trade_date"],
            end_date=df.iloc[-1]["trade_date"],
            initial_cash=self.initial_cash,
            final_value=final_value,
            total_return_pct=float(total_return_pct),
            annualized_return_pct=float(annualized),
            max_drawdown_pct=float(max_dd),
            sharpe_ratio=float(sharpe),
            n_trades=n_trades,
            win_rate=float(win_rate),
            profit_loss_ratio=float(pl_ratio),
            daily_values=daily_values,
        )

    def _max_drawdown(self, values: list[float]) -> float:
        if not values:
            return 0.0
        arr = np.array(values)
        peak = np.maximum.accumulate(arr)
        dd = (arr - peak) / peak
        return float(dd.min() * 100)  # 百分比，最负值

    def _sharpe(self, values: list[float], rf: float = 0.0) -> float:
        if len(values) < 2:
            return 0.0
        rets = np.diff(values) / np.array(values[:-1])
        if np.std(rets) == 0:
            return 0.0
        return float((np.mean(rets) - rf) / np.std(rets) * np.sqrt(252))


__all__ = [
    "Bar",
    "Context",
    "Position",
    "SignalKind",
    "Strategy",
    "SmaCrossStrategy",
    "BuyHoldStrategy",
    "BacktestResult",
    "BacktestEngine",
]
