# alphahunter · PM 首次 onboard · 路线图细化 + 第一迭代建议

> 作者：`alphahunter-pm` rein
> 日期：2026-06-27
> 适用：owner 金亚峰 / 后续接手 PM-RD-QA 的同事
> 状态：onboard 完成，待 owner 拍板第一刀

---

## 1. 现状盘点（按 AGENTS.md §1/§4 视角）

### 1.1 git worktree 总览（来自 `git worktree list`）

| 路径 | 分支 | HEAD commit | 备注 |
|---|---|---|---|
| `<repo>` | `main` | `fe6afa2` chore(harness) | 仓根，目前 Go 时代 worktree **全部未合 main** |
| `.worktrees/g0-go-scaffold` | `g0-go-scaffold` | `609e8c4` | G0 完整 + G1 模型迁移 4 批 |
| `.worktrees/g1-market-equity-analysis` | `g1-market-equity-analysis` | `d52d696` | G1.1 服务骨架 + G1.2a 市场宽度 |
| `.worktrees/g2-data-source` | `g2-data-source` | `4e308e1` | G2 数据源（akshare + tushare） |
| `.worktrees/g3-scheduler-jobs` | `g3-scheduler-jobs` | **`9870310`** | **G3 已实做**（scheduler+jobs+stock_list_sync+job_log）|
| `.worktrees/phase0-scaffold` ... `phase11-scheduler-lifespan` | 8 个 phase* 分支 | — | **archive**（Python 时代快照，按 AGENTS.md §1 **不动**）|

### 1.2 关键发现（必须让 owner 知道）

1. **`g3-scheduler-jobs` 实际已经实做完成。** HEAD `9870310` 的 commit message 是 `feat(backend): wire scheduler + jobs (stock_list_sync + job_log)`。我没用 `git log --all` 之前只看到 `f42fac5`，以为 G3 还没开干 —— 这是误判，**G3 的核心工作已完成**，AGENTS.md §4 的"G3 调度器"那一行需要更新为 ✅。
2. **4 个 Go 时代 worktree 都基于同一 base `02bcc84`**（`feat(backend): switch from Python to Go, Phases G0-G1, MVP stack`），互相分叉无合并。`git log --graph --all --decorate` 完整图见 §1.4。
3. **`g3-scheduler-jobs` 有 1 个 untracked 文件** `server/api/v1/scheduler.go`（在 `.worktrees/g3-scheduler-jobs/` 下，`git status` 报 `??`）。RD 还没 `git add`，可能是下个 commit 的预热 —— **需要 RD 确认意图**。
4. **`server/` 在 main 仓根的目录树**（main HEAD）：包含 `initialize/{config,gorm,log,redis,router}.go` + `model/{stock,kline,industry,index_basic,quote_realtime,financial,forecast,user}.go` + `api/v1/{health,stock}.go` + `source/{akshare,tushare}/` + `jobs/`(空)。这是 4 个 worktree 在 main 上**尚未合并的代码总和**（每个 worktree 的代码经过 checkout 后合并到 main 仓根目录）。
5. **AGENTS.md §4 G3 描述未更新**：原文"robfig/cron + jobs + JobLog 落库"已经全部实现（G3 HEAD `9870310`），需要 PM/owner 决定是否把状态从"未开始"改成"✅ 完成，待整合"。

### 1.3 各 Phase 真实进度表

