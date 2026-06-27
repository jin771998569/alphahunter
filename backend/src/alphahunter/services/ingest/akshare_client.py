"""akshare 数据源封装。

akshare 是爬虫聚合源（GitHub: akshare/akshare），特点：
- 接口稳定但偶发挂掉（站点变更 / 限流）
- 返回 pandas DataFrame
- 单只股票财务拉取慢（每只 ~3-10s）
- 需要主动加限流 + 重试

本模块：
- 实现 DataSource 协议
- 所有 akshare 调用放 run_in_executor（akshare 是同步阻塞）
- 限流（默认 0.5s）+ 指数退避重试（3 次）
- 解析函数纯函数化，输入 DataFrame 输出 DTO list（便于单测）
"""
from __future__ import annotations

import asyncio
import inspect
import random
from collections.abc import Callable
from datetime import date, datetime
from decimal import Decimal, InvalidOperation
from typing import Any, TypeVar

import pandas as pd
from loguru import logger

from alphahunter.services.ingest.base import (
    FinancialIncomeRow,
    IndexMeta,
    IndustryMeta,
    KLinePoint,
    StockMeta,
)

T = TypeVar("T")


# ---------- 限流 + 重试工具 ----------

class RateLimiter:
    """简单的最小间隔限流器。"""

    def __init__(self, min_interval: float = 0.5) -> None:
        self._min_interval = min_interval
        self._last_call = 0.0

    async def wait(self) -> None:
        now = asyncio.get_event_loop().time()
        gap = now - self._last_call
        if gap < self._min_interval:
            await asyncio.sleep(self._min_interval - gap)
        self._last_call = asyncio.get_event_loop().time()


async def with_retry(
    fn: Callable[[], Any],
    *,
    retries: int = 3,
    base_delay: float = 1.0,
    max_delay: float = 30.0,
    on_exception: Callable[[Exception], None] | None = None,
) -> Any:
    """指数退避重试。自动检测 sync / async 函数。

    delay = base_delay * 2^attempt + jitter
    """
    is_coro = inspect.iscoroutinefunction(fn)
    last_exc: Exception | None = None
    for attempt in range(retries + 1):
        try:
            if is_coro:
                return await fn()
            return fn()
        except Exception as e:  # noqa: BLE001
            last_exc = e
            if on_exception:
                on_exception(e)
            if attempt >= retries:
                break
            delay = min(base_delay * (2**attempt), max_delay)
            delay += random.uniform(0, 0.5)
            logger.warning(
                "retry attempt={} delay={:.1f}s err={}", attempt + 1, delay, e
            )
            await asyncio.sleep(delay)
    assert last_exc is not None
    raise last_exc


# ---------- 6 位代码 → ts_code 映射 ----------

# akshare 返回 6 位数字代码，tushare 风格是 XXXXXX.SH/SZ/BJ
_PREFIX_TO_MARKET: tuple[tuple[str, str], ...] = (
    ("60", "SH"),
    ("68", "SH"),  # 科创板
    ("90", "SH"),  # B 股
    ("00", "SZ"),
    ("30", "SZ"),  # 创业板
    ("20", "SZ"),  # B 股
    ("43", "BJ"),  # 北交所
    ("83", "BJ"),
    ("87", "BJ"),
    ("92", "BJ"),
)


def ts_code_from_symbol(symbol: str) -> str | None:
    """从 akshare 6 位代码生成 tushare 风格 ts_code。"""
    if not symbol or len(symbol) != 6 or not symbol.isdigit():
        return None
    for prefix, market in _PREFIX_TO_MARKET:
        if symbol.startswith(prefix):
            return f"{symbol}.{market}"
    return f"{symbol}.SH"  # fallback（极少触发）


# ---------- 解析函数（纯函数，输入 DataFrame 输出 DTO list） ----------

def parse_stock_list(df: pd.DataFrame) -> list[StockMeta]:
    """解析 akshare.stock_info_a_code_name() 返回的 DataFrame。

    akshare 该函数返回两列：code / name（无 market 字段）。
    """
    if df is None or df.empty:
        return []
    out: list[StockMeta] = []
    for _, row in df.iterrows():
        try:
            code = str(row.get("code", "")).strip()
            name = str(row.get("name", "")).strip()
            if not code or not name:
                continue
            ts_code = ts_code_from_symbol(code)
            if ts_code is None:
                continue
            market = ts_code.split(".")[-1]
            out.append(
                StockMeta(
                    ts_code=ts_code,
                    symbol=code,
                    name=name,
                    industry=None,
                    industry_code=None,
                    market=market,
                    is_active=1,
                )
            )
        except Exception as e:  # noqa: BLE001
            logger.warning("parse_stock_list skip row: {}", e)
    return out


