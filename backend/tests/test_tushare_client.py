"""tushare 客户端单元测试。

策略：mock tushare.pro_api() 返回的 pro client，验证：
1. parse_tushare_* 解析
2. _call 正确传参（list_status / ts_code / dates）
3. token 缺失立即报错
4. DataSource 协议实现
5. retry 行为
"""
from __future__ import annotations

from datetime import date
from decimal import Decimal
from unittest.mock import MagicMock, patch

import pandas as pd
import pytest

from alphahunter.services.ingest.base import DataSource
from alphahunter.services.ingest.tushare_client import (
    TushareSource,
    parse_tushare_daily,
    parse_tushare_income,
    parse_tushare_index_basic,
    parse_tushare_industry,
    parse_tushare_stock_basic,
)

# ---------- parse_tushare_stock_basic ----------

def test_parse_tushare_stock_basic_basic() -> None:
    df = pd.DataFrame(
        {
            "ts_code": ["600519.SH", "000001.SZ", "688981.SH"],
            "symbol": ["600519", "000001", "688981"],
            "name": ["贵州茅台", "平安银行", "中芯国际"],
            "industry": ["酒、饮料和精制茶制造业", "货币金融服务业", "计算机、通信和其他电子设备制造业"],
            "list_date": ["20010827", "19910403", "20200716"],
        }
    )
    result = parse_tushare_stock_basic(df)
    assert len(result) == 3
    assert result[0].ts_code == "600519.SH"
    assert result[0].industry == "酒、饮料和精制茶制造业"
    assert result[0].market == "SH"
    assert result[0].list_date == date(2001, 8, 27)


def test_parse_tushare_stock_basic_empty() -> None:
    assert parse_tushare_stock_basic(pd.DataFrame()) == []


# ---------- parse_tushare_index_basic ----------

def test_parse_tushare_index_basic() -> None:
    df = pd.DataFrame(
        {
            "ts_code": ["000300.SH", "000905.SH"],
            "name": ["沪深300", "中证500"],
            "market": ["SH", "SH"],
            "publisher": ["中证", "中证"],
            "category": ["规模指数", "规模指数"],
        }
    )
    result = parse_tushare_index_basic(df)
    assert len(result) == 2
    assert result[0].publisher == "中证"
    assert result[0].category == "规模指数"


# ---------- parse_tushare_industry ----------

def test_parse_tushare_industry_sw() -> None:
    df = pd.DataFrame(
        {
            "index_code": ["801120.SI", "801120.SI"],
            "industry_name": ["食品饮料", "食品饮料"],
            "level": [2, 2],
            "parent_code": ["801100.SI", "801100.SI"],
        }
    )
    result = parse_tushare_industry(df)
    assert len(result) == 2
    assert result[0].code == "801120.SI"
    assert result[0].level == 2
    assert result[0].parent_code == "801100.SI"


# ---------- parse_tushare_daily ----------

def test_parse_tushare_daily() -> None:
    df = pd.DataFrame(
        {
            "ts_code": ["600519.SH", "600519.SH"],
            "trade_date": ["20240102", "20240103"],
            "open": [1670.0, 1680.0],
            "high": [1690.0, 1685.0],
            "low": [1665.0, 1645.0],
            "close": [1680.5, 1650.0],
            "pre_close": [1670.0, 1680.5],
            "pct_chg": [0.63, -1.82],
            "vol": [10000.0, 12000.0],
            "amount": [1.68e9, 1.98e9],
        }
    )
    result = parse_tushare_daily(df, ts_code="600519.SH")
    assert len(result) == 2
    assert result[0].trade_date == date(2024, 1, 2)
    assert result[0].pre_close == Decimal("1670.0")
    assert float(result[0].change_pct) == pytest.approx(0.63)
    assert result[0].turnover_rate is None  # tushare daily 不给换手率


# ---------- parse_tushare_income ----------

