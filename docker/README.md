# alphahunter · Docker / 基础设施

本目录放 Docker 镜像构建与编排配置。

## 文件

| 文件 | 用途 |
| --- | --- |
| `docker-compose.yml` | MySQL 8.0 + Redis 7 + backend + frontend + nginx（nginx 用 `profiles: ["prod"]` 隔离） |
| `backend.Dockerfile` | Python 3.14 + uv 装依赖，挂载源码走 dev mode `uvicorn --reload` |
| `frontend.Dockerfile` | Node 22 + npm 装依赖，挂载源码走 dev mode `npm run dev` |
| `nginx.conf` | 反代配置（Phase 10 启用，prod profile 下生效） |
| `mysql/init/` | MySQL 首次启动 init 脚本（Phase 1 起放建表 SQL） |
| `.env.example` | docker-compose 环境变量样例 |

## 典型用法

```bash
# 复制环境变量
cp docker/.env.example docker/.env

# 只起 MySQL + Redis，backend / frontend 走本地命令（推荐开发期）
docker compose up -d mysql redis

# 全套容器化（含 backend / frontend / nginx，prod profile 才会起 nginx）
docker compose --profile prod up -d

# 关
docker compose down

# 销毁数据卷
docker compose down -v
```

## 后端容器内联调

backend 容器把 `./backend/src` / `./backend/alembic` / `./backend/alembic.ini` 挂进去，
本地改代码直接热重载，**不需要**重建镜像。

## 镜像层缓存策略

- backend：`pyproject.toml` + `uv.lock` 先 COPY，`uv sync --frozen` 装依赖；源码后 COPY
- frontend：`package.json` + `package-lock.json` 先 COPY，`npm install` 装依赖；源码后 COPY（实际由 volume 覆盖）
- 改源码不会触发依赖重装

## Phase 10 上线时要做的事

- backend Dockerfile 改 multi-stage（builder + runtime），runtime 镜像用 `python:3.14-slim` 不带 build-essential
- frontend Dockerfile 改 multi-stage：node:22-alpine build + nginx:alpine serve
- docker-compose 加 prod profile + env 文件分 prod / dev
- 加 `nginx` 强制 https / gzip / 缓存策略
- 加 prometheus + grafana 监控