| Phase | 范围 | 状态 | 证据（commit / 文件） |
|---|---|---|---|
| G0.1 scaffold | Go module + gin 入口 + 目录树 | ✅ | `97a6b78`（4 个 worktree 共用 base） |
| G0.2 initialize | Viper + GORM + Redis + Zap + global | ✅ | `b5b8d91`（在 g0）；g3 独立重做 `initialize/{config,gorm,log,redis,router,scheduler,source_manager}.go` |
| G0.3 `/health` | endpoint + CORS + minimal router | ✅ | `4cdc239`（仅在 g0 分支）|
| G1 模型迁移 | 19 张表 SQLAlchemy → GORM | ✅ 4 批 | `6bfac6b` market / `3c3e90c` financial / `609e8c4` forecast+user（仅在 g0 分支）|
| G1.1 市场分析服务 | `service/market_analysis/` 骨架 | 🚧 部分 | `7b02de7`（g1 分支；g0/g2/g3 没这份代码）|
| G1.2a 市场宽度 | market breadth models + Source ext | 🚧 部分 | `d52d696`（g1 分支）|
| G2 数据源 | Source interface + akshare + tushare + Manager | ✅ | `9ecfe5c` Source interface（g1/g2 共用）；`35c01b0` akshare（g2）；`4e308e1` tushare（g2）；`f42fac5` data-source layer（g3）|
| G3 调度器 | robfig/cron + jobs + JobLog + initialize 接入 | ✅ 实做完成 | `9870310`（g3 分支，含 `core/scheduler.go` `jobs/{job_log,stock_list_sync}.go` `initialize/scheduler.go` `initialize/source_manager.go`）|
| G4 行情 API | kline / quote / index_basic / industry API | ❌ 未开始 | `server/api/v1/` 只有 `health.go` `stock.go`，无 kline/quote/realtime endpoint |
| G5 基本面 API | financial_* 4 张表的 API | ❌ 未开始 | `server/model/financial.go` 已迁移，但 `api/v1/` 没对应 handler |
| G6 技术分析 / 预测 | 技术指标 / 形态 / 预测 / ML | ❌ 未开始 | `service/` 空目录（仅 `stock_list_sync.go` 在 jobs/，不在 service/）|
| G7 用户 / 自选 / 组合 / 回测 | user/watchlist/portfolio/position 模型已迁移，service/api 全空 | ❌ 未开始 | `server/model/user.go` 已有；`api/v1/stock.go` 仅有占位 |

### 1.4 git graph（精简版）

```
* 9870310 (g3-scheduler-jobs) feat(backend): wire scheduler + jobs (stock_list_sync + job_log)
| * d52d696 (g1-market-equity-analysis) feat(backend): add market breadth models + Source interface extension + mock
| * 7b02de7 feat(backend): add market_analysis service skeleton (Phase G1.1)
|/|
* | f42fac5 feat(backend): add data-source layer (Phases G2.1-G2.3)
| | * 4e308e1 (g2-data-source) feat(backend): add tushare source for financial-domain APIs
| | * 35c01b0 feat(backend): add akshare source via eastmoney push2 HTTP
| |/
| * 9ecfe5c feat(backend): define Source interface + Manager with fallback chain
|/
* 02bcc84 feat(backend): switch from Python to Go (Phases G0-G1, MVP stack)
| * 609e8c4 (g0-go-scaffold) feat(backend): port forecast + user tables to GORM models
| * 3c3e90c feat(backend): port financial-domain tables to GORM models
| * 6bfac6b feat(backend): port market-domain tables to GORM models
| * 4cdc239 feat(backend): add /health endpoint + minimal router + CORS
| * b5b8d91 feat(backend): wire up config + db + redis + logger via initialize/
| * 97a6b78 feat(backend): switch from Python to Go, init gin-vue-admin style scaffold
|/
* 68c3169 (phase11-scheduler-lifespan) ...
* 25e5207 feat: integrate Phase 0-10 (alphahunter MVP stack)
* 39b14a8 docs: init architecture v1.0
```

> 注意：main HEAD `fe6afa2` 是 `chore(harness): add 3-rein ...` —— **所有 Go 时代 commits 都在 worktree 分支上，没合 main**。

### 1.5 `docs/` 现状

`ls docs/` → 只有 `ARCHITECTURE.md` 一份（**Python 时代 v1.0**），提到 FastAPI/SQLAlchemy/APScheduler/uvicorn。Go 重启后**未重写**。

按 ARCHITECTURE.md §11，Phase 1 之后需要补的文档：
- `docs/API.md`（Go 时代可从 OpenAPI 自动生成）
- `docs/DATA-SOURCES.md`（akshare/tushare 速查）
- `docs/RUNBOOK.md`（运维）

**都还没建**。

---

## 2. Phase 路线图细化（基于 AGENTS.md §4 + 现状修正）

> 命名约定保持 AGENTS.md 原状：`g<N>-<scope>`。状态列 `✅/🚧/❌` 含义同上 §1.3。

