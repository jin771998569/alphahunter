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
| 后端语言 | **Go 1.22+**（Gin + GORM + Viper + Zap，目录结构参考 gin-vue-admin） |
| 后端路径 | `server/`（Go module `alphahunter`，main: `server/main.go`） |
| 前端 | Vue 3 + TS 5 + Vite + Element Plus + ECharts |
| 前端路径 | `frontend/src/`，`@` 别名 → `src/` |
| 仓库布局 | 单仓，`server/` + `frontend/` + `docs/` + `docker/` |
| 包管理 | go modules（backend）· npm（frontend） |
| 测试 | go test（backend）· vitest（frontend） |
| 部署 | Docker + docker-compose |
| 数据库 | MySQL 8（生产 / docker）/ SQLite（本地 dev，仅测试用） |
| 缓存 | Redis 7（生产 / docker） |

**架构文档**：[`docs/ARCHITECTURE.md`](./docs/ARCHITECTURE.md)（Go 版本待重写）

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

**worktree 命名约定**（2026-06 起）：

- 一个特性一个 worktree，命名 `g<N>-<scope>`（如 `g0-go-scaffold`、`g1-models`、`g2-source`、`g18.x-depth-aggregate`、`g22.8-housekeep-config`）
- kebab-case 避免路径斜杠
- 走过的 phase 合并到 main 后**及时清理 worktree + branch**（G22.9 housekeeping）—— `git worktree remove --force` + `git branch -D`，避免 `git worktree list` 列表噪音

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

---

## 3. 命令速查

### 3.1 Backend (Go)

```bash
cd server
go mod tidy                            # 整理依赖
go build ./...                         # 编译
go run .                               # 启动（占位 main：打印 hello）
go test ./...                          # 跑测试
go vet ./...                           # 静态检查
make build                             # 输出到 ./bin/alphahunter
make run                               # 同 go run .
make test
make lint
```

**重要约束**：

- **不要 fork gin-vue-admin 当基础** —— 项目用 BSL 1.1 授权，alphahunter 个人非商用 OK，但目录结构 / 命名约定参考即可，**所有 Go 代码自己写**
- 启动入口是 `server/main.go`，所有 initialize 函数从 `initialize/` 包按顺序调用
- 全局状态（DB、Redis、Config、Logger）放 `global/` 包，初始化由 `initialize/` 包负责
- 配置用 **Viper** 加载 `server/config.yaml`，本地 override 用 `config.local.yaml`（gitignored）
- DB 用 **GORM**（gorm.io/gorm + gorm.io/driver/mysql），启用 `*sql.DB` 的连接池配置
- 日志用 **Zap**（go.uber.org/zap），开发期 console encoder，生产期 JSON encoder
- API handler 在 `api/v1/`，业务逻辑在 `service/`，模型在 `model/`（含 `request/` `response/` DTO）
- 调度器（Phase G+）放 `jobs/`，由 `initialize/scheduler.go` 起 robfig/cron
- 数据源（akshare / tushare）放 `source/`，HTTP 调用而非绑死 SDK（避免 Python-only 包）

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
- 后端代理：`vite.config.ts` 把 `/api` 和 `/ws` 代理到 `http://localhost:8888`（Go server 默认端口）

### 3.3 Docker

```bash
docker compose up -d mysql redis      # 起基础设施（已用 owner 自管的 mysql8_dev 容器可跳过）
docker compose down                   # 停
docker compose down -v                # 销毁数据卷
```

---

## 4. 阶段与边界（**重要**）

Go 重启后的阶段划分（2026-06-27 起）：

- **G0.1** ✅ scaffold —— go.mod + main.go 占位 + server/ 目录树
- **G0.2** —— initialize（Viper + GORM + Redis + Zap + global）
- **G0.3** —— `/health` 端点 + 最小 router + CORS
- **G1** —— 模型迁移（SQLAlchemy models → GORM models，19 张表）
- **G2** —— 数据源（akshare / tushare HTTP client）
- **G3** —— 调度器（robfig/cron + jobs + JobLog 落库）
- **G4** —— 行情 API（kline / quote / index_basic / industry）
- **G5** —— 基本面 API（financial_* 4 张表）
- **G6** —— 技术分析 / 预测
- **G7** —— 用户 / 自选 / 组合 / 回测
- ...

