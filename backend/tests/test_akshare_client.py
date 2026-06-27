"""akshare 客户端单元测试。

策略：mock akshare 函数返回固定 DataFrame，验证：
1. parse_* 函数正确解析
2. ts_code 映射（6 位 → ts_code + market）
3. DataSource protocol 完整实现
4. 限流 + 重试行为
"""
from __future__ import annotations

from datetime import date
from decimal import Decimal
from unittest.mock import patch

import pandas as pd
import pytest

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
from alphahunter.services.ingest.base import DataSource

# ---------- ts_code 映射 ----------

@pytest.mark.parametrize(
    ("symbol", "expected"),
    [
        ("600519", "600519.SH"),
        ("688981", "688981.SH"),  # 科创板
        ("000001", "000001.SZ"),
        ("300750", "300750.SZ"),  # 创业板
        ("830799", "830799.BJ"),  # 北交所
        ("920", None),  # 太短
        ("abcdef", None),  # 非数字
        ("", None),
    ],
)
def test_ts_code_from_symbol(symbol: str, expected: str | None) -> None:
    assert ts_code_from_symbol(symbol) == expected


# ---------- parse_stock_list ----------

def test_parse_stock_list_empty() -> None:
    assert parse_stock_list(pd.DataFrame()) == []
    assert parse_stock_list(None) == []  # type: ignore[arg-type]


def test_parse_stock_list_basic() -> None:
    df = pd.DataFrame(
        {
            "code": ["600519", "000001", "688981", "300750", "830799", "bad", "600519"],
            "name": ["贵州茅台", "平安银行", "中芯国际", "宁德时代", "新三板", "no name", ""],
        }
    )
    # parse 不去重（akshare 偶尔同 code 重复行），去重交给 sync_tasks 的 upsert
    result = parse_stock_list(df)
    assert len(result) == 5  # bad/空名过滤，其他 5 行

    by_code = {r.ts_code: r for r in result}
    assert by_code["600519.SH"].symbol == "600519"
    assert by_code["600519.SH"].name == "贵州茅台"
    assert by_code["600519.SH"].market == "SH"
    assert by_code["688981.SH"].market == "SH"
    assert by_code["300750.SZ"].market == "SZ"
    assert by_code["830799.BJ"].market == "BJ"


def test_parse_stock_list_industry_pass_through() -> None:
    """industry / industry_code 默认 None，akhare 基础接口不带。"""
    df = pd.DataFrame({"code": ["600519"], "name": ["贵州茅台"]})
    r = parse_stock_list(df)[0]
    assert r.industry is None
    assert r.industry_code is None
    assert r.is_active == 1


# ---------- parse_industry ----------

def test_parse_industry_chinese_columns() -> None:
    df = pd.DataFrame(
        {
            "板块名称": ["白酒", "半导体", "新能源"],
            "板块代码": ["BK0446", "BK0481", "BK0480"],
        }
    )
    result = parse_industry(df)
    assert len(result) == 3
    assert result[0].name == "白酒"
    assert result[0].code == "BK0446"
    assert result[0].level == 2


def test_parse_industry_english_columns() -> None:
    df = pd.DataFrame({"name": ["白酒"], "code": ["BK0446"]})
    result = parse_industry(df)
    assert result[0].code == "BK0446"


def test_parse_industry_empty() -> None:
    assert parse_industry(pd.DataFrame()) == []


# ---------- parse_kline_daily ----------