### G0 — scaffold + initialize + /health（**已完成，待整合**）
- **G0.1 scaffold**：go.mod + `server/main.go` 占位 + 目录树。✅（`97a6b78`，所有 Go worktree 共用 base）
- **G0.2 initialize**：Viper + GORM + Redis + Zap + `global/` 单例。✅（`b5b8d91` 在 g0；g3 分支独立重做 `initialize/*.go`）
- **G0.3 `/health` + minimal router + CORS**：✅（`4cdc239`，仅 g0）
- **用户故事雏形**：作为 owner，启动 `go run .` 后能在 `http://localhost:8888/health` 看到 `{"status":"ok"}`，并确认 MySQL/Redis 连接正常。
- **AC 雏形**：
  - Given 启动服务，When GET `/health`，Then 返回 200 + `{"status":"ok","db":"up","redis":"up"}`
  - Given MySQL 不可用，When GET `/health`，Then 返回 503 + db 字段 `down`（不 panic）
  - Given 配置文件不存在，When 启动，Then 退出非 0 且打印明确错误

### G1 — 模型迁移（19 张表）+ 市场分析服务
- **G1.a 模型迁移**：stock / kline_daily / kline_30m / quote_realtime / index_basic / industry / financial_income / financial_balance / financial_cashflow / financial_indicator / prediction / model_training / industry_snapshot / user / watchlist / portfolio / position / job_log（共 18 张业务表 + job_log = 19 张）。✅ 4 批完成（`6bfac6b` / `3c3e90c` / `609e8c4` 在 g0 分支）
- **G1.b 市场分析服务骨架**：🚧 部分（`7b02de7` 仅 g1）+ 市场宽度（`d52d696` 仅 g1）
- **用户故事雏形**：作为 owner，能用 `alphahunter` CLI / API 拿全市场股票列表 + 按行业聚合的"涨停家数 / 连板高度 / 主力净流入"快照。
- **AC 雏形**：
  - Given 系统运行，When 调用 `GET /api/v1/stocks?market=SH&is_active=true`，Then 返回分页 stock 列表（page=1, page_size=20 默认）
  - Given 调用 `GET /api/v1/analysis/breadth?date=YYYY-MM-DD`，Then 返回当日"涨停 / 跌停 / 炸板率 / 连板高度"四指标
  - **不做的**：行业成分股权重、龙虎榜（这些是 G5 的范围）

### G2 — 数据源层
- **Source interface**：✅（`9ecfe5c`，g1/g2/g3 共用）
- **akshare 实现**（eastmoney push2 HTTP）：✅（`35c01b0` g2）
- **tushare 实现**（financial-domain）：✅（`4e308e1` g2）
- **Manager fallback chain**：✅（`f42fac5` g3）
- **用户故事雏形**：作为服务，能统一通过 `Source.FetchStockList() / FetchKLineDaily() / FetchFinancialIncome() ...` 拿数据，akshare 失败自动 fallback tushare。
- **AC 雏形**：
  - Given akshare 返回 200，When 调 `FetchStockList()`，Then 走 akshare
  - Given akshare 返回 transient error，When 调 `FetchFinancialBalance()`，Then 自动 fallback 到 tushare（**注意**：`9870310` 修了 `source/errors.go` 的 `IsTransient` 让 `ErrNotImplemented` 也算 transient，这是为了让 akshare 的 "未实现" 接口能 fallback）
  - Given 两个 source 都失败，When 调 `FetchStockList()`，Then 返回最后错误并写 `job_log`

### G3 — 调度器 + 任务日志（**已完成，待整合**）
- `robfig/cron/v3` 包装：`core/scheduler.go`（`9870310`）
- `jobs/job_log.go` RunWithLogging 装饰器：插入 running 行 → 跑函数 → 更新 success/failed + records_affected + error_message（TEXT 截断 65000 字节）
- `jobs/stock_list_sync.go`：每周日 00:00 跑，拉全市场股票列表 upsert 到 stock 表（`ON CONFLICT (ts_code) DO UPDATE`，批次 200）
- `initialize/scheduler.go`：从 `config.yaml` 的 `scheduler.jobs` 列表构建 + 按 name 派发到 factory（目前只 wire 了 `stock_list_sync`；`financial_sync` 等列了 TODO for G4-G6）
- `initialize/source_manager.go`：主 akshare + 备用 [tushare]，存到 `global.AH_SOURCE_MGR`
- `main.go` bootstrap 链：`InitConfig → InitLogger → InitGorm → InitRedis → InitSourceManager → InitRouter → InitScheduler + Start`，优雅停机先停 scheduler 再停 HTTP
- **用户故事雏形**：作为 owner，启动服务后，scheduler 在 lifespan 里跑，到周日 00:00 自动同步 stock 列表到 MySQL，`job_log` 表有完整 running/success 行。
- **AC 雏形**：
  - Given 配置 `scheduler.jobs: [{name: stock_list_sync, spec: "@weekly", enabled: true}]`，When 启动，Then 看到日志 `job stock_list_sync scheduled @weekly, next=...`
  - Given 手动 `curl POST /admin/jobs/stock_list_sync/run`（如果实现了该 admin endpoint），When 触发，Then job_log 表新增一行 status=running → 跑完 status=success
  - Given job 抛 panic，When 触发，Then job_log 记录 status=failed + error_message + 服务不挂