**agent 越界检查**：
- 写代码前先确认该 Phase 的范围，**不要顺手把后续 Phase 的功能做了**
- 看到空目录（带 `.gitkeep` 的 `core/` `service/` `router/` 等）时不要填，那是后续阶段的事
- 例外：当前 Phase 必需的子模块才实现

---

## 5. 必读章节（agent 第一次接手必看）

1. `docs/ARCHITECTURE.md` —— Go 重启后待重写，旧版（Python 时代）作 history
2. `docs/GOTCHAS.md` —— 项目级 gotcha 集中地（GORM zero-value default / source.Manager 注入等踩过的坑）
3. `server/main.go` —— 入口模板
4. `server/config.yaml` —— 配置 schema
5. `server/README.md` —— Go server 启动说明
6. `server/Makefile` —— 常用 make target
7. `frontend/src/main.ts` —— 前端入口
8. `frontend/src/api/http.ts` —— Axios 封装
9. `frontend/vite.config.ts` —— Vite 代理配置（联调后端用）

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

---

## 7. 策略 spec 约定（docs/strategies/）

策略规则落成机器可读 YAML，存到 `docs/strategies/`，作为后续回测引擎输入。
**当前状态**：`DRAFT`，未回测、未实盘验证，不构成买卖建议。

### 7.1 命名

- 通用规则 base：`<market>-<period>-<style>-v<N>.yaml`
  - 例：`a-share-midterm-trend-v1.yaml`
- 板块 overlay：`<market>-<period>-<style>-<sector>-v<N>.yaml`
  - 例：`a-share-midterm-trend-newenergy-v1.yaml`
- 版本号跟随 spec 主体变更（同分支下的字段调整不升 v，加新章节或 breaking change 升 v）

### 7.2 Overlay 合并语义

overlay 文件用 `extends` 指向 base，按 base + overlay 模式合并：

```yaml
extends: a-share-midterm-trend-v1.yaml
overrides:    # 标量字段直接覆盖；数组字段整体替换
additions:    # 标量路径写入新字段；数组路径追加到原数组
removals:     # 标量路径置 true 即从 base 删除
```

- 合并优先级：**overlay > base**
- 路径语法：点号分隔（`stock_filter.liquidity.avg_amount_20d_min`）
- 合并规则必须在 overlay 文件头 `merge_semantics` 字段写明，**回测引擎按这个实现**，不要各自解读

### 7.3 章节最小集

每个 spec 至少包含以下章节（缺失视为不完整）：

| 章节 | 说明 |
| --- | --- |
| `meta` | 名称 / 版本 / 状态 / 作者 / 市场 / 周期 / 回撤约束 |
| `*_filter` | 大盘过滤 + 个股过滤（流动性 + 基本面） |
| `entry` | 趋势判定 + 触发 + 资金面确认 |
| `position` | 单笔公式 + 加减仓 + 总仓位 + 分散度 |
| `take_profit` | 分批 + 移动 + 结构止盈 |
| `stop_loss` | 结构 + ATR + 时间三重止损 |
| `risk_event` | 无条件次日清仓的硬触发清单 |
| `monitoring` | 日终 / 周度 / 月度复盘规则 |
| `capital_assumptions` + `execution` | 起点资金、税费、滑点、T+1 等 |
| `red_lines` | 绝不（向下加仓、空头市开仓、…） |
| `known_weaknesses` | 已知弱项（不免疫假突破、依赖大盘过滤…） |
| `backtest_meta` | 所需数据 / benchmark / 指标 / 样本切分 |
| `changelog` | 版本 + 日期 + 作者 + 变更摘要 |

### 7.4 状态机

`meta.status` 必须是以下之一，**状态升级走单独 commit 记录 changelog**：

```
draft → backtested → paper → live
         ↑              ↓
         └── 失败回退 ───┘
```

- `draft`：设计阶段，未跑数据
- `backtested`：有样本内/外测试结果
- `paper`：sim 跑过 ≥ 50 笔
- `live`：实盘，跟踪 ≥ 3 个月

### 7.5 agent 越界检查

- **写新板块 overlay 前先看 v1 通用规则是否缺基础字段**（如果缺，先改 v1 再加 overlay；避免 overlay 自己造通用字段）
- **spec 是配置不是代码** —— 计算/回测逻辑放 `server/`，spec 写规则和阈值
- **改 spec 必走 worktree**（§1），merge 前 owner review
- **不要主动 push origin**（§1）
- **改 spec 时同步更新 `changelog` 和 `known_weaknesses`**——回测后发现的真实弱项要写进文件，不要只在聊天里讨论