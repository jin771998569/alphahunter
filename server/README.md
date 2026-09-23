# alphahunter Go server

> Gin + GORM v2 + Viper + Zap + robfig/cron，参考 gin-vue-admin 目录结构搭建（**所有代码自己写**，不 fork）。
> 当前阶段：G0 → G12.6 全部 landed；核心数据流 / LLM 决策 / 回测 / 推送 ready。

---

## 1. 环境要求

- **Go 1.22+**（`go version` 验证）
- **MySQL 8.0**（生产 / docker），可选 SQLite 本地 dev / 单测
- **Redis 7**（可选；nil 启动不阻塞）
- **Git** + worktree（owner 工作流，参考 [`../AGENTS.md`](../AGENTS.md)）

---

## 2. 快速启动

### 2.1 起基础设施

owner 自管 `mysql8_dev` Docker 容器（端口 3306 映射，root/smurf）可跳过；否则：

```bash
docker compose up -d mysql redis
```

### 2.2 本地 override

```bash
cp server/config.yaml server/config.local.yaml   # gitignored
# 按需修改：jwt signing_key / llm api_key / notify webhook_url / ...
```

### 2.3 启动后端

```bash
cd server
go mod tidy
make run                                          # → go run .
# 或显式编译
make build && ./bin/alphahunter
```

预期日志（顺序）：

```
config loaded                # InitConfig
logger initialized           # InitLogger
database initialized         # InitGorm（**G12.6 自动 CREATE DATABASE IF NOT EXISTS**）
redis client initialized     # InitRedis（warn if down，不阻塞）
source manager initialized   # InitSourceManager
llm manager initialized      # InitLLMManager
news aggregator initialized   # InitNews
notify manager initialized   # InitNotify
analysis service wired       # InitAnalysisService
agent service wired          # InitAgentService
tech analysis service wired  # InitTechAnalysisService
backtest service wired       # InitBacktestService
automigrate complete         # 13 张主表 AutoMigrate
router initialized
http server listening        addr=0.0.0.0:8888
```

健康检查：

```bash
curl http://localhost:8888/health
# → {"status":"ok"}
```

---

## 3. 配置（`server/config.yaml`）

Viper 加载；env var 覆盖（`SERVER__PORT=8888` 等双下划线嵌套）；`config.local.yaml` gitignored 兜底。

### 3.1 关键 section 速览

| section | 默认 | 说明 |
| --- | --- | --- |
| `server.host` / `server.port` | `0.0.0.0` / `8888` | HTTP listen |
| `server.mode` | `debug` | Gin mode（debug / release / test） |
| `server.cors_origins` | `[5173, 5174]` | dev 默认；生产收紧到前端域名 |
| `log.level` / `log.format` | `info` / `console` | Zap，prod 用 `json` |
| `db.dsn` | `root:smurf@tcp(127.0.0.1:3306)/alphahunter?...` | MySQL 8（容器 `mysql8_dev`） |
| `redis.addr` | `127.0.0.1:6379` | 可选；nil 启动不阻塞 |
| `jwt.signing_key` | `alphahunter-change-me-in-prod` | **生产必须改** |
| `llm.default_provider` | `mock` | 零成本 dev；想用真模型改 `openai_default` 并填 `api_key` |
| `scheduler.enabled` | `true` | robfig/cron 总开关 |
| `scheduler.warmup_on_start` | `false` | 启动时是否先跑一次所有 enabled job |
| `daily_analysis.stocks` | `"600519.SH,000001.SZ"` | 工作日 18:00 cron 跑的目标股 |
| `notify.channels[].enabled` | `false` | 6 个通道（wechat/feishu/telegram/discord/slack/email）默认全关 |

### 3.2 免费财务数据源

财务同步使用免费公开数据源，并通过 `source.Manager` 自动按能力回退：

- 资产负债表、利润表、现金流量表：优先从 AkShare 对应的公开 Eastmoney 报表接口获取；
- 季度财务比例指标：从 BaoStock 查询利润、偿债和杜邦指标后合并；
- 缺失的报告或指标保持数据库 NULL，不用 0 或大模型推断补齐；
- AkShare、BaoStock 都可能因无数据、限流或上游暂时不可用而失败，任务会记录具体原因并继续处理其他股票；
- 第一版不接入收费数据源，也不强行补齐 PE、PB、PS 和股息率。