- **不做的**：admin endpoint（admin API 是 G4 范围）；WS 进度推送（`/ws/job/{job_id}`，ARCHITECTURE.md §7 提到的，留到 G7）

### G4 — 行情 API（**下一阶段，未开始**）
- K 线查询 API（GET `/api/v1/stocks/{code}/kline?period=daily|30m&start=&end=&adj=`)
- 实时行情 API（GET `/api/v1/market/realtime?codes=` + Redis 3s TTL 缓存）
- 指数 / 板块列表 API（GET `/api/v1/market/indices`、`/api/v1/market/sectors`）
- WebSocket 推送（`/ws/market?codes=...` 订阅制）
- 前端 Dashboard 实时行情看板
- **用户故事雏形**：作为 owner 打开 Dashboard，能看到自选股实时报价 + 大盘指数实时刷新 + 点击进入个股详情看 K 线。
- **AC 雏形**：
  - Given 调用 `GET /api/v1/stocks/600519.SH/kline?period=daily&start=20260101&end=20260627`，Then 返回日 K 线数组（OHLCV + 复权因子）
  - Given 实时行情 last update < 3s，When 调 `GET /api/v1/market/realtime?codes=600519.SH,000001.SZ`，Then 返回最新价 + 涨跌 + 换手率
  - Given WS 客户端连上 `/ws/market?codes=600519.SH`，When 服务每 3s 拉一次 akshare，Then 客户端收到 `{code, price, snapshot_time}` JSON
  - **不做的**：分钟级 K 线（5m/1m，留到 G6）；L2 深度（券商源）

### G5 — 基本面 API
- 4 张财务表已有 GORM 模型，**需要**：akshare 采集 service（财务数据采集）+ 4 个 GET endpoint + 杜邦分析 service
- `GET /api/v1/stocks/{code}/financial?report_date=` 返回三表 + 关键指标
- `GET /api/v1/analysis/{code}` 综合分析（技术 + 基本面）
- **用户故事雏形**：作为 owner，在个股详情页能看到最近 4 个季度的营收 / 净利润 / ROE / 毛利率趋势。
- **AC 雏形**：
  - Given 调用 `GET /api/v1/stocks/600519.SH/financial?report_date=2025-12-31`，Then 返回 income + balance + cashflow + indicator 4 张表
  - Given `job_log` 有 financial_sync 成功记录，When 查 stock.financial_income，Then 数据非空
  - **不做的**：同行业对比 / 排名（放 G5.1 留到 G6 后段）

### G6 — 技术分析 + AI 预测
- 技术指标（MA/EMA/MACD/RSI/KDJ/BOLL/CCI）—— Go 时代需要选 `gonum` 或 `go-talib`（PM 决策点，建议 `gonum/plot` 做图 + 自实现指标计算避免 CGo）
- 形态识别（金叉死叉 / 头肩 / 双底）—— 简单 rule-based 起步
- 综合信号评分 -100 ~ +100
- ML 基线：RandomForest + XGBoost（Go 实现可选 `golearn` 或调 Python sidecar；**推荐初期用 sidecar**，理由：sklearn 生态成熟，避免重造）
- 模型训练记录入 `model_training` 表 + 推理 API `GET /api/v1/forecast/{code}?horizon=1|5|20`
- **用户故事雏形**：作为 owner，能看到"近 5 日看涨概率 Top 20"排行 + 单股预测卡片（涨跌 + 概率 + 置信区间 + 解释）。
- **AC 雏形**：
  - Given 调 `GET /api/v1/forecast/600519.SH?horizon=1`，Then 返回 `{direction: up, prob_up: 0.62, prob_down: 0.38, predicted_return: 1.2%, confidence: 0.55}`
  - Given 模型 `rf_v1` 训练完成，When 查 `model_training`，Then metrics JSON 包含 acc/f1/auc
  - **不做的**：PyTorch LSTM/Transformer（推到 G6 后段）