def test_parse_kline_daily_basic() -> None:
    df = pd.DataFrame(
        {
            "日期": ["2024-01-02", "2024-01-03", "2024-01-04"],
            "开盘": [1670.0, 1680.0, 1650.0],
            "收盘": [1680.5, 1650.0, 1700.0],
            "最高": [1690.0, 1685.0, 1705.0],
            "最低": [1665.0, 1645.0, 1648.0],
            "成交量": [10000.0, 12000.0, 11000.0],
            "成交额": [1.68e9, 1.98e9, 1.87e9],
            "涨跌幅": [0.5, -1.8, 3.0],
            "换手率": [0.08, 0.10, 0.09],
        }
    )
    result = parse_kline_daily(df, ts_code="600519.SH")
    assert len(result) == 3
    assert result[0].trade_date == date(2024, 1, 2)
    assert result[0].open == 1670.0
    assert result[0].close == 1680.5
    assert result[0].change_pct == 0.5
    assert float(result[0].turnover_rate) == pytest.approx(0.08)
    assert result[0].ts_code == "600519.SH"


def test_parse_kline_daily_garbage_values() -> None:
    """-- / NaN / None / 空字符串都正确转 None。"""
    df = pd.DataFrame(
        {
            "日期": ["2024-01-02", "2024-01-03"],
            "开盘": [1670.0, float("nan")],
            "收盘": ["--", 1680.0],
            "最高": [None, "abc"],
            "最低": [1665.0, 1645.0],
            "成交量": [10000.0, 12000.0],
            "成交额": [1.68e9, 1.98e9],
            "涨跌幅": [0.5, -1.8],
            "换手率": [0.08, 0.10],
        }
    )
    result = parse_kline_daily(df, ts_code="600519.SH")
    assert result[0].open == Decimal("1670.0")
    assert result[0].close is None  # "--"
    assert result[0].high is None  # None
    assert result[1].open is None  # NaN
    assert result[1].high is None  # "abc"


# ---------- parse_financial_income ----------

def test_parse_financial_income_em_columns() -> None:
    """东财源：REPORT_DATE / TOTAL_OPERATE_INCOME / PARENT_NETPROFIT ... 英文列。"""
    df = pd.DataFrame(
        {
            "REPORT_DATE": ["2023-09-30", "2023-06-30"],
            "ANNOUNCE_DATE": ["2023-10-26", "2023-08-25"],
            "TOTAL_OPERATE_INCOME": [105.2e9, 71.5e9],
            "OPERATE_INCOME": [105.2e9, 71.5e9],
            "OPERATE_COST": [10.5e9, 7.1e9],
            "OPERATE_PROFIT": [62.5e9, 41.8e9],
            "TOTAL_PROFIT": [62.0e9, 41.5e9],
            "NETPROFIT": [49.0e9, 33.0e9],
            "PARENT_NETPROFIT": [48.7e9, 32.8e9],
            "YSTZ": [19.5, 19.0],
            "BASIC_EPS": [38.78, 26.10],
        }
    )
    result = parse_financial_income(df, ts_code="600519.SH")
    assert len(result) == 2
    assert result[0].report_date == date(2023, 9, 30)
    assert result[0].announce_date == date(2023, 10, 26)
    assert float(result[0].total_revenue) == pytest.approx(105.2e9)
    assert float(result[0].np_parent) == pytest.approx(48.7e9)
    assert float(result[0].eps) == pytest.approx(38.78)
    assert result[0].ts_code == "600519.SH"


def test_parse_financial_income_chinese_columns() -> None:
    df = pd.DataFrame(
        {
            "报告日期": ["2023-12-31"],
            "营业总收入": [150.0e9],
            "归母净利润": [60.0e9],
        }
    )
    result = parse_financial_income(df, ts_code="000001.SZ")
    assert float(result[0].total_revenue) == pytest.approx(150.0e9)
    assert float(result[0].np_parent) == pytest.approx(60.0e9)


# ---------- parse_index_list ----------

def test_parse_index_list_basic() -> None:
    df = pd.DataFrame(
        {
            "code": ["000300.SH", "000905.SH"],
            "name": ["沪深300", "中证500"],
            "market": ["SH", "SH"],
            "publisher": ["中证", "中证"],
        }
    )
    result = parse_index_list(df)
    assert len(result) == 2
    assert result[0].ts_code == "000300.SH"
    assert result[0].publisher == "中证"