def test_parse_tushare_income() -> None:
    df = pd.DataFrame(
        {
            "ts_code": ["600519.SH"],
            "ann_date": ["20231026"],
            "end_date": ["20230930"],
            "total_revenue": [105.2e9],
            "revenue": [105.2e9],
            "oper_cost": [10.5e9],
            "oper_profit": [62.5e9],
            "total_profit": [62.0e9],
            "n_income": [49.0e9],
            "n_income_attr_p": [48.7e9],
            "ystz": [19.5],
            "basic_eps": [38.78],
        }
    )
    result = parse_tushare_income(df, ts_code="600519.SH")
    assert len(result) == 1
    assert result[0].report_date == date(2023, 9, 30)
    assert result[0].announce_date == date(2023, 10, 26)
    assert float(result[0].np_parent) == pytest.approx(48.7e9)
    assert float(result[0].eps) == pytest.approx(38.78)


# ---------- TushareSource 行为 ----------

def test_tushare_source_no_token_raises() -> None:
    with patch("alphahunter.services.ingest.tushare_client.settings") as ms:
        ms.tushare_token = ""
        with pytest.raises(ValueError, match="ALPHAHUNTER_TUSHARE_TOKEN"):
            TushareSource()


def test_tushare_source_implements_data_source() -> None:
    with patch("alphahunter.services.ingest.tushare_client.settings") as ms:
        ms.tushare_token = "test_token"
        src = TushareSource()
        assert isinstance(src, DataSource)
        assert src.name == "tushare"


async def test_tushare_get_stock_list_mocked() -> None:
    fake_df = pd.DataFrame(
        {
            "ts_code": ["600519.SH"],
            "symbol": ["600519"],
            "name": ["贵州茅台"],
            "industry": ["酒"],
        }
    )
    fake_pro = MagicMock()
    fake_pro.stock_basic = MagicMock(return_value=fake_df)

    with (
        patch("alphahunter.services.ingest.tushare_client.settings") as ms,
        patch("tushare.set_token"),
        patch("tushare.pro_api", return_value=fake_pro),
    ):
        ms.tushare_token = "test_token"
        src = TushareSource(rate_limit=0.0)
        result = await src.get_stock_list()

    # 验证传给 tushare 的参数
    fake_pro.stock_basic.assert_called_once_with(list_status="L")
    assert len(result) == 1
    assert result[0].ts_code == "600519.SH"
    assert result[0].industry == "酒"


async def test_tushare_get_kline_daily_mocked() -> None:
    fake_df = pd.DataFrame(
        {
            "ts_code": ["600519.SH"],
            "trade_date": ["20240102"],
            "open": [1670.0],
            "high": [1690.0],
            "low": [1665.0],
            "close": [1680.0],
            "pre_close": [1670.0],
            "pct_chg": [0.6],
            "vol": [10000.0],
            "amount": [1.68e9],
        }
    )
    fake_pro = MagicMock()
    fake_pro.daily = MagicMock(return_value=fake_df)

    with (
        patch("alphahunter.services.ingest.tushare_client.settings") as ms,
        patch("tushare.set_token"),
        patch("tushare.pro_api", return_value=fake_pro),
    ):
        ms.tushare_token = "test_token"
        src = TushareSource(rate_limit=0.0)
        result = await src.get_kline_daily(
            "600519.SH", date(2024, 1, 1), date(2024, 1, 31)
        )

    # 验证传给 tushare 的参数
    fake_pro.daily.assert_called_once_with(
        ts_code="600519.SH", start_date="20240101", end_date="20240131"
    )
    assert len(result) == 1
    assert result[0].pre_close == Decimal("1670.0")


async def test_tushare_retry_then_success() -> None:
    fake_df = pd.DataFrame(
        {"ts_code": ["600519.SH"], "symbol": ["600519"], "name": ["贵州茅台"]}
    )
    calls = {"n": 0}

    def flaky(**_kwargs: object) -> pd.DataFrame:
        calls["n"] += 1
        if calls["n"] < 3:
            raise ConnectionError("flaky")
        return fake_df

    fake_pro = MagicMock()
    fake_pro.stock_basic = flaky

    with (
        patch("alphahunter.services.ingest.tushare_client.settings") as ms,
        patch("tushare.set_token"),
        patch("tushare.pro_api", return_value=fake_pro),
    ):
        ms.tushare_token = "test_token"
        src = TushareSource(rate_limit=0.0)
        result = await src.get_stock_list()

    assert calls["n"] == 3
    assert len(result) == 1