### G7 — 用户 / 自选 / 组合 / 回测
- JWT 鉴权（access 30min + refresh 7d）
- 自选股分组 + 拖拽排序
- 持仓管理（增删 + 成本计算 + 浮动盈亏）
- 组合收益跟踪（市值 / 收益率 / Sharpe）
- 回测引擎（事件驱动，双均线 / MACD / 海龟 / 布林带模板）
- 性能指标（年化 / 最大回撤 / 夏普 / 胜率 / 盈亏比）
- **用户故事雏形**：作为 owner，能登录后建组合 → 选股 + 配权 → 看日收益曲线 → 跑双均线策略回测，看 Sharpe / 最大回撤。

---

## 3. 第一迭代建议（**单一推荐项**）

### 3.1 推荐：**先整合 4 个 Go 时代 worktree → 开一条 mainline，再开 G4**

**推荐项**：
- **第一刀 = `g-mainline-integration` 整合 worktree**，把 g0/g1/g2/g3 的 4 个分叉 commits 合并成一条 mainline，作为后续 G4+ 的基础。
- 推荐 base 选 **`g3-scheduler-jobs` HEAD `9870310`**（理由：它最完整 —— 含 G0.1 + G2 + G3 + G1.1 部分服务骨架，唯独缺 g0 的 G0.2 initialize wireup + G0.3 /health + 4 批 G1 模型迁移，正好 cherry-pick 进来）。
- 然后 cherry-pick：`b5b8d91`（G0.2 initialize wireup）+ `4cdc239`（G0.3 /health）+ `6bfac6b` + `3c3e90c` + `609e8c4`（G1 模型 4 批）。
- 解决冲突点（重点关注）：`initialize/{router,scheduler,gorm,redis,log,config}.go`（g0 和 g3 各自有版本）+ `main.go`（g3 重写过 bootstrap 链）+ `global/`（g0 和 g3 都加了变量）。
- **owner 拍板后**，再开 `g4-market-api` worktree（基于整合后的 mainline HEAD）。

**理由（3 句话）**：
1. **整合是阻塞项**：4 个 worktree 都基于 base `02bcc84` 互相分叉无合并，现在任何一条分叉上做 G4，未来都要再做一次跨分支冲突解决 —— 越拖越痛。
2. **g3 HEAD `9870310` 是天然最佳 base**：它已经覆盖 G0.1 + G2 + G3 三块独立工作，比 g0 base `609e8c4`（只有 G0 + G1 模型）更靠近"可运行"状态，少做一次合并。
3. **分块迭代友好**：整合本身就是 1 个可 review 的"块"（建议 2-3 个 commit），符合 owner "每块 < 半天可 review" 的习惯；做完整合后，G4 就能在干净的 mainline 上单线推进。

**替代方案（一句话）**：
- 替代 = 不整合，直接基于 `9870310` 开 `g4-market-api`，把 G0.2/G0.3/G1 模型 cherry-pick 到 G4 worktree 内做。**不推荐**，因为跨 worktree 后续冲突面更大。

### 3.2 这一刀切多大

- **worktree 名**：`g-mainline-integration`（kebab-case，符合 `g<N>-<scope>` 约定；这里 N 用 `g` 因为它跨多个 Phase）
- **建议拆 2-3 个 commit**（每块独立可 review）：
  1. `chore(g0): merge g3 HEAD `9870310` as new base, resolve init/main.go conflicts`
     - 把 g3 HEAD 拉成新 base，确认 `server/{initialize,core,jobs}/` 全套就位
     - 处理 untracked `server/api/v1/scheduler.go`（要么 add 进这一步 commit，要么留到下个 commit）
  2. `feat(backend): cherry-pick G1 model migrations (market/financial/forecast/user) onto mainline`
     - 从 g0 cherry-pick `6bfac6b` `3c3e90c` `609e8c4`（3 批 GORM 模型）
     - 跑 `go build ./...` + `go vet ./...` 确认无冲突
  3. `feat(backend): add /health endpoint + minimal router init to mainline, smoke test green`
     - cherry-pick `b5b8d91`（G0.2 initialize wireup）+ `4cdc239`（G0.3 /health）
     - `curl http://localhost:8888/health` 200 + `{"status":"ok","db":"up","redis":"up"}`（MySQL `mysql8_dev` 必须已起，Redis 暂时 warn 不阻塞）
