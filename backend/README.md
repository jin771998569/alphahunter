# alphahunter · backend

FastAPI + SQLAlchemy 2.0 (async) + Alembic + akshare/tushare 的后端。

## 环境要求

- Python **3.14**（用 Homebrew 装的 `python3.14` 即可）
- [uv](https://docs.astral.sh/uv/) 包管理器

## 初始化

```bash
cd backend
uv sync                      # 创建 .venv 并安装所有依赖
cp .env.example .env         # 按需修改
```

## 启动开发服务器

```bash
uv run uvicorn alphahunter.main:app --reload --port 8000
```

打开 [http://localhost:8000/docs](http://localhost:8000/docs) 看 OpenAPI 文档。

端点：

| 路径 | 说明 |
| --- | --- |
| `GET /api/v1/health` | 健康检查 / 版本 / 运行环境 |
| `GET /docs` | Swagger UI |
| `GET /redoc` | ReDoc |

## 测试

```bash
uv run pytest                # 跑全部测试
uv run pytest -k health      # 跑单个
uv run pytest --cov=src/alphahunter  # 覆盖率
```

## 代码质量

```bash
uv run ruff check .
uv run ruff format .
uv run mypy src
```

## 数据库迁移（Phase 1+ 起）

```bash
# 1. 在 .env 配 ALPHAHUNTER_DATABASE_URL
# 2. 生成迁移
uv run alembic revision --autogenerate -m "init schema"
# 3. 应用
uv run alembic upgrade head
```

## 目录结构

```
backend/
├── src/alphahunter/
│   ├── main.py            # FastAPI 入口
│   ├── config.py          # pydantic-settings
│   ├── core/              # DB / Redis / 日志 / 异常 / 调度
│   ├── models/            # SQLAlchemy ORM
│   ├── schemas/           # Pydantic schemas
│   ├── api/               # 路由（v1 REST + ws）
│   ├── services/          # 业务服务（采集 / 行情 / 分析 / 预测 / 回测）
│   └── utils/
├── alembic/               # DB 迁移
├── tests/                 # pytest
├── scripts/               # 运维脚本
├── pyproject.toml
├── alembic.ini
└── .env.example
```

## 设计文档

`../docs/ARCHITECTURE.md` —— 完整的架构 / Schema / 模块设计。
