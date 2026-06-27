# AGENTS.md

> 给 AI 编码 agent（Codex / OpenCode / Cursor / Devin 等）阅读的协作规约。
> 人类 owner 也能看，但目的不是给你讲怎么用 Git，而是让 agent 跟 owner 协作时少踩坑。

---

## 0. 项目速查

| 项 | 值 |
| --- | --- |
| 代号 | `alphahunter` |
| 用途 | 个人量化研究 + 投研辅助（A 股为主） |
| Owner | 金亚峰 `<jinyafeng@zhoupdata.com>` |
| 主分支 | `main` |
| 主语言 | Python 3.14 + TypeScript 5 |
| 主包路径 | `backend/src/alphahunter/`（src layout，PYTHONPATH=`backend/src`） |
| 前端路径 | `frontend/src/`，`@` 别名 → `src/` |
| 仓库布局 | 单仓，backend/frontend 分目录，各自有 .gitignore + .venv/node_modules |
| 包管理 | uv（backend）· npm（frontend） |
| 测试 | pytest（backend）· vitest（frontend） |
| 部署 | Docker + docker-compose |

**详细架构**：必读 [`docs/ARCHITECTURE.md`](./docs/ARCHITECTURE.md)。

---

## 1. 分支与 worktree 习惯（**重要**）

owner 用 git worktree 隔离分支：

- worktree 路径：`<repo>/.worktrees/<branch>/`
- 一个特性一个 worktree
- agent 卡住 / 跑崩时，owner 直接接手同一个 worktree 继续干

**agent 的责任**：
- 不要在主仓根目录直接写代码；先 `git worktree add .worktrees/<branch-name> -b <branch-name>`
- worktree 名用 kebab-case（避免路径里的斜杠）
- 一个 worktree 只做一个特性的子集
- **不要主动 `git push origin`**——owner 自己推

---

## 2. 分块迭代 + commit 习惯

- 一个特性拆成 N 个**独立** commit，每块停下让 owner review 再走下一块
- 例外：owner 说"自动完成"时，一次性跑完所有块，最后一次 commit + 报告

**commit author 固定**：

```bash
git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "..."
```

> 不要改 git config（global / local / system 都不许）。每次 commit 用 `-c` 一次性传入。

**commit message 风格**（conventional）：

```
<type>(<scope>): <subject>

<body>

<footer>
```

- `type`: `feat` / `fix` / `docs` / `refactor` / `test` / `chore` / `perf`
- `scope`（可选）: `backend` / `frontend` / `docker` / `docs` / `db` / `ml` ...
- `subject`: 英文，1 行，祈使句，首字母不大写，结尾无句号
- `body`: 解释 *为什么*，不解释 *做了什么*（diff 自己看得见）
- 引用架构文档的章节时用 `§X` 或 `Phase N`

**好的例子**：

```
feat(backend): add akshare stock list sync

akshare.stock_zh_a_spot_em() returns ~5400 rows. Wrap in async
AkshareSource and schedule weekly Sunday 00:00 via APScheduler.

Refs: ARCHITECTURE.md §6.1
```

---

## 3. 命令速查

### 3.1 Backend

```bash
cd backend
uv sync --extra dev                   # 装依赖（含 dev extras）
uv run pytest                          # 跑测试
uv run pytest -k health                # 单个
uv run ruff check .                    # lint
uv run ruff format .                   # format
uv run mypy src                        # type check（strict）
uv run uvicorn alphahunter.main:app --reload --port 8000
uv run alembic revision --autogenerate -m "msg"   # 生成迁移
uv run alembic upgrade head
```

**重要约束**：
- `pythonpath = ["src"]` 已在 `pyproject.toml` 的 `[tool.pytest.ini_options]` 配好，测试时**不要**手写 `PYTHONPATH=src`
- 不要装 `pandas-ta`——它依赖的 `llvmlite` 还没发 Python 3.14 wheel。技术指标代码留到 Phase 3 启用时再加
- 类型注解用 `from __future__ import annotations`，避免 forward ref 问题

### 3.2 Frontend

```bash
cd frontend
npm install
npm run dev                # http://localhost:5173
npm run type-check         # vue-tsc --noEmit
npm run build              # type-check + vite build
npm test                   # vitest run
npm run lint
```

**重要约束**：
- Element Plus 走 `unplugin-vue-components` + `ElementPlusResolver` 自动按需注册，**不要**在 vue 文件里手动 `import { ElButton } from 'element-plus'`
- vitest config 故意不引入 AutoImport / Components 插件（避免 dev-only 插件在 collect 阶段触发 element-plus CSS 解析），新增测试时只在 `tests/**` 写
- Axios 实例在 `src/api/http.ts`，所有 API 调它，**不要**在视图里直接 `import axios`

### 3.3 Docker

```bash
cp docker/.env.example docker/.env
docker compose up -d mysql redis    # 起基础设施
docker compose down                  # 停
docker compose down -v               # 销毁数据卷
docker compose --profile prod up -d  # 含 nginx（Phase 10 启用）
```

---

## 4. 阶段与边界（**重要**）

每个 Phase 的边界在 [`docs/ARCHITECTURE.md` §9](./docs/ARCHITECTURE.md#9-实施路线图分块迭代)。

**agent 越界检查**：
- 写代码前先确认该 Phase 的范围，**不要顺手把后续 Phase 的功能做了**
- 看到"占位文件"（`core/db.py` / `core/redis.py` / `core/scheduler.py` / `services/` / `api/ws/` 等）时不要填，那是后续阶段的事
- 例外：当前 Phase 必需的子模块才实现

**遇到 llvmlite / numba 等 3.14 wheel 没发的包**：
- 跳过该包，相关功能移到能跑通 3.14 的后续阶段
- pyproject.toml 注释里说明原因 + 何时再加

---

## 5. 必读章节（agent 第一次接手必看）

1. `docs/ARCHITECTURE.md` §1 项目定位 · §2 技术栈 · §5 数据库 Schema · §6 核心模块 · §9 路线图
2. `backend/src/alphahunter/main.py` —— FastAPI 入口模板
3. `backend/src/alphahunter/config.py` —— 配置加载（pydantic-settings）
4. `frontend/src/main.ts` —— 前端入口
5. `frontend/src/api/http.ts` —— Axios 封装
6. `frontend/vite.config.ts` —— Vite 代理配置（联调后端用）

---

## 6. 反馈通道

agent 做完一块 → 给 owner 一份结构化报告：

```
## Phase X.Y 收工

| 项 | 结果 |
| --- | --- |
| commit | <hash> <message> |
| 范围 | N 个文件，+/-M 行 |
| 验证 | <test/lint/build/dev server 状态> |

**关键决策**：...
**已知包袱 / TODO**：...
**下一块预告**：...
```

owner 看完点头 → agent 走下一块。