def parse_index_list(df: pd.DataFrame) -> list[IndexMeta]:
    """解析 akshare.index_stock_info() 或 stock_board_industry_index_em() 类接口。

    期望字段：code / name（也可能叫 index_code / display_name）
    """
    if df is None or df.empty:
        return []
    out: list[IndexMeta] = []
    for _, row in df.iterrows():
        try:
            code = str(row.get("code", row.get("index_code", ""))).strip()
            name = str(row.get("name", row.get("display_name", ""))).strip()
            if not code or not name:
                continue
            market = str(row.get("market", "")).strip() or None
            publisher = str(row.get("publisher", "")).strip() or None
            category = str(row.get("category", "")).strip() or None
            out.append(
                IndexMeta(
                    ts_code=code,
                    name=name,
                    market=market,
                    publisher=publisher,
                    category=category,
                    is_active=1,
                )
            )
        except Exception as e:  # noqa: BLE001
            logger.warning("parse_index_list skip row: {}", e)
    return out


def parse_industry(df: pd.DataFrame) -> list[IndustryMeta]:
    """解析 akshare.stock_board_industry_name_em() 返回的 DataFrame。

    期望字段：板块名称 / 板块代码（实际列名可能是「板块名称」+「板块代码」中文）
    """
    if df is None or df.empty:
        return []
    out: list[IndustryMeta] = []
    for _, row in df.iterrows():
        try:
            name = str(
                row.get("板块名称", row.get("name", ""))
            ).strip()
            code = str(
                row.get("板块代码", row.get("code", ""))
            ).strip()
            if not name or not code:
                continue
            out.append(
                IndustryMeta(code=code, name=name, level=2, parent_code=None)
            )
        except Exception as e:  # noqa: BLE001
            logger.warning("parse_industry skip row: {}", e)
    return out


def _to_decimal(v: Any) -> Decimal | None:
    """安全转 Decimal，None / NaN / 不可解析值统一返回 None。"""
    if v is None:
        return None
    if isinstance(v, float) and pd.isna(v):
        return None
    if isinstance(v, str) and v.strip() in {"", "--", "-", "nan", "None"}:
        return None
    try:
        return Decimal(str(v))
    except (InvalidOperation, ValueError):
        return None


def _to_date(v: Any) -> date | None:
    if v is None or (isinstance(v, float) and pd.isna(v)):
        return None
    if isinstance(v, date) and not isinstance(v, datetime):
        return v
    if isinstance(v, datetime):
        return v.date()
    try:
        return pd.to_datetime(v).date()
    except Exception:  # noqa: BLE001
        return None


def parse_kline_daily(
    df: pd.DataFrame, *, ts_code: str
) -> list[KLinePoint]:
    """解析 akshare.stock_zh_a_hist() 返回的 DataFrame。

    akshare 该接口返回列：日期 / 开盘 / 收盘 / 最高 / 最低 / 成交量 / 成交额 / 振幅 / 涨跌幅 / 涨跌额 / 换手率
    """
    if df is None or df.empty:
        return []
    out: list[KLinePoint] = []
    for _, row in df.iterrows():
        try:
            trade_date = _to_date(row.get("日期"))
            if trade_date is None:
                continue
            out.append(
                KLinePoint(
                    ts_code=ts_code,
                    trade_date=trade_date,
                    open=_to_decimal(row.get("开盘")),
                    high=_to_decimal(row.get("最高")),
                    low=_to_decimal(row.get("最低")),
                    close=_to_decimal(row.get("收盘")),
                    pre_close=None,  # akshare 不直接给，由 close / (1 + 涨跌幅) 反推
                    change_pct=_to_decimal(row.get("涨跌幅")),
                    vol=_to_decimal(row.get("成交量")),
                    amount=_to_decimal(row.get("成交额")),
                    turnover_rate=_to_decimal(row.get("换手率")),
                )
            )
        except Exception as e:  # noqa: BLE001
            logger.warning("parse_kline_daily skip row: {}", e)
    return out


