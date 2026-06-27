"""Alembic 迁移环境（SQLite 同步 / MySQL 异步）。"""
from __future__ import annotations

import asyncio
from logging.config import fileConfig

from sqlalchemy import create_engine, pool
from sqlalchemy.engine import Connection
from sqlalchemy.ext.asyncio import async_engine_from_config

from alembic import context
from alphahunter.config import settings
from alphahunter.models import Base

config = context.config

# 日志配置
if config.config_file_name is not None:
    fileConfig(config.config_file_name)

# 数据库 URL：
# - 优先使用 ALPHAHUNTER_DATABASE_URL
# - 否则 fallback 到本地 sqlite（开发/测试不依赖 MySQL）
db_url = settings.database_url or "sqlite:///./alphahunter.db"
config.set_main_option("sqlalchemy.url", db_url)

target_metadata = Base.metadata

# SQLite 检测：alembic 走同步 + render_as_batch
_is_sqlite = db_url.startswith("sqlite")


def run_migrations_offline() -> None:
    """离线模式：生成 SQL 脚本，不连库。"""
    url = config.get_main_option("sqlalchemy.url")
    context.configure(
        url=url,
        target_metadata=target_metadata,
        literal_binds=True,
        dialect_opts={"paramstyle": "named"},
        compare_type=True,
        render_as_batch=_is_sqlite,
    )
    with context.begin_transaction():
        context.run_migrations()


def do_run_migrations(connection: Connection) -> None:
    context.configure(
        connection=connection,
        target_metadata=target_metadata,
        compare_type=True,
        render_as_batch=_is_sqlite,
    )
    with context.begin_transaction():
        context.run_migrations()


def run_migrations_online_sync() -> None:
    """SQLite 走同步 engine。"""
    section = config.get_section(config.config_ini_section, {})
    url = section.get("sqlalchemy.url", "")
    connectable = create_engine(url, future=True)
    with connectable.connect() as connection:
        do_run_migrations(connection)
    connectable.dispose()


async def run_migrations_online_async() -> None:
    """MySQL / Postgres 走 async engine。"""
    section = config.get_section(config.config_ini_section, {})
    connectable = async_engine_from_config(
        section,
        prefix="sqlalchemy.",
        poolclass=pool.NullPool,
    )
    async with connectable.connect() as connection:
        await connection.run_sync(do_run_migrations)
    await connectable.dispose()


if context.is_offline_mode():
    run_migrations_offline()
else:
    if _is_sqlite:
        run_migrations_online_sync()
    else:
        asyncio.run(run_migrations_online_async())
