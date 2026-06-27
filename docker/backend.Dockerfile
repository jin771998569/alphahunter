# 后端 Docker 镜像（开发用，单 stage）
# 生产环境在 Phase 10 改 multi-stage + 依赖 uv 预编译 wheel
FROM python:3.14-slim

ENV PYTHONUNBUFFERED=1 \
    PYTHONDONTWRITEBYTECODE=1 \
    PIP_NO_CACHE_DIR=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    UV_LINK_MODE=copy \
    UV_PROJECT_ENVIRONMENT=/app/.venv

# 系统依赖：build-essential 留给需要编译的 wheel（pandas/numpy 等）
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential \
    curl \
    && rm -rf /var/lib/apt/lists/*

# 装 uv
COPY --from=ghcr.io/astral-sh/uv:latest /uv /usr/local/bin/uv

WORKDIR /app

# 先拷贝锁文件和 pyproject 让 uv 装依赖（层缓存友好）
COPY pyproject.toml uv.lock .python-version ./

RUN uv sync --frozen --extra dev

# 拷源码
COPY src ./src
COPY alembic ./alembic
COPY alembic.ini ./
COPY tests ./tests

# 创建日志目录
RUN mkdir -p /app/logs

EXPOSE 8000

# 开发模式：uvicorn 监听 0.0.0.0，挂载点由 docker-compose volumes 覆盖
CMD ["uv", "run", "uvicorn", "alphahunter.main:app", "--host", "0.0.0.0", "--port", "8000", "--reload"]