- **验证清单**（RD 自验 + PM 验收）：
  - [ ] `cd server && go build ./...` 0 error
  - [ ] `cd server && go vet ./...` 0 warning
  - [ ] `cd server && go test ./...` 全过（注意 `source/source_test.go` 现在有测试依赖）
  - [ ] `cd server && go run .` 启动后日志显示 `InitConfig OK → InitLogger OK → InitGorm OK → InitRedis WARN → InitSourceManager OK → InitRouter OK → InitScheduler OK → scheduler started, N jobs registered`
  - [ ] `curl localhost:8888/health` 200
  - [ ] `mysql -uroot -psmurf alphahunter -e "SELECT COUNT(*) FROM stock"` 至少 1 条（`stock_list_sync` 跑过一次后）
  - [ ] `mysql -uroot -psmurf alphahunter -e "SELECT * FROM job_log ORDER BY started_at DESC LIMIT 5"` 看到 stock_list_sync 的成功记录

### 3.3 整合完成后第二刀预告

`g4-market-api`：kline / quote / realtime / index / sector / industry API + WS 推送 + Dashboard 前端。**不在本次 onboard 写 spec**，等 owner 确认整合完成 + 实际看到 mainline HEAD 再开。

---

## 4. 协作注意事项

### 4.1 RD 在 worktree 上的边界（防越界）

基于 AGENTS.md §4 + 现状盘点，**写给 RD 的强约束**：

| Phase | 允许改 | **禁止碰**（留给后续 Phase）|
|---|---|---|
| **当前：整合 mainline** | `initialize/*.go` `main.go` `global/*.go` `core/scheduler.go` `jobs/*.go` `source/*.go` + cherry-pick 冲突解决 | 新增任何业务 service / api / model（除非是 cherry-pick 进来的）|
| G4 行情 API | `api/v1/market.go` `service/market/` `model/kline.go` `model/quote_realtime.go` `model/index_basic.go` + 前端 `views/DashboardView.vue` | `service/financial/` `service/analysis/`（G5/G6）|
| G5 基本面 API | `api/v1/stock.go` 扩 financial endpoint + `service/financial/` | `service/forecast/` `service/backtest/`（G6/G7）|
| G6 技术分析 | `service/analysis/` `service/forecast/` + `model/prediction.go` | `service/backtest/` `api/v1/auth.go`（G7）|
| G7 用户 / 回测 | `api/v1/auth.go` `api/v1/portfolio.go` `api/v1/backtest.go` + `service/auth/` `service/portfolio/` `service/backtest/` | 全部历史 phase 的东西一律不回改（除非 bug）|

**额外约束**（来自 AGENTS.md §3.1 + §3.2）：
- **不要 fork gin-vue-admin 当基础**（BSL 1.1 授权问题），**所有 Go 代码自己写**。
- **前端 Element Plus 走 `unplugin-vue-components` + `ElementPlusResolver` 自动按需注册**，**不要**在 vue 文件里手动 `import { ElButton } from 'element-plus'`。
- **不要 `git push origin`**——owner 自己推。
- **commit author 固定**为 `金亚峰 <jinyafeng@zhoupdata.com>`，每次用 `git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "..."`，**不改 git config**。

### 4.2 QA 介入时机

按 "RD 自验 → QA 中验 → PM 终验" 三档：

| 时机 | 谁 | 做什么 | 工具 |
|---|---|---|---|
| **每块 commit 后** | RD 自验 | `go build ./...` + `go vet ./...` + 受影响 package 的 `go test ./pkg/...` + 关键路径手动 smoke | terminal |
| **每 Phase 收工**（多个 commit 完成后） | QA 中验 | 按本 spec §2 的 AC 清单跑完整 `go test ./...` + Phase 关键 E2E + 覆盖率报告（>60% 起步）| pytest 风格 + 覆盖率报告 |
| **整合 / 合并 main 前** | QA 终验 + PM 验收 | 跨 Phase 集成 smoke：`/health` → `/api/v1/stocks` → scheduler 触发 → `job_log` 落库 → DB 检查 | 手工 + 集成测试 |

**明确不做**：
- 不做像素级 UI 测试（owner 个人项目，UI 验收靠人眼）
- 不做压力测试（首期用户 = owner 一个人）
- 不做跨 worktree 自动化 CI（owner 自己 review + push）

### 4.3 PM 介入时机

