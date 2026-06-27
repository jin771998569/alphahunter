"""Phase 2 model 测试：KLine30m + QuoteRealtime + Redis client。"""
from __future__ import annotations

from datetime import UTC, datetime
from decimal import Decimal
from unittest.mock import AsyncMock, MagicMock

import pytest
from sqlalchemy import create_engine, inspect
from sqlalchemy.exc import IntegrityError
from sqlalchemy.orm import sessionmaker

from alphahunter.core.redis import (
    DEFAULT_QUOTE_TTL,
    MARKET_CHANNEL_PREFIX,
    QUOTE_CACHE_PREFIX,
    cache_quote,
    get_cached_quote,
    get_redis,
    publish_market,
)
from alphahunter.models import (
    Base,
    KLine30m,
    QuoteRealtime,
    Stock,
)

# ---------- model fixture ----------

@pytest.fixture
def engine():
    eng = create_engine("sqlite:///:memory:", future=True)
    Base.metadata.create_all(eng)
    yield eng
    eng.dispose()


@pytest.fixture
def session(engine):
    session_local = sessionmaker(bind=engine, future=True)
    with session_local() as s:
        yield s


# ---------- KLine30m ----------

def test_kline_30m_crud(session) -> None:
    session.add(Stock(ts_code="600519.SH", symbol="600519", name="贵州茅台", market="SH"))
    session.commit()

    k = KLine30m(
        ts_code="600519.SH",
        trade_time=datetime(2024, 1, 2, 9, 30),
        open=Decimal("1670.0"),
        close=Decimal("1680.0"),
    )
    session.add(k)
    session.commit()

    fetched = session.get(KLine30m, k.id)
    assert fetched.ts_code == "600519.SH"
    assert fetched.trade_time == datetime(2024, 1, 2, 9, 30)
    assert fetched.close == Decimal("1680.0")


def test_kline_30m_unique_code_time(session) -> None:
    session.add(Stock(ts_code="600519.SH", symbol="600519", name="贵州茅台", market="SH"))
    session.commit()
    t = datetime(2024, 1, 2, 9, 30)
    k1 = KLine30m(ts_code="600519.SH", trade_time=t, close=Decimal("1680"))
    k2 = KLine30m(ts_code="600519.SH", trade_time=t, close=Decimal("1690"))
    session.add(k1)
    session.commit()
    session.add(k2)
    with pytest.raises(IntegrityError):
        session.commit()
    session.rollback()


# ---------- QuoteRealtime ----------

def test_quote_realtime_crud(session) -> None:
    session.add(Stock(ts_code="600519.SH", symbol="600519", name="贵州茅台", market="SH"))
    session.commit()

    now = datetime.now(UTC).replace(tzinfo=None)
    q = QuoteRealtime(
        ts_code="600519.SH",
        snapshot_time=now,
        price=Decimal("1680.5"),
        open=Decimal("1670.0"),
        high=Decimal("1690.0"),
        low=Decimal("1665.0"),
        pre_close=Decimal("1668.0"),
        vol=Decimal("10000"),
        amount=Decimal("1.68e9"),
        bid1=Decimal("1680.0"),
        ask1=Decimal("1681.0"),
        bid1_vol=100,
        ask1_vol=200,
    )
    session.add(q)
    session.commit()

    fetched = session.get(QuoteRealtime, q.id)
    assert fetched.price == Decimal("1680.5")
    assert fetched.bid1 == Decimal("1680.0")
    assert fetched.bid1_vol == 100


# ---------- 迁移 / 表结构 ----------

def test_phase2_tables_in_db(engine) -> None:
    insp = inspect(engine)
    tables = set(insp.get_table_names())
    assert "kline_30m" in tables
    assert "quote_realtime" in tables


def test_alembic_migration_includes_phase2_tables() -> None:
    """alembic 跑过的 db 应该包含 kline_30m / quote_realtime。"""
    import sqlite3

    con = sqlite3.connect("alphahunter.db")
    cur = con.execute(
        "SELECT name FROM sqlite_master WHERE type='table' ORDER BY name"
    )
    tables = {r[0] for r in cur.fetchall() if not r[0].startswith("alembic")}
    con.close()
    assert "kline_30m" in tables
    assert "quote_realtime" in tables


