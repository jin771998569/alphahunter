"""AI 预测 service：基线（RF / XGBoost）+ 训练 + 推理。

ARCHITECTURE.md §6.3：
- 轨 1（基线）：sklearn RF / XGBoost → 1-2 周可上线
- 轨 2（深度学习）：LSTM/Transformer → 1-2 月（Phase 6 后段）

本模块只实现轨 1（RF + XGBoost）。
"""
from __future__ import annotations

from dataclasses import dataclass
from datetime import date
from pathlib import Path

import joblib
import numpy as np
from sklearn.ensemble import RandomForestClassifier
from sklearn.metrics import accuracy_score, f1_score

# 模型持久化目录
MODEL_REGISTRY = Path("model_registry")


@dataclass
class TrainResult:
    """训练结果。"""

    model_name: str
    version: str
    train_start: date
    train_end: date
    metrics: dict[str, float]
    artifact_path: str
    n_samples: int


# ---------- 训练 ----------


def _features_to_array(features: dict[str, float], feature_names: list[str]) -> np.ndarray:
    return np.array([[features.get(k, 0.0) for k in feature_names]], dtype=np.float64)


def train_random_forest(
    X: np.ndarray,
    y: np.ndarray,
    feature_names: list[str],
    model_name: str = "rf_v1",
    version: str = "1.0.0",
    train_start: date | None = None,
    train_end: date | None = None,
    n_estimators: int = 100,
    max_depth: int | None = 8,
) -> TrainResult:
    """训练随机森林涨跌分类器。"""
    if X.shape[0] != y.shape[0]:
        raise ValueError(f"X len {X.shape[0]} != y len {y.shape[0]}")
    if X.shape[0] < 50:
        raise ValueError(f"训练样本太少: {X.shape[0]} < 50")

    model = RandomForestClassifier(
        n_estimators=n_estimators,
        max_depth=max_depth,
        random_state=42,
        n_jobs=-1,
    )
    model.fit(X, y)

    # 训练集评估（in-sample，仅作 sanity check）
    y_pred = model.predict(X)
    metrics = {
        "acc_in_sample": float(accuracy_score(y, y_pred)),
        "f1_in_sample": float(f1_score(y, y_pred, zero_division=0)),
        "n_estimators": float(n_estimators),
        "n_samples": float(X.shape[0]),
        "n_features": float(X.shape[1]),
    }

    # 持久化
    MODEL_REGISTRY.mkdir(parents=True, exist_ok=True)
    artifact_dir = MODEL_REGISTRY / model_name / version
    artifact_dir.mkdir(parents=True, exist_ok=True)
    artifact_path = artifact_dir / "model.joblib"
    joblib.dump(
        {"model": model, "feature_names": feature_names, "metrics": metrics},
        artifact_path,
    )

    return TrainResult(
        model_name=model_name,
        version=version,
        train_start=train_start or date.today(),
        train_end=train_end or date.today(),
        metrics=metrics,
        artifact_path=str(artifact_path),
        n_samples=int(X.shape[0]),
    )


# ---------- 推理 ----------


def load_model(model_name: str, version: str) -> dict:
    """加载训练产物。"""
    artifact_path = MODEL_REGISTRY / model_name / version / "model.joblib"
    if not artifact_path.exists():
        raise FileNotFoundError(f"model not found: {artifact_path}")
    return joblib.load(artifact_path)


def predict(
    features: dict[str, float],
    model_name: str = "rf_v1",
    version: str = "1.0.0",
) -> dict:
    """单条样本推理。返回 {direction, prob_up, prob_down, confidence}。"""
    bundle = load_model(model_name, version)
    model = bundle["model"]
    feature_names = bundle["feature_names"]
    X = _features_to_array(features, feature_names)
    proba = model.predict_proba(X)[0]
    # proba[0]=down, proba[1]=up (RF 二分类默认按类别字母序排序)
    classes = list(model.classes_)
    up_idx = classes.index(1) if 1 in classes else 1
    down_idx = 1 - up_idx
    prob_up = float(proba[up_idx])
    prob_down = float(proba[down_idx])
    direction = 1 if prob_up > prob_down else 0
    confidence = max(prob_up, prob_down)
    return {
        "direction": direction,
        "prob_up": prob_up,
        "prob_down": prob_down,
        "confidence": confidence,
    }


__all__ = [
    "TrainResult",
    "MODEL_REGISTRY",
    "train_random_forest",
    "load_model",
    "predict",
]
