"""loguru 统一日志配置。"""
from __future__ import annotations

import sys

from loguru import logger

from alphahunter.config import settings


def setup_logging() -> None:
    """初始化 loguru 处理器。重复调用不会重复绑定。"""
    logger.remove()
    logger.add(
        sys.stdout,
        level=settings.log_level,
        format=(
            "<green>{time:YYYY-MM-DD HH:mm:ss.SSS}</green> | "
            "<level>{level: <8}</level> | "
            "<cyan>{name}</cyan>:<cyan>{function}</cyan>:<cyan>{line}</cyan> | "
            "<level>{message}</level>"
        ),
        backtrace=True,
        diagnose=settings.debug,
        enqueue=False,
    )
    logger.add(
        "logs/alphahunter-{time:YYYY-MM-DD}.log",
        level=settings.log_level,
        rotation="00:00",
        retention="30 days",
        compression="zip",
        encoding="utf-8",
        backtrace=True,
        diagnose=settings.debug,
        enqueue=True,
    )


__all__ = ["logger", "setup_logging"]
