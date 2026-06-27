"""Phase 6 测试：特征 + RF 训练 + 预测。"""
from __future__ import annotations

import os
import tempfile
from datetime import date
from decimal import Decimal

import numpy as np
import pandas as pd
import pytest
import pytest_asyncio
from httpx import ASGITransport, AsyncClient

from alphahunter.config import settings
from alphahunter.services.forecast.features import (
    build_feature_dataframe,
    build_features,
    build_label,
)
from alphahunter.services.forecast.inference import (
    load_model,
    predict,
    train_random_forest,
)

# ---------- 特征工程 ----------


def _make_kline(n: int = 100, seed: int = 42) -> pd.DataFrame:
    np.random.seed(seed)
    base = 10.0
    closes = []
    price = base
    for _ in range(n):
        price *= 1 + np.random.normal(0.0005, 0.02)
        closes.append(price)
    df = pd.DataFrame(
        {
            "open": [c * 0.998 for c in closes],
            "high": [c * 1.01 for c in closes],
            "low": [c * 0.99 for c in closes],
            "close": closes,
            "vol": np.random.uniform(1e4, 5e4, n),
        }
    )
    return df


def test_build_features_returns_30_plus() -> None:
    df = _make_kline(100)
    feats = build_features(df)
    assert len(feats) >= 30, f"expected 30+ features, got {len(feats)}"
    assert "close" in feats
    assert "returns_1d" in feats
    assert "rsi14" in feats
    assert "macd_hist" in feats


def test_build_features_short_data() -> None:
    """少于 30 根 bar 返回空 dict。"""
    df = _make_kline(20)
    feats = build_features(df)
    assert feats == {}


def test_build_label_up() -> None:
    """horizon 后涨：direction = 1。"""
    s = pd.Series([10.0, 10.5, 11.0, 12.0])
    assert build_label(s, horizon=1) == 1


def test_build_label_down() -> None:
    s = pd.Series([12.0, 11.5, 11.0, 10.0])
    assert build_label(s, horizon=1) == 0


def test_build_feature_dataframe_shape() -> None:
    df = _make_kline(100)
    X, y, names = build_feature_dataframe(df, horizon=1)
    assert X.ndim == 2
    assert y.ndim == 1
    assert X.shape[0] == y.shape[0]
    assert X.shape[1] == len(names)
    assert X.shape[0] > 30  # 至少 30 样本
    # label 应该是 0 或 1
    assert set(y.tolist()).issubset({0, 1})


# ---------- 训练 ----------


def test_train_random_forest_minimum_samples() -> None:
    """样本数 < 50 应该抛错。"""
    X = np.random.rand(40, 5)
    y = np.random.randint(0, 2, 40)
    feature_names = ["a", "b", "c", "d", "e"]
    with pytest.raises(ValueError, match="训练样本太少"):
        train_random_forest(X, y, feature_names, model_name="rf_test", version="0.0.1")


def test_train_random_forest_basic(tmp_path) -> None:
    """训练 + 持久化。"""
    import os
    os.chdir(tmp_path)
    np.random.seed(0)
    X = np.random.rand(200, 8)
    y = (X.sum(axis=1) > 4).astype(int)
    feature_names = [f"f{i}" for i in range(8)]
    result = train_random_forest(
        X, y, feature_names, model_name="rf_v1", version="9.9.9"
    )
    assert result.n_samples == 200
    assert "acc_in_sample" in result.metrics
    assert "f1_in_sample" in result.metrics
    assert result.metrics["acc_in_sample"] > 0.5
    # artifact 存在
    assert os.path.exists(result.artifact_path)


def test_predict_round_trip(tmp_path) -> None:
    """训练 -> 加载 -> 推理 一条样本。"""
    os.chdir(tmp_path)
    np.random.seed(1)
    X = np.random.rand(200, 5)
    y = (X[:, 0] > 0.5).astype(int)
    feature_names = [f"f{i}" for i in range(5)]
    train_random_forest(X, y, feature_names, model_name="rf_v1", version="1.0.0")
    features = {f"f{i}": float(X[0, i]) for i in range(5)}
    res = predict(features, model_name="rf_v1", version="1.0.0")
    assert "direction" in res
    assert "prob_up" in res
    assert "prob_down" in res
    assert "confidence" in res
    assert 0 <= res["prob_up"] <= 1
    assert 0 <= res["prob_down"] <= 1
    assert abs(res["prob_up"] + res["prob_down"] - 1.0) < 0.01


