"""tushare pro 数据源封装。

tushare 特点（vs akshare）：
- token 鉴权（无 token 立即报错）
- 接口稳定，列名统一 snake_case
- 限流按积分等级（200/min ~ 10000/min）
- 同步 SDK，调用放 run_in_executor
- 需要积分才解锁高阶接口（基础 stock_basic / daily / income 不需要太高积分）

tushare 列名（主要接口）：
- pro.stock_basic: ts_code / symbol / name / industry / market / list_date / ...
- pro.index_basic: ts_code / name / market / publisher / category / list_date
- pro.stock_company: 行业代码（com_name / office / ...）
- pro.daily: ts_code / trade_date / open / high / low / close / pre_close / change / pct_chg / vol / amount
- pro.income: ts_code / ann_date / end_date / revenue / operate_cost / n_income / n_income_attr_p / ...
- pro.index_classify: 申万行业分类
"""
from __future__ import annotations

import asyncio
from datetime import date
from typing import Any

import pandas as pd
from loguru import logger

from alphahunter.config import settings
from alphahunter.services.ingest.akshare_client import (
    RateLimiter,
    _to_date,
    _to_decimal,
    with_retry,
)
from alphahunter.services.ingest.base import (
    FinancialIncomeRow,
    IndexMeta,
    IndustryMeta,
    KLinePoint,
    StockMeta,
)

# ---------- 解析函数 ----------

def parse_tushare_stock_basic(df: pd.DataFrame) -> list[StockMeta]:
    """解析 pro.stock_basic(list_status='L')。"""
    if df is None or df.empty:
        return []
    out: list[StockMeta] = []
    for _, row in df.iterrows():
        try:
            ts_code = str(row.get("ts_code", "")).strip()
            if not ts_code:
                continue
            out.append(
                StockMeta(
                    ts_code=ts_code,
                    symbol=str(row.get("symbol", "")).strip(),
                    name=str(row.get("name", "")).strip(),
                    industry=str(row.get("industry", "")).strip() or None,
                    industry_code=None,  # tushare 不直接给，靠 industry 字符串匹配
                    market=ts_code.split(".")[-1] if "." in ts_code else "SH",
                    list_date=_to_date(row.get("list_date")),
                    is_active=1,
                )
            )
        except Exception as e:  # noqa: BLE001
            logger.warning("parse_tushare_stock_basic skip row: {}", e)
    return out


def parse_tushare_index_basic(df: pd.DataFrame) -> list[IndexMeta]:
    """解析 pro.index_basic()。"""
    if df is None or df.empty:
        return []
    out: list[IndexMeta] = []
    for _, row in df.iterrows():
        try:
            ts_code = str(row.get("ts_code", "")).strip()
            name = str(row.get("name", "")).strip()
            if not ts_code or not name:
                continue
            market = row.get("market")
            publisher = row.get("publisher")
            category = row.get("category")
            out.append(
                IndexMeta(
                    ts_code=ts_code,
                    name=name,
                    market=str(market).strip() if market else None,
                    publisher=str(publisher).strip() if publisher else None,
                    category=str(category).strip() if category else None,
                    list_date=_to_date(row.get("list_date")),
                    is_active=1,
                )
            )
        except Exception as e:  # noqa: BLE001
            logger.warning("parse_tushare_index_basic skip row: {}", e)
    return out


def parse_tushare_industry(df: pd.DataFrame) -> list[IndustryMeta]:
    """解析 pro.index_classify()（申万行业分类）。"""
    if df is None or df.empty:
        return []
    out: list[IndustryMeta] = []
    for _, row in df.iterrows():
        try:
            code = str(row.get("index_code", row.get("industry_code", ""))).strip()
            name = str(row.get("industry_name", row.get("name", ""))).strip()
            level_raw = row.get("level")
            parent = row.get("parent_code")
            try:
                level = int(level_raw) if level_raw is not None else 2
            except (TypeError, ValueError):
                level = 2
            if not code or not name:
                continue
            out.append(
                IndustryMeta(
                    code=code,
                    name=name,
                    level=level,
                    parent_code=str(parent).strip() if parent else None,
                )
            )
        except Exception as e:  # noqa: BLE001
            logger.warning("parse_tushare_industry skip row: {}", e)
    return out