财务数据同步仍由 `financial_sync` 任务负责。运行前不需要配置 Tushare token；只需保证网络可以访问公开数据源。首次接入建议先用少量股票运行，确认报告日期和字段质量后再扩大范围。

### 3.3 LLM 真模型接入（10 分钟）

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

兼容 backend：OpenAI / Anspire / DeepSeek / 通义千问 / Ollama（带 OpenAI shim）等任何 `/chat/completions` 协议。

---

## 4. 目录结构（实际布局）

```
server/
├── main.go                      # 入口；按依赖顺序调用 initialize/*
├── api/v1/                      # 13 类 HTTP handler（market/analysis/agent/backtest/health/...）
├── service/                     # 业务服务层（含 agent/ + prompt/ 子包）
│   ├── market_service.go        # DB-first；kline DB miss 回源 + 回写
│   ├── analysis_service.go      # LLM 决策仪表盘（G10.2）
│   ├── tech_analysis_service.go # G11 指标 + 信号 + 形态编排
│   ├── backtest_service.go      # 回测 run 编排（G12.3）
│   ├── g11_signal_strategy.go   # G11SignalStrategy: MACross(5,20)（G12.5）
│   ├── news_aggregator.go       # 新闻 + 中文情绪打分（G10.6）
│   ├── agent/                   # Agent 策略问股子包（G10.9，6 策略）
│   └── prompt/                  # LLM prompt 模板子包
├── backtest/                    # 回测引擎（纯函数式，无 DB/HTTP 依赖）
│   ├── engine.go                # 事件驱动 + onTrade callback
│   ├── metrics.go               # 年化 / 夏普 / 最大回撤 / 胜率 / 盈亏比
│   └── strategies.go            # 内置策略 registry
├── indicator/                   # G11 技术指标纯函数包
│   ├── indicator.go             # MA / EMA / MACD / KDJ / BOLL / RSI
│   ├── signal.go                # 金叉死叉 / 突破 / 超买超卖
│   └── pattern.go               # 头肩 / 双底 / 三角 / 通道
├── jobs/                        # robfig/cron 调度任务
│   ├── stock_list_sync.go       # 每周日 00:00 全量
│   ├── kline_sync.go            # 工作日 16:30 增量
│   ├── quote_sync.go            # 交易时段每分钟
│   ├── index_list_sync.go       # 每周一 00:30
│   ├── industry_sync.go         # 每周一 01:00
│   ├── daily_analysis.go        # 工作日 18:00 LLM 决策 + 推送
│   └── job_log.go               # JobLog 落库 + 失败重试
├── source/                      # 外部数据源（HTTP 调用，不绑 SDK）
│   ├── source.go + manager.go   # 抽象接口 + provider registry
│   ├── akshare/                 # 主数据源（kline/quote/index/industry/stock/财务报表）
│   ├── baostock/                # 免费基础数据源（目录 / 行业 / 日线 / 季度财务指标）
│   ├── llm/                     # Mock + OpenAI-compatible + Manager
│   ├── news/                    # eastmoney + mock
│   └── notify/                  # 6 通道（wechat/feishu/telegram/discord/slack/email）
├── model/                       # GORM 模型（24 张表）
│   ├── stock.go                 # stock
│   ├── index_basic.go           # index_basic
│   ├── industry.go              # industry
│   ├── kline.go                 # kline_daily + kline_30m
│   ├── quote_realtime.go        # quote_realtime
│   ├── financial.go             # financial_balance/cashflow/income/indicator
│   ├── forecast.go              # prediction + model_training + industry_snapshot
│   ├── user.go                  # user + watchlist + portfolio + position + job_log
│   ├── decision_dashboard.go    # analysis_reports + agent_conversations
│   ├── signal.go                # tech_analysis_results + signal_points
│   └── backtest.go              # backtest_runs + backtest_trades
├── initialize/                  # 启动顺序（每子系统一个文件）
│   ├── config.go + log.go + gorm.go + redis.go
│   ├── source_manager.go        # 含 MarketService 装配
│   ├── llm_manager.go + news_manager.go + notify_manager.go
│   ├── analysis_manager.go + agent_manager.go
│   ├── tech_analysis_manager.go + backtest_manager.go
│   ├── scheduler.go + router.go
├── core/                        # 跨服务基础设施
│   └── scheduler.go             # robfig/cron 封装 + EntryID + PrevRun
├── global/                      # 13 个 AH_* 单例
├── middleware/                  # Zap logger + CORS
├── router/                      # 路由注册（**唯一一处**）
├── config/                      # Viper 配置 struct
├── config.yaml                  # 默认配置（提交到 git）
├── config.local.yaml            # 本地 override（gitignored）
├── Makefile                     # make tidy/build/run/test/lint/fmt/clean
├── go.mod + go.sum
└── bin/                         # make build 产物
```

