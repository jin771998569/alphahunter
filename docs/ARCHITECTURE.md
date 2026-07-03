# alphahunter · 架构设计 v2.0

> 项目代号：`alphahunter`
> 文档版本：v2.0（Go era）
> 适用人群：项目 owner / 后续协作者 / AI 编码 agent
> 上一版本：[v1.0 Python era（已 archive）](#附录-v10-python-era-归档) —— 历史快照，跟当前代码已脱钩，请勿参考实现细节

---

## 0. 文档地图

- §1 项目定位
- §2 技术栈选型（带理由）
- §3 系统架构图
- §4 项目目录结构（Go era 实际布局）
- §5 数据库 Schema（24 张表）
- §6 核心模块设计
- §7 API 设计（Gin v1 实际路由）
- §8 性能 / 安全
- §9 实施路线图（G0-G12 已完成，G13+ TBD）
- §10 风险 & 待确认事项
- §11 交付物 & 文档链接

---

## 1. 项目定位

| 维度       | 定位                                                                  |
| ---------- | --------------------------------------------------------------------- |
| 类型       | **个人量化研究 + 投研辅助系统**（B 端量化平台、交易执行不在首期）      |
| 核心能力   | 数据采集 · 行情分析 · AI 决策仪表盘 · Agent 策略问股 · 回测 · 多通道推送 |
| 数据范围   | A 股为主，港股 / 美股 / ETF / 指数作扩展                              |
| 用户       | 项目 owner 本人（个人研究）+ 后续可对外开放                          |

**核心功能（首期）**：
1. A 股全市场行情采集（实时 + 历史，akshare 主 / tushare 备）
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
│  │ /health │ │ market  │ │ analysis│ │ agent   │ │ backtest│    │
│  │ /stock  │ │ /system │ │  (LLM)  │ │  (LLM)  │ │         │    │
│  └─────────┘ └─────────┘ └─────────┘ └─────────┘ └─────────┘    │
└──────┬───────────────────────────────────────────────────────────┘
       │ 读 / 写
       ▼
┌──────────────────────────────────────────────────────────────────┐
│                  Service Layer (业务编排)                          │
│  MarketService · AnalysisService · AgentService                   │
│  TechAnalysisService · BacktestService · NewsAggregator           │
└──────┬──────────────┬─────────────────┬─────────────────┬────────┘
       │              │                 │                 │
       ▼              ▼                 ▼                 ▼
┌──────────────┐ ┌──────────────┐ ┌──────────────┐ ┌──────────────┐
│ GORM DB      │ │ Source Mgr   │ │ LLM Mgr      │ │ Notify Mgr   │
│ (MySQL/SQLite│ │ akshare/tush │ │ Mock/OpenAI  │ │ wechat/feishu│
│  AutoMigrate)│ │ are/news     │ │ compatible   │ │ /tg/disc/sl  │
│ 24 张表      │ │              │ │              │ │ /email       │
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
InitConfig → InitLogger → InitGorm → InitRedis
   → InitSourceManager
   → InitLLMManager → InitNews → InitNotify
   → InitAnalysisService → InitAgentService
   → InitTechAnalysisService → InitBacktestService
   → AutoMigrate(13 张主表)
   → InitRouter
   → [optional] InitScheduler + Start + WarmupOnStart
   → http.ListenAndServe(:8888) + SIGINT/SIGTERM graceful drain (5s)
```

每个 `Init*` 函数：
- 读 `global.AH_CONFIG` 决定是否启用 / 走哪个 provider
- 把构造好的实例挂到 `global.AH_*` 单例上
- 失败用 `global.AH_LOG.Fatal` 直接退出（无 fallback）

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

## 4. 项目目录结构（Go era 实际布局）

```
alphahunter/
├── server/                        # Go 1.22+ · Gin + GORM + Viper + Zap + robfig/cron
│   ├── main.go                    # 入口：按依赖顺序调用 initialize/*
│   ├── api/v1/                    # HTTP handler 层（11 个文件 + 2 个 test）
│   │   ├── market.go              # /stocks /stocks/:code /kline /quote /indices /industries
│   │   ├── analysis.go            # /analyses (LLM dashboard)
│   │   ├── analysis_tech.go       # /analysis/:ts_code + /analysis/batch (G11)
│   │   ├── agent.go               # /agent/* (G10.9)
│   │   ├── backtest.go            # /backtest/* (G12.3)
│   │   ├── stock.go               # /stock/count
│   │   ├── scheduler.go           # /system/scheduler + /system/scheduler/run
│   │   └── health.go              # /health
│   ├── service/                   # 业务服务层
│   │   ├── market_service.go      # DB-first；kline 命中走 source.Manager 回写
│   │   ├── analysis_service.go    # LLM 决策仪表盘
│   │   ├── tech_analysis_service.go # G11 技术分析
│   │   ├── tech_payload.go        # G11 indicator/signal/pattern payload 拼装
│   │   ├── backtest_service.go    # 回测 run 编排
│   │   ├── g11_signal_strategy.go # G11SignalStrategy: MACross(5,20)
│   │   ├── news_aggregator.go     # 新闻 + 简单中文情绪打分
│   │   ├── errors.go              # service 共享 sentinel errors
│   │   ├── agent/                 # Agent 策略问股子包
│   │   │   ├── agent_service.go   # 多轮持久化 + 6 策略
│   │   │   └── helpers.go
│   │   └── prompt/                # LLM prompt 模板子包
│   │       └── builder.go
│   ├── backtest/                  # 回测引擎（纯函数式，无 DB / HTTP 依赖）
│   │   ├── engine.go              # 事件驱动 + onTrade callback
│   │   ├── metrics.go             # 年化 / 夏普 / 最大回撤 / 胜率 / 盈亏比
│   │   └── strategies.go          # 内置策略 registry
│   ├── indicator/                 # G11 技术指标纯函数包
│   │   ├── indicator.go           # MA / EMA / MACD / KDJ / BOLL / RSI
│   │   ├── signal.go              # 金叉死叉 / 突破 / 超买超卖
│   │   └── pattern.go             # 头肩顶 / 头肩底 / 双底 / 双顶 / 三角 / 通道
│   ├── jobs/                      # robfig/cron 调度任务
│   │   ├── stock_list_sync.go     # 每周日全量
│   │   ├── index_list_sync.go     # 指数列表
│   │   ├── industry_sync.go       # 行业分类
│   │   ├── kline_sync.go          # 日 K 增量
│   │   ├── quote_sync.go          # 实时快照
│   │   ├── daily_analysis.go      # 工作日 18:00 跑 LLM 决策 + 推送
│   │   └── job_log.go             # JobLog 落库 + 失败重试封装
│   ├── source/                    # 外部数据源（HTTP 调用，不绑 SDK）
│   │   ├── source.go + manager.go # 抽象接口 + provider registry
│   │   ├── akshare/               # akshare HTTP 客户端（kline/quote/index/industry/stock）
│   │   ├── tushare/               # tushare token 鉴权版
│   │   ├── llm/                   # Mock + OpenAI-compatible + Manager
│   │   ├── news/                  # eastmoney 实时新闻 + mock
│   │   └── notify/                # 6 通道 + Manager
│   ├── model/                     # GORM 模型
│   │   ├── stock.go               # stock
│   │   ├── index_basic.go         # index_basic
│   │   ├── industry.go            # industry
│   │   ├── kline.go               # kline_daily + kline_30m
│   │   ├── quote_realtime.go      # quote_realtime
│   │   ├── financial.go           # financial_balance/cashflow/income/indicator
│   │   ├── forecast.go            # prediction + model_training + industry_snapshot
│   │   ├── user.go                # user + watchlist + portfolio + position + job_log
│   │   ├── decision_dashboard.go  # analysis_reports + agent_conversations
│   │   ├── signal.go              # tech_analysis_results + signal_points
│   │   └── backtest.go            # backtest_runs + backtest_trades
│   ├── initialize/                # 启动顺序（每子系统一个文件）
│   │   ├── config.go + log.go + gorm.go + redis.go
│   │   ├── source_manager.go      # 含 MarketService 装配
│   │   ├── llm_manager.go + news_manager.go + notify_manager.go
│   │   ├── analysis_manager.go + agent_manager.go
│   │   ├── tech_analysis_manager.go + backtest_manager.go
│   │   ├── scheduler.go + router.go
│   ├── core/                      # 跨服务基础设施
│   │   └── scheduler.go           # robfig/cron 封装 + EntryID + PrevRun
│   ├── global/                    # 13 个 AH_* 单例
│   │   └── global.go              # AH_CONFIG/VP/LOG/DB/REDIS/SOURCE_MGR/LLM_MGR/...
│   ├── middleware/                # Zap logger + CORS
│   ├── router/                    # Gin 路由注册
│   │   └── router.go              # 唯一一处注册路由
│   ├── config/                    # Viper 配置 struct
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
│   │   ├── views/                 # 13 个视图（Dashboard/StockDetail/Industry/...）
│   │   ├── api/                   # 8 个 axios 客户端（market/analyses/agent/backtest/...）
│   │   ├── router/                # Vue Router 配置
│   │   ├── components/            # 公共组件（KLine / IndustryPie / ...）
│   │   └── main.ts
│   ├── tests/                     # vitest
│   ├── vite.config.ts             # dev proxy → http://localhost:8888
│   └── vitest.config.ts           # 独立配置，不 merge vite 插件
│
├── .github/workflows/
│   ├── ci.yml                     # 基础 CI（build + vet + test，矩阵并行）
│   └── daily-analysis.yml         # 零成本定时（cron 触发 daily_analysis job）
│
├── docker/                        # Dockerfile + nginx 配置
├── docs/
│   ├── ARCHITECTURE.md            # 本文档
│   └── GOTCHAS.md                 # 项目级踩坑集中地
├── docker-compose.yml             # 多 profile：mysql / redis / backend / frontend
├── AGENTS.md                      # AI agent 协作规约
└── README.md
```

---

## 5. 数据库 Schema（24 张表）

> 主键策略：**自增 BIGINT** + 业务唯一键（如 `ts_code + trade_date`）联合唯一约束
> 时间字段：K 线 / 报告期用 **DATE**；快照 / 实时用 **DATETIME(3)** 毫秒精度
> 字符集：**utf8mb4 / utf8mb4_unicode_ci**
> 索引：**(ts_code, trade_date DESC)** 等组合索引覆盖核心查询
> 迁移：启动时 `global.AH_DB.AutoMigrate(...)`（见 `main.go:67`），幂等可重复跑

### 5.1 元数据表（4 张）

| 表名 | 模型 | 主键 / 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `stock` | `model.Stock` | id / `ts_code` UNIQUE | ts_code, symbol, name, industry, industry_code, market, list_date, is_active, extra(JSON) |
| `index_basic` | `model.IndexBasic` | id / `ts_code` UNIQUE | ts_code, name, market, publisher, category, list_date, is_active |
| `industry` | `model.Industry` | id / `code` UNIQUE | code, name, level, parent_code |
| `industry_snapshot` | `model.IndustrySnapshot` | id / `(industry_code, snapshot_date)` UNIQUE | pe_avg, pb_avg, change_pct_*, net_inflow, top_stocks(JSON) |

### 5.2 行情表（3 张）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `kline_daily` | `model.KlineDaily` | `(ts_code, trade_date)` | open/high/low/close, pre_close, change_pct, vol, amount, turnover_rate, adj_factor |
| `kline_30m` | `model.Kline30M` | `(ts_code, trade_time)` | open/high/low/close, vol, amount |
| `quote_realtime` | `model.QuoteRealtime` | id 自增 | ts_code, snapshot_time, price, bid1/ask1/volume, 索引 `(ts_code, snapshot_time)` |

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

### 5.5 AI / LLM 表（4 张，G10）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `analysis_reports` | `model.AnalysisReport` | id | ts_code, status(pending/success/failed), score, recommendation, summary, dashboard(JSON), error |
| `agent_conversations` | `model.AgentConversation` | id | session_id, ts_code, strategy_id, title, messages(JSON), last_message_at |
| `prediction` | `model.Prediction` | id / 索引 `(ts_code, predict_date DESC)` | model_name, target_date, horizon, direction, prob_up/down, predicted_return, confidence, features(JSON), is_actual_filled, actual_return |
| `model_training` | `model.ModelTraining` | id / 索引 `(model_name, version)` | train_start/end, metrics(JSON), params(JSON), artifact_path, status, started_at, finished_at |

### 5.6 回测表（2 张，G12）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `backtest_runs` | `model.BacktestRun` | id | strategy_id, ts_code, start_date, end_date, initial_cash, metrics(JSON), equity_curve(JSON), config(JSON), status, finished_at |
| `backtest_trades` | `model.BacktestTrade` | id / 索引 `(run_id, trade_date)` | run_id, trade_date, side(buy/sell), price, qty, notional, commission, realized_pnl, note |

### 5.7 用户 / 自选 / 组合（5 张，G7）

| 表名 | 模型 | 唯一键 | 核心字段 |
| --- | --- | --- | --- |
| `user` | `model.User` | id / `username` UNIQUE | username, email, password_hash(bcrypt), is_active, created_at |
| `watchlist` | `model.Watchlist` | id / `(user_id, ts_code, group_name)` UNIQUE | user_id, ts_code, group_name, sort_order, note |
| `portfolio` | `model.Portfolio` | id / 索引 `(user_id)` | user_id, name, initial_cash, created_at |
| `position` | `model.Position` | id / `(portfolio_id, ts_code)` UNIQUE | portfolio_id, ts_code, shares, avg_cost, open_date, note |
| `job_log` | `model.JobLog` | id / 索引 `(job_name, started_at DESC)` | job_name, status, started_at, finished_at, records_affected, error_message |

**24 张表总览**：
- 元数据 4 + 行情 3 + 基本面 4 + 技术 2 + AI/LLM 4 + 回测 2 + 用户域 5 = **24**

> **Schema 演进纪律**：新建表 / 加列都通过 GORM model 的 struct tag 描述，启动时 `AutoMigrate` 自动同步。**不引入 alembic / migrate CLI**（AGENTS.md §3 已说明）；改动后跑一遍 `go test ./model` 验证 model 与 DB 一致。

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
    // ...
}

// Provider 注册
source.Register("akshare", akshare.New(...))
source.Register("tushare", tushare.New(token))

// 使用（业务层不感知 provider）
rows, err := global.AH_SOURCE_MGR.FetchKlineDaily(ctx, "akshare", "600519.SH", start, end)
```

**已实现的 provider**：
- `akshare`（主）：免费中文活跃，HTTP 调用 akshare 的 REST endpoint
- `tushare`（备）：pro token 鉴权版，财务数据更全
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

### 6.8 全局状态（`global.AH_*`，13 个单例）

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
| `AH_NOTIFY_MGR` | `*notify.Manager` | InitNotify |
| `AH_AGENT_SVC` | `*agent.Service` | InitAgentService |
| `AH_TECH_SVC` | `*service.TechAnalysisService` | InitTechAnalysisService |
| `AH_BACKTEST_SVC` | `*service.BacktestService` | InitBacktestService |
| `AH_SCHED` | `*core.Scheduler` | main.go 末尾（条件：config.scheduler.enabled） |

> 命名规范：所有 global 前缀 `AH_`（alphahunter），避免与 stdlib / 第三方同名冲突（见 `global/global.go` 顶部注释）。

---

## 7. API 设计

> 实际路由见 `server/router/router.go`。下方表与代码 1:1 对齐，加新路由只改一个文件。

### 7.1 系统 / 诊断

| 方法 | 路径 | Handler | 说明 |
| --- | --- | --- | --- |
| GET | `/health` | `v1.HealthHandler` | k8s probe 约定，不带 `/api` 前缀 |
| GET | `/api/v1/stock/count` | `v1.StockCountHandler` | stock 表行数快速校验 |
| GET | `/api/v1/system/scheduler` | `v1.SchedulerHandler` | 列出所有 job 及其 next run |
| POST | `/api/v1/system/scheduler/run` | `v1.RunJobHandler` | 手动触发 job（同步执行，返回结果） |

### 7.2 行情（G4.2）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/stocks` | 股票列表（分页 + 筛选） |
| GET | `/api/v1/stocks/:code` | 个股详情 |
| GET | `/api/v1/stocks/:code/kline` | K 线（日 / 30m / 5m，复权） |
| GET | `/api/v1/stocks/:code/quote` | 单只实时报价 |
| GET | `/api/v1/stocks/quote` | 批量报价 `?codes=600519.SH,000001.SZ` |
| GET | `/api/v1/indices` | 指数列表 |
| GET | `/api/v1/industries` | 行业列表（按 level 过滤） |

### 7.3 AI 决策 / Agent（G10.2-G10.9）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/analyses` | 创建 LLM 决策报告 |
| GET | `/api/v1/analyses` | 历史列表 |
| GET | `/api/v1/analyses/:id` | 单份报告详情 |
| GET | `/api/v1/agent/strategies` | 6 个策略 ID + 描述 |
| POST | `/api/v1/agent/chat` | 多轮对话（session_id + strategy_id + question） |
| GET | `/api/v1/agent` | 会话列表 |
| GET | `/api/v1/agent/:id` | 单会话历史 messages |

### 7.4 技术分析（G11.4）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/analysis/:ts_code` | 单只股票的技术分析（指标 + 信号 + 形态） |
| POST | `/api/v1/analysis/batch` | 批量（券商 / 自选股场景） |

> 与 `/analyses`（LLM dashboard）路径上故意区分开——前者是纯指标管线，后者是 LLM 决策报告。

### 7.5 回测（G12.3）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/backtest/strategies` | 可用策略列表 |
| POST | `/api/v1/backtest/run` | 跑回测（同步返回 metrics + equity_curve + trades） |
| GET | `/api/v1/backtest/runs` | 历史 runs |
| GET | `/api/v1/backtest/runs/:id` | 单次 run 详情 |

### 7.6 WebSocket

> 当前未启用（Go era 暂未迁入；Python era 时代 `/ws/market` 计划在 G14+ 重新引入，参见 §9）。

---

## 8. 性能 / 安全

| 维度       | 方案                                                                 |
| ---------- | -------------------------------------------------------------------- |
| 接口限流   | 待引入（G13+）；当前依赖 Nginx 上游限流                              |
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

### 9.1 已完成（main 分支 39 个 commit，HEAD = `9224cf0`）

| 阶段 | 内容 | 关键 commit |
| --- | --- | --- |
| **G0** | Go 重启脚手架 / Viper+GORM+Zap / `/health` / CORS | `02bcc84` |
| **G1** | GORM 模型（24 张表） | `02bcc84` |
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

### 9.2 下一阶段方向（G13+ · **待 owner 拍板**）

> 不预设路线，由 owner 根据实际使用情况定先后。下面是候选方向，每条都标了**前置依赖**和**预期收益**。

| 候选 | 前置依赖 | 预期收益 | 风险 |
| --- | --- | --- | --- |
| **G13.1 — 回测异步化**（长任务走 job + 进度轮询） | 当前 POST 同步返回（G12.3） | 大数据量回测不阻塞 HTTP 连接；前端可显示进度 | 引入异步任务 ID 协议，前端要改造 |
| **G13.2 — WebSocket 实时推送**（/ws/market 行情 + /ws/job 任务进度） | Redis pub/sub（已具备 AH_REDIS） | 行情实时性 + 回测进度可视化 | 鉴权 / 心跳 / 断线重连 |
| **G13.3 — 预测模型落地**（G6 已搭 schema + 框架，缺实际 sklearn 模型） | 历史 K 线 + 财务数据已具备（跑 G4.3 + G5.2 job） | 完整闭环：数据 → 特征 → 模型 → 推理 → UI | 模型准确率天花板需 owner 接受"参考信号非交易信号" |
| **G13.4 — 港股 / 美股扩展** | akshare 已支持；tushare 需另开 pro token | 数据范围从 A 股扩到全球主要市场 | 时区 / 交易日历 / 复权规则差异 |
| **G13.5 — 多用户 + 权限** | 当前 user 表 + JWT 已具备 | 支持多人共用 / 团队场景 | 数据库 schema 微调 + 前端登录态切换 |
| **G13.6 — Prometheus + Grafana 监控** | 无 | 服务可观测性 | 中等工作量，主要是 metrics 埋点 |
| **G13.7 — 接口限流**（slowapi-go / 自实现 token bucket） | 无 | 防滥用 + 防 akshare 频次限制 | 限流策略要 owner 拍 |
| **G13.8 — 回测策略市场**（用户上传自定义策略 + 共享） | backtest/ 引擎已抽象 Strategy 接口 | 社区化 | 安全沙箱 + 审核流程 |
| **G13.9 — 实盘交易接入** | ⚠️ 不在首期（监管 + 合规复杂） | 真正闭环 | 合规 / 风控 / 资金账户；建议显式不做 |

**建议优先级（仅供参考）**：
1. **G13.3 预测模型** —— 已有 schema / 框架，是「数据 → 投研」闭环的最后一环
2. **G13.2 WebSocket** —— 行情实时性是 A 股投研刚需
3. **G13.1 异步回测** —— 当前同步 POST 大数据量会 timeout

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
| akshare 频繁调用被封       | 已加 jobs 调度限频；下一步（G13.7）加应用层限流                                   |
| 实时行情延迟               | akshare 是聚合源，秒级延迟；高频需求后期换券商 L2（G13.2 后）                    |
| AI 预测准确率天花板         | UI 已强调"参考信号非交易信号"；G13.3 上线时再统一文案                             |
| 数据合规                   | **不接入实盘交易接口**（G13.9 仍建议显式不做）                                    |
| 单兵开发节奏               | worktree 分块 + 每块 < 1 天可 review                                               |
| SQLite vs MySQL 行为差异   | GORM zero-value / DATETIME 精度等差异已在 [`docs/GOTCHAS.md`](./GOTCHAS.md) 集中记录 |
| ARCHITECTURE.md 与代码漂移 | 本次重写对齐了 main HEAD（`9224cf0`）；后续每次大改动 owner 应主动要求同步文档  |

### 待确认 / 已决策

1. ✅ **项目代号**：`alphahunter`
2. ✅ **包名**：`alphahunter`（go module path）
3. ✅ **数据库**：`MySQL 8.0`（utf8mb4 / utf8mb4_unicode_ci，无分区）
4. ✅ **数据源主选**：`akshare` 主 + `tushare` 备
5. ✅ **LLM**：OpenAI-compatible 协议（Mock + 真实 provider 都走同一抽象）
6. ✅ **UI 库**：`Element Plus`
7. ⏳ **G13+ 优先级** —— 候选见 §9.2，owner 拍板
8. ⏳ **WebSocket 鉴权机制** —— G13.2 上线前需定
9. ⏳ **限流策略** —— G13.7 上线前需定（按 IP / 按 user / 按接口分级？）

---

## 11. 交付物 & 文档链接

| 文档 | 路径 | 状态 |
| --- | --- | --- |
| 架构文档（本文件） | [`docs/ARCHITECTURE.md`](./ARCHITECTURE.md) | v2.0 Go era（本次重写） |
| 项目级踩坑集中地 | [`docs/GOTCHAS.md`](./GOTCHAS.md) | 维护中 |
| 项目门面 | [`README.md`](../README.md) | v1.7（覆盖 G10 套件） |
| AI agent 协作规约 | [`AGENTS.md`](../AGENTS.md) | v1.0 |
| 后端启动 / 测试 / 代码质量 | [`server/README.md`](../server/README.md) | 需更新（G12 后） |
| 前端启动 / 类型检查 / 构建 | [`frontend/README.md`](../frontend/README.md) | 需更新（G11.5 后） |
| Docker 编排 | [`docker-compose.yml`](../docker-compose.yml) | 多 profile |
| CI | [`.github/workflows/ci.yml`](../.github/workflows/ci.yml) | 基础 |
| 零成本调度 | [`.github/workflows/daily-analysis.yml`](../.github/workflows/daily-analysis.yml) | G10.8 |

---

## 附录 · v1.0 Python era 归档

v1.0 文档描述的是 Python 3.14 + FastAPI + SQLAlchemy + APScheduler 时代（已 archive）。其内容跟当前 Go 代码已完全脱钩，作为历史快照保留参考：

- 主要技术栈（Python 时代）：Python 3.14 / FastAPI / SQLAlchemy 2.0 (async) / Pydantic v2 / alembic / APScheduler / akshare / tushare / loguru / pydantic-settings / httpx / sklearn + PyTorch
- 当时路线图：Phase 0-10（scaffold → ingest → market-api → ta-analysis → fundamental → forecast → user-backtest → scheduler-lifespan → llm-polish）
- 当时目录结构：`backend/src/alphahunter/` + `frontend/src/`
- 旧 worktree：`phase0-scaffold` / `phase1-ingest` / ... / `phase9-10-llm-polish` —— **已 archive**，不要往里加 commit
- 切换原因：性能 + 部署友好性 + 静态类型安全 → Go 1.22+

> **建议**：v1.0 文档当前在 git 历史中可访问（`git log -- docs/ARCHITECTURE.md`），不必保留单独 archive 文件；如需明确标 history，可在 git tag 上记一笔 `arch-v1-python`。

---

_文档维护者：项目 owner · 最后更新：2026-07-03 · 对应 main HEAD `9224cf0`_