def test_load_model_not_found() -> None:
    with pytest.raises(FileNotFoundError):
        load_model("nonexistent_model", "0.0.0")


# ---------- API 端到端 ----------


@pytest_asyncio.fixture
async def app_client(monkeypatch: pytest.MonkeyPatch, tmp_path):
    os.chdir(tmp_path)
    with tempfile.NamedTemporaryFile(suffix=".db", delete=False) as f:
        db_path = f.name
    monkeypatch.setattr(settings, "database_url", f"sqlite+aiosqlite:///{db_path}")
    sync_url = f"sqlite:///{db_path}"
    monkeypatch.setattr(settings, "database_url", sync_url)
    from alembic.config import Config

    from alembic import command

    # 从 backend/ 读 alembic.ini（不依赖 cwd）
    backend_dir = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    cfg = Config(os.path.join(backend_dir, "alembic.ini"))
    cfg.set_main_option("sqlalchemy.url", sync_url)
    cfg.set_main_option("script_location", os.path.join(backend_dir, "alembic"))
    command.upgrade(cfg, "head")

    monkeypatch.setattr(settings, "database_url", f"sqlite+aiosqlite:///{db_path}")
    import alphahunter.core.db as db_mod
    await db_mod.close_engine()
    db_mod._engine = None
    db_mod._session_factory = None

    from alphahunter.main import app

    transport = ASGITransport(app=app)
    async with AsyncClient(transport=transport, base_url="http://test") as ac:
        yield ac

    await db_mod.close_engine()
    os.unlink(db_path)


async def _seed_stock_and_kline(n_kline: int = 100):
    from alphahunter.core.db import get_session_factory
    from alphahunter.models import KLineDaily, Stock

    factory = get_session_factory()
    async with factory() as session:
        session.add(Stock(ts_code="600519.SH", symbol="600519", name="贵州茅台", market="SH"))
        await session.commit()
        for i in range(n_kline):
            d = date(2024, 1, 1) + pd.Timedelta(days=i).to_pytimedelta()
            price = 1670 + (i % 30) * 0.5
            session.add(
                KLineDaily(
                    ts_code="600519.SH",
                    trade_date=d,
                    open=Decimal(str(price - 1)),
                    high=Decimal(str(price + 1)),
                    low=Decimal(str(price - 2)),
                    close=Decimal(str(price)),
                    vol=Decimal("10000"),
                )
            )
        await session.commit()


async def test_forecast_404_no_stock(app_client: AsyncClient) -> None:
    resp = await app_client.get("/api/v1/forecast/999999.SH")
    assert resp.status_code == 404


async def test_forecast_503_no_model(app_client: AsyncClient) -> None:
    await _seed_stock_and_kline(60)
    resp = await app_client.get("/api/v1/forecast/600519.SH")
    assert resp.status_code == 503
    assert "model not found" in resp.json()["detail"]


async def test_forecast_endpoint(tmp_path, app_client: AsyncClient) -> None:
    """训练一个临时模型，再调 /forecast 端到端。"""
    os.chdir(tmp_path)
    np.random.seed(42)
    n = 200
    X = np.random.rand(n, 8)
    y = (X[:, 0] + X[:, 1] > 1.0).astype(int)
    feature_names = [f"f{i}" for i in range(8)]
    train_random_forest(X, y, feature_names, model_name="rf_v1", version="1.0.0")

    await _seed_stock_and_kline(60)
    resp = await app_client.get("/api/v1/forecast/600519.SH?horizon=1")
    assert resp.status_code == 200
    data = resp.json()
    assert data["ts_code"] == "600519.SH"
    assert data["horizon"] == 1
    assert "features" in data
    assert "prediction" in data
    assert data["prediction"]["direction"] in {0, 1}
    assert 0 <= data["prediction"]["prob_up"] <= 1
    assert data["feature_count"] >= 30