def test_alembic_indexes_for_phase2() -> None:
    """Phase 2 索引：kline_30m time / quote_realtime code+time / quote_realtime time。"""
    import sqlite3

    con = sqlite3.connect("alphahunter.db")
    cur = con.execute(
        "SELECT name FROM sqlite_master WHERE type='index' AND name NOT LIKE 'sqlite_%'"
    )
    index_names = {r[0] for r in cur.fetchall()}
    con.close()
    assert "idx_kline_30m_time" in index_names
    assert "idx_quote_realtime_code_time" in index_names
    assert "idx_quote_realtime_time" in index_names


# ---------- Redis client ----------

def test_get_redis_returns_client() -> None:
    client = get_redis()
    assert client is not None
    # decode_responses=True 标志在 pool 的 kwargs 里
    assert client.connection_pool.connection_kwargs.get("decode_responses") is True


def test_market_channel_prefix() -> None:
    assert MARKET_CHANNEL_PREFIX == "alphahunter:market"


def test_quote_cache_prefix() -> None:
    assert QUOTE_CACHE_PREFIX == "alphahunter:quote"


def test_default_quote_ttl() -> None:
    assert DEFAULT_QUOTE_TTL == 3  # 3s TTL


# ---------- Redis helper (mock redis) ----------

async def test_cache_quote_and_get(monkeypatch: pytest.MonkeyPatch) -> None:
    """cache_quote 调 SET with 3s TTL，get_cached_quote 调 GET。"""
    mock_redis = MagicMock()
    mock_redis.set = AsyncMock()
    mock_redis.get = AsyncMock(return_value='{"ts_code":"600519.SH","price":1680.5}')

    monkeypatch.setattr(
        "alphahunter.core.redis.get_redis", lambda: mock_redis
    )

    await cache_quote("600519.SH", {"ts_code": "600519.SH", "price": 1680.5})
    mock_redis.set.assert_called_once()
    call_args = mock_redis.set.call_args
    assert call_args.args[0] == f"{QUOTE_CACHE_PREFIX}:600519.SH"
    assert call_args.kwargs.get("ex") == 3

    result = await get_cached_quote("600519.SH")
    assert result == {"ts_code": "600519.SH", "price": 1680.5}
    mock_redis.get.assert_called_once_with(f"{QUOTE_CACHE_PREFIX}:600519.SH")


async def test_get_cached_quote_miss(monkeypatch: pytest.MonkeyPatch) -> None:
    """缓存未命中返回 None。"""
    mock_redis = MagicMock()
    mock_redis.get = AsyncMock(return_value=None)
    monkeypatch.setattr("alphahunter.core.redis.get_redis", lambda: mock_redis)

    result = await get_cached_quote("999999.SH")
    assert result is None


async def test_get_cached_quote_invalid_json(monkeypatch: pytest.MonkeyPatch) -> None:
    """JSON 解析失败返回 None（不抛错）。"""
    mock_redis = MagicMock()
    mock_redis.get = AsyncMock(return_value="not json")
    monkeypatch.setattr("alphahunter.core.redis.get_redis", lambda: mock_redis)

    result = await get_cached_quote("600519.SH")
    assert result is None


async def test_publish_market(monkeypatch: pytest.MonkeyPatch) -> None:
    """publish_market 调 PUBLISH 到 market channel。"""
    mock_redis = MagicMock()
    mock_redis.publish = AsyncMock()
    monkeypatch.setattr("alphahunter.core.redis.get_redis", lambda: mock_redis)

    await publish_market(["600519.SH"], {"price": 1680.5})
    mock_redis.publish.assert_called_once()
    channel, msg = mock_redis.publish.call_args.args
    assert channel == MARKET_CHANNEL_PREFIX
    import json

    payload = json.loads(msg)
    assert payload["codes"] == ["600519.SH"]
    assert payload["data"] == {"price": 1680.5}


async def test_redis_set_failure_logged_but_not_raised(
    monkeypatch: pytest.MonkeyPatch, caplog: pytest.LogCaptureFixture
) -> None:
    """redis 失败不向上抛（保证行情服务降级运行）。"""
    mock_redis = MagicMock()
    mock_redis.set = AsyncMock(side_effect=ConnectionError("redis down"))
    monkeypatch.setattr("alphahunter.core.redis.get_redis", lambda: mock_redis)

    # 不应该抛
    await cache_quote("600519.SH", {"price": 1680.5})