# ---------- RateLimiter ----------

async def test_rate_limiter_waits() -> None:
    """两次连续调用至少间隔 min_interval。"""
    import time

    limiter = RateLimiter(min_interval=0.1)
    t0 = time.monotonic()
    await limiter.wait()
    t1 = time.monotonic()
    await limiter.wait()
    t2 = time.monotonic()
    # 第一次 wait 不应 sleep（0）
    assert t1 - t0 < 0.05
    # 第二次 wait 至少 sleep 0.1s
    assert t2 - t1 >= 0.09


# ---------- with_retry ----------

async def test_with_retry_eventual_success() -> None:
    """第 2 次成功的场景。"""

    calls = {"n": 0}

    def fn() -> str:
        calls["n"] += 1
        if calls["n"] < 2:
            raise ValueError("transient")
        return "ok"

    result = await with_retry(fn, retries=3, base_delay=0.01)
    assert result == "ok"
    assert calls["n"] == 2


async def test_with_retry_exhausts() -> None:
    """超过重试次数后抛最后的异常。"""
    calls = {"n": 0}

    def fn() -> None:
        calls["n"] += 1
        raise RuntimeError("persistent")

    with pytest.raises(RuntimeError, match="persistent"):
        await with_retry(fn, retries=2, base_delay=0.01)
    assert calls["n"] == 3  # 1 + 2 retries


# ---------- AkshareSource 实现 DataSource 协议 ----------

def test_akshare_source_implements_data_source() -> None:
    src = AkshareSource()
    assert isinstance(src, DataSource)
    assert src.name == "akshare"


async def test_akshare_get_stock_list_mocked() -> None:
    """mock akshare.stock_info_a_code_name 返回固定 DF。"""
    fake_df = pd.DataFrame({"code": ["600519"], "name": ["贵州茅台"]})

    with patch("akshare.stock_info_a_code_name", return_value=fake_df):
        src = AkshareSource(rate_limit=0.0)  # 限流关掉，测试快
        result = await src.get_stock_list()

    assert len(result) == 1
    assert result[0].ts_code == "600519.SH"
    assert result[0].name == "贵州茅台"


async def test_akshare_get_kline_daily_mocked() -> None:
    fake_df = pd.DataFrame(
        {
            "日期": ["2024-01-02"],
            "开盘": [1670.0],
            "收盘": [1680.0],
            "最高": [1690.0],
            "最低": [1665.0],
            "成交量": [10000.0],
            "成交额": [1.68e9],
            "涨跌幅": [0.5],
            "换手率": [0.08],
        }
    )

    with patch("akshare.stock_zh_a_hist", return_value=fake_df) as m:
        src = AkshareSource(rate_limit=0.0)
        result = await src.get_kline_daily(
            "600519.SH", date(2024, 1, 1), date(2024, 1, 31)
        )

    # 验证传给 akshare 的参数
    kwargs = m.call_args.kwargs
    assert kwargs["symbol"] == "600519"
    assert kwargs["start_date"] == "20240101"
    assert kwargs["end_date"] == "20240131"
    assert kwargs["adjust"] == "qfq"

    assert len(result) == 1
    assert result[0].ts_code == "600519.SH"
    assert result[0].trade_date == date(2024, 1, 2)


async def test_akshare_retry_then_success() -> None:
    """akshare 函数前两次抛异常，第三次成功，验证 with_retry 生效。"""
    fake_df = pd.DataFrame({"code": ["600519"], "name": ["贵州茅台"]})
    calls = {"n": 0}

    def flaky() -> pd.DataFrame:
        calls["n"] += 1
        if calls["n"] < 3:
            raise ConnectionError("flaky")
        return fake_df

    with patch("akshare.stock_info_a_code_name", side_effect=flaky):
        src = AkshareSource(rate_limit=0.0)
        result = await src.get_stock_list()

    assert len(result) == 1
    assert calls["n"] == 3
