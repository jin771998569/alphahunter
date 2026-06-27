"""alphahunter 配置（pydantic-settings）。"""
from __future__ import annotations

from typing import Literal

from pydantic import Field
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    """全局配置。

    读取优先级：环境变量 > .env 文件 > 字段默认值。
    嵌套字段用双下划线分隔，例如 ``ALPHAHUNTER_DATABASE__URL``。
    """

    model_config = SettingsConfigDict(
        env_prefix="ALPHAHUNTER_",
        env_file=".env",
        env_file_encoding="utf-8",
        env_nested_delimiter="__",
        extra="ignore",
        case_sensitive=False,
    )

    # 基础
    environment: Literal["local", "dev", "prod"] = "local"
    debug: bool = False
    log_level: str = "INFO"

    # API
    api_host: str = "0.0.0.0"
    api_port: int = 8000
    cors_origins: list[str] = Field(default_factory=lambda: ["http://localhost:5173"])

    # 数据库（Phase 1 起使用）
    database_url: str = ""

    # Redis
    redis_url: str = "redis://localhost:6379/0"

    # 数据源
    tushare_token: str = ""


settings = Settings()