---

## 5. 启动顺序（`server/main.go:33-116`）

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

每个 `Init*` 函数读 `global.AH_CONFIG` 决定是否启用 / 走哪个 provider；构造好的实例挂到 `global.AH_*` 单例上；失败用 `global.AH_LOG.Fatal` 直接退出。

> ⚠️ **G12.6 行为**：`InitGorm` 会在最开头 `CREATE DATABASE IF NOT EXISTS alphahunter`（utf8mb4 / utf8mb4_unicode_ci），所以 MySQL 上可以**不预先建库**，app 自己兜底。生产环境无副作用（MySQL 对已存在的 DB 是 no-op）。

---

## 6. API 路由

> 完整路由见 [`server/router/router.go`](router/router.go)。**加新路由只改这一个文件**。

| 路径 | 方法 | 说明 |
| --- | --- | --- |
| `/health` | GET | k8s probe 约定 |
| `/api/v1/stocks` | GET | 股票列表（分页） |
| `/api/v1/stocks/:code` | GET | 个股详情 |
| `/api/v1/stocks/:code/kline` | GET | K 线（日 / 30m / 5m） |
| `/api/v1/stocks/:code/quote` | GET | 单只实时报价 |
| `/api/v1/stocks/quote` | GET | 批量报价 `?codes=600519.SH,000001.SZ` |
| `/api/v1/indices` | GET | 指数列表 |
| `/api/v1/industries` | GET | 行业列表 |
| `/api/v1/analyses` | POST / GET | 创建 / 列表 LLM 决策报告 |
| `/api/v1/analyses/:id` | GET | 单份报告详情 |
| `/api/v1/agent/strategies` | GET | 6 个策略 ID + 描述 |
| `/api/v1/agent/chat` | POST | 多轮对话 |
| `/api/v1/agent` | GET | 会话列表 |
| `/api/v1/agent/:id` | GET | 单会话历史 |
| `/api/v1/analysis/:ts_code` | GET | G11 技术分析（指标 + 信号 + 形态） |
| `/api/v1/analysis/batch` | POST | G11 批量技术分析 |
| `/api/v1/backtest/strategies` | GET | 可用策略列表 |
| `/api/v1/backtest/run` | POST | 跑回测（同步返回） |
| `/api/v1/backtest/runs` | GET | 历史 runs |
| `/api/v1/backtest/runs/:id` | GET | 单次 run 详情 |
| `/api/v1/system/scheduler` | GET | 列出所有 job + next run |
| `/api/v1/system/scheduler/run` | POST | 手动触发 job（G12.8） |
| `/api/v1/stock/count` | GET | stock 表行数快速校验 |

---

## 7. Makefile

```bash
cd server
make tidy      # go mod tidy
make build     # → ./bin/alphahunter
make run       # → go run .（前台）
make test      # → go test -v ./...
make lint      # → go vet ./...
make fmt       # → gofmt -w
make clean     # → 删 ./bin
make help      # 列所有 target
```

---

## 8. 测试

### 8.1 跑全部测试

```bash
cd server
make test
```

