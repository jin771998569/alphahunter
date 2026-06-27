"""AI 预测 service 入口。"""
from alphahunter.services.forecast.features import (
    build_feature_dataframe,
    build_features,
    build_label,
)
from alphahunter.services.forecast.inference import (
    MODEL_REGISTRY,
    TrainResult,
    load_model,
    predict,
    train_random_forest,
)

__all__ = [
    "build_features",
    "build_label",
    "build_feature_dataframe",
    "TrainResult",
    "MODEL_REGISTRY",
    "train_random_forest",
    "load_model",
    "predict",
]
