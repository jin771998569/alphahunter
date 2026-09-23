# alphahunter · 架构设计 v2.4

> 项目代号：`alphahunter`
> 文档版本：**v2.4（Go era · G23.1 market facts 同步）**
> 适用人群：项目 owner / 后续协作者 / AI 编码 agent
> 上一版本：v2.1（G18.x 时代快照，缺 G22 阶段全部增量）
> 历史版本：[v1.0 Python era（已 archive）](#附录-v10-python-era-归档) —— 历史快照，跟当前代码已脱钩，请勿参考实现细节

---

## 0. 文档地图

- §1 项目定位
- §2 技术栈选型（带理由）
- §3 系统架构图
- §4 项目目录结构（Go era 实际布局）
- §5 数据库 Schema（**40 张表**，G23.1 同步）
- §6 核心模块设计
- §7 API 设计（Gin v1 实际路由，覆盖 G22.7 全部端点）
- §8 性能 / 安全（G22.6 rate limit 落地）
- §9 实施路线图（**G0-G22.1.d 已完成，G23.0/G23.1 在 branch 完成**，后续 G23.x 方向）
- §10 风险 & 待确认事项
- §11 交付物 & 文档链接

**v2.2 相对 v2.1 的主要变更**：
- §6.1 数据源层加 per-fill 接入（`FetchPerFill` 1-min kline，order_type discriminator）+ G22.5 源层埋点（`source_fetch_total` 5 status / `source_errors_total` 4 kind / per-fill 3 metric / trySources 中央拦截）
- §6.7 调度器加 G22.1.d per-fill 7d retention（共享表 + discriminator column 拆 2 method）
- §7.10 WebSocket 加 `/ws/job` 任务进度（独立 JobHub 复用同一 bus 的 `ws.job` 通道）+ 端点计数 63 → 65
- §8 限流从 "待引入" 改为 "G22.6 per-IP token bucket middleware 已落地（0 new deps）"
- §9.1 路线图 G0-G18.x → G0-G22.1.d（+7 行 G22 阶段）
- §9.2 候选表删 G22.1/5/6/7/8/9 已完成的 6 行，新增 G22.10+ follow-up
- §10 风险清单新增 HTTP429 alert / per-fill 30d 表膨胀 已通过 G22.1.d 缓解

---

## 1. 项目定位

| 维度       | 定位                                                                  |
| ---------- | --------------------------------------------------------------------- |
| 类型       | **个人量化研究 + 投研辅助系统**（B 端量化平台、交易执行不在首期）      |
| 核心能力   | 数据采集 · 行情分析 · AI 决策仪表盘 · Agent 策略问股 · 回测 · 多通道推送 |
| 数据范围   | A 股为主，港股 / 美股 / ETF / 指数作扩展                              |
| 用户       | 项目 owner 本人（个人研究）+ 后续可对外开放                          |

**核心功能（首期）**：
1. A 股全市场行情采集（腾讯实时与日线，BaoStock / AkShare 免费回退）
2. 个股技术面 + 基本面综合分析
3. 行业 / 板块分析
4. LLM 驱动的 AI 决策仪表盘（评分 / 建议 / 趋势 / 风险 / 催化 / 操作清单）
5. Agent 策略问股（6 策略模板 + 多轮对话持久化）
6. 策略回测（事件驱动引擎 + 信号驱动策略）
7. 自选股 + 投资组合跟踪（JWT 鉴权）
8. 多通道推送（企微 / 飞书 / Telegram / Discord / Slack / Email）
9. 零成本定时（GitHub Actions 公开仓库免费触发）

**显式不在首期**：实盘交易接口（监管 + 合规复杂）、多账户、社交化。

---

## 2. 技术栈选型

### 2.1 后端

| 组件        | 选型                                                          | 理由                                                |
| ----------- | ------------------------------------------------------------- | --------------------------------------------------- |
| 语言        | **Go 1.22+**                                                  | 单二进制部署、高并发、静态类型安全                  |
| Web 框架    | **Gin**（`github.com/gin-gonic/gin`）                          | 性能稳、生态熟、中间件链清晰                        |
| ORM         | **GORM v2**（`gorm.io/gorm` + `gorm.io/driver/mysql`）         | AutoMigrate 友好、Hook 机制便于横切关注点           |
| 配置        | **Viper**（`github.com/spf13/viper`）                          | YAML + env 双层覆盖（`config.local.yaml` gitignored） |
| 日志        | **Zap**（`go.uber.org/zap`）                                   | 零分配、dev 期 console / prod 期 JSON 双模式       |
| 缓存        | **go-redis v9**（`github.com/redis/go-redis/v9`）              | 行情快照 / 限流 / 热点缓存                          |
| 任务调度    | **robfig/cron v3**                                             | 替代 Python 时代的 APScheduler；同步接口 + EntryID  |
| HTTP 客户端 | **`net/http`** + 自封装 `source/akshare/client.go`            | 不绑死第三方 SDK，方便加超时 / 重试 / mock          |
| 测试        | **`testing`** + `github.com/stretchr/testify`                 | 标准库 + 断言库足够；不引入 ginkgo / gomega         |
| 依赖管理    | **go modules**                                                | Go 1.16+ 官方方案                                   |
| 构建        | **Makefile** → `make build` → `./bin/alphahunter`             | 静态二进制，单文件部署                              |

**已踩的坑**（细节见 [`docs/GOTCHAS.md`](./GOTCHAS.md)）：
- GORM v2 zero-value 字段在 `Create()` 时会跳过 `default:X` tag → 历史 G4.2 `stock.is_active` 已命中
- `analysis_reports.dashboard` 是 `type:json` 列，MySQL 8 strict mode 拒 `''` → 初始化要 `'{}'`
- Vite dev proxy 默认指向 `:8000`（Python 时代遗留），Go 时代必须改 `:8888`

### 2.2 前端

| 组件         | 选型                                                          | 理由                                        |
| ------------ | ------------------------------------------------------------- | ------------------------------------------- |
| 框架         | **Vue 3.5+ + TypeScript 5.x + Vite 6**                        | 单文件组件 + 强类型 + 秒级 HMR             |
| 状态管理     | **Pinia**                                                     | 替代 Vuex；TypeScript 友好                  |
| 路由         | **Vue Router 4**                                              | 标配，13 条核心路由                         |
| HTTP         | **Axios**（拦截器统一错误处理）                               | 业界标准；`src/api/http.ts` 单实例          |
| UI 库        | **Element Plus**（按需自动注册）                              | 管理后台风格；走 `unplugin-vue-components` |
| 图表         | **ECharts 5 + vue-echarts**                                   | 股票标配；K 线 / 净值曲线 / 热力图全能     |
| 测试         | **vitest + @vue/test-utils + jsdom**                          | 与 Vite 共配置；`vitest.config.ts` 独立不 merge vite 插件 |
| 类型检查     | **vue-tsc**                                                   | `npm run type-check` 全量检查              |

### 2.3 基础设施

| 组件       | 选型                                |
| ---------- | ----------------------------------- |
| 部署       | Docker + docker-compose（多 profile） |
| 反向代理   | Nginx（前端镜像内）                 |
| CI         | GitHub Actions（`.github/workflows/ci.yml`） |
| 零成本调度 | GitHub Actions（`.github/workflows/daily-analysis.yml`） |
| 版本控制   | Git + worktree（`<repo>/.worktrees/<branch>/`） |
| 数据库     | MySQL 8.0（生产 / docker） / SQLite（本地 dev / 单测） |

---

## 3. 系统架构

### 3.1 总体架构图

```
┌──────────────────────────────────────────────────────────────────┐
│                   Frontend (Vue 3 + TS)                          │
│  Dashboard · StockDetail · Industry · Forecast · Financial       │
│  Portfolio · Backtest · Analyses · TechAnalysis · AgentChat      │
│      │ HTTP/REST (axios)                                          │
└──────┼───────────────────────────────────────────────────────────┘
       │
       ▼
┌──────────────────────────────────────────────────────────────────┐
│              Gin HTTP Server  (:8888, mode 走 config)             │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │  Middleware: ZapLogger → Recovery → Cors                 │   │
│  └──────────────────────────────────────────────────────────┘   │
│  ┌─────────┐ ┌─────────┐ ┌─────────┐ ┌─────────┐ ┌─────────┐    │
│  │ /health │ │ market  │ │ analysis│ │ agent   │ │knowledge│    │
│  │ /stock  │ │ /system │ │  (LLM)  │ │  (LLM)  │ │  (JWT)  │    │
│  └─────────┘ └─────────┘ └─────────┘ └─────────┘ └─────────┘    │
└──────┬───────────────────────────────────────────────────────────┘
       │ 读 / 写
       ▼
┌──────────────────────────────────────────────────────────────────┐
│                  Service Layer (业务编排)                          │
│  MarketService · AnalysisService · AgentService                   │
│  TechAnalysisService · BacktestService · KnowledgeService         │
│  NewsAggregator                                                     │
└──────┬──────────────┬─────────────────┬─────────────────┬────────┘
       │              │                 │                 │
       ▼              ▼                 ▼                 ▼
┌──────────────┐ ┌──────────────┐ ┌──────────────┐ ┌──────────────┐
│ GORM DB      │ │ Source Mgr   │ │ LLM Mgr      │ │ Notify Mgr   │
│ (MySQL/SQLite│ │ akshare/tush │ │ Mock/OpenAI  │ │ wechat/feishu│
│  AutoMigrate)│ │ are/news     │ │ compatible   │ │ /tg/disc/sl  │
│ 38 张表      │ │              │ │              │ │ /email       │
└──────────────┘ └──────┬───────┘ └──────────────┘ └──────────────┘
                        │
                        ▼
              ┌──────────────────┐
              │  Scheduler       │
              │  robfig/cron     │
              │  + 7 jobs        │
              │  + JobLog 表     │
              └──────────────────┘
                        │
                        ▼
                ┌──────────────────┐
                │  Redis (可选)    │
                │  - 行情快照       │
                │  - 限流计数       │
                └──────────────────┘
```

### 3.2 启动顺序（`server/main.go`）

```
InitConfig → InitLogger → InitGorm → InitKnowledgeService → InitRedis
   → InitSourceManager
   → InitWSHub  ──→ AH_WS_HUB + AH_WS_BUS (G14.1 + G22.7)
   → InitJobHub ──→ AH_JOB_HUB (复用 AH_WS_BUS, channel "ws.job")
   → InitLLMManager → InitNews → InitNotify
   → InitAnalysisService → InitAgentService
   → InitTechAnalysisService → InitBacktestService
   → [G22.7] BusJobPublisher 注入 BacktestService
   → InitChipService + G17/G18/G19/G20/G21 services
   → AutoMigrate(36 张主表 + G22.1 per-fill 不需 DDL)
   → InitRouter (挂 /ws/market + /ws/job + /api/v1/ws/* + rate limit)
   → [optional] InitScheduler + Start + WarmupOnStart
   → http.ListenAndServe(:8888) + SIGINT/SIGTERM graceful drain (5s)
   → shutdown order: scheduler → quote ticker → wsHub.Stop
                     → jobHub.Stop → srv.Shutdown
```

每个 `Init*` 函数：
- 读 `global.AH_CONFIG` 决定是否启用 / 走哪个 provider
- 把构造好的实例挂到 `global.AH_*` 单例上
- 失败用 `global.AH_LOG.Fatal` 直接退出（无 fallback）

**G22.7 加注**：market hub 和 job hub 共享同一 `MessageBus` 实例（不同 channel）：
- 单 pod 模式：1 个 `InMemoryBus` + 2 个 channel namespace（`ws.quote` / `ws.job`）
- 多 pod 模式：1 个 `*redis.Client` + Redis pub/sub 同时背两个 channel
- bus 全局挂在 `global.AH_WS_BUS` 上，InitJobHub 复用；不在每个 hub 里 new 第二个 bus

### 3.3 数据流

**离线同步流**（scheduler 触发）：
```
robfig/cron tick → jobs/*.go → source.Manager.FetchXxx()
  → GORM.Create/Upsert → job_log 表 → [optional] Notify
```

**读路径流**（HTTP 触发）：
```
Gin handler → service.XxxService → GORM DB-first
  → [optional] on cache miss: source.Manager.FetchXxx() + 回写 DB
  → JSON response
```

**LLM 决策流**（user 触发 / cron daily-analysis 触发）：
```
trigger → AnalysisService.CreateReport
  → 拉行情 + K 线 + 技术指标 + 新闻 + 财务
  → service/prompt/builder.go 拼 prompt
  → LLM Manager.Call (Mock 或 OpenAI-compatible)
  → 解析 → analysis_reports 表 → 推送 Notify channels
```

---

## 4. 项目目录结构（Go era 实际布局 · v2.1 同步）

```
alphahunter/
├── server/                        # Go 1.22+ · Gin + GORM + Viper + Zap + robfig/cron
│   ├── main.go                    # 入口：按依赖顺序调用 initialize/*
│   ├── api/v1/                    # HTTP handler 层（~25 个文件）
│   │   ├── market.go              # /stocks /stocks/:code /kline /quote /indices /industries
│   │   ├── market_ws.go           # /ws/market /ws/stats（G14+）
│   │   ├── analysis.go            # /analyses (LLM dashboard)
│   │   ├── analysis_tech.go       # /analysis/:ts_code + /analysis/batch (G11)
│   │   ├── agent.go               # /agent/* (G10.9)
│   │   ├── ai_pick.go             # /ai-pick/* (G19.1)
│   │   ├── auth.go                # /auth/signup + /auth/login (G7.1)
│   │   ├── backtest.go            # /backtest/* (G12.3)
│   │   ├── cancel_signal.go       # /cancel-signal/:tsCode (G18.4)
│   │   ├── chip.go                # /chip/:tsCode (G16.4)
│   │   ├── depth.go               # /depth/:tsCode + /history + /aggregate (G18.0 / G18.x.a)
│   │   ├── extra_signals.go       # /orderbook-imbalance + /spread-signal + /book-lock (G18.10a + cleanup)
│   │   ├── financial.go           # /stocks/:code/financial + /history (G5)
│   │   ├── forecast.go            # /forecast/rank + /forecast/:code (G13.4)
│   │   ├── health.go              # /health
│   │   ├── industry.go            # /industries + /industry/:code/stocks
│   │   ├── large_order.go         # /large-order/:tsCode (G18.4)
│   │   ├── news.go                # /news/* (G21.1)
│   │   ├── paper_trade.go         # /paper-trade/* (G20.0 / G20.3)
│   │   ├── portfolio.go + position.go + transaction.go + watchlist.go
│   │   ├── scheduler.go + scheduler_config.go  # /system/scheduler + /jobs CRUD (G3 / G14.1)
│   │   ├── snapshot.go            # /snapshot/* (周期快照)
│   │   ├── stock.go               # /stock/count
│   │   ├── top_list.go            # /top-list/* (G17.0)
│   │   ├── ws_helper.go           # WS 通用 helper
│   │   └── zt_pool.go             # /zt-pool/* (G17.1)
│   ├── service/                   # 业务服务层（~25 个文件 + 2 子包）
│   │   ├── market_service.go      # DB-first；kline 命中走 source.Manager 回写
│   │   ├── analysis_service.go    # LLM 决策仪表盘
│   │   ├── tech_analysis_service.go + tech_payload.go  # G11 技术分析
│   │   ├── backtest_service.go + g11_signal_strategy.go
│   │   ├── chip_service.go        # G16 筹码分布
│   │   ├── depth_service.go + large_order_service.go + cancel_signal_service.go  # G18.0 / G18.4
│   │   ├── extra_signals_service.go + book_lock_service.go  # G18.10a / cleanup（orderbook_imbalance / spread_signal / book_lock 3 service 共一文件）
│   │   ├── ai_pick_service.go + auto_trade_service.go + paper_trade_service.go  # G19 / G20
│   │   ├── news_service.go + news_aggregator.go  # G21
│   │   ├── portfolio_service.go + position_service.go + transaction_service.go + auth_service.go  # G7 + G20
│   │   ├── top_list_service.go + zt_pool_service.go  # G17
│   │   ├── forecast_service.go + financial_service.go + industry_service.go
│   │   ├── scheduler_config.go    # G14.1 DB-driven job CRUD
│   │   ├── errors.go              # service 共享 sentinel errors
│   │   ├── agent/                 # Agent 策略问股子包（G10.9）
│   │   │   ├── agent_service.go + helpers.go
│   │   └── prompt/                # LLM prompt 模板子包
│   │       └── builder.go
│   ├── backtest/                  # 回测引擎（纯函数式，无 DB / HTTP 依赖）
│   │   ├── engine.go + metrics.go + strategies.go
│   ├── indicator/                 # G11 技术指标纯函数包
│   │   ├── indicator.go + signal.go + pattern.go
│   ├── jobs/                      # robfig/cron 调度任务（~20 个文件）
│   │   ├── dispatch.go + lock.go + job_log.go + test_helpers.go  # 基础设施
│   │   ├── stock_list_sync.go + index_list_sync.go + industry_sync.go + kline_sync.go + quote_sync.go + quote_push.go
│   │   ├── financial_sync.go + financial_upsert.go
│   │   ├── daily_analysis.go      # LLM 决策 + 推送
│   │   ├── depth_poll.go + large_order_poll.go + extra_signals_sync.go  # G18.0/4/10 + cleanup
│   │   ├── pankou_housekeep.go    # G18.9 config 化 retention
│   │   ├── chip_distribution_sync.go + top_list_sync.go + zt_pool_sync.go + forecast_batch.go  # G16 / G17 / G13.4
│   │   ├── ai_pick_sync.go + auto_trade_sync.go + news_sync.go + snapshot_daily.go  # G19 / G20 / G21
│   ├── source/                    # 外部数据源（HTTP 调用，不绑 SDK）
│   │   ├── source.go + manager.go # 抽象接口 + provider registry
│   │   ├── akshare/               # kline/quote/index/industry/stock/large_order/chip
│   │   ├── baostock/              # 免费目录 / 行业 / 日线适配器
│   │   ├── tencent/               # 腾讯财经备用源
│   │   ├── llm/                   # Mock + OpenAI-compatible + Manager
│   │   ├── news/                  # eastmoney 实时新闻 + mock
│   │   └── notify/                # 6 通道 + Manager
│   ├── model/                     # GORM 模型（26 文件，38 张表）
│   │   ├── stock.go + index_basic.go + industry.go
│   │   ├── kline.go + quote_realtime.go + depth_snapshot.go (G18.0)
│   │   ├── large_order.go + cancel_signal.go (G18.4) + orderbook_imbalance.go + spread_signal.go (G18.10a) + book_lock_signal.go (cleanup)
│   │   ├── financial.go + forecast.go + signal.go
│   │   ├── ai_pick.go (G19)
│   │   ├── top_list.go (G17.0) + zt_pool.go (G17.1) + chip.go (G16) + news.go (G21)
│   │   ├── user.go                # user + watchlist + portfolio + position + position_transaction + portfolio_snapshot + job_log (G7 / G14.3 / G20)
│   │   ├── decision_dashboard.go  # analysis_reports + agent_conversations
│   │   ├── scheduler.go           # G14.1 scheduler_jobs
│   │   ├── paper_trade.go (G20.1)
│   │   ├── backtest.go            # backtest_runs + backtest_trades
│   │   ├── knowledge_document.go + knowledge_chunk.go (G23.0)
│   │   ├── request/ + response/   # DTO（部分 handler 用）
│   │   ├── automigrate.go         # GORM AutoMigrate 注册入口
│   │   └── errors.go
│   ├── initialize/                # 启动顺序（每子系统一个文件）
│   │   ├── config.go + log.go + gorm.go + redis.go
│   │   ├── source_manager.go + llm_manager.go + news_manager.go + notify_manager.go
│   │   ├── analysis_manager.go + agent_manager.go + tech_analysis_manager.go + backtest_manager.go
│   │   ├── scheduler.go + router.go
│   ├── core/                      # 跨服务基础设施
│   │   └── scheduler.go           # robfig/cron 封装 + EntryID + PrevRun
│   ├── global/                    # 22 个 AH_* 单例
│   │   └── global.go              # AH_CONFIG/VP/LOG/DB/REDIS/SOURCE_MGR/LLM_MGR/NEWS_AGG/...
│   ├── middleware/                # Zap logger + CORS + recovery
│   ├── router/                    # Gin 路由注册（70 端点集中点）
│   │   └── router.go
│   ├── config/                    # Viper 配置 struct（含 G18.9 PankouConfig / G20.3 PankouConfig.SpreadWindow）
│   ├── plugin/                    # 预留：可插拔能力
│   ├── docs/                      # swagger 生成产物（预留）
│   ├── resource/                  # 静态资源（预留）
│   ├── utils/                     # 工具函数
│   ├── config.yaml                # 默认配置（提交到 git）
│   ├── config.local.yaml          # 本地 override（gitignored）
│   └── Makefile                   # make build / run / test / lint
│
├── frontend/                      # Vue 3 + TS 5 + Vite + Element Plus + ECharts
│   ├── src/
│   │   ├── views/                 # ~15 个视图（Dashboard/StockDetail/Industry/Portfolio/Auth/Scheduler/...）
│   │   ├── api/                   # ~15 个 axios 客户端（market/analyses/agent/backtest/extra_signals/depth/...）
│   │   ├── components/            # ~25 个公共组件（KLine / IndustryPie / ImbalancePanel / SpreadSignalPanel / BookLockPanel / DepthProfilePanel / ExtraSignalsAggregateChart / CancelSignalBarChart / ...）
│   │   ├── composables/           # useWebSocket / useTheme
│   │   ├── utils/                 # cancel_signal_buckets / extra_signals_buckets / large_order_aggregates
│   │   ├── router/                # Vue Router 配置
│   │   ├── stores/                # Pinia stores（用户 / 自选 / 调度）
│   │   └── main.ts
│   ├── tests/                     # vitest（~30 个 test 文件，315+ tests）
│   ├── vite.config.ts             # dev proxy → http://localhost:8888
│   └── vitest.config.ts           # 独立配置，不 merge vite 插件
│
├── .github/workflows/
│   ├── ci.yml                     # 基础 CI（build + vet + test，矩阵并行）
│   └── daily-analysis.yml         # 零成本定时（cron 触发 daily_analysis job）
│
├── docker/                        # Dockerfile + nginx 配置
├── docs/
│   ├── ARCHITECTURE.md            # 本文档（v2.1）
│   ├── PHASES.md                  # 实施阶段详情（v2.1 同步，~50 阶段）
│   └── GOTCHAS.md                 # 项目级踩坑集中地（v2.1 累计 50+ 条）
├── docker-compose.yml             # 多 profile：mysql / redis / backend / frontend
├── AGENTS.md                      # AI agent 协作规约
└── README.md
```

**v2.1 vs v2.0 增量（仅列出新增 / 大改）**：
- `api/v1/`: 11 → 25 文件（+14: ai_pick / auth / cancel_signal / chip / depth / extra_signals / financial / forecast / industry / large_order / news / paper_trade / portfolio / position / scheduler_config / snapshot / top_list / transaction / watchlist / ws_helper / zt_pool）
- `service/`: ~10 → ~25 文件（+15: chip / depth / large_order / cancel_signal / extra_signals / book_lock / ai_pick / auto_trade / paper_trade / news / portfolio / position / transaction / auth / top_list / zt_pool / scheduler_config）
- `model/`: 10 → 24 文件（+14: depth_snapshot / large_order / cancel_signal / orderbook_imbalance / spread_signal / book_lock_signal / ai_pick / chip / top_list / zt_pool / news / scheduler / paper_trade / automigrate + request/response 子包）
- `jobs/`: 7 → ~20 文件（+13: depth_poll / large_order_poll / extra_signals_sync / pankou_housekeep / chip_distribution_sync / top_list_sync / zt_pool_sync / forecast_batch / ai_pick_sync / auto_trade_sync / news_sync / snapshot_daily / financial_upsert）
- `source/`: 5 → 6 子包（+tencent/）
- `global/`: 13 → 22 单例（+AH_BOOK_LOCK_SVC / AH_PAPER_TRADE_HDL 等）
- `frontend/components/`: ~10 → ~25（+ImbalancePanel / SpreadSignalPanel / BookLockPanel / DepthProfilePanel / ExtraSignalsAggregateChart / CancelSignalBarChart / LargeOrderSideFlow / CancelSignalBadge / AIPickBadge / NewsPanel / ...）
- `frontend/utils/`: 0 → 3 工具函数（cancel_signal_buckets / extra_signals_buckets / large_order_aggregates）

---

## 5. 数据库 Schema（36 张表）

> 主键策略：**自增 BIGINT** + 业务唯一键（如 `ts_code + trade_date`）联合唯一约束
> 时间字段：K 线 / 报告期用 **DATE**；快照 / 实时用 **DATETIME(3)** 毫秒精度
> 字符集：**utf8mb4 / utf8mb4_unicode_ci**
> 索引：**(ts_code, trade_date DESC)** 等组合索引覆盖核心查询
> 迁移：启动时 `global.AH_DB.AutoMigrate(...)`（见 `server/model/automigrate.go`），幂等可重复跑
> **v2.1 同步**：G13-G18.x 阶段新增 12 张表，从 v2.0 的 24 张扩展到 36 张

### 5.1 元数据表（3 张）

| 表名 | 模型 | 主键 / 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `stock` | `model.Stock` | id / `ts_code` UNIQUE | ts_code, symbol, name, industry, industry_code, market, list_date, is_active, extra(JSON) |
| `index_basic` | `model.IndexBasic` | id / `ts_code` UNIQUE | ts_code, name, market, publisher, category, list_date, is_active |
| `industry` | `model.Industry` | id / `code` UNIQUE | code, name, level, parent_code |

### 5.2 行情表（4 张）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `kline_daily` | `model.KlineDaily` | `(ts_code, trade_date)` | open/high/low/close, pre_close, change_pct, vol, amount, turnover_rate, adj_factor |
| `kline_30m` | `model.Kline30M` | `(ts_code, trade_time)` | open/high/low/close, vol, amount |
| `quote_realtime` | `model.QuoteRealtime` | id 自增 | ts_code, snapshot_time, price, bid1/ask1/volume, 索引 `(ts_code, snapshot_time)` |
| `depth_snapshot` | `model.DepthSnapshot` (G18.0) | `(ts_code, snapshot_time, side, level)` UNIQUE | ts_code, snapshot_time, side(buy/sell), level(1-10), price, volume, order_count |

### 5.3 基本面表（4 张）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `financial_income` | `model.FinancialIncome` | `(ts_code, report_date)` | total_revenue, revenue, op_profit, net_profit, np_parent, np_parent_yoy, eps |
| `financial_balance` | `model.FinancialBalance` | `(ts_code, report_date)` | total_assets, total_liab, total_equity, equity_parent, debt_ratio |
| `financial_cashflow` | `model.FinancialCashflow` | `(ts_code, report_date)` | cfo, cfi, cff |
| `financial_indicator` | `model.FinancialIndicator` | `(ts_code, report_date)` | roe, roa, gross_margin, net_margin, debt_ratio, current_ratio, pe_ttm, pb, ps_ttm, dividend_yield |

### 5.4 技术分析表（2 张，G11）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `tech_analysis_results` | `model.TechAnalysisResult` | id / `(ts_code, trade_date, timeframe)` | indicator_payload(JSON), signal_summary, pattern_summary, computed_at |
| `signal_points` | `model.SignalPoint` | id / 索引 `(ts_code, trade_date)` | kind (MA_CROSS/MACD/BOLL/KDJ/RSI/PATTERN), direction, strength, payload(JSON) |

### 5.5 AI / 选股 / 预测表（5 张）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `analysis_reports` | `model.AnalysisReport` (G10) | id | ts_code, status(pending/success/failed), score, recommendation, summary, dashboard(JSON), error |
| `agent_conversations` | `model.AgentConversation` (G10) | id | session_id, ts_code, strategy_id, title, messages(JSON), last_message_at |
| `prediction` | `model.Prediction` (G10) | id / 索引 `(ts_code, predict_date DESC)` | model_name, target_date, horizon, direction, prob_up/down, predicted_return, confidence, features(JSON), is_actual_filled, actual_return |
| `model_training` | `model.ModelTraining` (G10) | id / 索引 `(model_name, version)` | train_start/end, metrics(JSON), params(JSON), artifact_path, status, started_at, finished_at |
| `ai_pick` | `model.AIPick` (G19) | id / 索引 `(ts_code, predict_date)` | as_of, action(buy/sell/hold), confidence, reason, raw_response(JSON), created_at |

### 5.6 龙虎榜 / 涨停 / 筹码 / 资讯（4 张）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `top_list` | `model.TopList` (G17.0) | id / 索引 `(trade_date, ts_code)` | trade_date, ts_code, name, close, change_pct, net_buy, net_buy_pct, buy_amount, sell_amount, total_amount, turnover_rate, net_amount, net_rate, amount_rate, ts_sum, tag(涨停/炸板/...), listed_reason |
| `zt_pool` | `model.ZtPool` (G17.1) | id / 索引 `(trade_date, ts_code)` | trade_date, ts_code, name, zt_price, change_pct, zt_time, zt_type, reason, amount, lp_amount, lp_count, zs_amount, turnover_rate, fund_amount, is_new, is_again, limit_order |
| `chip_distribution_results` | `model.ChipDistributionResult` (G16) | id / 索引 `(ts_code, trade_date)` | ts_code, trade_date, buckets(JSON: price → volume), main_cost, cost_50, cost_90, concentration |
| `news_article` | `model.NewsArticle` (G21) | id / 索引 `(ts_code, published_at DESC)` | ts_code, source, title, summary, url, content_hash, language, sentiment_score, published_at |

### 5.7 盘口派生信号表（5 张，G18.0 + G18.10 + G18.10 cleanup）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `large_order` | `model.LargeOrder` (G18.4) | id / 索引 `(ts_code, trade_date, side)` | ts_code, trade_date, time, side(buy/sell), tier(超大/大/中), level, price, volume, amount, net_amount |
| `cancel_signal` | `model.CancelSignal` (G18.4) | id / 索引 `(ts_code, signal_time)` | ts_code, signal_time, side(buy/sell), level, price, volume_before, volume_drop, signal_type(rapid_drop/sudden_clear) |
| `orderbook_imbalance` | `model.OrderBookImbalance` (G18.10a) | id / 索引 `(ts_code, signal_time)` | ts_code, signal_time, bid_total, ask_total, imbalance_pct, signal_type(imbalance_buy_extreme/sell_extreme), levels_used |
| `spread_signal` | `model.SpreadSignal` (G18.10a) | id / 索引 `(ts_code, signal_time)` | ts_code, signal_time, bid1, ask1, curr_spread_pct, baseline_spread_pct, ratio, signal_type(spread_widening), window_minutes |
| `book_lock_signal` | `model.BookLockSignal` (G18.10 cleanup) | id / 索引 `(ts_code, signal_time)` | ts_code, signal_time, bid1, ask1, lock_type(crossed/locked/unknown) |

**关键设计**：5 张表统一 `(ts_code, signal_time)` 复合索引 + 10s hot tier 写入 + 30s dedup；详见 §6.4 派生信号章节。

### 5.8 行业 / 调度表（2 张）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `industry_snapshot` | `model.IndustrySnapshot` (G10) | id / `(industry_code, snapshot_date)` UNIQUE | industry_code, snapshot_date, pe_avg, pb_avg, change_pct_*, net_inflow, top_stocks(JSON) |
| `scheduler_jobs` | `model.SchedulerJob` (G14) | id / `name` UNIQUE | name, description, cron_expr, enabled, last_run_at, next_run_at, last_status, last_error, created_at, updated_at |

**v2.0 没覆盖**：`industry_snapshot` 在 v2.0 §5.1 元数据表里，v2.1 归到行业类（更准确）；`scheduler_jobs` 是 G14 新增，DB-driven 调度核心。

### 5.9 用户 / 自选 / 组合 / 模拟交易（8 张，G7 + G14 + G20）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `user` | `model.User` (G7) | id / `username` UNIQUE | username, email, password_hash(bcrypt), is_active, created_at |
| `watchlist` | `model.Watchlist` (G7) | id / `(user_id, ts_code, group_name)` UNIQUE | user_id, ts_code, group_name, sort_order, note |
| `portfolio` | `model.Portfolio` (G7) | id / 索引 `(user_id)` | user_id, name, initial_cash, is_paper(G20), created_at |
| `position` | `model.Position` (G7) | id / `(portfolio_id, ts_code)` UNIQUE | portfolio_id, ts_code, shares, avg_cost, open_date, note |
| `position_transaction` | `model.PositionTransaction` (G20) | id / 索引 `(portfolio_id, ts_code, trade_date DESC)` | portfolio_id, ts_code, trade_date, side(buy/sell), price, qty, notional, source(manual/auto_ai_pick), source_pick_id, note |
| `portfolio_snapshot` | `model.PortfolioSnapshot` (G20) | id / 索引 `(portfolio_id, snapshot_at DESC)` | portfolio_id, snapshot_at, total_value, cash, position_value, realized_pnl, unrealized_pnl |
| `paper_trade` | `model.PaperTrade` (G20.1) | id / 索引 `(ts_code, trade_date DESC)` | user_id, ts_code, trade_date, side(buy/sell), price, qty, source(ai_pick/manual), ai_pick_id, pnl, status |
| `job_log` | `model.JobLog` (G14.3) | id / 索引 `(job_name, started_at DESC)` | job_name, status, started_at, finished_at, records_affected, error_message |

**v2.0 vs v2.1 差异**：
- v2.0 §5.7 写"5 张"用户域（user / watchlist / portfolio / position / job_log），job_log 当时还没建（是 G14.3 跟 scheduler_jobs 一起加的）
- v2.1 补 4 张：position_transaction（G20 paper-trade 用）/ portfolio_snapshot（G20 净值快照）/ paper_trade（G20.1）/ scheduler_jobs（移到 §5.8 行业/调度）

### 5.10 回测表（2 张，G12）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `backtest_runs` | `model.BacktestRun` | id | strategy_id, ts_code, start_date, end_date, initial_cash, metrics(JSON), equity_curve(JSON), config(JSON), status, finished_at |
| `backtest_trades` | `model.BacktestTrade` | id / 索引 `(run_id, trade_date)` | run_id, trade_date, side(buy/sell), price, qty, notional, commission, realized_pnl, note |

### 5.11 私有研究知识表（2 张，G23.0）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `knowledge_documents` | `model.KnowledgeDocument` | `(owner_id, content_hash)` UNIQUE | owner_id, title, source_kind, media_type, source_url, raw_content, published_at, ingested_at, status |
| `knowledge_chunks` | `model.KnowledgeChunk` | `(document_id, chunk_index)` UNIQUE | document_id, chunk_index, heading, content, start_offset, end_offset, content_hash, locator, token_count |

知识文档是 owner-scoped 的个人研究材料。原文先做换行归一化，再按稳定 rune offset 分块；chunk 的 hash、顺序和 locator 用于后续引用与重建。当前检索为数据库可移植的 lexical search，后续可在不改变证据契约的前提下增加 embedding / rerank。

### 5.12 市场事实表（2 张，G23.1）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `market_facts` | `model.MarketFact` | `(subject_type, subject_id, metric, observed_at, source)` UNIQUE | domain, subject, metric, value, numeric_value, unit, observed_at, as_of, source, freshness, confidence |
| `market_fact_sources` | `model.MarketFactSource` | `(fact_id, source, source_record_id)` UNIQUE | fact_id, source, source_record_id, source_url, fetched_at, conflict_group |

事实表是研究读模型，不是交易信号表。`observed_at` 表示事实对应的报告期或观测时刻；`as_of` 表示该事实何时可被当时的研究者知道。`market_fact_sources` 保留同一事实的来源记录，支持冲突审计。

**40 张表总览**（G23.1 同步）：
- 原有 36 张 + 私有研究知识 2 张 + 市场事实 2 张 = **40**

> **Schema 演进纪律**：新建表 / 加列都通过 GORM model 的 struct tag 描述，启动时 `AutoMigrate` 自动同步。**不引入 alembic / migrate CLI**（AGENTS.md §3 已说明）；改动后跑一遍 `go test ./model` 验证 model 与 DB 一致。
> **v2.1 特别提示**：v2.0 §5.7 把 job_log 列在用户域（24 张表计算时是 5+0=5），但实际 job_log 是 G14.3 跟 scheduler_jobs 配套的审计表；v2.1 拆开并按主类别归位。

---

## 6. 核心模块设计

### 6.1 数据源层（`server/source/`）

抽象接口 + provider registry，避免业务层绑死第三方 SDK。

```go
// source/source.go（简化）
type Source interface {
    Name() string
    FetchKlineDaily(ctx, ts_code, start, end) ([]Kline, error)
    FetchQuote(ctx, ts_codes []string) ([]Quote, error)
    FetchIndexList(ctx) ([]Index, error)
    FetchIndustryList(ctx) ([]Industry, error)
    FetchPerFill(ctx, ts_code, since time.Time) ([]model.LargeOrder, error)  // G22.1
    // ...
}

// Provider 注册（按能力路由，全部为免费数据源）
source.Register("baostock", baostock.New(...))
source.Register("akshare", akshare.New(...))

// 使用（业务层不感知 provider）
rows, err := global.AH_SOURCE_MGR.FetchKlineDaily(ctx, "akshare", "600519.SH", start, end)
perFill, err := global.AH_SOURCE_MGR.FetchPerFill(ctx, "akshare", "600519.SH", since)  // G22.1
```

**G22.1 per-fill source**（详见 PHASES.md G22.1）：在 `Source` 接口加 `FetchPerFill` 方法
（`baostock` / `tencent` stub 返 `ErrNotImplemented`），akshare 实现走 `push2his kline/get klt=1` 1-min kline，
~240 rows/code/day（vs daily 4 rows）。输出 `LargeOrder` 表，`order_type="1min_kline"` 跟 daily
的 `"主力"/"大单"/"中单"/"小单"` 共存同表（同 `(ts_code, trade_time, order_type)` 唯一索引）。
G22.1.d 拆 retention：daily 30d + per-fill 7d，两条 service method 互不干扰。

**G22.5 源层可观测性**（详见 PHASES.md G22.5）：`source/manager.go` `trySources` 中央
拦截埋点（每 attempt primary + fallback 都 observe，不只是成功的）：
- `source_fetch_total{source,method,status}` counter 5 status (ok / error_transient / error_permanent / error_not_implemented / error_exhausted)
- `source_errors_total{source,method,kind}` counter 4 kind (http / parse / rate_limit / upstream_5xx)
- `source_fetch_duration_seconds{source,method}` histogram DefBuckets 5ms-10s
- `source_fallback_used_total{method,fallback_source}` counter
- per-fill 专属：`perfill_bars_total{source,outcome}` 5 outcome / `perfill_calls_total{source,status}` / `perfill_last_bar_timestamp_seconds{source}` gauge

Bounded cardinality：3 sources × 12 methods × 5 status = 180 max series + 144 errors = 324；
不引 ts_code label（避免 18k series 爆炸）。

**已实现的 provider**：
- `tencent`（主）：实时行情与日线
- `baostock`（免费基础源）：股票目录、行业、历史日线及可扩展季度数据
- `akshare`（免费增强源）：行业回退、盘口、逐笔与资金流等公开端点
- `llm`（Mock + OpenAI-compatible）：任何兼容 `/chat/completions` 协议的 backend
- `news`（eastmoney + mock）：实时财经新闻 + 简单中文情绪打分
- `notify`（6 通道）：wechat / feishu / telegram / discord / slack / email

### 6.2 行情服务（`service.MarketService`，G4.2）

**DB-first 策略**：所有读请求先查 `kline_daily` / `quote_realtime` / `stock` / `industry` 表；DB miss 时通过 `source.Manager` 回源，回写 DB，下次命中。

| 端点 | DB-first | 回源 |
| --- | --- | --- |
| `GET /api/v1/stocks` | ✅ `stock` 表分页 | 否 |
| `GET /api/v1/stocks/:code` | ✅ | 否 |
| `GET /api/v1/stocks/:code/kline` | ✅ `kline_daily` | ✅ akshare + 回写 |
| `GET /api/v1/stocks/:code/quote` | ✅ `quote_realtime` | ✅ |
| `GET /api/v1/stocks/quote?codes=...` | ✅ 批量 | ✅ |
| `GET /api/v1/indices` | ✅ `index_basic` | 否 |
| `GET /api/v1/industries` | ✅ `industry` | 否 |

### 6.3 技术分析流水线（`indicator/` + `service.TechAnalysisService`，G11）

纯函数包 `indicator/`（无 DB / HTTP 依赖），三档：

1. **指标引擎**：`MA / EMA / MACD / KDJ / BOLL / RSI` —— 输入 K 线序列，输出指标序列
2. **信号检测**：`金叉死叉 / 突破 / 超买超卖` —— 输入指标序列，输出信号点（`signal_points` 表）
3. **形态识别**：`头肩顶 / 头肩底 / 双底 / 双顶 / 三角整理 / 通道` —— 输入 K 线 + 指标，输出形态事件

`TechAnalysisService` 编排：拉 K 线 → 跑指标 → 跑信号 → 跑形态 → 落 `tech_analysis_results` + `signal_points` 表 → 返回 payload 给 handler。

`tech_payload.go` 把结果拼成 ECharts-friendly JSON 给前端 K 线叠加渲染（G11.5）。

### 6.4 LLM 智能层（`service.AnalysisService` + `service/agent`，G10）

**决策仪表盘**（G10.1-G10.4）：
1. `service/prompt/builder.go` 拼 prompt：股票基础 + K 线尾段 + 技术指标摘要 + 新闻情绪 + 财务摘要
2. `llm.Manager.Call` 调 LLM（Mock / OpenAI-compatible）
3. 解析 LLM JSON 输出 → 落 `analysis_reports` 表
4. Notify Manager 推送到所有 enabled channels

**Agent 策略问股**（G10.9）：
- 6 个内置策略模板：`ma_cross` / `chan` / `elliott_wave` / `trend_following` / `event_driven` / `growth_quality`
- 每个策略独立 system prompt（`service/agent/helpers.go`）
- 多轮对话持久化到 `agent_conversations` 表（`messages` JSON 字段）
- session_id 由 client 传入（前端用 UUID）

**LLM Provider 配置**（零成本 dev 默认走 Mock）：
```yaml
# config.local.yaml
llm:
  default_provider: openai_default
  providers:
    - name: openai_default
      type: openai_compatible
      enabled: true
      base_url: "https://api.openai.com/v1"
      api_key: "sk-..."
      model: "gpt-4o-mini"
```

### 6.5 回测引擎（`backtest/`，G12）

```
backtest/
  engine.go      # 事件驱动 + onTrade callback
  metrics.go     # 年化 / 夏普 / 最大回撤 / 胜率 / 盈亏比
  strategies.go  # registry（ma_cross / hold / g11_signal ...）
```

**特性**：
- 纯函数式：无 DB / HTTP 依赖，便于单测
- 整百股 1 手规则（A 股惯例），小资金 fallback 到碎股
- 支持 `commission_rate` / `allow_fractional` / `initial_cash` 参数化
- `service.BacktestService` 串起：参数校验 → engine.Run → metrics 算 → 持久化到 `backtest_runs` + `backtest_trades` → 返回 payload

**前端**（G12.4-G12.5）：`BacktestView.vue` —— 表单 + 8 个指标卡片 + ECharts 净值曲线（带买卖三角标记）+ 完整交易明细表 + 历史 runs 列表。

### 6.6 多通道推送（`source/notify/`，G10.7）

```
Notify Manager
  ├─ wechat    (企业微信 webhook)
  ├─ feishu    (飞书机器人)
  ├─ telegram  (Telegram Bot API)
  ├─ discord   (Discord webhook)
  ├─ slack     (Slack webhook)
  └─ email     (SMTP)
```

- 配置在 `config.yaml` `notify.channels[]`，每条 channel 独立 enabled
- Manager fan-out：同一条 dashboard 报告并发推到所有 enabled channels
- 失败 channel 不阻塞其他 channel（errors 走 zap log）
- 由 `jobs/daily_analysis.go` 在 cron 触发后调用

### 6.7 调度器（`core.Scheduler` + `jobs/`，G3 / G12.6）

```
core.Scheduler 包装 robfig/cron v3
  ├─ AddFunc(name, spec, fn)        # 注册 job
  ├─ Run(name) bool                 # 手动触发（G12.8 加的）
  ├─ PrevRun(name) time.Time        # 上次执行时间
  ├─ Start() / Stop(ctx)            # 启停 + graceful drain
  └─ Entries() map[name]Entry       # 列表（/system/scheduler）
```

**已注册的 7 个 job**：

| Job 名 | 触发 | 作用 |
| --- | --- | --- |
| `stock_list_sync` | 每周日 02:00 | 全量同步 A 股列表 |
| `index_list_sync` | 每周日 02:30 | 同步指数基础信息 |
| `industry_sync` | 每周日 03:00 | 同步申万行业分类 |
| `kline_daily_sync` | 工作日 16:00 | 增量同步日 K 线 |
| `quote_realtime_sync` | 工作日交易时段每 3s | 拉实时快照 |
| `daily_analysis` | 工作日 18:00 | 跑 LLM 决策 + 推送 |
| `financial_sync` | 财报披露后 7 天内 | 增量同步财务三表 + 指标 |

每个 job 走 `jobs.JobLog` 装饰器自动落 `job_log` 表（`status` / `started_at` / `finished_at` / `records_affected` / `error_message`）。

### 6.8 全局状态（`global.AH_*`，G23.1 增加事实服务）

| 单例 | 类型 | 初始化时机 |
| --- | --- | --- |
| `AH_CONFIG` | `config.Config` | InitConfig |
| `AH_VP` | `*viper.Viper` | InitConfig |
| `AH_LOG` | `*zap.Logger` | InitLogger |
| `AH_DB` | `*gorm.DB` | InitGorm（**G12.6**：自动 `CREATE DATABASE IF NOT EXISTS`） |
| `AH_REDIS` | `*redis.Client` | InitRedis（nil 也不阻塞启动） |
| `AH_SOURCE_MGR` | `*source.Manager` | InitSourceManager |
| `AH_LLM_MGR` | `*llm.Manager` | InitLLMManager（nil 时 analysis/agent handler 返回 503） |
| `AH_MARKET_SVC` | `*service.MarketService` | InitSourceManager 末尾 |
| `AH_ANALYSIS_SVC` | `*service.AnalysisService` | InitAnalysisService |
| `AH_NEWS_AGG` | `*service.NewsAggregator` | InitNews |
| `AH_KNOWLEDGE_SVC` | `*service.KnowledgeService` | InitKnowledgeService（config 开启且 DB 可用时） |
| `AH_MARKET_FACTS_SVC` | `*service.MarketFactsService` | InitMarketFactsService（facts 开启且 DB 可用时） |
| `AH_NOTIFY_MGR` | `*notify.Manager` | InitNotify |
| `AH_AGENT_SVC` | `*agent.Service` | InitAgentService |
| `AH_TECH_SVC` | `*service.TechAnalysisService` | InitTechAnalysisService |
| `AH_BACKTEST_SVC` | `*service.BacktestService` | InitBacktestService |
| `AH_SCHED` | `*core.Scheduler` | main.go 末尾（条件：config.scheduler.enabled） |

> 命名规范：所有 global 前缀 `AH_`（alphahunter），避免与 stdlib / 第三方同名冲突（见 `global/global.go` 顶部注释）。

---

## 7. API 设计

> 实际路由见 `server/router/router.go`。下方表与代码 1:1 对齐，加新路由只改一个文件。
> **G23.1 同步**：新增 3 个 JWT 保护的只读事实端点；facts API 不暴露给匿名请求，并始终返回时间与来源字段。

### 7.1 系统 / 诊断 / 调度

| 方法 | 路径 | Handler | 说明 |
| --- | --- | --- | --- |
| GET | `/health` | `v1.HealthHandler` | k8s probe 约定，不带 `/api` 前缀 |
| GET | `/api/v1/stock/count` | `v1.StockCountHandler` | stock 表行数快速校验 |
| GET | `/api/v1/system/scheduler` | `v1.SchedulerHandler` | 列出所有运行中 job 及其 next run（G3） |
| POST | `/api/v1/system/scheduler/run` | `v1.RunJobHandler` | 手动触发 job（同步执行，返回结果） |
| GET | `/api/v1/system/scheduler/jobs` | `v1.ListSchedulerJobsHandler` | 列出 DB 中注册的 job（G14.1 CRUD 起点） |
| POST | `/api/v1/system/scheduler/jobs` | `v1.CreateSchedulerJobHandler` | 创建新 job（DB-driven，不再写 YAML） |
| GET | `/api/v1/system/scheduler/jobs/:name` | `v1.GetSchedulerJobHandler` | 单个 job 详情 |
| PUT | `/api/v1/system/scheduler/jobs/:name` | `v1.UpdateSchedulerJobHandler` | 更新 cron / enabled / 描述 |
| DELETE | `/api/v1/system/scheduler/jobs/:name` | `v1.DeleteSchedulerJobHandler` | 删除 job |

### 7.2 行情（G4.2 + G4.7）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/stocks` | 股票列表（分页 + 筛选） |
| GET | `/api/v1/stocks/:code` | 个股详情 |
| GET | `/api/v1/stocks/:code/kline` | K 线（日 / 30m / 5m，复权） |
| GET | `/api/v1/stocks/:code/quote` | 单只实时报价 |
| GET | `/api/v1/stocks/quote` | 批量报价 `?codes=600519.SH,000001.SZ` |
| GET | `/api/v1/indices` | 指数列表 |
| GET | `/api/v1/industries` | 行业列表（按 level 过滤） |
| GET | `/api/v1/stocks/:code/financial` | 个股最新财务快照（G5） |
| GET | `/api/v1/stocks/:code/financial/history` | 个股历史财报 |
| GET | `/api/v1/industry/:code/stocks` | 行业成分股 |

### 7.3 AI 决策 / Agent / 选股（G10.2-G10.9 + G19）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/analyses` | 创建 LLM 决策报告 |
| GET | `/api/v1/analyses` | 历史列表 |
| GET | `/api/v1/analyses/:id` | 单份报告详情 |
| GET | `/api/v1/agent/strategies` | 6 个策略 ID + 描述 |
| POST | `/api/v1/agent/chat` | 多轮对话（session_id + strategy_id + question） |
| GET | `/api/v1/agent` | 会话列表 |
| GET | `/api/v1/agent/:id` | 单会话历史 messages |
| GET | `/api/v1/ai-pick?date=YYYY-MM-DD` | 某日全部 ai_pick（G19.1） |
| GET | `/api/v1/ai-pick/code/:tsCode?days=N` | 单 code 历史 ai_pick |
| GET | `/api/v1/ai-pick/code/:tsCode/latest` | 单 code 最新 ai_pick |
| GET | `/api/v1/ai-pick/generate` | GET mirror（前端偶尔用 GET） |
| POST | `/api/v1/ai-pick/generate` | 触发 LLM 选股（body: `{ts_code, as_of?}`） |

### 7.4 技术分析 / 预测（G11.4 + G13.4）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/analysis/:ts_code` | 单只股票的技术分析（指标 + 信号 + 形态） |
| POST | `/api/v1/analysis/batch` | 批量（券商 / 自选股场景） |
| GET | `/api/v1/forecast/rank` | 预测排名榜（G13.4 batch 持久化） |
| GET | `/api/v1/forecast/:code` | 单只预测详情 |

### 7.5 筹码 / 龙虎榜 / 涨停 / 资讯（G16.4 + G17.0 + G17.1 + G21.1）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/chip/:ts_code` | 单只筹码分布（G16.4） |
| GET | `/api/v1/top-list?date=YYYY-MM-DD` | 龙虎榜日榜（G17.0） |
| GET | `/api/v1/top-list/code/:tsCode?days=N` | 单 code 龙虎榜历史 |
| GET | `/api/v1/zt-pool?date=YYYY-MM-DD` | 涨停板日榜（G17.1） |
| GET | `/api/v1/zt-pool/code/:tsCode?days=N` | 单 code 涨停历史 |
| GET | `/api/v1/news?date=YYYY-MM-DD` | 资讯 / 公告日榜（G21.1） |
| GET | `/api/v1/news/code/:tsCode?days=N` | 单 code 资讯历史 |
| GET | `/api/v1/news/code/:tsCode/latest?limit=N` | 单 code 最新 N 篇 |

### 7.6 盘口深度 / 大单 / 撤单代理（G18.0 + G18.4 + G18.10 + G18.10 cleanup + G18.x.a）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/depth/:tsCode` | 最新 1 个 snapshot（20 row = 2 side × 10 level，G18.0） |
| GET | `/api/v1/depth/:tsCode/history?minutes=N` | time-windowed history（G18.4 配合 G18.5 前端 chart） |
| GET | `/api/v1/depth/:tsCode/aggregate?period=1m/5m/15m` | bucketed volume profile（G18.x.a backend aggregation） |
| GET | `/api/v1/large-order/:tsCode?minutes=N` | 大单流（日聚合 per tier，G18.4） |
| GET | `/api/v1/cancel-signal/:tsCode?minutes=N` | 撤单代理事件（G18.4，proxy heuristic 非真实撤单） |
| GET | `/api/v1/orderbook-imbalance/:tsCode?minutes=N` | 订单簿不平衡事件（G18.10a） |
| GET | `/api/v1/spread-signal/:tsCode?minutes=N` | L1 价差扩大事件（G18.10a，window 5m 默认可通过 `pankou_config.spread_window` 配） |
| GET | `/api/v1/book-lock/:tsCode?minutes=N` | L1 倒挂 / 锁价事件（G18.10 cleanup，bid ≥ ask 触发） |

> **G18.10a 三表对同一份 depth_snapshot 数据算三种 anomaly**：imbalance (|bid-ask|/(bid+ask) ≥ 0.7) / spread_widening (curr_spread / 5min_baseline ≥ 1.5x) / book_lock (bid ≥ ask)。三者都骑 10s hot tier tick，30s dedup。详见 §6.4 派生信号 + docs/PHASES.md G18.10a。

### 7.7 模拟交易（G20.0 + G20.3 + G20.3 ext）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/paper-trade/summary` | 用户模拟组合总览（cash + 持仓 + 净值） |
| GET | `/api/v1/paper-trade/win-rate?days=N&min_confidence=X` | 胜率（含 G20.3 ext 置信度过滤） |
| GET | `/api/v1/paper-trade/equity-curve?days=N&min_confidence=X` | 净值曲线（含 G20.3 ext 置信度过滤） |

> 模拟交易"不写新表"，复用 `portfolio.is_paper` + `position_transaction.source` + `position_transaction.source_pick_id` 列区分真实/模拟/手工/AI 选股来源。详细见 §6.7 + docs/PHASES.md G20.0。

### 7.8 回测（G12.3 + G12.7 async）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/backtest/strategies` | 可用策略列表 |
| POST | `/api/v1/backtest/run` | 跑回测（同步返回 metrics + equity_curve + trades） |
| POST | `/api/v1/backtest/async-run` | 异步回测（长任务 G12.7 加的，避免 HTTP timeout） |
| GET | `/api/v1/backtest/runs` | 历史 runs |
| GET | `/api/v1/backtest/runs/:id` | 单次 run 详情 |

### 7.9 鉴权（G7.1）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/auth/signup` | 注册（开发期，无邀请码） |
| POST | `/api/v1/auth/login` | 登录（返回 access + refresh JWT） |

### 7.10 私有研究知识库（G23.0，JWT 必须）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/knowledge/documents` | multipart 上传 `.txt` / `.md` / `.markdown`，保存标题、来源和 provenance |
| GET | `/api/v1/knowledge/documents` | 当前用户文档分页列表 |
| GET | `/api/v1/knowledge/documents/:id` | 当前用户文档详情与有序 chunks |
| DELETE | `/api/v1/knowledge/documents/:id` | 当前用户删除文档及 chunks |
| GET | `/api/v1/knowledge/search?q=...&limit=...&as_of=...` | 当前用户 evidence-first lexical search，可选 RFC3339 AsOf 截面 |

上传内容受配置的大小与 rune 上限约束；搜索结果带 document / chunk ID、标题、来源、locator、时间和 score，后续 Agent 必须把这些 evidence 作为回答的可追溯依据。

### 7.11 市场事实（G23.1，JWT 必须）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/facts/latest?subject_type=stock&subject_id=600519.SH&metric=close&as_of=...` | 按时间截面和来源优先级返回最新事实 |
| GET | `/api/v1/facts/history?subject_id=600519.SH&metric=close&start=...&end=...` | 返回有稳定顺序的事实历史 |
| GET | `/api/v1/facts/conflicts?subject_id=600519.SH&metric=close&as_of=...` | 返回匹配事实的来源记录，供冲突审计 |

事实接口只读、不下单；调用方必须把 `as_of`、`observed_at`、`freshness` 和 `source_record_id` 一并展示或传给后续研究编排。

### 7.12 WebSocket

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/ws/market` | 实时行情推送（G14+ 重新引入，承接 Python era 的 `/ws/market` 计划） |
| GET | `/api/v1/ws/stats` | WS 连接 / 订阅统计（监控用） |
| GET | `/api/v1/ws/job` | 异步任务进度推送（G22.7 — 独立 `JobHub` 复用同一 bus 的 `ws.job` 通道） |
| GET | `/api/v1/ws/job/stats` | JobHub 连接 / 订阅统计（监控用） |

**G22.7 加注**：market hub 和 job hub 是**两个独立 `wshub.Hub` 实例**（一个 `*Hub` 给
行情用 `*model.QuoteRealtime`，一个 `*JobHub` 给 job 进度用 `wshub.JobProgressEvent`），
但**共享一个 `wshub.MessageBus` 实例**（不同 channel：market `ws.quote` / job `ws.job`）。
bus 是 transport，channel 是 namespace — 单 pod 1 个 `InMemoryBus` / 多 pod 1 个 Redis
pub/sub 同时背两个 channel。新增 bus 类型不需改 hub（`Publish(ctx, channel, msg)`
接口不变）；新增 hub 类型走 `NewJobHub(log, bus, channel)` 而不是新建 bus。

后端 emit 4 个 checkpoint：`pending`（RunAsync 同步返 ID 前）/ `running`（executeAsyncRun
status UPDATE 后）/ `success`（transaction commit 后）/ `failed`（markAsyncFailed 后）。
`service.JobPublisher` 是接口层（nil-safe），bus-backed 实现 `*BusJobPublisher` 由
`main.go` 注入到 `BacktestService`。

**73 端点 v2.4 计数**：原 v2.2 的 65 + G23.0 知识库 5 + G23.1 事实 3 = 73（不重复计算 `/ai-pick/generate` GET mirror）。

---

## 8. 性能 / 安全

| 维度       | 方案                                                                 |
| ---------- | -------------------------------------------------------------------- |
| 接口限流   | **G22.6 per-IP token bucket middleware 已落地**（`server/middleware/ratelimit.go` 手写 250 行，0 new deps）—— per-IP `map[string]*bucket` + LRU 50k（4MB 内存上限）+ `X-RateLimit-Limit/Remaining/Reset` + `Retry-After` header；`0-or-explicit` 规则（`rps=0 \|\| burst=0 \|\| !enabled` → no-op）；exact-match `ExcludePaths`（防 `/health` 误匹配 `/healthz`）；HTTP429 alert（G22.6 close-out）监控 429 比率 > 10% 持续 5m |
| 鉴权       | JWT（access 30min + refresh 7d）；`POST /api/v1/auth/login` 等接口在 G7.1 实现，前端 `src/api/http.ts` 拦截器统一处理 401 |
| CORS       | 开发期 `*`，生产期收敛到前端域名；`middleware/cors.go`             |
| SQL 注入   | GORM 参数化；不拼接 SQL                                              |
| 敏感配置   | `.env` / `config.local.yaml` 注入，**不提交**（`.gitignore` 覆盖）  |
| 行情缓存   | Redis 3s TTL（`AH_REDIS` 可选；nil 时降级走 DB）                    |
| 历史查询   | MySQL 索引 + 分页（`kline_daily` 上 `(ts_code, trade_date)` 联合唯一） |
| 大数据量   | 暂未按月分区；数据量过千万再加                                       |
| 长任务     | 同步执行（`POST /backtest/run` 返回结果）；异步 + 任务 ID 走 G13+    |
| 优雅停机   | SIGINT/SIGTERM → 5s drain → scheduler 先停 → HTTP 后停              |
| 数据库自动恢复 | G12.6：`ensureDatabase` 在 InitGorm 开头自动 `CREATE DATABASE IF NOT EXISTS` |
| LLM 失败   | `llm.Manager.Call` 错误返回 503，前端引导用户检查 config             |

**GORM zero-value 陷阱**（高频踩坑）：`int` / `bool` / `string` 零值 + `gorm:"default:X"` tag 时，`Create()` 会跳过该列写入。详见 [`docs/GOTCHAS.md`](./GOTCHAS.md#gorm-v2-zero-value-会跳过-default-tag)。

---

## 9. 实施路线图

### 9.1 已完成（main 分支 230+ commit，HEAD = `cad6925`）

> **v2.2 同步**：G22 阶段全部完成（详见 `docs/PHASES.md` 每个 phase section）。下表只列**阶段级别**摘要，详细子阶段见 PHASES.md。

| 阶段 | 内容 | 关键 commit |
| --- | --- | --- |
| **G0** | Go 重启脚手架 / Viper+GORM+Zap / `/health` / CORS | `02bcc84` |
| **G1** | GORM 模型（24 张表 v2.0 baseline） | `02bcc84` |
| **G2** | 数据源层（akshare / tushare HTTP client + Manager 抽象） | `f42fac5` |
| **G3** | robfig/cron 调度 + jobs + JobLog | `7e360d6` |
| **G4** | 行情 API（DB-first + jobs sync） | `d88c466` → `feda8ce` |
| **G5** | 基本面 4 表 API + financial_sync job | `7118958` → `f979c17` |
| **G6** | 技术指标包 / 信号评分 / 预测服务 | `319030a` → `8ccf36c` |
| **G7** | 用户 / 自选 / 组合 / 回测引擎初版 | `f0e91e2` → `e1ba36a` |
| **G8** | docker + e2e smoke + AutoMigrate | `6cc1d55` → `887d124` |
| **G9** | 前端 wiring（auth / watchlist / portfolio） | `35be62e` → `9b088be` |
| **G10** | LLM Intelligence Suite（G10.0-G10.10） | `e3a055b` → `f3cdf2a` |
| **G11** | 技术分析重做（指标引擎 / 信号 / 形态 / LLM 集成 / K 线 UI） | `a58a5be` → `e6dba30` |
| **G12** | 回测（引擎 / API / UI / G11 策略 / auto-init DB） | `7d7482a` → `70ddc7e` |
| **G13** | 预测落地（forecast batch 持久化 + scheduler 配 + 前端） | `1bc49a2` → `3a99c0f` |
| **G14** | 调度 UI（DB-driven config + CRUD API + admin 页面） | `fec9514` |
| **G14.1** | 调度 ops UI（job_log 审计 / 健康检查） | `6de73f3` |
| **G15** | 数据同步 meta（zombie job_log cleanup 等） | `80a3131` |
| **G16** | 筹码分布（service + REST + G16.4 schema + 测试） | G16.x 多 commit |
| **G17.0** | 龙虎榜（top_list 表 + service + REST + 前端） | G17.0 |
| **G17.1** | 涨停板（zt_pool 表 + service + REST + 前端） | G17.1 |
| **G17.5** | 龙虎榜 / 涨停 UI polish | `f6c9576` 等 |
| **G18.0-G18.5** | 盘口（depth_snapshot + large_order + cancel_signal + 3-cell panel） | G18.0-G18.5 |
| **G18.9** | 盘口 config 化 retention | `a13cdc6` |
| **G18.10** | order-book imbalance + spread signal + book lock | `c634534` → `521ea59` |
| **G18.11** | 撤单柱状图 + 大单 side-flow bar + 盘口跨周期 | `f6c9576` → `1cb68b5` |
| **G18.10/11 cleanup** | book_lock signal + period aggregation | `521ea59` → `64db36a` |
| **G19** | AI 选股（ai_pick 表 + LLM generate + REST + 4 档 verdict badge） | G19.0-G19.5 |
| **G20** | 模拟交易（paper-trade service + summary / win-rate / equity-curve） | G20.0-G20.4 |
| **G20.3 ext** | paper-trade min_confidence filter | `348b9bd` |
| **G20.3 cleanup** | spread_window config 化 + data-too-stale warn | `effb4df` → `cb52f77` |
| **G21** | 资讯 / 公告（news 表 + aggregator + REST + 前端） | G21.0-G21.4 |
| **G18.x** | depth period aggregation（volume profile over time） | `362254c` → `459dae8` |
| **G22.1** | per-fill source（`Source.FetchPerFill` 1-min kline 接入 `large_order` 表 `order_type="1min_kline"`，跟 daily 共存同表） | `ad0ec8f` → `adc7de6` → `9295fd5` |
| **G22.1.d** | per-fill 7d retention（拆 `DeleteOlderThan` daily-only + `DeletePerFillOlderThan` per-fill-only，shared table + `order_type` discriminator，0 schema 改动） | `fe828fd` + `c82c2d1` |
| **G22.5** | Prometheus + Grafana source 层可观测性（7 metric + 3 panel + 4 alert + trySources 中央拦截 + bounded label cardinality） | `4870be2` + `d8e0cfa` |
| **G22.6** | per-IP token bucket rate limit middleware（0 new deps / 0-or-explicit 规则 / LRU 50k IP / exact-match path exclusion / X-RateLimit-* + Retry-After headers / HTTP429 alert） | `382c517` + `a4889e5` |
| **G22.7** | WS task progress（`/ws/job` 端点 + 独立 `JobHub` 复用同 bus 的 `ws.job` 通道 + `BacktestService` 4-checkpoint emit + 前端 `useJobProgress` composable + progress bar UI） | `c1b5f03` + `3dcb2c8` |
| **G22.8** | housekeep config 收尾（`PankouConfig` +9 字段全 config-driven，viper decimal hook，0-or-explicit 一致） | `14e292a` |
| **G22.9** | legacy worktree 清理（19 个老 / 已合并 worktree 一次性 archive + AGENTS.md §1 重写） | `4cdd678` |
| **G23.0** 🟡 | 金融研究知识基础：owner-scoped 私有文档、稳定分块、provenance evidence、词法检索与 JWT API | `62a2245` → `a0695d5` |
| **G23.1** 🟡 | 市场事实层：事实契约、来源与 freshness、as-of 查询、已有数据适配器、同步作业与 JWT 只读 API | `6f09f62` → `384f909` |

> 详细 commit hash 列表参见 `git log --oneline main` + `docs/PHASES.md` 每个 phase 行的"关键 commit"列。

### 9.2 下一阶段方向（G23.2+ · **待 owner 拍板**）

> G23.0 知识底座与 G23.1 市场事实层已在当前 branch 完成（见 §9.1）。下面列主动雷达和研究 Agent 的后续候选方向。
> 不预设路线，由 owner 根据实际使用情况定先后。

| 候选 | 前置依赖 | 预期收益 | 风险 |
| --- | --- | --- | --- |
| **G23.2 — market radar / brief** | G23.1 facts + scheduler | 盘前 / 盘后扫描异动、公告和 watchlist 变化，生成可回溯简报 | 噪声控制、重复提醒、行情源限频 |
| **G23.3 — research agent** | G23.1 facts + G23.2 radar + G23.0 personal KB | 对话式研究、自动引用证据、区分事实与推断 | LLM 幻觉、引用完整性、成本与延迟 |
| **G23.4 — semantic retrieval + evaluation** | G23.0 lexical baseline + research traces | embedding / rerank、离线检索评测和回答质量回归 | 引入向量基础设施、评测集维护 |
| **G22.2 — depth profile 涨跌幅 / 板块归类视图** | G18.x.a volume profile 已具备 | 按板块归类深度走势，发现板块整体异动 | 行业分类准确度依赖 stock.industry_code |
| **G22.3 — Agent 平台化**（多策略调度 + 用户自建） | G10 agent_conversations 已具备 | 让 owner 自定义 6 个策略之外的对话模板 | 策略沙箱 + 审核流程 |
| **G22.4 — paper-trade 实盘对照**（拉券商 API 真实成交） | ⚠️ 监管 + 合规复杂 | 模拟 → 实盘闭环 | **建议显式不做**（G13.9 同源）|
| **G22.10 — realtime per-tick**（`push2.eastmoney.com details/get` market hours only） | G22.1 per-fill source 已具备 + G22.7 WS 推送已具备 | book_lock signal 切到 per-tick 触发；buy/sell 准确判定（取代 close>open 启发式） | market hours only（09:30-15:00 之外空）需要前端友好提示 |
| **G22.11 — WS snapshot-on-subscribe**（subscribe 时主动 push 当前 state） | G22.7 JobHub + BacktestService 集成 | 消除 late-subscribe 丢早期事件的痛点（用户提交后再开 WS 看不到 pending/running） | hub 加 snapshot provider 闭包，复杂度 O(1) |
| **G22.12 — multi-pod shared rate limit**（Redis bucket store） | G22.6 rate limit 已具备 | N pod 部署时跨 pod 共享限流（当前每 pod 独立 bucket = N× rate） | 加 Redis 依赖（已经有 AH_REDIS，只加用法） |
| **G22.13 — Prometheus pushgateway / short-lived job metrics** | G22.5 source monitoring 已具备 | 短命任务（fetch_history 一次性 SQL）现在打不进 prometheus，pushgateway 让 cron 任务上报 | 引入新依赖 + pushgateway 部署 |
| **G22.14 — per-route rate limit** | G22.6 rate limit 已具备 | `/api/v1/backtest/run` 跟 `/health` 走不同 rate（防 backtest 跑满） | route-specific config block（参考 PankouConfig 模式） |

**建议优先级（仅供参考）**：
1. **G22.10 realtime per-tick** —— G22.1 的 side 启发式不准确（close>open≠buy dominant），book_lock signal 切到真实逐笔才闭环
2. **G22.11 WS snapshot-on-subscribe** —— G22.7 的 late-subscribe 痛点有现成解（小改动），高 ROI 低风险
3. **G22.12 multi-pod shared rate limit** —— 多 pod 部署 day-1 痛点（每 pod 独立 bucket = N× rate），G22.6 已留 escape hatch（注释里写"future 切 Redis"）

### 9.3 工程纪律（贯穿所有阶段）

- 一个特性一个 worktree（`<repo>/.worktrees/<branch>/`）
- 一个特性 N 个独立 commit，每块停下等 owner review 再走下一块
- commit author 固定 `金亚峰 <jinyafeng@zhoupdata.com>`，走 `-c` 临时注入
- 不 fork gin-vue-admin 当基础（BSL 1.1），目录结构参考即可，所有代码自己写
- 不主动 `git push origin` —— owner 自己推
- 看到空目录（带 `.gitkeep`）不要填，那是后续阶段的事

---

## 10. 风险 & 待确认事项

### 风险（提前打预防针）

| 风险                       | 应对                                                                              |
| -------------------------- | --------------------------------------------------------------------------------- |
| akshare 频繁调用被封       | **G22.6 落地**：应用层 per-IP token bucket middleware（0 new deps） + jobs 调度限频 + 公开 scrape 友好提示 |
| 实时行情延迟               | akshare 是聚合源，秒级延迟；高频需求后期换券商 L2                                |
| AI 预测准确率天花板         | UI 已强调"参考信号非交易信号"；G19 verdict badge 4 档分级                          |
| 数据合规                   | **不接入实盘交易接口**（G22.4 仍建议显式不做）                                    |
| 单兵开发节奏               | worktree 分块 + 每块 < 1 天可 review                                               |
| SQLite vs MySQL 行为差异   | GORM zero-value / DATETIME 精度等差异已在 [`docs/GOTCHAS.md`](./GOTCHAS.md) 集中记录（v2.2 累计 50+ 条） |
| ARCHITECTURE.md 与代码漂移 | **v2.2 同步 G22.x 后**：PHASES.md 是 ground truth（每个 phase commit 后立即 append），ARCHITECTURE.md 滞后 1-2 阶段；G23.x 收尾时再做 v2.3 同步 |
| 数据源 push2his 公开端点不可达 | dev box 网络受限，akshare 实时行情 + eastmoney 大单 / 资金明细公开端点偶发不可达；dev 部署前 owner 必须手验 |
| per-fill source 数据精度差距 | **G22.1 落地**：1-min kline 接入，`large_order` 表 `order_type="1min_kline"` 走 7d retention；side 启发式仍不准确（close>open≠buy dominant），真正 buy/sell 准确判定留 G22.10 realtime per-tick（`push2.eastmoney.com details/get` market hours only）|
| spread_window / 派生信号参数硬编码 | **G22.8 落地**：`PankouConfig` +9 字段全 config-driven（imbalance / spread / dedup / 6 poller timeouts），viper decimal hook；0-or-explicit 规则一致 |
| Cron enabled 开关 yaml-vs-DB 漂移 | G14 把 job 迁到 DB-driven config 后 `config.yaml` 里的 `scheduler.jobs[].enabled` 字段被 Viper merge 时覆盖 DB 配置；老 job 改 DB 不会生效；详见 PHASES.md G14 已知遗留 |
| 大数据量深度分桶内存压力 | G18.x.a 24h × 6 tick × 20 row = 57.6k row，limit 200k 设了 sanity check；G22.8 收尾统一 housekeep 已完成（`pankou_housekeep` 4-cutoff bundle：depth 1h / cancel 24h / large_order daily 30d / large_order per-fill 7d，per-table zero-check + log warn） |
| 静态资源 frontend 跨 worktree node_modules | monorepo + git worktree 切分支时，frontend/node_modules 不会自动带过来；fastest 复用主仓：`rm -f node_modules && ln -s ../../../frontend/node_modules node_modules`（绝对路径，不是相对）；详见 [`docs/GOTCHAS.md`](./GOTCHAS.md#frontend-node_modules-symlink-陷阱) |
| 派 5 个 worktree 跨 minute boundary flake test | G18.x.a Aggregate 内部用 `time.Now()` 算 partial-bucket 边界，test fixture 用 `time.Date(...)` 跟 service 差几年 SQL 永远 miss；解法是 service 加 `aggregateWithNow` private variant 给 test pin time，public `Aggregate` 走 `time.Now()`；详见 GOTCHAS.md |
| G22.7 WS late-subscribe 丢早期事件 | 用户开 WS 时 worker 已 emit `running`，收不到 pending/running 早期事件；兜底走 HTTP `GET /backtest/runs/:id`；G22.11 WS snapshot-on-subscribe 是现成解（hub 加 snapshot provider 闭包，复杂度 O(1)）|
| 私有研究资料越权或失去来源 | G23.0 所有文档 / chunk 查询都带 owner_id；搜索返回 evidence locator / hash；后续 Agent 不得把无来源的 LLM 文本当成事实 |
| 知识库检索初期召回不足 | G23.0 先使用可解释 lexical baseline；保留 chunk provenance 和 Searcher 接口，G23.4 再引入 embedding / rerank 与评测集 |

### 待确认 / 已决策

1. ✅ **项目代号**：`alphahunter`
2. ✅ **包名**：`alphahunter`（go module path）
3. ✅ **数据库**：`MySQL 8.0`（utf8mb4 / utf8mb4_unicode_ci，无分区）
4. ✅ **数据源主选**：`tencent` + `baostock` + `akshare` 免费能力路由；**per-fill 数据源（东财资金明细）已接入**（G22.1）
5. ✅ **LLM**：OpenAI-compatible 协议（Mock + 真实 provider 都走同一抽象）
6. ✅ **UI 库**：`Element Plus`
7. ✅ **G13-G22.1.d 全部完成**（230+ commit）；🟡 **G23.0 知识底座已在 branch 完成**（38 张表，70 端点）
8. ✅ **G22.6 限流策略**：per-IP token bucket（按 IP）+ 0-or-explicit 开关（operator 全局 enable / disable）；按 user / 按接口分级留 G22.14 跟进
9. ✅ **WebSocket 鉴权**：G22.7 `/ws/job` 不带鉴权（个人单兵工具，无 multi-tenant；与 `/ws/market` 一致）；future 加 user auth 走 Bearer token in query
10. ✅ **per-fill 数据源端点 + 反爬策略**：东财 `push2his kline/get klt=1`（公开端点无需 token），threshold 50 万 + tier 5m/1m/500k/200k 分类；realtime per-tick 留 G22.10
11. ⏳ **G22.10+ 优先级** —— 候选见 §9.2，owner 拍板

---

## 11. 交付物 & 文档链接

| 文档 | 路径 | 状态 |
| --- | --- | --- |
| 架构文档（本文件） | [`docs/ARCHITECTURE.md`](./ARCHITECTURE.md) | **v2.2 Go era · G22.x 同步**（本次重写） |
| 实施阶段详情 | [`docs/PHASES.md`](./PHASES.md) | **v2.2 同步**（G0-G22.1.d 全部，~57 阶段，55+ 已知遗留条目） |
| 项目级踩坑集中地 | [`docs/GOTCHAS.md`](./GOTCHAS.md) | 维护中（v2.2 累计 55+ 条，涵盖 G13-G22.1.d 高频踩坑） |
| 项目门面 | [`README.md`](../README.md) | v1.7（覆盖 G10 套件；G18.x 同步建议下个 phase 单独走） |
| AI agent 协作规约 | [`AGENTS.md`](../AGENTS.md) | v2.0（G22.9 housekeeping 重写 §1 命名约定） |
| 后端启动 / 测试 / 代码质量 | [`server/README.md`](../server/README.md) | 需更新（G12 后） |
| 前端启动 / 类型检查 / 构建 | [`frontend/README.md`](../frontend/README.md) | 需更新（G11.5 后） |
| Docker 编排 | [`docker-compose.yml`](../docker-compose.yml) | 多 profile |
| CI | [`.github/workflows/ci.yml`](../.github/workflows/ci.yml) | 基础 |
| 零成本调度 | [`.github/workflows/daily-analysis.yml`](../.github/workflows/daily-analysis.yml) | G10.8 |
| Prometheus 监控 | [`docker/monitoring/README.md`](../docker/monitoring/README.md) | v2.2 同步（16 panel / 25 alert / 5 rule 文件） |

---

## 附录 · v1.0 Python era 归档

v1.0 文档描述的是 Python 3.14 + FastAPI + SQLAlchemy + APScheduler 时代（已 archive）。其内容跟当前 Go 代码已完全脱钩，作为历史快照保留参考：

- 主要技术栈（Python 时代）：Python 3.14 / FastAPI / SQLAlchemy 2.0 (async) / Pydantic v2 / alembic / APScheduler / akshare / tushare / loguru / pydantic-settings / httpx / sklearn + PyTorch
- 当时路线图：Phase 0-10（scaffold → ingest → market-api → ta-analysis → fundamental → forecast → user-backtest → scheduler-lifespan → llm-polish）
- 当时目录结构：`backend/src/alphahunter/` + `frontend/src/`
- 旧 worktree（G22.9 housekeeping 已清理）：`phase0-scaffold` / `phase1-ingest` / `phase2-market-api` / `phase3-ta-analysis` / `phase4-fundamental` / `phase6-forecast` / `phase7-user-backtest` / `phase9-10-llm-polish` —— 分支已删除，历史 commit 仍在 git reflog / 远端
- 切换原因：性能 + 部署友好性 + 静态类型安全 → Go 1.22+

> **建议**：v1.0 文档当前在 git 历史中可访问（`git log -- docs/ARCHITECTURE.md`），不必保留单独 archive 文件；如需明确标 history，可在 git tag 上记一笔 `arch-v1-python`。

---

_文档维护者：项目 owner · 最后更新：2026-07-30 · 对应 main HEAD `cad6925`_