跳过需要 MySQL 的包（`model/` + `jobs/`），这些包在没 MySQL 时会失败：

```bash
# README 推荐的窄口径
go test $(go list ./... | grep -vE 'alphahunter/(model|jobs)$') -count=1
```

### 8.2 当前覆盖

| 包 | 测试文件数 | 主要覆盖 |
| --- | --- | --- |
| `backtest/` | 1 | 引擎 + metrics + G11SignalStrategy |
| `core/` | 1 | Scheduler + PrevRun |
| `indicator/` | 3 | MA/EMA/MACD/KDJ/BOLL/RSI + 信号 + 形态 |
| `initialize/` | 4 | config/gorm/scheduler + 4 个 ensureDatabase 集成测试 |
| `jobs/` | 7 | 5 个 sync + daily_analysis + job_log（需 MySQL） |
| `model/` | 1 | 13 张表 AutoMigrate（需 MySQL） |
| `service/` | 10 | market + analysis + tech + backtest + news + tech_payload |
| `service/agent/` | 1 | 多轮持久化 + 6 策略 |
| `service/prompt/` | 1 | builder 模板 |
| `source/` | 1 + 6 个子包 | tencent / baostock / akshare / llm / news / notify + manager |

> MySQL 集成测试默认 skip（env-tunable `ALPHAHUNTER_TEST_MYSQL_HOST` / `USER` / `PASS`，默认 `root:smurf@127.0.0.1:3306`）。

### 8.3 lint

```bash
cd server
make lint      # go vet ./...
```

---

## 9. 跨模块纪律

- **worktree 习惯**：一个特性一个 worktree（`<repo>/.worktrees/<branch>/`），AGENTS.md §1
- **commit author 固定** `金亚峰 <jinyafeng@zhoupdata.com>`，每次 `git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com'`
- **不主动 push origin**，owner 自己推
- **加路由**只改 `router/router.go` 一处
- **加 model** 在 `model/<domain>.go`，表名走 `TableName() string`，启动时 `AutoMigrate` 兜底
- **加 service** 在 `service/<domain>_service.go`，不在 `api/v1/` 写业务
- **新数据源 provider** 走 `source/<provider>/` 子包 + `source.Register(...)`，业务层不感知

---

## 10. 调试小抄

| 现象 | 排查 |
| --- | --- |
| `POST /api/v1/analyses` 报 `Error 3140: Invalid JSON text` | `analysis_reports.dashboard` 是 `type:json`，GORM zero-value `""` 会被 MySQL 8 strict mode 拒；已修（`93946ae`）。如果新表遇到同类问题，初始化成 `'{}'` 兜底 |
| 前端 500 但后端日志无 404 | 看 Vite proxy 端口 —— 默认 `:8888`，老配置 `:8000` 是 Python era 残留 |
| `redis: nil` 启动 warn | 正常；`AH_REDIS` 为 nil 不阻塞；跑缓存相关功能前先起 Redis |
| LLM endpoint 503 | `config.yaml` 里 `llm.providers[].enabled` 都是 false；改 `config.local.yaml` 开真 provider |
| `scheduler.enabled: false` 时 job 不跑 | 正常；可以 `POST /api/v1/system/scheduler/run` 手动触发单次（G12.8） |
| GORM 创建记录字段值不是预期 | 经典 GORM v2 zero-value 跳过 `default:X` tag，详见 [`../docs/GOTCHAS.md`](../docs/GOTCHAS.md) |

---

## 11. 相关文档

| 文档 | 路径 |
| --- | --- |
| 架构 v2.0（Go era） | [`../docs/ARCHITECTURE.md`](../docs/ARCHITECTURE.md) |
| 项目级 gotcha | [`../docs/GOTCHAS.md`](../docs/GOTCHAS.md) |
| AI agent 协作规约 | [`../AGENTS.md`](../AGENTS.md) |
| 项目门面 README | [`../README.md`](../README.md) |
| 前端 README | [`../frontend/README.md`](../frontend/README.md) |

---

_最后更新：2026-07-03 · 对应 main HEAD `9224cf0`_