def parse_tushare_daily(df: pd.DataFrame, *, ts_code: str) -> list[KLinePoint]:
    """解析 pro.daily()。

    tushare 列：ts_code / trade_date / open / high / low / close / pre_close /
              change / pct_chg / vol / amount
    """
    if df is None or df.empty:
        return []
    out: list[KLinePoint] = []
    for _, row in df.iterrows():
        try:
            trade_date = _to_date(row.get("trade_date"))
            if trade_date is None:
                continue
            out.append(
                KLinePoint(
                    ts_code=ts_code,
                    trade_date=trade_date,
                    open=_to_decimal(row.get("open")),
                    high=_to_decimal(row.get("high")),
                    low=_to_decimal(row.get("low")),
                    close=_to_decimal(row.get("close")),
                    pre_close=_to_decimal(row.get("pre_close")),
                    change_pct=_to_decimal(row.get("pct_chg")),
                    vol=_to_decimal(row.get("vol")),
                    amount=_to_decimal(row.get("amount")),
                    turnover_rate=None,  # tushare daily 不直接给换手率
                )
            )
        except Exception as e:  # noqa: BLE001
            logger.warning("parse_tushare_daily skip row: {}", e)
    return out


def parse_tushare_income(df: pd.DataFrame, *, ts_code: str) -> list[FinancialIncomeRow]:
    """解析 pro.income()。

    tushare 列：ts_code / ann_date / f_ann_date / end_date / report_type /
              total_revenue / revenue / oper_cost / oper_profit / total_profit /
              n_income / n_income_attr_p / ystz / basic_eps
    """
    if df is None or df.empty:
        return []
    out: list[FinancialIncomeRow] = []
    for _, row in df.iterrows():
        try:
            report_date = _to_date(row.get("end_date"))
            if report_date is None:
                continue
            out.append(
                FinancialIncomeRow(
                    ts_code=ts_code,
                    report_date=report_date,
                    announce_date=_to_date(row.get("ann_date")),
                    total_revenue=_to_decimal(row.get("total_revenue")),
                    revenue=_to_decimal(row.get("revenue")),
                    op_cost=_to_decimal(row.get("oper_cost")),
                    op_profit=_to_decimal(row.get("oper_profit")),
                    total_profit=_to_decimal(row.get("total_profit")),
                    net_profit=_to_decimal(row.get("n_income")),
                    np_parent=_to_decimal(row.get("n_income_attr_p")),
                    np_parent_yoy=_to_decimal(row.get("ystz")),
                    eps=_to_decimal(row.get("basic_eps")),
                )
            )
        except Exception as e:  # noqa: BLE001
            logger.warning("parse_tushare_income skip row: {}", e)
    return out


# ---------- TushareSource 主类 ----------

class TushareSource:
    """tushare pro 数据源（实现 DataSource 协议）。

    配置：通过 ALPHAHUNTER_TUSHARE_TOKEN 配置 token。无 token 立即抛错。
    """

    name = "tushare"

    def __init__(self, token: str | None = None, rate_limit: float = 0.3) -> None:
        self._token = token or settings.tushare_token
        if not self._token:
            raise ValueError(
                "TushareSource 需要 token：通过环境变量 ALPHAHUNTER_TUSHARE_TOKEN 配置"
            )
        self._pro: Any = None
        self._limiter = RateLimiter(min_interval=rate_limit)
        self._retries = 3

    def _pro_client(self) -> Any:
        if self._pro is None:
            import tushare as ts  # 延迟 import

            ts.set_token(self._token)
            self._pro = ts.pro_api()
        return self._pro

    async def _call(self, method_name: str, /, **kwargs: Any) -> Any:
        pro = self._pro_client()
        method = getattr(pro, method_name)

        async def _do() -> Any:
            await self._limiter.wait()
            loop = asyncio.get_running_loop()
            return await loop.run_in_executor(
                None, lambda: method(**kwargs)
            )

        return await with_retry(_do, retries=self._retries)

    async def get_stock_list(self) -> list[StockMeta]:
        df = await self._call("stock_basic", list_status="L")
        return parse_tushare_stock_basic(df)

    async def get_index_list(self) -> list[IndexMeta]:
        df = await self._call("index_basic")
        return parse_tushare_index_basic(df)

    async def get_industry(self) -> list[IndustryMeta]:
        df = await self._call("index_classify", level="L2", src="SW")
        return parse_tushare_industry(df)

    async def get_kline_daily(
        self, ts_code: str, start: date, end: date, adj: str = "qfq"
    ) -> list[KLinePoint]:
        df = await self._call(
            "daily",
            ts_code=ts_code,
            start_date=start.strftime("%Y%m%d"),
            end_date=end.strftime("%Y%m%d"),
        )
        return parse_tushare_daily(df, ts_code=ts_code)

    async def get_financial_income(self, ts_code: str) -> list[FinancialIncomeRow]:
        df = await self._call("income", ts_code=ts_code)
        return parse_tushare_income(df, ts_code=ts_code)