- **每块 commit 后**（RD 报告"收工"时）：看 commit message + diff 范围，**不**主动读代码细节；只判断"是否越界 / 是否符合 AC"。
- **每 Phase 收工**（QA 出 PASS 报告时）：看 QA 报告 + AC checklist 勾选情况，决定"合并 / 修 bug 循环 / 退回到 RD 重做"。
- **路线图变化时**（owner 提新需求或方向变）：PM 第一时间更新 `docs/ARCHITECTURE.md` §9 + 本文件 + AGENTS.md §4。

---

## 5. 风险点 / TODO

### 5.1 高优先级（必须 owner 拍板）

1. **整合 mainline 是不是 owner 同意的方向？** 第一刀建议就是整合，如果不整合需要 owner 明确说"先做 G4，整合以后再说" —— 我会改成方案 B。
2. **AGENTS.md §4 G3 状态**：原文"G3 调度器"那一行（"robfig/cron + jobs + JobLog 落库"）没标 ✅，但实际 `9870310` 已经实做完成。**是否把状态改成 ✅ + 加完成日期？**（建议是，理由：避免 PM/RD/QA 三方对"哪些做了哪些没做"认知错位）
3. **`g3-scheduler-jobs` 的 untracked `server/api/v1/scheduler.go`** —— 是要 add 进整合 commit，还是留作 G4 的一部分？**需要 RD 确认意图**。

### 5.2 中优先级（建议记录）

4. **docs/ARCHITECTURE.md 待重写**：还是 Python 时代 v1.0（FastAPI/SQLAlchemy/APScheduler）。Go 时代需要重写 §2/§3/§4/§5（技术栈、架构图、目录结构、Schema 不变但 ORM 字段类型可能要小调）。**建议**等整合 mainline 完成后，由 PM 在 `g-doc-architecture-v2` worktree 里出 spec，RD 改写。
5. **`docs/{API,DATA-SOURCES,RUNBOOK}.md` 都还没建**。**建议**：G4 阶段补 `docs/API.md`（从 Gin OpenAPI 自动生成）；`docs/DATA-SOURCES.md` 在 G2 收工时补；`docs/RUNBOOK.md` 等首次 Docker 部署时再写。
6. **MySQL DSN 写死在 `server/config.yaml`**（`root:smurf@tcp(127.0.0.1:3306)/alphahunter`）—— 跟 owner user profile 描述一致，但生产环境必须切 env var。**建议**：在 G0.2 整合时确认 `config.local.yaml` 的 override 机制是否正常工作（Viper 已支持，需要 smoke test 验证）。
7. **Redis 暂未启动**（user profile 提到），app 启动会 warn 但不阻塞 —— 等 G4 实时行情需要 Redis cache 时再起。**记录**：启动容器 `redis:7-alpine`，host port `6379`，无密码。

### 5.3 低优先级（观察即可）

8. **架构文档里 AGENTS.md 没提**：Go 时代所有 commits 都在 worktree 分支上没合 main，**owner push 之前 main HEAD `fe6afa2` 上看不到任何 Go 代码**。这是 owner 主动控制的（AGENTS.md §1 明说 "owner 自己推"），但外部协作者/未来的 PM/RD onboarding 可能会困惑。**建议**：在 `docs/ARCHITECTURE.md` §0 加一段 "Go 重启 timeline" 简述。
9. **server/ 仓根目录的代码状态**：4 个 worktree 的代码经过 checkout 后合并显示在 main 仓根目录，但 main 分支 git 历史里没这些 commits。这是 git worktree 的天然行为，**不要手动改 main 仓根目录的代码**——只在 worktree 里改。
10. **3 个 rein 的 session 边界**：pm / rd / qa 在 `mavis` 体系里是独立 session，协作通过 `mavis communication send` + `mavis team plan`。**owner 已经看到 pm 的 handoff 模板**（本文件 + deliverable.md）。

---

## 附：下一步建议（给 owner）

1. **拍板第一刀方向**：整合 mainline（推荐）vs 先做 G4（不推荐）vs 其他。
2. **拍板 G3 状态**：AGENTS.md §4 的 G3 那一行改成 ✅ + 完成日期 `2026-06-27`（commit `9870310`）。
3. **问 RD**：g3 worktree 里 untracked 的 `server/api/v1/scheduler.go` 是要 add 进整合还是留到 G4？
4. **如果同意整合第一刀**：建议 worktree 名 `g-mainline-integration`，拆 3 个 commit（详见 §3.2），让 RD 开工。
