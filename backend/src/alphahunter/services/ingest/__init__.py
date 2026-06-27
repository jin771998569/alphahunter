"""数据采集服务（ingest）— DataSource 协议 + akshare / tushare 实现。

Phase 1 范围：akshare 主数据源 + tushare 备选（仅实现协议，sync_tasks 阶段接入 APScheduler）。
"""
from __future__ import annotations

from alphahunter.services.ingest.akshare_client import (
    AkshareSource,
    RateLimiter,
    parse_financial_income,
    parse_index_list,
    parse_industry,
    parse_kline_daily,
    parse_stock_list,
    ts_code_from_symbol,
    with_retry,
)
from alphahunter.services.ingest.base import (
    DataSource,
    FinancialIncomeRow,
    IndexMeta,
    IndustryMeta,
    KLinePoint,
    StockMeta,
)
from alphahunter.services.ingest.tushare_client import (
    TushareSource,
    parse_tushare_daily,
    parse_tushare_income,
    parse_tushare_index_basic,
    parse_tushare_industry,
    parse_tushare_stock_basic,
)

__all__ = [
    "DataSource",
    "StockMeta",
    "IndexMeta",
    "IndustryMeta",
    "KLinePoint",
    "FinancialIncomeRow",
    "AkshareSource",
    "TushareSource",
    "RateLimiter",
    "parse_stock_list",
    "parse_index_list",
    "parse_industry",
    "parse_kline_daily",
    "parse_financial_income",
    "parse_tushare_stock_basic",
    "parse_tushare_index_basic",
    "parse_tushare_industry",
    "parse_tushare_daily",
    "parse_tushare_income",
    "ts_code_from_symbol",
    "with_retry",
]