def parse_financial_income(
    df: pd.DataFrame, *, ts_code: str
) -> list[FinancialIncomeRow]:
    """解析 akshare 利润表 DataFrame（东财源 stock_profit_sheet_by_report_em）。

    期望列（中文）：REPORT_DATE / TOTAL_OPERATE_INCOME / OPERATE_INCOME / ...
    不同接口列名差异大，用模糊匹配 + 容错。
    """
    if df is None or df.empty:
        return []
    out: list[FinancialIncomeRow] = []
    for _, row in df.iterrows():
        try:
            report_date = _to_date(row.get("REPORT_DATE", row.get("报告日期")))
            if report_date is None:
                continue
            out.append(
                FinancialIncomeRow(
                    ts_code=ts_code,
                    report_date=report_date,
                    announce_date=_to_date(row.get("ANNOUNCE_DATE", row.get("公告日期"))),
                    total_revenue=_to_decimal(row.get("TOTAL_OPERATE_INCOME", row.get("营业总收入"))),
                    revenue=_to_decimal(row.get("OPERATE_INCOME", row.get("营业收入"))),
                    op_cost=_to_decimal(row.get("OPERATE_COST", row.get("营业成本"))),
                    op_profit=_to_decimal(row.get("OPERATE_PROFIT", row.get("营业利润"))),
                    total_profit=_to_decimal(row.get("TOTAL_PROFIT", row.get("利润总额"))),
                    net_profit=_to_decimal(row.get("NETPROFIT", row.get("净利润"))),
                    np_parent=_to_decimal(row.get("PARENT_NETPROFIT", row.get("归母净利润"))),
                    np_parent_yoy=_to_decimal(row.get("YSTZ", row.get("净利润同比"))),
                    eps=_to_decimal(row.get("BASIC_EPS", row.get("基本每股收益"))),
                )
            )
        except Exception as e:  # noqa: BLE001
            logger.warning("parse_financial_income skip row: {}", e)
    return out


# ---------- AkshareSource 主类 ----------

class AkshareSource:
    """akshare 数据源（实现 DataSource 协议）。"""

    name = "akshare"

    def __init__(self, rate_limit: float = 0.5, retries: int = 3) -> None:
        self._limiter = RateLimiter(min_interval=rate_limit)
        self._retries = retries

    async def _call_ak(self, func_name: str, /, **kwargs: Any) -> Any:
        """akshare 是同步阻塞，放到默认 executor。重试在 async 层（带 async sleep）。"""
        import akshare as ak  # 延迟 import：测试时不需要真的 akshare

        async def _do() -> Any:
            await self._limiter.wait()
            loop = asyncio.get_running_loop()
            return await loop.run_in_executor(
                None, lambda: getattr(ak, func_name)(**kwargs)
            )

        return await with_retry(_do, retries=self._retries)

    async def get_stock_list(self) -> list[StockMeta]:
        df = await self._call_ak("stock_info_a_code_name")
        return parse_stock_list(df)

    async def get_index_list(self) -> list[IndexMeta]:
        # akshare 没有统一的"指数列表"接口；先用沪深主要指数
        df = await self._call_ak("index_stock_info")
        return parse_index_list(df)

    async def get_industry(self) -> list[IndustryMeta]:
        df = await self._call_ak("stock_board_industry_name_em")
        return parse_industry(df)

    async def get_kline_daily(
        self, ts_code: str, start: date, end: date, adj: str = "qfq"
    ) -> list[KLinePoint]:
        symbol = ts_code.split(".")[0]
        period = "daily"
        start_str = start.strftime("%Y%m%d")
        end_str = end.strftime("%Y%m%d")
        df = await self._call_ak(
            "stock_zh_a_hist",
            symbol=symbol,
            period=period,
            start_date=start_str,
            end_date=end_str,
            adjust=adj,
        )
        return parse_kline_daily(df, ts_code=ts_code)

    async def get_financial_income(self, ts_code: str) -> list[FinancialIncomeRow]:
        symbol = ts_code.split(".")[0]
        df = await self._call_ak(
            "stock_profit_sheet_by_report_em", stock=symbol
        )
        return parse_financial_income(df, ts_code=ts_code)
