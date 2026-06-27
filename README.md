# alphahunter · 个人量化研究 + 投研辅助系统

> 目标用户：项目 owner 本人（个人研究）+ 后续可对外开放
> 核心能力：数据采集 · 行业分析 · AI 预测 · 回测 · 可视化 · 报告生成
> 数据范围：A 股为主，港股 / 美股 / ETF / 指数作扩展

---

## 当前状态

**Phase 0 脚手架完成**。下一阶段：Phase 1 数据采集（akshare 接入 + 股票/行业/财务表 + APScheduler 调度）。

完整路线图见 [`docs/ARCHITECTURE.md` §9](./docs/ARCHITECTURE.md#9-实施路线图分块迭代)。

---

## 快速开始

### 环境

- Python **3.14**
- Node.js **>= 20**（推荐 LTS 22）
- [uv](https://docs.astral.sh/uv/)（包管理）
- Docker + Docker Compose（可选，用于跑 MySQL / Redis）

### 本地原生（不走 Docker）

```bash
# 1) Backend
cd backend
uv sync --extra dev
cp .env.example .env
uv run uvicorn alphahunter.main:app --reload --port 8000
# → http://localhost:8000/docs

# 2) Frontend（另一个终端）
cd frontend
npm install
cp .env.example .env
npm run dev
# → http://localhost:5173
```

### Docker Compose（推荐起 MySQL + Redis）

```bash
cp docker/.env.example docker/.env
docker compose up -d mysql redis    # 只起基础设施
# backend / frontend 用本地命令跑，享受热重载
```

要全套容器化（含 backend / frontend / nginx）：

```bash
docker compose --profile prod up -d
```

---

## 目录结构

```
alphahunter/
├── backend/                # FastAPI + SQLAlchemy 2.0 async + Alembic
│   ├── src/alphahunter/
│   ├── tests/
│   ├── alembic/
│   ├── pyproject.toml
│   └── README.md
├── frontend/               # Vue 3.5 + TS 5 + Vite 6 + Element Plus
│   ├── src/
│   ├── tests/
│   ├── vite.config.ts
│   └── README.md
├── docker/                 # Dockerfile + nginx.conf + mysql init
├── docs/                   # 架构 / API / 数据源 / 运维
│   └── ARCHITECTURE.md     # 主设计文档（v1.0）
├── docker-compose.yml
├── AGENTS.md               # AI agent 协作规约
├── README.md               # 本文件
├── LICENSE                 # MIT
├── .editorconfig
└── .gitignore
```

---

## 文档

| 文档 | 内容 |
| --- | --- |
| [`docs/ARCHITECTURE.md`](./docs/ARCHITECTURE.md) | 架构 v1.0：技术栈、模块、Schema、API、路线图 |
| [`backend/README.md`](./backend/README.md) | 后端启动、测试、迁移、代码质量 |
| [`frontend/README.md`](./frontend/README.md) | 前端启动、类型检查、构建、代理 |
| [`AGENTS.md`](./AGENTS.md) | AI agent 协作规约（worktree / commit / 分块迭代） |

Phase 1 之后陆续补：`docs/API.md`（自动从 OpenAPI 生成）、`docs/DATA-SOURCES.md`（akshare/tushare 速查）、`docs/RUNBOOK.md`（运维）。

---

## 技术栈速查

| 层 | 选型 |
| --- | --- |
| Backend | Python 3.14 · FastAPI · SQLAlchemy 2.0 async · Alembic · Pydantic v2 · loguru · APScheduler |
| Frontend | Vue 3.5 · TypeScript 5 · Vite 6 · Pinia · Vue Router 4 · Element Plus · ECharts 5 · vue-echarts |
| Database | MySQL 8.0（utf8mb4） |
| Cache | Redis 7 |
| ML | scikit-learn（基线 RF/XGB）→ PyTorch（进阶 LSTM/Transformer） |
| 数据源 | akshare（主）· tushare pro（备） |
| LLM 增强 | 复用 Mavis skill（`stock-investment-advisor` / `stock-financial-analysis`），**不引入 LLM API 依赖** |
| 部署 | Docker + docker-compose（首期）· Nginx · 监控后续接 Prometheus + Grafana |

---

## License

MIT — 详见 [LICENSE](./LICENSE)。
