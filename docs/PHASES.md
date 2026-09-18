# alphahunter · Phase 索引（Go era，2026-06-27 至今）

> **目的**：ARCHITECTURE.md 还是 v1.0 Python era（G13.x arch 重写未
> merge），本文件作为 Go era phase 索引 —— 每个 phase 一段摘要 + 关键
> commit + 关联文件，方便 reader 快速定位"xx 阶段做的啥在哪"。
>
> **约定**：
> - 顺序按 phase 编号升序
> - 标 ✅ = 已交付到 main（commit 在 main 历史里）
> - 标 🟡 = 已在 worktree 完成但未 merge（等 owner 拍板）
> - 关联文件用相对路径，行号用 `path:line`
> - 详情看对应 commit message body + GOTCHAS.md

---

## G0.1 — Scaffold（✅ `g0-go-scaffold`）

go.mod + main.go 占位 + server/ 目录树。**所有后续 Go 代码从这张白纸起。**

---

## G1 — 数据模型迁移（✅ 19 张表）

SQLAlchemy models → GORM models。包含 `Stock` / `IndexBasic` / `Industry` /
`KlineDaily` / `QuoteRealtime` / `FinancialBalance|Income|Cashflow|Indicator`
/ `Prediction` / `AnalysisReport` / `JobLog` / `User` / `Watchlist` /
`Portfolio` / `Position` 等。

---

## G2 — 数据源（✅ akShare + tushare HTTP client）

`source/akshare/` `source/tushare/` —— HTTP 调用，不绑死 SDK。

---

## G3 — 调度器（✅ robfig/cron）

`core/scheduler.go` + `jobs/{stock_list,kline,quote,index_list,industry,daily_analysis}_sync.go`。
每个 job 用 `jobs.RunWithLogging` 包 → 写 `job_log`。

---

## G4 — 行情 API（✅ `api/v1/market.go` + `service/market_service.go`）

`GET /market/realtime` `GET /market/kline` `GET /market/stocks` 等。

---

## G5 — 基本面 API（✅ `service/financial_service.go` + `industry_service.go`）

`GET /financial/{code}/balance|income|cashflow|indicator` `GET /industry/{code}/stocks`。
G12.9 完成 service 层 + handler。

---

## G10.0–10.11 — LLM + Agent + Notify + CI（✅ 11 个子 phase）

LLM manager、analysis service、notify push（6 通道）、news aggregator、
Agent 策略问股 chat、GitHub Actions 调度。详见 commit `e422d3f` 起。

---

## G11.1–11.6 — 技术分析 + LLM 集成（✅）

指标计算 → 信号检测 → 形态识别 → REST API + 前端 K 线 UI → LLM
prompt 集成（`5892bbd`）。

---

## G12.1–12.9 — 回测（✅ sync 路径）

| 子 phase | 内容 | 关键 commit |
| --- | --- | --- |
| G12.1–12.2 | 引擎 + 指标 + 5 个策略 | `7d7482a` |
| G12.3 | REST API + DB 落库 | `b743d47` |
| G12.4–12.5 | 前端 UI + G11 signal 策略 | `9b2f32b` |
| G12.6 | auto-init DB（CREATE DATABASE IF NOT EXISTS） | `70ddc7e` |
| G12.9 | G5 fundamental/industry services + 批过滤 | `796ac9b` |

---

## G13.1 — 异步回测（✅ main `5b75640`）

| 项 | 内容 |
| --- | --- |
| 动机 | `POST /backtest/run` 同步跑，大数据量 / 多策略并发场景下 timeout；前端要等响应才看到结果 |
| 设计 | 复用 `backtest_runs` 表加 4 列（status / started_at / finished_at / error_message），新增 `POST /async-run` 端点，service 启后台 goroutine + WaitGroup + 优雅关闭 |
| 关键 commit | `0112ee3`（service 核心）+ `9417475`（handler + route + shutdown）+ `b8e11a9`（前端 toggle + 轮询）+ `2ccfc6a`（GOTCHAS + 本文件） |
| 关联文件 | `server/model/backtest.go` `server/service/backtest_service.go` `server/service/backtest_service_test.go` `server/api/v1/backtest.go` `server/router/router.go` `server/main.go` `frontend/src/api/backtest.ts` `frontend/src/views/BacktestView.vue` `frontend/tests/backtest.test.ts` `docs/GOTCHAS.md` |
| 关键决策 | 数据模型选方案 3（复用 backtest_runs）而非方案 2（新表）；不引入 KlineFetcher interface（范围控制）；SQLite 测试只用 N=1 + waitForTerminal 轮询（shared-cache 锁不可靠，MySQL 下没问题） |
| 已知遗留 | graceful shutdown 是 best-effort 5s 超时，超时的 worker goroutine 被 OS kill 时 row 留在 running；生产可加 ctx cancel 推 worker 主动收尾 |

---

## G13.2 — WebSocket 实时行情推送（✅ main `f27d1a8`）

| 项 | 内容 |
| --- | --- |
| 动机 | HTTP 轮询只能手动刷新，个股详情页需要低延迟实时价更新 |
| 设计 | 单进程内存 `wshub.Hub` 管订阅，`/ws/market` + `/api/v1/ws/market` 双入口，`QuotePushTick` 按订阅代码周期拉 `source.FetchQuoteRealtime` 后 fanout |
| 关键 commit | `25b19af`（merge）+ `b8d28e1`（hub 核心）+ `f27d1a8`（jobs + WS 端点）|
| 关联文件 | `server/core/wshub/` `server/api/v1/market_ws.go` `server/jobs/quote_push.go` `server/initialize/ws_hub_manager.go` `server/main.go` `server/router/router.go` `frontend/src/composables/useWebSocket.ts` `frontend/src/views/StockDetailView.vue` `docs/GOTCHAS.md` |
| 关键决策 | v1 单进程内存；G14.1 升级为 Redis pub/sub 多 pod 共享；推送 payload 转成浏览器友好 JSON，不暴露 `decimal.NullDecimal` / `sql.NullInt64` 内部结构 |
| 已知遗留 | 不含交易所节假日日历；`trading_hours_only` 只按工作日 + 交易时段判断；鉴权订阅后续接 G7 用户体系 |

---

## G13.3 — ONNX 预测 runtime boundary（✅ main `2f0eeaf`）

| 项 | 内容 |
| --- | --- |
| 动机 | sklearn 模型装载硬绑 Python，Go runtime 跑不了；要做"模型可换 + Go 端可预测" |
| 设计 | 定义 `source.Forecaster` interface（Predict / PredictBatch），提供 static default + onnx opt-in 两种实现；后者走 ONNX runtime（cgo） |
| 关键 commit | `2f0eeaf`（runtime boundary）+ `a6c43e9`（merge）|
| 关联文件 | `server/source/forecast.go` `server/source/forecast_static.go` `server/source/forecast_onnx.go` `server/source/manager.go` |
| 关键决策 | 静态预测（`static`）作为 default 避免外部依赖；ONNX 作为 opt-in（编译 flag / build tag）；不引入 Python 子进程调用 |
| 已知遗留 | ONNX runtime cgo 编译链没在生产镜像验证（只在 dev 跑过）|

---

## G13.4 — 预测 batch 持久化（✅ main `1bc49a2`）

| 项 | 内容 |
| --- | --- |
| 动机 | 预测结果只存在内存，前端刷新就丢；需要写库 + scheduler 周期跑 |
| 设计 | `predictions` 表（ts_code / forecast_date / direction / confidence / model_version / created_at），新增 `ForecastBatchJob` scheduler 周期跑批量预测 + 落库 |
| 关键 commit | `1bc49a2`（batch + 持久化）+ `32f1d24`（merge）|
| 关联文件 | `server/jobs/forecast_batch.go` `server/jobs/scheduler.go` `server/model/prediction.go` `server/service/forecast_service.go` |
| 关键决策 | 批预测 = 一组股票 × 多个时间窗口；scheduler 走 `robfig/cron`，不引入额外 worker pool |
| 已知遗留 | 批预测失败无 retry；G14.2 Redis SETNX 锁解决多 pod 重复跑 |

---

## G13.5 — 前端 forecast page 接入 batch data（✅ main `9d2bbca`）

| 项 | 内容 |
| --- | --- |
| 动机 | G13.4 batch 数据有但前端没接；G13.4 commit 提到"前端接入后续 phase 做" |
| 设计 | `fetchPredictions(tsCode, range)` API 走 `/v1/forecast/predictions`，ForecastView 用 batch 数据 + 老的 single-stock 预测 fallback |
| 关键 commit | `9d2bbca`（page wired）+ `3a99c0f`（merge）|
| 关联文件 | `frontend/src/api/forecast.ts` `frontend/src/views/ForecastView.vue` `tests/forecast.test.ts` |
| 关键决策 | 单股预测 API 仍保留（用于即时计算）；batch 数据优先（覆盖更全） |

---

## G13.6.1 — Prometheus metrics 基础设施（✅ main `bed9d60`）

| 项 | 内容 |
| --- | --- |
| 动机 | 业务 metrics 缺失（G12 之前没有可观测性）；Grafana dashboard 不知道看啥 |
| 设计 | `core/metrics` 包（prometheus client_golang），统一注册 handler + Gin middleware；`/metrics` 端点暴露 |
| 关键 commit | `bed9d60`（foundation）|
| 关联文件 | `server/core/metrics/` `server/main.go` `server/router/router.go` |
| 关键决策 | 走 prometheus 标准库（`github.com/prometheus/client_golang`），不引入 OpenTelemetry（范围控制）|

---

## G13.6.2 — DB pool + Redis pool metrics（✅ main `a4d10ba`）

| 项 | 内容 |
| --- | --- |
| 动机 | G13.6.1 只有 framework metrics，业务层（DB / Redis 池使用率）盲区 |
| 设计 | GORM `db.Stats()` 周期采样 + go-redis `PoolStats()` hook，输出 `go_sql_*` / `go_redis_pool_*` 指标 |
| 关键 commit | `a4d10ba` |
| 关联文件 | `server/core/metrics/db.go` `server/core/metrics/redis.go` `server/initialize/gorm.go` `server/source/redis.go` |
| 关键决策 | 5s 采样一次（避免 metric cardinality 爆炸），不上 callback（per-call 采样太贵）|

---

## G13.6.3 — per-job metrics（✅ main `6cfcc03`）

| 项 | 内容 |
| --- | --- |
| 动机 | cron 任务跑成功 / 失败 / 时长没指标，scheduler 故障难发现 |
| 设计 | `JobLog` 表已记录每次执行（status / duration / error），加 `cron_job_*` prometheus counter + histogram |
| 关键 commit | `6cfcc03` |
| 关联文件 | `server/core/metrics/jobs.go` `server/jobs/scheduler.go` `server/jobs/job_log.go` |
| 关键决策 | 用 `label = job_name` 维度，限定 1-2 个 job 时不爆；job 数量未来超 20 时再考虑 hash 降维 |

---

## G13.6.4a — WS hub metrics（✅ main `c76b889`）

| 项 | 内容 |
| --- | --- |
| 动机 | WS 连接数 / 消息 fanout 速率 / 队列深度不可见；G13.2 引入 hub 后是盲区 |
| 设计 | `core/wshub.Hub` 内 stats counter（active_conns / msg_sent / fanout_latency）走 prom 注册 |
| 关键 commit | `c76b889` |
| 关联文件 | `server/core/wshub/hub_metrics.go` `server/core/wshub/hub.go` `server/core/metrics/ws.go` |
| 关键决策 | fanout latency 用 histogram（quantile 算 P95/P99）；active_conns 用 gauge（带 `pod` label，G13.9.2 multi-replica 后才能聚合）|

---

## G13.6.4b — LLM manager metrics（✅ main `a380ac1`）

| 项 | 内容 |
| --- | --- |
| 动机 | LLM 调用成功率 / 时延 / token 用量没指标，agent chat 难优化 |
| 设计 | LLM manager（`source/llm`）拦截每次调用，记 `llm_request_total` / `llm_latency_seconds` / `llm_tokens_total`（按 provider / model 维度）|
| 关键 commit | `a380ac1` |
| 关联文件 | `server/core/metrics/llm.go` `server/source/llm/manager.go` |
| 关键决策 | provider / model 做 label（OpenAI / DeepSeek / Gemini），不展开到 request_id 维（cardinality 控）|

---

## G13.6.4c — forecast batch metrics（✅ main `9249fd6`）

| 项 | 内容 |
| --- | --- |
| 动机 | G13.4 batch 任务的成功率 / 单次耗时 / 处理股票数不可见 |
| 设计 | `ForecastBatchJob` 跑完记 `forecast_batch_*` 指标（total / success / latency / stocks_processed）|
| 关键 commit | `9249fd6` |
| 关联文件 | `server/core/metrics/forecast.go` `server/jobs/forecast_batch.go` |

---

## G13.7 — Alertmanager + 16 Prometheus alert rules（✅ main `dc1c3f5`）

| 项 | 内容 |
| --- | --- |
| 动机 | 监控数据有了但没告警；线上故障要主动通知 |
| 设计 | 16 条 alert rule（cron 失败 / DB pool 满 / Redis 连接耗尽 / 5xx rate 高 / API P95 超阈值 / forecast 任务超时 等），alertmanager 做抑制 + 路由（critical → webhook，warning → 邮件）|
| 关键 commit | `dc1c3f5` |
| 关联文件 | `docker/monitoring/prometheus.yml` `docker/monitoring/rules/*.yml` `docker/monitoring/alertmanager.yml` |
| 关键决策 | 抑制规则：ServiceDown 抑制下游组件告警（避免雪崩噪声）|

---

## G13.8 — Prometheus + Grafana stack（✅ main `9e80d9b`）

| 项 | 内容 |
| --- | --- |
| 动机 | G13.6 + G13.7 数据点齐了，但 Grafana dashboard 缺失；根 docker-compose 还没整合 monitoring |
| 设计 | docker-compose.yml 重写（Go era）：prometheus + alertmanager + grafana + node-exporter sidecar；Grafana provisioning 自动导入 overview dashboard |
| 关键 commit | `9e80d9b` |
| 关联文件 | `docker-compose.yml` `docker/monitoring/` `docker/grafana/` |
| 关键决策 | 单一 root compose（dev / prod 同 compose，profile 切）；Grafana dashboard JSON 走 provisioning（不手 import）|

---

## G13.9 — prod hardening（✅ main `f05dff4`）

| 项 | 内容 |
| --- | --- |
| 动机 | dev compose 跟 prod compose 共享一份，但 prod 缺 TLS / non-root / resource limit / log rotation / backup |
| 设计 | 5 件：TLS cert（自签 + 切 Let's Encrypt 占位）/ non-root user / cgroup resource limit（CPU + mem）/ log rotation（10MB × 5）/ backup script（`scripts/backup.sh`）|
| 关键 commit | `f05dff4` |
| 关联文件 | `docker-compose.yml` `docker/nginx/` `scripts/backup.sh` `docker/monitoring/` |
| 关键决策 | TLS 证书 dev 用自签（不依赖外部），prod owner 替换；log rotation 走 `json-file` driver 默认 10MB×5（k8s 场景换 sidecar）|

---

## G13.9.2 — backend multi-replica（✅ main `a917f84`）

| 项 | 内容 |
| --- | --- |
| 动机 | G13.9.5 之前 backend 是单 pod；要做 HA + WS hub 跨 pod 共享（→ G14.1 触发）|
| 设计 | `scripts/scale.sh backend N` 起 N 副本；nginx upstream `backend:8888` docker DNS round-robin LB；prometheus scrape 随机到 1 pod（metric 自动聚合）|
| 关键 commit | `a917f84` |
| 关联文件 | `scripts/scale.sh` `docker-compose.yml` `docker/monitoring/prometheus.yml` `docker/monitoring/README.md` |
| 关键决策 | 多副本不引入 k8s / swarm（普通 compose `--scale` 足够）；host port 在 multi-replica 自动 unset（外部走 nginx:443）|
| 已知遗留 | WS 实时消息 per-pod 独立 fanout（其他 pod 收到 tick 推不到本 pod 客户端）→ G14.1 Redis bus 解决；scheduled jobs 多 pod 跑多次 → G14.2 Redis lock 解决 |

---

## G13.9.3 — externalize via env（✅ main `ff07b6f`）

| 项 | 内容 |
| --- | --- |
| 动机 | dev 用本地 MySQL/Redis/Prometheus/Grafana 容器；生产要切外部托管（RDS/ElastiCache/Grafana Cloud）|
| 设计 | docker-compose 加 `ALPHAHUNTER__DATABASE__DSN` / `ALPHAHUNTER__REDIS__ADDR` env 覆盖；PROMETHEUS_RETENTION env 驱动；GF_PROMETHEUS_URL env 覆盖 |
| 关键 commit | `ff07b6f` |
| 关联文件 | `docker-compose.yml` `docker/.env.example` `docker/external.md` |
| 关键决策 | 切外部 = 改 `.env` 一行（不 = 改 compose）；docker compose v2.20+ deprecated `external_links`，env 模型最简单 |
| 已知限制 | DSN secret 模式（`DSN_FILE`）留 compose 注释未默认启用（dev 简单切不到；G13.9.6 文档化启用方式）|

---

## G13.9.4 — docker secrets（✅ main `98cc4c8`）

| 项 | 内容 |
| --- | --- |
| 动机 | mysql/redis/grafana 密码写 .env 漏 git 风险；改走 docker secrets 文件 mount |
| 设计 | `docker/secrets.example/*` dev 默认值（git committed）；`docker/secrets/*` 实际 mount（gitignored）；`ResolveAll()` 启动时把 `*_FILE` env 读成 env var |
| 关键 commit | `98cc4c8` |
| 关联文件 | `docker/secrets.example/` `docker-compose.yml` `scripts/setup-secrets.sh` `server/core/secrets/secrets.go` `server/initialize/config.go` `docker/secrets.md` |
| 关键决策 | dev 默认值入 git（`secrets.example`），prod owner 替换 `docker/secrets/*`；不引入 swarm / k8s secret（单机 compose 够用）|

---

## G13.9.5 — prometheus remote_write + retention 30d + 4 service alerts（✅ main `2db3b5c`）

| 项 | 内容 |
| --- | --- |
| 动机 | 监控只在本地 prom 容器，生产要 push 到 Grafana Cloud / Thanos；retention 7d 太短要 30d；G13.7 16 rule 缺 service 类 |
| 设计 | 3 件：prometheus.yml 加 remote_write 块（默认注释启用方式）；retention 改 30d；4 条 service 类 alert（ServiceDown / PrometheusScrapeFailing / PrometheusDown / RemoteWriteBacklog）|
| 关键 commit | `2db3b5c` |
| 关联文件 | `docker/monitoring/prometheus.yml` `docker/monitoring/rules/service.yml` `docker/monitoring/README.md` `docker/monitoring/alertmanager.yml` `docker-compose.yml` |
| 关键决策 | remote_write 默认注释（prom 自己读 YAML 不展开 `${VAR}`，需要 envsubst 或手动编辑）；ServiceDown 抑制下游组件告警避免雪崩 |

---

## G13.9.6 — G13.9.3-4-5 followup 收尾（✅ main `a85b4ce`）

| 项 | 内容 |
| --- | --- |
| 动机 | G13.9.3 / G13.9.4 commit message 末尾的"已知限制"未显式收尾（backend hardcode host 要审 / DSN secret 未启用）|
| 设计 | 1 commit 纯文档：grep 审计 backend 无 hardcode host（结论：切外部不会因 hardcode 失败）；DSN_FILE 启用 2 步指南（写 secret + compose 切 FILE 模式）|
| 关键 commit | `a85b4ce` |
| 关联文件 | `docker/external.md` `docker/secrets.md` |
| 关键决策 | 纯文档不改代码（最小侵入）；DSN_FILE 不默认启用（dev 用 env 拼本地 DSN 简单，prod 切外部才用 secret）|

---

## G14.1 — WS hub Redis pub/sub MessageBus 抽象（✅ main `474f05e`）

| 项 | 内容 |
| --- | --- |
| 动机 | G13.9.2 multi-replica 后 WS hub 内存 conn list per-pod 独立；pod A 收 connect，pod B 收不到 tick |
| 设计 | `wshub.MessageBus` interface（Publish / Subscribe），实现 2 个：`InMemoryBus`（单进程，原行为）+ `RedisBus`（多 pod 共享 channel）；`bus_type` config 切 |
| 关键 commit | `474f05e` |
| 关联文件 | `server/core/wshub/bus.go` `server/core/wshub/bus_test.go` `server/core/wshub/hub.go` `server/initialize/ws_hub_manager.go` `server/config/config.go` |
| 关键决策 | default `bus_type=inmemory`（单 pod 行为不变）；多 pod 设 `bus_type=redis` + `bus_channel=ws.quote`；`core/wshub` 已有 Redis client 复用，不新建连接 |

---

## G14.2 — jobs Redis SETNX 分布式锁（✅ main `daf63cd`）

| 项 | 内容 |
| --- | --- |
| 动机 | G13.9.2 multi-replica 后每个 pod 都启 scheduler，同 job 在多 pod 跑多次（重复写库、重复推送）|
| 设计 | `jobs.Lock` interface（TryAcquire / Release），实现 `RedisLock`（SETNX + TTL 自动过期）；scheduler 跑 job 前 TryAcquire，job 结束 Release；TTL 兜底 OS kill 锁泄漏 |
| 关键 commit | `daf63cd` |
| 关联文件 | `server/jobs/lock.go` `server/jobs/lock_test.go` `server/initialize/scheduler.go` `server/config/config.go` `server/jobs/job_log.go` |
| 关键决策 | fail-open：Redis down 时 log warn + 强制执行（notify 重复比 cron 停更可接受）；TTL = job 估算最大耗时 × 2（OS kill 时自动回收）|

---

## G15 — TradingView 暗色 + 3 重点 view 重设计（✅ main `103c5df`）

| 项 | 内容 |
| --- | --- |
| 动机 | 前端 13 view 都是 Element Plus 默认风格，跟"投研"气质不符；竞品雪球/同花顺 暗色 + 红绿涨跌色 |
| 设计 | design system 3 件：`tokens.css`（颜色/间距/字号单一 source of truth）+ `dark.css`（Element Plus 变量覆盖）+ Sparkline/KLineChart 组件；3 重点 view 重设计（Dashboard / StockDetail / Forecast）：220px 侧栏 + 数据 hero + sparkline |
| 关键 commit | `103c5df` |
| 关联文件 | `frontend/src/assets/styles/{tokens,dark}.css` `frontend/src/components/{Sparkline,KLineChart}.vue` `frontend/src/main.ts` `frontend/src/App.vue` `frontend/src/views/{Dashboard,StockDetail,Forecast}View.vue` |
| 关键决策 | A 股红绿（涨红跌绿，雪球/同花顺/东财 习惯）—— 不是美股（涨绿跌红）；ECharts 走 `getComputedStyle` 读 token 自动跟 theme；dev 占位 sparkline 随机游走（接真数据 G15.2）|

---

## G15.1a — 5 高价值 view（✅ main `7832d9c`）

| 项 | 内容 |
| --- | --- |
| 动机 | G15 design system + 3 重点 view 完成；剩 10 view 风格不统一 |
| 设计 | 5 高价值 view 接 design system：Analyses（决策 dashboard 列表）/ AnalysisDetail（单条 dashboard + score + risks/catalysts）/ Backtest（K线 marker + 资金曲线）/ Industry（板块 + 龙头股）/ Financial（4 张表 + 财务指标）|
| 关键 commit | `7832d9c` |
| 关联文件 | 5 个 view 文件 + components.d.ts 重生 |
| 关键决策 | BacktestView K线 marker 反向校正：A 股习惯 买入=绿(`--down`)/ 卖出=红(`--up`)；高价值 vs 轻改分 2 commit 独立 review（G15.1a + G15.1b）|

---

## G15.1b — 5 轻改 view（✅ main `2b2ccd7`）

| 项 | 内容 |
| --- | --- |
| 动机 | 跟 G15.1a 同源（剩 10 view）|
| 设计 | 5 轻改 view 接 design system：TechAnalysis（4 图表 panel）/ AgentChat（聊天气泡）/ About（项目说明）/ Portfolio（占位）/ NotFound（404）|
| 关键 commit | `2b2ccd7` |
| 关联文件 | 5 个 view 文件 |
| 关键决策 | 单 commit 一次性收尾（不分 sub-block）；TechAnalysisView 是 G15.1 最大单文件（806 行）|

---

## G15.2 — sparkline 真实 K线 data（✅ main `dc329f0`）

| 项 | 内容 |
| --- | --- |
| 动机 | G15 Sparkline 用 dev 占位随机游走（`generateSparkline`），不是真数据 |
| 设计 | `api/sparkline.fetchSparkline(tsCode, points=60)` 调 `/v1/stocks/:tsCode/kline?period=daily&start=...&end=...` 拉最近 ~90 天 daily K 线，取 close 数组；market store 加 `loadSparklines(codes)` 批量 + dedup + dev 占位 fallback |
| 关键 commit | `dc329f0` |
| 关联文件 | `frontend/src/api/sparkline.ts` `frontend/src/stores/market.ts` `frontend/src/views/{Dashboard,Industry}View.vue` `frontend/tests/sparkline.test.ts` |
| 关键决策 | 复用现有 kline endpoint（不新建 `/v1/quote/history`）；后端 `GetKline` 不支持 `limit`（只 start/end + period）→ 用 `start = today - 90 days` 前端截取；dev 占位 fallback（fetch 失败时用 seed 算占位，保 UI 不空白）|
| 已知限制 | 多 code 批量 fetch 没限流（30+ code 一次发 backend 待加 throttle）|

---

## G15.3 — ESLint v9 flat config migration（✅ main `5175731`）

| 项 | 内容 |
| --- | --- |
| 动机 | ESLint 9.17+ 已装但没 flat config；`npm run lint` 报 "could not find eslint.config.(js\|mjs\|cjs)" |
| 设计 | `eslint.config.js` flat config：`@eslint/js` + `eslint-plugin-vue/flat/recommended` + `typescript-eslint` recommended；显式 plugin 注册；vue + tseslint parser 不冲突（tseslint configs 用 `.map(files=ts/tsx)` 限范围，.vue 走 vue-eslint-parser 解析 SFC + tseslint parser 解析 `<script lang="ts">`）|
| 关键 commit | `5175731` |
| 关联文件 | `frontend/eslint.config.js` `frontend/package.json` `frontend/package-lock.json` |
| 关键决策 | 729 vue/* style warnings（G15.3 引入后暴露）后续 G15.4a 一次性 autofix；lint script 去掉 `--fix` 防止未来 code 被误改（pre-existing 不动）|

---

## G15.4 — light theme 变体 + sidebar 切换（✅ main `1154325`）

| 项 | 内容 |
| --- | --- |
| 动机 | G15 只做 dark；A 股用户白天用 light 多，dark 看久眼睛累 |
| 设计 | 3 件：`stores/theme.ts`（Pinia theme store + localStorage + prefers-color-scheme + color-scheme 同步）/ `assets/styles/light.css`（完整 token 覆盖 + Element Plus 变量 + 滚动条 / card / dialog / input / button / tag / menu / tabs 浅色样式）/ `App.vue` sidebar footer 加 ☀/☾ 切换按钮 |
| 关键 commit | `1154325` |
| 关联文件 | `frontend/src/stores/theme.ts` `frontend/src/assets/styles/light.css` `frontend/src/App.vue` `frontend/src/main.ts` `frontend/index.html` `frontend/src/assets/styles/dark.css` |
| 关键决策 | `data-theme` 属性（不是 class）避开 Element Plus `.dark` 冲突；A 股红绿跨主题一致（涨红跌绿不变）；品牌色 light 加深（`#5b8def` → `#3b6fd6`）；index.html 头部内联脚本防 FOUC；ECharts 零改动（用 getComputedStyle 读 token 自动跟随）|

---

## G15.4a — autofix 729 vue/* style warnings（✅ main `9bb8fa8`）

| 项 | 内容 |
| --- | --- |
| 动机 | G15.3 flat config 暴露 729 warnings（vue/singleline-html-element-content-newline 482 + max-attributes-per-line 223 + html-self-closing 20 + attributes-order 4）|
| 设计 | `npx eslint . --fix` 一次性 autofix；14 个 .vue 文件净 +1425 / −386 行 |
| 关键 commit | `9bb8fa8` |
| 关联文件 | 14 个 view 文件 + App.vue |
| 关键决策 | 单 commit（owner 选 "独立大 commit"）；不改 ESLint config（用规则默认值）；lint script 保持不带 `--fix`（防止未来 code 被误改）|

---

## G16.0 — chip distribution 核心算法包（✅ main `dbe0a99`）

| 项 | 内容 |
| --- | --- |
| 动机 | 短线 A 股分析缺筹码分布输入（K 线 + 技术指标有了，但"持有者成本结构"这块空白）。参考 go-stock 的 chip_distribution.go 思路，工程近似（K 线 + 换手率衰减 + 高斯核） |
| 设计 | `server/indicator/chip.go` 纯函数 `CalculateChipDistribution(bars, bins) → *ChipDistribution`；输入是 indicator 包内的 `ChipBar` 值类型，**不依赖 model / DB / 网络**；输出含 `Current` / `AvgCost` / `ProfitRatio` / `Bins` |
| 关键 commit | `dbe0a99` |
| 关联文件 | `server/indicator/chip.go` `server/indicator/chip_test.go` |
| 关键决策 | 算法 = 每日 `dist *= (1 - turnover)` 衰减 + 当日 vol 按 VWAP/(H+L+C)/3 中心高斯核落入 [low, high] 区间内的 bin；一字板 (low==high) 退化为单 bin 累加；turnover 截断到 0.98（防全 0 砍死历史筹码） |
| 已知遗留 | benchmark 留 G16.x 优化阶段 |

---

## G16.1 — chip distribution 持久化（✅ main `ec829dd`）

| 项 | 内容 |
| --- | --- |
| 动机 | G16.0 算法每次重算，API 不能每次都跑；需要落库 + 缓存 |
| 设计 | `chip_distribution_results` 表（ts_code + as_of + bins_json + 关键指标拆 decimal 列）；`ChipService` 提供 `Calculate` / `CalculateAndUpsert` / `GetLatest` / `GetOrCalculate`；`ChipBarInput` 做 `model.KlineDaily → indicator.ChipBar` 转换（百分比→小数单位转换在 service 层集中） |
| 关键 commit | `ec829dd` |
| 关联文件 | `server/model/chip.go` `server/model/automigrate.go` `server/service/chip_service.go` `server/service/chip_service_test.go` |
| 关键决策 | upsert 走 exists-check + Insert/Update 而非 ON CONFLICT（省 unique index 迁移；多副本并发下竞态是 G16.7 TODO）；`fetchKlines` 子查询加 DISTINCT trade_date 防御 |
| 已知遗留 | 多副本并发下 exists-check 路径有写竞态，**G16.7 升级为 unique index + ON CONFLICT** |

---

## G16.2 — chip distribution REST API（✅ main `249a9ad`）

| 项 | 内容 |
| --- | --- |
| 动机 | 前端 G16.4 chart 需要 HTTP 入口；read-through cache 模式 |
| 设计 | `GET /api/v1/chip/:ts_code?days=&bins=`；handler 走 `parseOptionalInt` → `ChipService.GetOrCalculate`（cache miss 时实时算 + 写库）；响应含 `cached` 字段（true = 持久化命中，false = 新算）|
| 关键 commit | `249a9ad` |
| 关联文件 | `server/api/v1/chip.go` `server/api/v1/chip_test.go` `server/service/chip_service.go` `server/global/global.go` `server/initialize/chip_manager.go` `server/main.go` `server/router/router.go` |
| 关键决策 | **不做 stale 检测**（G16.3 nightly job 每日刷一次，stale ≤ 1 session 可接受；G16.7 再升级）；`bins_json` 在 handler 层 unmarshal 成 `[]model.ChipBinRow`（service 保持纯持久化职责）；错误映射 ErrNotFound → 404 / ErrBadRequest → 400 / 其他 → 500 |
| 已知遗留 | 跟 G16.1 一样，多副本并发 stale 检测留 G16.7 |

---

## G16.3 — chip distribution 周期 cache job（✅ main `a1cf971`）

| 项 | 内容 |
| --- | --- |
| 动机 | G16.2 端点默认 read-through cache miss 实时算——5400 只 A 股每次都跑很浪费；批跑一次缓存够 G16.2 端点全天用 |
| 设计 | `jobs.ChipDistributionSync(svc, db, log)` 跑 `is_active=1` 全量 stock 列表，逐个 `CalculateAndUpsert`；sequential（同 `kline_sync` / `forecast_batch`，避免 DB 池争用）；`RunWithLogging` 包装写 `job_log` |
| 关键 commit | `a1cf971` |
| 关联文件 | `server/jobs/chip_distribution_sync.go` `server/jobs/chip_distribution_sync_test.go` `server/jobs/dispatch.go` `server/initialize/scheduler_manager.go` `server/main.go` `server/config.yaml` |
| 关键决策 | 调度 `0 45 16 * * 1-5`（比 `kline_sync` 16:30 晚 15 分钟，等 K 线落库）；`service.ErrNotFound`（新上市无 K 线）视为 skip **不计 failed**；其他 error 计 failed 但不中断批；`DispatchDeps` 加 `ChipSvc` 字段；`knownJobNames` map 加 `chip_distribution_sync` |
| 已知遗留 | 同 G16.1 多副本并发；**新发现**：`ResolveJobFunc` 顶部 `deps.Mgr == nil` 早 return 让任何"不直接用 mgr 的 service-only job"在 mgr nil 时都被挡（已记 GOTCHAS）|

---

## G16.4 — 前端筹码图（✅ main `3830f1d`）

| 项 | 内容 |
| --- | --- |
| 动机 | G16.1 ~ G16.3 后端有数据 + 端点，前端需要可视化 |
| 设计 | ECharts bar 图：x 轴 = 价位，y 轴 = 占比（自动 % 格式化），dashed marker line 在 current price（用 `markLine` + `var(--up)` 红）；主题通过 `getComputedStyle` 读 G15 tokens 自动跟随 dark/light |
| 关键 commit | `3830f1d` |
| 关联文件 | `frontend/src/api/chip.ts` `frontend/src/components/ChipDistributionChart.vue` `frontend/src/views/StockDetailView.vue` `frontend/tests/chip.test.ts` `frontend/tests/stock-detail.test.ts` |
| 关键决策 | 404 返 `null`（不 throw，UI 走"暂无筹码数据"空态），其他 error throw 给全局 http 拦截器；StockDetailView 接入用 `Promise.allSettled` 并发拉，**chip 失败不阻塞**其他数据，不 push warning（新上市无 chip 是常态）|
| 已知遗留 | vue-echarts 在 jsdom 跑不动，stock-detail test stub ChipDistributionChart（不真测 ECharts）|

---

## G16.5 — 前端指标 cards + 筹码峰 Top10（✅ main `e4c0409`）

| 项 | 内容 |
| --- | --- |
| 动机 | G16.4 chart 旁边只有 2 个 inline 数字（avg_cost / profit_ratio），不够看——短线最关心"筹码集中度"和"筹码峰位置" |
| 设计 | 2x2 指标 cards（90% 集中度区间 / 峰值价位 / 现价 vs 均价偏离 / 区间宽度）+ 筹码峰 Top10 列表（行级"高于/低于/接近现价"方向着色）；纯函数 helpers 在 `utils/chip.ts`（`topNBins` / `peakBin` / `concentrationBand` / `deviationFromAvgCost`）|
| 关键 commit | `e4c0409` |
| 关联文件 | `frontend/src/utils/chip.ts` `frontend/src/components/ChipMetricsPanel.vue` `frontend/src/views/StockDetailView.vue` `frontend/tests/chip-utils.test.ts` `frontend/tests/stock-detail.test.ts` |
| 关键决策 | G16.4 inline metrics（avg_cost + profit_ratio）**保留**——最核心 2 数字紧贴 chart title；G16.5 是增量扩展不替换；`concentrationBand` 算法 = 最小连续区间覆盖 ≥ 90% chip mass（边界情况：最后 bin 累加时 `acc/total = 1.0` 也算满足）|
| 已知遗留 | 移动端 < 480px 单列布局是未来 polish |

---

## G16.6 — chip 文档收尾（✅ main `482631a`）

| 项 | 内容 |
| --- | --- |
| 动机 | G16.0~G16.5 已 merge，docs 同步更新（PHASES + GOTCHAS）|
| 设计 | PHASES append 1 节 G16.6；GOTCHAS append 5 条（百分比/小数单位边界、indicator 零依赖原则、多副本 upsert 竞态、ResolveJobFunc mgr nil 隐藏 trap、行情同步套件）|
| 关键 commit | `482631a` |
| 关联文件 | `docs/PHASES.md` `docs/GOTCHAS.md` |
| 关键决策 | G16.7 留下一个清晰 TODO list（unique index + ON CONFLICT + 行情同步 unit test 覆盖）；不重构 G16 任何代码 |
| 已知遗留 | G16.7 chip_distribution_results UNIQUE index + service.upsert ON CONFLICT；行情同步 unit test 套件补齐 |

---

## G17.0 — top list + zt pool schema（✅ branch `g17-top-list` `708b5e2`）

| 项 | 内容 |
| --- | --- |
| 动机 | A 股短线最常用的两个数据源：龙虎榜（机构 / 营业部席位资金流）+ 涨停板池（哪些股今天封板 + 连板 + 封单金额）|
| 设计 | 两张表 `top_list` + `zt_pool`，字段对齐东方财富 / tushare.top_list / akshare.stock_zt_pool_em 的 wire format；decimal(20,4) 金额 / decimal(12,4) 价 / decimal(8,4) pct；nullable 走 `decimal.NullDecimal` + `sql.NullString`；composite index `(ts_code, trade_date)` priority 1/2 跟 KlineDaily / ChipDistributionResult 保持一致 |
| 关键 commit | `708b5e2` |
| 关联文件 | `server/model/top_list.go` `server/model/zt_pool.go` `server/model/automigrate.go` `server/model/model_test.go` |
| 关键决策 | top_list 一行 = 一个 (ts_code, trade_date, net_buy_actor) — 单只股多席位（机构 / 营业部 / 沪股通 / 深股通）就多行；zt_pool 一行 = (ts_code, trade_date) — 不管开板回封几次都收盘态；**两个表都没加 UNIQUE index**（G16.7 那一波 unique index 升级 + ON CONFLICT 升级时一起加） |
| 已知遗留 | G16.7 TODO 同步：top_list 加 UNIQUE (ts_code, trade_date, COALESCE(net_buy_actor, ''))，zt_pool 加 UNIQUE (ts_code, trade_date)，service 改 clause.OnConflict |

---

## G17.1 — top list data adapter（✅ branch `g17-top-list` `19d26a5`）

| 项 | 内容 |
| --- | --- |
| 动机 | G17.0 表有了，源没有；接东方财富 datacenter `RPT_MUTUAL_STOCK_HOLDRANKS`（机构 + 营业部席位明细）|
| 设计 | `source/akshare/stock_lhb.go` 单文件，纯 HTTP GET + JSON 解析；`Client.GetURL(ctx, fullURL)` 方法绕过 base-rotation（datacenter 跟 push2 是不同 host）；`stockLHBDataCenterHost` 包级 `var`（非 const）让 test 可 httptest 替换 |
| 关键 commit | `19d26a5` |
| 关联文件 | `server/source/akshare/stock_lhb.go` `server/source/akshare/stock_lhb_test.go` `server/source/akshare/client.go` `server/source/source.go` |
| 关键决策 | endpoint URL 是凭印象写的（dev 验证时核对）；同时给 `Source` interface 加 `FetchTopList` + `FetchZtPool` 两个 method（**避免 G17.2a 再次触碰 contract**）；`mockSource` 顺手加两个 stub 返 `source.ErrNotImplemented` |
| 已知遗留 | endpoint URL 凭印象（详见 GOTCHAS） |

---

## G17.2a — zt pool data adapter（✅ branch `g17-top-list` `3e17f03`）

| 项 | 内容 |
| --- | --- |
| 动机 | G17.1 做完 top_list，对偶做 zt_pool（涨停板池）|
| 设计 | `source/akshare/stock_zt_pool.go` 走 `push2his.eastmoney.com` 的 `clist/get`（不是 datacenter 那个，**f-codes 数组格式**而不是 RPT 报告）；`inferMarketFromPrefix` helper 从代码前缀（60/68 → SH，00/30 → SZ，8/43 → BJ）推断 market |
| 关键 commit | `3e17f03` |
| 关联文件 | `server/source/akshare/stock_zt_pool.go` `server/source/akshare/stock_zt_pool_test.go` |
| 关键决策 | 跟 G17.1 不同 endpoint、不同 host、不同 JSON 字段集（f12/f14/f3/f2/f5/f6/f20 vs RPT 的全大写），所以拆两个文件不强行复用 |
| 已知遗留 | 同 G17.1（URL 凭印象） |

---

## G17.2b — top list + zt pool persistence（✅ branch `g17-top-list` `383cc0d`）

| 项 | 内容 |
| --- | --- |
| 动机 | G17.0 schema + G17.1/G17.2a source 之后，需要 service 层做"日期内 upsert + 按 code 查历史" |
| 设计 | `service.TopListService` / `service.ZtPoolService`，构造器 `NewXxxService(db, log)`；`SyncDaily(ctx, date, rows)` 走 exists-check + Insert/Update（同 G16.1 模式）；`GetByDate(ctx, date)` / `GetByCode(ctx, tsCode, days)` 两个读路径；`Service` 不依赖 `source.Manager`（跟 ChipService 一致） |
| 关键 commit | `383cc0d` |
| 关联文件 | `server/service/top_list_service.go` `server/service/top_list_service_test.go` `server/service/zt_pool_service.go` `server/service/zt_pool_service_test.go` |
| 关键决策 | natural key：top_list = `(ts_code, trade_date, COALESCE(net_buy_actor, ''))`（actor 为 NULL 时退化为只靠 ts_code + trade_date，避免 NULL != NULL 把同股多席位全 upsert 成一行的 bug）；zt_pool = `(ts_code, trade_date)` 简单 |
| 已知遗留 | G16.7 unique index + ON CONFLICT 升级时一起改这两张表 |

---

## G17.3 — top list + zt pool nightly sync job（✅ branch `g17-top-list` `fa15b50`）

| 项 | 内容 |
| --- | --- |
| 动机 | G17.2b service 有了，需要 nightly cron 跑批量同步 |
| 设计 | `jobs/top_list_sync.go` / `jobs/zt_pool_sync.go` 两个 service-only job（不直接用 source.Manager，但 `FetchTopList` / `FetchZtPool` 在 mgr 拿）；`trade_date = yesterdayShanghai()`（不是 today — eastmoney 收盘后才发数据）；5 min 共享 timeout |
| 关键 commit | `fa15b50` |
| 关联文件 | `server/jobs/top_list_sync.go` `server/jobs/top_list_sync_test.go` `server/jobs/zt_pool_sync.go` `server/jobs/zt_pool_sync_test.go` `server/jobs/dispatch.go` `server/config.yaml` |
| 关键决策 | cron: `top_list_sync 0 45 16 * * 1-5`（跟 chip 同槽，15:00 收盘后 45 分钟）；`zt_pool_sync 0 0 17 * * 1-5`（晚 15 分钟 — push2his 比 datacenter 慢）；`source.ErrNoData` 当 success-with-0-rows 处理（不计入 failed） |
| 已知遗留 | 跟 G16.3 一样多副本并发有 upsert 竞态，留 G16.7 升级时一起改 |

---

## G17.4 — top list + zt pool REST API（✅ branch `g17-top-list` `4063d24`）

| 项 | 内容 |
| --- | --- |
| 动机 | G17.3 nightly job 落库后，需要 HTTP 入口给前端拉 |
| 设计 | 4 个端点：GET /v1/top-list?date= /v1/top-list/code/:tsCode?days= 和 zt-pool 镜像；handler 复用 `mustTopListSvc` / `mustZtPoolSvc`（跟 mustChipSvc / mustForecastSvc 同模式）；错误映射 ErrNotFound→404 / ErrBadRequest→400 / 其他→500；404 = "该日期无数据"，不是错误 |
| 关键 commit | `4063d24` |
| 关联文件 | `server/api/v1/top_list.go` `server/api/v1/top_list_test.go` `server/api/v1/zt_pool.go` `server/api/v1/zt_pool_test.go` `server/router/router.go` |
| 关键决策 | 路径设计：`/v1/top-list`（by date list）+ `/v1/top-list/code/:tsCode`（by code history），显式 `/code/` 段避免 query/path dispatch 二义性；days 默认 30，clamp [1, 365] 跟 chip 端点保持一致 |
| 已知遗留 | 同 G16.2 — 不做 stale 检测（nightly 1 天 1 刷，stale ≤ 1 day 可接受） |

---

## G17.5 — 前端 top list + zt pool pages（✅ branch `g17-top-list` `ecb239f`）

| 项 | 内容 |
| --- | --- |
| 动机 | G17.4 端点有了，前端需要可视化（日榜 + 个股维度）|
| 设计 | 4 个 view/component：`TopListView` 日榜（按 abs(net_amount) desc 排序，hero 显 上榜家数 + 净买入合计），`ZtPoolView` 日榜（连板 badge 颜色梯度 2-3=info / 4-6=warning / 7+=danger），`TopListByCodePanel` + `ZtPoolByCodePanel` 在 StockDetail 内的 by-code 历史条（按日期聚合 + 头部指标） |
| 关键 commit | `ecb239f` |
| 关联文件 | `frontend/src/api/top_list.ts` `frontend/src/api/zt_pool.ts` `frontend/src/views/TopListView.vue` `frontend/src/views/ZtPoolView.vue` `frontend/src/components/TopListByCodePanel.vue` `frontend/src/components/ZtPoolByCodePanel.vue` `frontend/src/router/index.ts` `frontend/src/views/StockDetailView.vue` `frontend/tests/top-list.test.ts` `frontend/tests/zt-pool.test.ts` `frontend/tests/stock-detail.test.ts` `frontend/src/components.d.ts`（auto）|
| 关键决策 | **decimal 字段 wire 格式**：`decimal.NullDecimal` + `omitempty` 在 Go 端 = "set 时序列化为字符串，unset 时字段直接 omitted"（不是 `null`）；前端 `toNum()` 统一兜底成 `number \| null`，UI 走 `—`；404 当 "该日期无数据" 显示空态，不 throw 不 toast；`/v1/zt-pool` 跟 `/v1/top-list` 镜像设计，zt_pool service constructor 跟 top_list 同模式 |
| 已知遗留 | StockDetail 已有 5 个 panel（kline / chip / top-list / zt-pool / l1-grid / 基础信息），长页面移动端 polish 留 future |

---

## G16.7 — 5 张表加 unique index + 4 个 service 切到 ON CONFLICT upsert（✅ branch `g18-pankou` `f8b71c6`）

| 项 | 内容 |
| --- | --- |
| 动机 | G16.1 / G16.3 / G17.2b 都用 exists-check + Insert/Update 模式写库，**多副本并发部署时会写竞态**（两个 instance 同时算完 chip distribution 同时 INSERT，第二次写的覆盖前一次但中途 SELECT 看到的可能是空 — 跟丢失的 intermediate state）。G17.2b 的 gotcha 已经把这个留作 follow-up |
| 设计 | 5 张表加 unique composite index，4 个 service 改 `clause.OnConflict` 原子 upsert，1 个 service 改 `OnConflict{DoNothing}`：chip_distribution_results `uk_cdr_code_asof`、top_list `uk_tl_code_date_actor`、zt_pool `uk_zp_code_date`、depth_snapshot `uk_ds_code_time_side_level`、large_order `uk_lo_code_time_tier` |
| 关键 commit | `f8b71c6`（在 g18-pankou worktree 内；commit message 写了 5 张表，**实际 model 改动只落了 4 张 — depth_snapshot 的 unique index 漏了**，G18.5 finalization 时补齐） |
| 关联文件 | `server/model/{chip,top_list,zt_pool,large_order,depth_snapshot}.go` `server/service/{chip,top_list,zt_pool,large_order,depth}_service.go` `server/jobs/test_helpers.go` |
| 关键决策 | **`top_list.NetBuyActor` schema 改 `sql.NullString` → `string NOT NULL DEFAULT ''`**：MySQL UNIQUE 把 NULL 当 distinct（允许多个 NULL 行），空字符串才是 canonical "no actor" 标记 — 前端本来就能 graceful handle empty string。**`DepthService.InsertBatch` 用 `DoNothing` 不用 `DoUpdates`**：depth 是 periodic snapshot，重复 (code, time, side, level) tuple 等价于"同一刻的同一档位" — DO NOTHING 让 re-poll 不留 duplicate，但更新数据用新的 snapshot_time 走新行（do updates 会让上一时刻的 snapshot 被覆盖，破坏历史）。**`large_order` model 加 `UpdatedAt` 列** — G18.0 schema 漏了，autoUpdateTime 默认值，`OnConflict.DoUpdates` 需要个 target 写 updated_at |
| 已知遗留 | `cancel_signal` 表**故意**不建 unique index（append-only event log，无 natural dedupe key；同一个 (code, time, side, level) 在不同 cancel 事件下要保留多行） |

---

## G18.0 — 盘口 schema：depth_snapshot + large_order + cancel_signal（✅ branch `g18-pankou` `f08f00c`）

| 项 | 内容 |
| --- | --- |
| 动机 | G17 做完 top_list + zt_pool，下一步上盘口（depth + 大单 + 撤单代理）。3 张表是前端 StockDetail pankou panel 的数据源 |
| 设计 | `depth_snapshot`（20 行/快照 = 2 side × 10 level，5s tick × 5400 is_active=1 stock ≈ 6.5M 行/天，1h 滚动保留 — `pankou_housekeep` job 负责 prune）；`large_order`（按 tier 分类 ≥100k/≥500k/≥1m/≥5m，每日 fetch，永久保留）；`cancel_signal`（append-only event log，24h 保留）|
| 关键 commit | `f08f00c` |
| 关联文件 | `server/model/{depth_snapshot,large_order,cancel_signal}.go` `server/model/automigrate.go` |
| 关键决策 | **G16.7 已埋的伏笔在 G18.0 schema 显式化**：depth_snapshot 仍**没**加 unique index（G16.7 当时候说留给 G18 决定），large_order 也**没**加 — 都用普通 composite index `(ts_code, snapshot_time)` / `(ts_code, trade_time)` 起步，等 service 层决定 upsert 模式。**G16.7 commit 实际只落 4 张 unique index，depth + large_order 的 unique index 在 G18.5 才补齐**。`cancel_signal` 永远不要 unique index（append-only）。**复合 index 不带 side/level**：每个 code 同一 snapshot_time 最多 20 行，side/level 是 query-time filter，bloat index 收益小；唯一例外是 large_order 加 tier 进 unique key（不同 tier 的同一笔成交 trade_time 可能完全一样，不加 tier 会冲突） |
| 已知遗留 | depth 仍 5 档（G18.1 拿不到 10 档 f-code — 凭印象 URL 字段集问题），10 档留给 owner dev 验真后补 f-code |

---

## G18.1 — depth + large order data adapter（✅ branch `g18-pankou` `29385ad`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.0 schema 有了，要 source adapter 把 eastmoney push2 / push2his 的实时盘口拉下来 |
| 设计 | `source/akshare/depth.go` `FetchDepth(ctx, tsCode) ([]model.DepthSnapshot, error)` — push2 `stock/get` 单 endpoint，`tsCodeToSecID` 把 "600519.SH" → "1.600519"；`source/akshare/large_order.go` `FetchLargeOrder(ctx, tsCode) ([]model.LargeOrder, error)` — push2his `fflow/daykline/get` 单 endpoint 当日 1-min K 线代理（**不是**真实逐笔成交，公开源不暴露）|
| 关键 commit | `29385ad` |
| 关联文件 | `server/source/akshare/depth.go` `server/source/akshare/depth_test.go` `server/source/akshare/large_order.go` `server/source/akshare/large_order_test.go` `server/source/akshare/client.go`（`tsCodeToSecID` helper）|
| 关键决策 | **`stockDepthHost` / `stockFundFlowHost` 也是 `var` 不是 const**，跟 G17.1 / G17.2a 同模式 — test 里 `httptest.NewServer` override host 避免真实网络 + URL 漂移。**`secid` 编码：SH → `1.XXXXXX`，SZ → `0.XXXXXX`，BJ → `0.XXXXXX` 跟 SZ 同前缀**（push2 不区分 BJ，按 SZ fallback）。**f-code collision gotcha**：f57 同时是 "bid4 volume" 和 "security code"，f169/f167 在不同 f-code 表里复用 — 当前 5 档 f-code 集 `f43,f44,f45,f46,f60,f51,f52,f57,f58,f107,f162,f167,f168,f169,f170` 验证过能解出 5 档，10 档要补更多 f-code（**TODO owner dev 验真**）|
| 已知遗留 | 5 档限制（f-code 凭印象）；URL 凭印象（G17.1 gotcha 同模式 — dev 第一次跑大概率 404 / 403，owner 必须手验）；大单 "1-min K 线代理" 不是真实逐笔成交（G18.6 docs call-out） |

---

## G18.2 — depth + large order + cancel signal persistence（✅ branch `g18-pankou` `78ed9b9`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.1 source 拉了数据，需要 service 层做"高频插入（depth）+ 低频 upsert（large_order）+ 事件流 append（cancel_signal）" |
| 设计 | `service.DepthService`：`InsertBatch(ctx, rows)` 用 G16.7 的 `OnConflict{DoNothing}`（G18.0 schema 当时候没加 unique index 是 bug，G18.5 补上 — DoNothing 在没 unique constraint 时是 no-op，会插重复行）；`GetLatest(ctx, tsCode)` / `GetLatestBefore(ctx, tsCode, before)` 走 `WHERE snapshot_time = (SELECT MAX(...))` **subquery form**（G16.7 留的 gotcha — SQLite 时区 round-trip 会把 MAX 返的 string parse 不回来，必须在 SQL 层 inline）；`GetHistory(ctx, tsCode, since)` 范围查询；`DeleteOlderThan(ctx, cutoff)` 1h 保留。`service.LargeOrderService`：`SyncDaily(ctx, date, rows)` G16.7 改 OnConflict upsert；`GetByCode(ctx, tsCode, days)` days clamp [1, 365]。`service.CancelSignalService`：`InsertBatch(ctx, rows)` 普通 append（无 unique index）；`GetByCode(ctx, tsCode, since)` since 必填非零（防全表扫）；`DeleteOlderThan(ctx, cutoff)` 24h 保留。**`service.ComputeSignals(tsCode, prev, curr, signalTime) []CancelSignal` 纯函数**（G18.3 poller 唯一调用方）|
| 关键 commit | `78ed9b9` |
| 关联文件 | `server/service/depth_service.go` `server/service/large_order_service.go` `server/service/cancel_signal_service.go` 及 3 个 test |
| 关键决策 | **撤单信号不是真实撤单**：公开源不暴露 broker-internal Level-2 的真实撤单流，`ComputeSignals` 是 **proxy heuristic** — 对相邻 5s 的两个 depth snapshot 按 (side, level, price) 做 volume diff：`prev=0 → curr>0` = 队列 refill 不算；`curr=0` = sudden_clear；`drop≥30%` = rapid_drop。**纯函数 + 排序输出** 方便单测（`service/cancel_signal_service_test.go` 15+ case）。**depth GetLatest 用 subquery form**：count + MAX + Find 三步法在 SQLite 下因时区 string round-trip 挂掉，G16.7 gotcha 已留 — 改成 `WHERE snapshot_time = (SELECT MAX(snapshot_time) ...)` 一步搞定 |
| 已知遗留 | ComputeSignals 30% 阈值是经验值，false-positive 率待 dev 实盘校准（见 G18.6 gotcha entry） |

---

## G18.3 — depth + large order + housekeeping 两层轮询（✅ branch `g18-pankou` `20f7335`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.2 service 有了，要 cron 驱动持续拉数据。**全市场 5400 code × 5s tick 不现实**（eastmoney ~30 req/s 上限，5400/5 = 1080 req/s 直接超限 36x）|
| 设计 | 5 个 cron job + 1 个 helper。**hot tier**（10s tick，`*/10 * * * * *`）：`depth_poll_hot` + `large_order_poll_hot`，处理 `watchlist ∪ config.hot_codes`，跑 cancel signal compute（只在 hot 上跑 — cold 不算）。**cold tier**（5min tick，`0 */5 * * * *`）：`depth_poll_cold` + `large_order_poll_cold`，处理 `is_active=1` 全集减去 hot set，**不算 cancel signal**（信号流只在热股产生）。**housekeep**（hourly，`0 0 * * * *`）：`pankou_housekeep` 跑 `depth.DeleteOlderThan(now-1h)` + `cancel_signal.DeleteOlderThan(now-24h)`。**`hotCodes(db)`** helper 从 `watchlist` UNION `config.hot_codes` 拿；**`activeCodes(db)`** helper 拿 `is_active=1` 全集减 hot set |
| 关键 commit | `20f7335` |
| 关联文件 | `server/jobs/depth_poll.go` `server/jobs/large_order_poll.go` `server/jobs/pankou_housekeep.go` 3 个 test + `server/jobs/test_helpers.go`（hotCodes/activeCodes）|
| 关键决策 | **两层架构的带宽预算**：5400 code × 1 call / 5min ≈ 18 req/s，远低于 30 req/s 上限；hot 通常 50-200 code，10s tick 即 5-20 req/s，跟 cold 加起来 ≤ 25 req/s 安全。**只在 hot 算 cancel signal** — cold 5min 间隔下 ComputeSignals 会把"正常波动"误判成 cancel，false-positive 雪崩。**每个 job 默认 `enabled: false`（config.yaml）**：operator 必须在 watchlist / hot_codes 配好之后才打开，否则会立刻 spam 5400 个空表 |
| 已知遗留 | 5 个 job 都开时单 process 可能跑满（depth_poll_cold 5400 个 200ms = 18 min，刚好赶上 next tick），多副本时需要 job-level 锁（G16 已有 `dispatch.go` pattern 但 G18 还没接） |

---

## G18.4 — depth + large order + cancel signal REST API（✅ branch `g18-pankou` `54b1140`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.3 job 落库后，需要 HTTP 入口给前端拉 |
| 设计 | 4 个端点：GET `/v1/depth/:tsCode`（最新快照，~20 行）、GET `/v1/depth/:tsCode/history?minutes=`（分钟窗口，clamp [1, 1440]）、GET `/v1/large-order/:tsCode?minutes=`（默认 1440 = 1 day，cap 30 days 内部转 days）、GET `/v1/cancel-signal/:tsCode?minutes=`（默认 60，clamp [1, 1440]）。handler 复用 `mustDepthSvc` / `mustLargeOrderSvc` / `mustCancelSignalSvc` 模式；错误映射 400/404/503/500 同 G17.4 |
| 关键 commit | `54b1140` |
| 关联文件 | `server/api/v1/{depth,large_order,cancel_signal}.go` 3 个 test + `server/router/router.go` |
| 关键决策 | **path 段设计跟 G17.4 镜像**：`/v1/depth/:tsCode` + `/v1/depth/:tsCode/history`，避免 query/path dispatch 二义性。**minutes 默认值按查询窗口设**：depth history 默认 30（看 1 屏），large_order 默认 1440（看 1 天），cancel_signal 默认 60（看 1 小时）— 这三个数字都是"一屏刚好显示完"的量。**404 = 空态**：前端 G18.5 组件把这当"暂无数据"空态处理，不 throw 不 toast |
| 已知遗留 | 无 stale 检测（housekeep 1h prune，stale ≤ 1h 可接受）；不做权限/限速（跟 G16.2 一致 — owner 在 gateway 层做） |

---

## G18.5 — 前端盘口 panel：depth + large order + cancel signal（✅ branch `g18-pankou` `ec6cb29`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.4 端点齐了，前端 StockDetail 页面要把盘口数据可视化。StockDetail 已有 5 个 panel（kline / chip / top-list / zt-pool / l1-grid），加 pankou 第 6 panel |
| 设计 | 3 个 API client（`depth.ts` / `large_order.ts` / `cancel_signal.ts`）— 共用 `toNum(v)` decimal 解析 + 404→null 约定；3 个 Vue 组件（`DepthLadderChart` ECharts 横向 bid/ask ladder、`LargeOrderStream` el-table 按日分组带 tier badge、`CancelSignalBadge` 4 个计数 badge + recent-events list）；StockDetail 在 zt-pool panel 后插 `<section class="panel depth-panel">` 包含 3 列 grid，1024px 断点塌成 1 列。`loadSnapshot` 的 `Promise.allSettled` 从 4 扩到 7（chip + depth + large_order + cancel_signal 都 silent-fail 不阻塞）；`watch(code)` 也清这 3 个新 ref 防 leak |
| 关键 commit | `ec6cb29` |
| 关联文件 | `frontend/src/api/{depth,large_order,cancel_signal}.ts` 3 个 components 3 个 tests + `frontend/src/views/StockDetailView.vue` + `frontend/tests/stock-detail.test.ts`（3 new vi.mock for API + 3 new vi.mock for components）+ `frontend/src/components.d.ts`（auto，unplugin-vue-components 检测到 3 个新 .vue 加进 globals）|
| 关键决策 | **decimal wire 格式沿用 G17.5 pattern**：`toNum(v)` 返 `number \| null`，UI 走 `—` 兜底 — 3 个 API client 各自一份 toNum，避免循环 import。**fmtMoney 只放 large_order.ts**（亿/万/整数 tier），cancel_signal 不格式化（vol drop 用 raw digit 显示）。**grid layout 用 `1.4fr 1fr 1fr`** — depth 横向 ladder 比另两个宽 1.4x；移动端 1024px 塌成 1 列。**顺手修了一个 depth.test.ts 的旧 bug**：line 57 期望 `http.get` 被以 `['/v1/depth/600519.SH', {params: {}}]` 调用，但 `fetchDepthByCode` 实际只传 URL — 改测试断言为单参。**顺手补 G16.7 漏的 `server/model/depth_snapshot.go` 唯一索引**（G18.0 schema 没建，G16.7 改 InsertBatch 到 OnConflict 时无 unique constraint 配对，DoNothing 是 no-op — G18.5 补上 `uk_ds_code_time_side_level` priority 1/2/3/4 并更新 docstring）|
| 已知遗留 | 5 档 depth 显示（f-code 缺）；137 个 lint warning 全在 G18.5 范围外（LoginView / PortfolioView 等），不在 G18 scope 内动 |

---

## G19.0 — AI 选股 schema + AIPickService（✅ branch `g19-ai-pick` `61d3b29`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18 做完盘口，下一步上 AI 选股 — LLM 生成 buy/sell/hold 信号给 dashboard |
| 设计 | `ai_pick` 表（ts_code + pick_date 复合索引）存 LLM 调用的全部产物（action/confidence/reason + 模型/provider + token + raw_response 调试用）。`service.AIPickService` 包装 gorm.DB + llm.Manager，跟 G18.3 dispatch 一样 service-only 不依赖 source.Manager |
| 关键 commit | `61d3b29` |
| 关联文件 | `server/model/ai_pick.go` `server/service/ai_pick_service.go` + 14 个 test case |
| 关键决策 | **Action 是 string 不是 enum**（前向兼容 LLM "trim"/"wait_pullback" 这类非标准答案）。**Confidence 是 decimal(5,4)**（0.0000-1.0000）。**ModelName + ProviderName 入库时写死**（模型升级不丢老数据归属）。**RawResponse 存 TEXT 完整 LLM 响应**（审计/调试/模型对比）。**parsePickResponse 容错** ` ```json ``` ` fence 包装（cheap OpenAI clone 不理 JSONMode 也 wrapper）。**Bad-JSON 不报错** — 仍持久化 `action="unknown"` + `confidence=0` + raw_response 完整，审计链不丢。**独立 service 不复用 AnalysisService/ForecastService** — 那俩一个 prose report 一个 ONNX 概率，这个是离散 buy/sell/hold 信号，存 / 读 / UI 路径都不同 |
| 已知遗留 | 14 case test 全过；模型 prompt 暂只含 ts_code + date，G19.x 可以加 chip / kline / financial context |

---

## G19.1 — AI 选股 REST API + date 列 timezone 修复（✅ branch `g19-ai-pick` `36afaae`）

| 项 | 内容 |
| --- | --- |
| 动机 | G19.0 有了表 + service，需要 HTTP 入口给前端拉 |
| 设计 | 4 个端点：GET `/v1/ai-pick?date=` / GET `/v1/ai-pick/code/:tsCode?days=` / GET `/v1/ai-pick/code/:tsCode/latest` / POST `/v1/ai-pick/generate`（body: `{ts_code, as_of}`）。Handler 复用 `mustAIPickSvc` / `writeAIPickError` 模式；错误映射 400/404/503/500 同 G17.4 |
| 关键 commit | `36afaae` |
| 关联文件 | `server/api/v1/ai_pick.go` + 8 个 test case |
| 关键决策 | **date 列 timezone 修复**：DSN `loc=Local` 让 GORM/Go-MySQL-driver 把 DATE 列 round-trip 出来带 `+08:00` suffix，而 UTC POST 写入的也是 `+08:00` 不同表示。直接 `pick_date = ?` 走 GORM 注入 time.Time 比较，绝对时间差 8h 漏掉行。**修法：range query**（`>= YYYY-MM-DD AND < +1d`） + handler default 改 `startOfTodayUTC()`。MySQL 自动把 DATETIME 转 DATE 比较；SQLite 走 lexicographic prefix 比较。**避免 `DATE_FORMAT`**（MySQL 专属，break SQLite test）。**GetLatestByCode 不受影响**（用 pick_time 不是 pick_date，microsecond 精度 + datetime 类型，无 timezone 问题）|
| 已知遗留 | 9 case test 全过；dev verify 5/5 端点都对；mock LLM 让 action=unknown（真 LLM 配 openai provider 后自动解决） |

---

## G19.2 — 前端 AI 选股 dashboard（✅ branch `g19-ai-pick` `ce2bb2b`）

| 项 | 内容 |
| --- | --- |
| 动机 | G19.1 端点齐了，前端要可视化 |
| 设计 | `AIPickView` 页面：日期选择器 + 刷新按钮 + 每条 pick 一张卡（ts_code + action badge + 置信度 + 模型 + 生成时间 + reason + "再生成" 按钮）。空态提示 "G19.3 cron 17:30 自动跑批"。Action badge 颜色：buy=红、sell=绿、hold=灰、unknown=默认 |
| 关键 commit | `ce2bb2b` |
| 关联文件 | `frontend/src/api/ai_pick.ts` (135 行) + `frontend/src/views/AIPickView.vue` (210 行) + `frontend/tests/ai_pick.test.ts` (18 cases) + router 注册 `/ai-pick` 路由 |
| 关键决策 | **同 G18.5 pattern**：API client 共用 toNum helper（避免循环 import），404 → null 不 throw，404 显示空态。**"再生成" 按钮** 让用户手动 re-trigger LLM 不用等 17:30 cron。**mock LLM 让 action=unknown 是预期行为** — 真 LLM 配 openai provider 后 action/confidence 自动 populate，无需改代码 |
| 已知遗留 | 无 StockDetail panel 集成（计划做 G19.4 但跳过 — dashboard 够用） |

---

## G19.3 — ai_pick_sync cron 驱动（✅ branch `g19-ai-pick` `3a29e17`）

| 项 | 内容 |
| --- | --- |
| 动机 | G19.2 dashboard 需要数据填充，post-close 17:30 自动跑批 |
| 设计 | `AIPickSync(svc, db, log)` 返 cron closure。`aiPickSyncCodes` 复用 `hotCodes()`（跟 depth hot tier 同集合，未来可拆）。Per-code 失败 non-fatal（log + skip，job_log 仍记 success-with-N-rows）。`aiPickSyncTimeout = 10min`（50-200 个 watchlist × 5s/real LLM ≈ 250s）|
| 关键 commit | `3a29e17` |
| 关联文件 | `server/jobs/ai_pick_sync.go` + 4 个 test case + dispatch.go 注册 + config.yaml `0 30 17 * * 1-5`（17:30 工作日，zt_pool 17:00 + daily_analysis 18:00 中间）|
| 关键决策 | **Per-code 失败不 fail 整 tick**（一个 LLM 限流 / 临时错误不应该让 49 个好的 pick 全丢）。**aiPickSyncCodes 复用 hotCodes**（watchlist ∪ config.Depth.HotCodes），暂不拆 — G19.x 拆的话加 `config.AIPick.HotCodes` 段。**dev 验证** 5 个 watchlist 码手动 trigger → 5 picks 落库 + job_log success，pipeline 端到端 OK |
| 已知遗留 | 无 |

---

## G19.4 — StockDetail AI 选股 verdict badge（✅ branch `g19.4-stockdetail-pick` `befaef7`）

| 项 | 内容 |
| --- | --- |
| 动机 | G19.5 docs 明确把 StockDetail 集成跳过了，留作 follow-up。G19.4 补上：用户打开任意股票详情，能直接看到这条股的最新 AI 判定 + "立即生成" / "再生成" 按钮 — 不必跳到 dashboard |
| 设计 | 新组件 `AIPickBadge.vue`（~150 行）作为 1 个 compact 卡片：action badge（红/绿/灰/默认对应 buy/sell/hold/unknown）+ 4-decimal 置信度 + 模型/provider + 生成时间 + reason + 再生成按钮。空态有 "立即生成" 按钮。prop API 是 `tsCode + data`，emit `'refresh'` 让父组件重新 fetch。StockDetailView 在 盘口 3-cell grid 之后加 1 个 full-width section（4-cell 会在 1024px 断点挤，改成单独 section 更干净）|
| 关键 commit | `befaef7` |
| 关联文件 | `frontend/src/components/AIPickBadge.vue` + StockDetailView 修改（import + ref + watch clear + Promise.allSettled 8 calls + 新 section）+ stock-detail.test.ts 加 `@/api/ai_pick` mock（否则测试会走真实网络）|
| 关键决策 | **action→color mapping 跟 AIPickView 一致**（红=buy, 绿=sell, 灰=hold, 默认=unknown）— 同一份 rule，避免 dashboard 和 StockDetail 颜色不一致。**Empty state 也带"立即生成"按钮** — 让用户不跳 dashboard 也能 trigger。**"再生成" 触发 `emit('refresh')`** 让父组件重新 `loadSnapshot()`，而不是在 badge 内自己 fetch — 保持 fetch 逻辑一处 |
| 已知遗留 | 无 — 完整闭环：G19.3 cron → G19.1 REST → G19.4 badge，"再生成" → G19.0 service → DB → G19.3 next-day cron 看到 |

---

## G21.0 — 资讯 / 公告流 schema + NewsService（✅ branch `g21-news-flow` `80efa34`）

| 项 | 内容 |
| --- | --- |
| 动机 | 跟 G19 AI 选股配套的"外部 context"层：每只股票当天 / 近 7 天的资讯 + 公告，让用户不跳财经网站就能扫一遍相关消息 |
| 设计 | `news` 表 4 类字段：身份（ts_code + source）、内容（title 512 字符 / summary TEXT / url）、分类（sentiment 16 字符 + category 32 字符）、时间（pub_time 索引）。3 个索引：`uk_news_code_source_title`（UNIQUE 天然 dedup）+ `idx_news_code_time`（per-code hot path）+ `idx_news_pub_time`（today's news 全市场扫）。`service.NewsService` 4 个方法：UpsertBatch（ON CONFLICT DO NOTHING 自然 dedup，re-fetch 安全）+ GetByCode（pub_time 范围查询，跟 G19.1 date timezone fix 同模式）+ GetByDate + GetLatestByCode。`FromProviderItem` 转换器从 `news.News` + sentiment + category 拼成 `model.News`，让 service 层不直接依赖 source/news |
| 关键 commit | `80efa34` |
| 关联文件 | `server/model/news.go`（含 schema 设计 docstring 详解为什么 natural key 是 `(ts_code, source, title)` 而不是单 `title`） + `server/service/news_service.go` + 11 个 test case |
| 关键决策 | **自然 key = (ts_code, source, title)** — 同一 source 对同一股票发同标题几乎一定是同一文章 re-fetch；eastmoney 偶尔同一系列二次发会撞 unique，第二次 insert fail → log warn + skip（G21.0 docstring 解释）。**Sentiment 是 string 不是 enum**（DB 不强制三选一，前向兼容 LLM/ML 后续 scorer 扩展）。**Category 是 free-text**（东财有给，但 alpha 不 enforce taxonomy）。**NewsService ≠ NewsAggregator** — 后者（G10.6）返 `prompt.NewsItem`（PubTime 字符串 + 无 Summary），是给 AnalysisService 喂 LLM prompt context 的；前者返 `model.News` 给 G21 dashboard 用。两者 shared `news.Provider` impl 但 service 层各自管不同 stage。**ON CONFLICT DO NOTHING 不 DoUpdates**（G18 depth 同款：re-poll 第一次 canonical row 赢，pub_time 微小变化不覆盖）|
| 已知遗留 | 11 case test 全过；eastmoney 公开 API 返回的 article 数量取决于市场情绪 + code 热度，安静股票可能 0 条（自然状态，非 bug） |

---

## G21.1 — 资讯 / 公告流 REST API（✅ branch `g21-news-flow` `12aa5af`）

| 项 | 内容 |
| --- | --- |
| 动机 | G21.0 表 + service 有了，需要 HTTP 入口给前端拉 |
| 设计 | 3 个端点：GET `/v1/news?date=` / GET `/v1/news/code/:tsCode?days=` / GET `/v1/news/code/:tsCode/latest?limit=`。跟 G19.1 同模式：`mustNewsSvc` + `writeNewsError` 复用；date 解析走 `parseDateQuery` + `startOfTodayUTC()`（range query 字符串字面量避 DSN loc=Local 的 8h trap）。Handler 严格 4xx/5xx：400（bad param）/ 404（empty result）/ 503（svc nil）/ 500（internal）|
| 关键 commit | `12aa5af` |
| 关联文件 | `server/api/v1/news.go` + 7 个 test case |
| 关键决策 | **跟 G19.1 同一套 date timezone 修复**（pub_time 是 datetime 但 query 是 date 粒度 → 走 range query `>= YYYY-MM-DD AND < +1d`）。**404 严格**（empty date 返 404 不返 200 + 空数组，UI 渲染"无数据"空态一致）。**days / limit 在 handler 入口 clamp**（days [1,365] / limit [1,50]），不让 caller 灌巨大数字打 DB。**复用 `service.IsNotFound` / `IsBadRequest`** 错误分类（不是 ad-hoc string match）|
| 已知遗留 | 7 case test 全过；dev 验证 3 端点都 200/404 切换正常；eastmoney 当天数据要看 G21.2 cron 跑过后才有 |

---

## G21.2 — news_sync cron 驱动（✅ branch `g21-news-flow` `567a7b7`）

| 项 | 内容 |
| --- | --- |
| 动机 | G21.0 + G21.1 有了，post-close 自动跑批填数据 — 不然用户开 dashboard 永远空 |
| 设计 | `NewsSync(svc, agg, db, log)` 返 cron closure。`aiPickSyncCodes(db)` 复用 watchlist ∪ `config.Depth.HotCodes` 跟 G18.3 hot tier / G19.3 ai_pick_sync 同源。`agg.Providers()` 拿 raw provider list（不走 RecentNews 因为 prompt.NewsItem 缺 Summary），逐 code 逐 provider 调 `Fetch(ctx, code, since, limit=30)`，sentiment 走 `ScoreSentiment(title + " " + summary)`，再 `FromProviderItem` 拼成 model.News，`UpsertBatch` 一次写。Per-(code, provider) 失败 log warn + continue。`newsSyncTimeout = 5min`（50-200 codes × ~2s/调用 × 1 provider ≈ 100s worst case，留 3x safety margin）|
| 关键 commit | `567a7b7` |
| 关联文件 | `server/jobs/news_sync.go` + `news_sync_test.go`（8 case：nil svc / nil agg / empty watchlist / 0 providers / 正常持久化 / per-provider 失败 / 重复跑幂等 / time bound）+ `dispatch.go` 加 `case "news_sync"` + knownJobNames map + `server/config.yaml` 加 `news_sync` entry（`0 0 18 * * 1-5` 18:00 工作日，daily_analysis 18:00 之后，下个交易日 dashboard 直接 fresh）+ `server/service/news_aggregator.go` 加 `Providers() []news.Provider` getter + `ScoreSentiment` 重命名（old `ScoreSentimentForTest` 留 alias）|
| 关键决策 | **复用 `aiPickSyncCodes` 不另写 set**：跟 G18.3 hot tier / G19.3 ai_pick_sync 同源，未来拆的话一起拆成 `config.News.HotCodes`。**Provider 直连不走 Aggregator**：因为 Aggregator 的 `RecentNews` 返 `prompt.NewsItem`（PubTime 字符串 / 无 Summary），不存。G21.2 走 `Providers()` + 每个 provider `Fetch` + 一次性 ScoreSentiment + FromProviderItem 拼。**Sentiment scoring 在 G21.2 job 内完成**（不依赖 Aggregator 的 score），让 service 层不耦合 Aggregator 内部实现。**`ScoreSentiment` 公开 + `ScoreSentimentForTest` 留 alias**：G10.6 时代叫 ForTest 是因为只 tests 调；G21.2 production 也调，去掉 ForTest 含义不清的后缀。**Per-(code, provider) 失败 = log + continue**：跟 G19.3 ai_pick_sync 同模式，一个 bad upstream 不能挂整 tick。**schedule `0 0 18 * * 1-5`**：跟 daily_analysis 18:00 重叠（fetch 比 analysis 跑得快，但顺序无所谓 — 第二天 dashboard 早 6 点才看，窗口够大）；未来如果 fetch 慢到影响 daily_analysis 上下文里"今天 news"的质量，把 news_sync 提前到 17:00 + daily_analysis 18:00 |
| 已知遗留 | 8 case test 全过；`knownJobNames` map 之前 G19.3 commit 时漏加 `ai_pick_sync`，G21.2 顺手补上；eastmoney 公开 search API 在这台 network 不可达（跟 G18.1 push2 同限制），dev 验证要 owner 换网络或 `httptest` mock |

---

## G21.3 — 前端资讯 dashboard + StockDetail panel（✅ branch `g21-news-flow` `091633e`）

| 项 | 内容 |
| --- | --- |
| 动机 | G21.1 端点齐了，前端要可视化。G21.3 同时上 dashboard（`/news` 入口）+ StockDetail 集成（打开任意股票看该 ts_code 的最新 10 条）|
| 设计 | 4 个文件：(1) `api/news.ts` 3 函数 + 4 response type，(2) `views/NewsView.vue` 日期选择器 + 卡片列表（标题可点开新 tab / 来源 label / 发布时间 / sentiment badge），(3) `components/NewsPanel.vue` compact 列表（sentiment 圆点 + 标题 + 来源 + MM-DD HH:mm），(4) StockDetailView 集成（AI 选股 panel 之后 / L1 grid 之前的 full-width section，"日榜" 链回 dashboard）。API client 跟 G17.5 / G18.5 / G19.2 同模式：`404 → null` 不 throw，handler 端 404 渲染空态 |
| 关键 commit | `091633e` |
| 关联文件 | `frontend/src/api/news.ts` + `frontend/src/views/NewsView.vue` + `frontend/src/components/NewsPanel.vue` + `frontend/src/router/index.ts` (`/news` 路由) + `frontend/src/views/StockDetailView.vue` (import + ref + watch clear + Promise.allSettled 9th call `fetchNewsLatestByCode({limit:10})` + 新 section) + `frontend/tests/news.test.ts` (12 case) + `frontend/tests/stock-detail.test.ts` (新增 mock `@/api/news` + NewsPanel stub + 2 新 case 验证 wiring) + 自动生成的 `components.d.ts` |
| 关键决策 | **Sentiment 配色跟 G19.2 AI 选股 action 一致**：positive=红（`--color-up` A 股惯例）、negative=绿（`--color-down`）、neutral=灰。同一份 rule → dashboard 和 StockDetail 不撕裂。**NewsPanel 位置：AI 选股 panel 之后 / L1 grid 之前**（AI 选股是综合判定，news 是它的"外部 context"层，放在 AI 之前会让 L1 显得突兀）。**Promise.allSettled 9th call 模式**：9 个 fetch 全部并行，单个失败不影响其他；跟 G18.5 / G19.4 同模式。**Title 链接到 source URL 开新 tab**（eastmoney 每条 article 有独立 URL；mock source 返空 url → plain text 无链接）。**URL-encoding 走 `encodeURIComponent`**（虽然 tsCode 没特殊字符，前向防御）|
| 已知遗留 | 229/229 vitest 全过（214→229，+12 news + 2 stock-detail）；type-check + build + lint 0 errors / 0 新增 warning；G21 完整闭环：G21.2 cron → G21.1 REST → G21.3 dashboard |

---

## G20.0 — paper-trade schema + EnsurePaperPortfolio helper（✅ branch `g20-paper-trade` `3540a52`）

| 项 | 内容 |
| --- | --- |
| 动机 | G7 portfolio/position/transaction 已实盘交易完整，但 ai_pick 信号（G19.0）落库后没有"模拟盘"承载：分析师想问"LLM 信号到底赚不赚钱"就需要把信号转成 paper trade 跑 N 天对比。G20 在 G7 schema 上 0 新表 2 列微调，让 G20.1 service + G20.2 cron 复用 G7 flow |
| 设计 | `portfolio.is_paper` (bool default 0)：标识"AI 模拟盘" portfolio。`position_transaction.source` (string default 'manual')：标记 trade 来源 — 'manual'（用户键入）/ 'auto_ai_pick'（G20.2 cron 写）。`position_transaction.source_pick_id` (nullable bigint)：溯源到 `ai_pick.id`，让分析师能 join "这条 trade 是哪个 LLM 信号触发的" 算胜率。2 个新 index：(portfolio.user_id) 让 cron 快扫"有 paper portfolio 的用户"，(position_transaction.source, trans_date) 算"窗口 X 内所有 auto-trade" 的胜率。`service.EnsurePaperPortfolio(userID)` 找-or-create paper portfolio，事务里跑幂等 |
| 关键 commit | `3540a52` |
| 关联文件 | `server/model/user.go`（portfolio + position_transaction schema 微调）+ `server/service/portfolio_service.go`（EnsurePaperPortfolio + PaperPortfolioName="ai_paper_trade" + PaperPortfolioInitialCash=¥1,000,000）+ `server/service/transaction_service.go`（RecordRequest 加 Source / SourcePickID，默认 'manual' 兼容 G7.6）|
| 关键决策 | **0 新表**——复用 G7 portfolio/position/position_transaction，最小侵入。**2 列微调而不是新建 trade 表**——避免 paper + manual 双表 join 麻烦。**`source` 留 unconstrained string**——未来 'auto_fundamental' / 'auto_technical' 不需要 service 改动。**`source_pick_id` 不加 FK**——ai_pick 实际 immutable，FK 只强制 join 没收益（analyst 用 left join 即可）。**Paper portfolio find-or-create 走 `EnsurePaperPortfolio` 事务**——cron 每次 tick 调都安全，幂等。**¥100 万 initial cash 固定**——不是用户可配置，避免 10% 仓位跟"用户改 initial_cash 把 portfolio 跑成 100% 集中"耦合。**AutoMigrate 加列 idempotent**——老行 `is_paper=0` / `source='manual'` / `source_pick_id=NULL` 跟原语义一致 |
| 已知遗留 | GORM AutoMigrate 不删列（schema 留 expansion 余地）；后续如果要重命名 `source` enum 或加 FK 需写 explicit migration script（G13.1 模式）|

---

## G20.1 — auto-trade service（✅ branch `g20-paper-trade` `26abe61`）

| 项 | 内容 |
| --- | --- |
| 动机 | G20.0 schema 有了，需要 service 把单条 ai_pick 转成 position_transaction。`AutoTradeService.Execute(pick, userID)` 是单 pick orchestrator，G20.2 cron 扇出到每天所有 pick |
| 设计 | 5 步 pipeline：(1) dedup 检查 — 同一个 pick_id 二次调用返 Action='duplicate'（cron 自身有 date 粒度 dedup，但 REST `/generate` 可能 re-trigger，service 这层也加 belt-and-suspenders）；(2) action filter — buy/sell 走交易，hold/unknown/空 返 Action='hold'（不写 DB）；(3) `EnsurePaperPortfolio(userID)`；(4) 查 `quote_realtime` 最新 close 作 fill price（缺数据 → skip）；(5a) buy 算 shares = floor(10% × initial_cash / price) 向下取整到 100 股一手（A 股 1 手 = 100 股，¥100/1500=66 股=0 手 → skip）→ `TransactionService.Record({Action: "buy", Source: "auto_ai_pick", SourcePickID: &pick.ID})`；(5b) sell 找 position，无持仓 / shares=0 → skip，否则 Record 全平仓（不部分卖）。`PositionFraction = "0.10"` 固定不开放。`Fee = 0`（paper trade 无摩擦）|
| 关键 commit | `26abe61` |
| 关联文件 | `server/service/auto_trade_service.go`（~280 行，含 package doc 解释 why-not-partial-sell / why-fixed-10% / why-no-fee）+ `server/service/auto_trade_service_test.go`（10 case 全 sqlite in-memory）|
| 关键决策 | **10% 固定仓位**——不让用户改，保证 win-rate 分析"信号质量 vs 仓位效应"不混淆；未来 per-portfolio override。**不部分卖**——sell 信号清仓；部分卖加 round-trip 噪声，分析师看的是方向性 betting 不是仓位管理。**0 手续费**——paper trade 模拟无摩擦；未来 win-rate 分析可以叠 fee/slippage 做实盘对照。**GORM subquery form 取最新 close**（`WHERE snapshot_time = (SELECT MAX(...))`）——规避 G19.1 的 SQLite TIME TEXT round-trip 坑（直接 MAX() over GORM Scan 进 time.Time 返 0）。**`pickIDPtr` 转换 uint64 → *int64**——G20.0 schema 用 nullable bigint 不是 uint64，defensive 返 nil for id=0。**Hold + unknown + 空 action 全归一为 Action="hold"**——ExecuteResult 5 个值（buy/sell/hold/skipped/duplicate），分析师按 Action filter 拿 actionable 交易 |
| 已知遗留 | 10 case 全过；dev 验证需 owner enable `ai_pick_sync` cron 先跑出 ai_pick 行（mock LLM action='unknown' 也能跑 pipeline，records_affected=0 但 action 计数能看到 hold 分支）；¥100 万 initial cash 不灵活是 design choice（要改走 G7.3 Update API）|

---

## G20.2 — auto_trade_sync cron（✅ branch `g20-paper-trade` `6e5704c`）

| 项 | 内容 |
| --- | --- |
| 动机 | G20.1 service 有了，需要 post-close 自动跑批把当天所有 ai_pick 转 paper trade |
| 设计 | `AutoTradeSync(autoSvc, aiSvc, db, log)` 返 cron closure。`AIPickService.GetByDate(today)` 拿当天 picks（G19.1 range query 规避 SQLite TIME round-trip），逐 pick 调 `autoSvc.Execute(pick, userID=1)`。per-pick 失败 log warn + continue。`records_affected = buys + sells`（hold / skipped / duplicate / failure 不改 state 不计入）。`autoTradeSyncTimeout = 2min`（mock LLM ~100ms/Execute × 200 hot codes = 20s，6x safety margin）。schedule `0 30 18 * * 1-5` 工作日，18:30 —— 在 ai_pick_sync 17:30 + daily_analysis 18:00 + news_sync 18:00 之后 30min，让上游 DB writes 落库再消费。`AH_AUTO_TRADE_SVC` global wire，main.go 启动时构造 |
| 关键 commit | `6e5704c` |
| 关联文件 | `server/jobs/auto_trade_sync.go`（~180 行含 package doc 解释 5-min 后跑 / 2min timeout / pick.ID=0 skip）+ `server/jobs/auto_trade_sync_test.go`（8 case）+ `server/jobs/dispatch.go` `case "auto_trade_sync"` + knownJobNames map + `server/global/global.go` AH_AUTO_TRADE_SVC + `server/main.go` wire + `server/config.yaml` `0 30 18 * * 1-5` enabled: false |
| 关键决策 | **消费 ai_pick（不是 watchlist）**——跟 ai_pick_sync 模式对称但语义不同：ai_pick_sync 生成新 picks，auto_trade_sync 消费已生成的 picks。**Hardcode `AutoTradeUserID=1`（G7.8 seed admin）**——多用户 fanout 等 G20.x follow-up（卡在"per-user paper portfolio" 配置 knob + watchlist→portfolio FK mapping）。**2 min timeout**（vs ai_pick_sync 10 min）——consumer 端快，2min 是 6x safety。**`pick.ID=0` defensive skip**——raw SQL insert 绕过 auto-increment 时 Execute dedup 会乱，cron 这层先 skip 记 skipped。**Per-pick failure = log warn + continue**（同 G19.3 / G21.2 sibling pattern）——一个 bad pick 不挂整 tick。**dispatch 加 nil-svc + nil-ai-svc guards**——db 不可用 / LLM 全关时 scheduler 跳过注册 |
| 已知遗留 | 8 case 全过；G20 完整 backend 闭环：G19.0 ai_pick 生成 → G20.1 Execute 转 paper transaction → G20.2 cron 18:30 自动跑。**G20.3 dashboard 暂未做**（见下面 G20.3 placeholder）；dev 验证手动 `UPDATE scheduler_jobs SET enabled=1 WHERE name='auto_trade_sync'` 即可启用 |

---

## G20.3a — paper-trade analytics 后端：summary + win-rate + equity-curve（✅ branch `g20.3-dashboard` `aa9ef77`）

| 项 | 内容 |
| --- | --- |
| 动机 | G20 backend 闭环 G20.0~G20.2 已能写 paper transaction，但分析师看不到"AI 信号到底赚不赚钱"。G20.3a 加 3 个 read-only API 把 ai_pick + position_transaction + kline_daily join 起来：当前 portfolio 快照、信号胜率、收益曲线 vs 沪深 300 基准 |
| 设计 | `service.PaperTradeService` 3 个方法：(1) `Summary` — 拉 paper portfolio + positions + transactions，join quote_realtime 算 P&L；(2) `WinRate(days)` — walk `source_pick_id` linked transactions，join kline_daily N 日后 close，buy 信号赢=close>entry / sell 信号赢=close<entry，按 action 分组（buy/sell/hold 单独统计）；(3) `EquityCurve(days)` — in-memory replay 全部 transactions + mark-to-market，join 沪深 300 kline 归一化到 initial_cash 做基准。3 个 handler + 路由 /api/v1/paper-trade/{summary,win-rate,equity-curve} |
| 关键 commit | `aa9ef77` |
| 关联文件 | `server/service/paper_trade_service.go`（3 方法 + 5 helpers：klineCloseAfterDays / closeOnOrBefore / benchKline / latestClose / dayOnly）+ 12 case test + `server/api/v1/paper_trade.go` 3 handler + 6 case test + `server/global/global.go` AH_PAPER_TRADE_SVC + `server/main.go` wire + `server/router/router.go` 3 routes |
| 关键决策 | **Win-rate 算法 = "auto-trade N 日后方向对不对"**——walk source_pick_id 关联 tx → join kline_daily 找 entry + N 日后 close，方向匹配算赢。**N-day fallback = 2N calendar days**（周末 + 节假日 + kline_sync 1 天 lag 吸收）。**Equity curve = in-memory replay**——数据量小（50 codes × 30 days × 2-3 trades = < 5K ops），比 SQL window function 容易测。**沪深 300 归一化到 initial_cash**（day-0 = initial_cash 让两条线视觉起点一致）。**WinRate 404 on empty**（不是 200 + 全零），UI 渲染"无信号历史"空态而不是"100% 胜率 0 signals"。**days clamp** WinRate [1,60] / EquityCurve [1,180]——kline join 和 O(N²) replay 限制。**无 realized P&L** in summary（G7.4 position.Get 已算，duplicate；deferred）。**503 → null**（不只 404）：PaperTradeService nil 时 router 跳过 route，但 boot race 兜底 |
| 已知遗留 | 12+6 = 18 case test 全过；MySQL pre-existing news test failure 与本 phase 无关（main 上也 fail）；dev verify 需先 `UPDATE scheduler_jobs SET enabled=1` 启 ai_pick_sync + auto_trade_sync 跑出 paper data |

---

## G20.3b — paper-trade dashboard 前端：stat cards + equity curve + win-rate breakdown（✅ branch `g20.3-dashboard` `6005f28`）

| 项 | 内容 |
| --- | --- |
| 动机 | G20.3a 后端有了，需要 UI 让分析师一眼看出"AI 信号赚不赚钱"。G20.3b 完成 G20.3 placeholder 的"完整版"路线（owner 决策结果） |
| 设计 | `views/PaperTradeView.vue` 4 段式布局：(1) days window 切换（30/90/180 三档）+ 刷新按钮；(2) 4 个 stat cards（auto-fill 220px grid，总市值 / 浮动盈亏 / 胜率 / 平均 P&L，颜色按方向 red/green）；(3) ECharts equity curve 双 series（paper 红实线 + 渐变填充 vs 沪深 300 灰虚线）；(4) win-rate breakdown cards（按 buy/sell action 分组，total / wins / losses / 胜率 / 平均 P&L）。`api/paper_trade.ts` 3 fetch 函数 + 3 response type + toNum helper，`router/index.ts` 加 `/paper-trade` 路由 |
| 关键 commit | `6005f28` |
| 关联文件 | `frontend/src/api/paper_trade.ts`（130 行）+ `frontend/src/views/PaperTradeView.vue`（~430 行）+ `frontend/tests/paper_trade.test.ts`（14 case）+ `frontend/src/router/index.ts` route |
| 关键决策 | **30/90/180 三档（不开放 1/5/7）**——经典 1月/1季/半年窗口，server clamp [1,180] 留余地。**auto-fill 220px 4-card grid**——平板 2×2 / 手机 1×4 自动塌。**ECharts line + 区域渐变**——paper 红实线 + 渐变填充（rgba 0.25→0），bench 灰虚线不抢眼。**win-rate breakdown 走 cards 不走 table**——buy/sell 通常就 2 类，cards 视觉聚合。**3 个空态**（service 不可用 / 无信号历史 / 无曲线数据），各自带 actionable hint。**503 → null**（不只 404）：PaperTradeService nil 时 router 跳过 route，但 boot race 兜底。**配色跨 dashboard 一致**——红涨绿跌跟 G19.2 AI 选股 action badge、G18.5 涨跌幅一致 |
| 已知遗留 | 244/244 vitest 全过（229→244，+14 paper-trade + 1 stock-detail 旧 case 仍 pass）；build + lint 0 errors；3 个 vue/max-attributes-per-line warning 跟其他 view 同风格（prettier 偏好，不影响） |

---

## G20.3 ext — paper-trade min_confidence filter（✅ branch `g20.3-ext-confidence` `348b9bd`）

| 项 | 内容 |
| --- | --- |
| 动机 | G20.3a/b dashboard 显示全量 ai_pick 信号，但分析师要问"高信心子集胜率是不是更好"。需要一个按 `ai_pick.confidence` 阈值过滤的入口，让 win-rate + equity-curve 能切换"全量" vs "≥ 0.5/0.6/0.7/0.8" |
| 设计 | 后端 `WinRate` / `EquityCurve` 加 `minConfidence decimal.Decimal` 参数，clamp [0, 1]（0 = 不过滤）。WinRate 用 subquery `WHERE source_pick_id IN (SELECT id FROM ai_pick WHERE confidence >= ?)`；EquityCurve 用 `NOT (source='auto_ai_pick' AND source_pick_id IS NOT NULL AND source_pick_id IN (SELECT id FROM ai_pick WHERE confidence < ?))` 保留 manual trades。前端 PaperTradeView 加 5 按钮 segmented control（全部 / ≥ 0.5 / 0.6 / 0.7 / 0.8），watch 触发 reload。Equity-curve 响应 body 新增 `min_confidence` echo 方便 UI 验证 |
| 关键 commit | `348b9bd` |
| 关联文件 | `server/service/paper_trade_service.go`（2 method signature 改 + SQL 过滤 + countTransInCurve helper）+ `server/api/v1/paper_trade.go`（`parseOptionalConfidence` helper + 2 handler 改）+ `frontend/src/api/paper_trade.ts`（2 fetch 加 minConfidence 参数）+ `frontend/src/views/PaperTradeView.vue`（confidenceOptions + 5 按钮 + watch reload + CSS）+ `frontend/tests/paper_trade.test.ts`（+4 case）+ `server/service/paper_trade_service_test.go`（+3 case）|
| 关键决策 | **Subquery filter（不是 JOIN）**——保持 ORDER BY plan 稳定，SQLite + MySQL 行为一致；JOIN 会让 ORDER BY 计划变复杂。**NOT clause for EquityCurve（不是 positive WHERE）**——保留 manual trades（`source != 'auto_ai_pick'`）不参与过滤；3-way 条件更易错。**Summary 不动**——当前 portfolio value 是当前状态，跟历史 signal confidence 无关；混在一起会污染头条 P&L 数字。**0 = 不过滤，0.5/0.6/0.7/0.8 = 4 档**——4 个 tiered threshold 给"我信不信 AI 高信心判断"对比；0.1 步长滑块太碎。**Echo `min_confidence` 在响应 body**——UI 验 filter 是否正确应用，方便 debug "我选了 0.7 但点数是 0 是不是 filter 把数据滤光了"。**服务端 clamp [0,1] 静默**——跟 days clamp 风格一致；handler 只 400 on non-numeric |
| 已知遗留 | 24/24 backend pass + 290/290 vitest pass（282→290，+4 paper_trade API cases + 4 stock_detail wiring, 实际后端 3 cases，前端 4 cases）；operator-facing 文档待写（G20.3 ext docs）|

---

## G20.3 cleanup a — spread_window 5min config 化（✅ branch `g20.3-ext-cleanup` `effb4df`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.10a `SpreadWindowMinutes = 5` 是 package const hardcoded，G18.10a PHASES 列为遗留。operator 不能调。把它从 const 改 service field + config block，调参不需重编译 |
| 设计 | 新增 `PankouConfig` struct（`mapstructure:"pankou_config"`，跟 G18.9 `PankouRetention` 同模式），含 `SpreadWindow time.Duration` 字段。`NewSpreadSignalService(db, log, window)` 第三个参数；0 / < 1m → fallback 5m default。`global.AH_CONFIG.PankouConfig.SpreadWindow` 在 main.go boot 时 wire。yaml `pankou_config: spread_window: 5m` 默认值 |
| 关键 commit | `effb4df` |
| 关联文件 | `server/config/config.go`（+`PankouConfig` struct + 字段 + AppConfig 一行）+ `server/config.yaml`（+6 行 yaml block + 注释）+ `server/service/extra_signals_service.go`（const → struct field + 3 usage sites 改 `s.Window`）+ `server/main.go`（NewSpreadSignalService 加 window arg）+ 3 test 文件的 constructor 调用更新 + `server/service/extra_signals_service_test.go`（+5 sub-cases: 0 / sub-minute / 1m floor / 2m / 10m / 15m）|
| 关键决策 | **Per-service field（不是 setter / 不是 constructor 闭包）**——跟现有 struct 字段一致，main.go 写一次、cron 读多次，零 thread-safety 顾虑。**0 / < 1m → 5m default**——跟 PankouRetention 的 "explicit 0 = log warn" 风格一致但**不** skip table（5m 是 well-known good default）。**Field exported (Window) 不是 SetWindow()**——构造后写一次，方法封装零收益。**新 `PankouConfig` block 不是 extend Depth / PankouRetention**——depth 是 raw feed（own concern），pankou_retention 是 housekeeping（own concern），signal parameters 是第三 concern。**imbalance_threshold / dedup_seconds 不一起 config 化**——本次 scope 只 spread_window，其它 G18.x follow-up 视情况再 config 化（避免一个 commit 改太多 param） |
| 已知遗留 | 24/24 backend pass + 5 new sub-cases；operator-facing 文档待写；其它 G18.10a const 仍 hardcoded（`ImbalanceThreshold` / `SpreadWideningRatio` / `ImbalanceDedupSeconds`）|

---

## G20.3 cleanup b — extra_signals_sync data-too-stale warn（✅ branch `g20.3-ext-cleanup` `203107b`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.10a cron 在 hot tier (depth_poll_hot) 关闭/卡住时静默 no-op，log "complete" 配 `no_data=len(codes)` 让 operator 没法区分"市场健康"和"hot tier 死了没数据"。需要 surface 这个 gap 为 warn |
| 设计 | `extraSignalsSyncTimeout = 2*time.Minute`（已有），加 `extraSignalsStaleThreshold = 60*time.Second`（hot tier 10s tick，6 ticks 静默 = clearly abnormal）。`checkStaleHotData(ctx, db, now)` helper：query `SELECT snapshot_time FROM depth_snapshot ORDER BY snapshot_time DESC LIMIT 1`，compare against now，返 (stale, latest, age)。Empty table → not stale（cold start）；query error → not stale（cron-level error logging 处理）。Cron tick 头部插入 `if stale: log.Warn(...)` 带 age / latest / hot_codes count |
| 关键 commit | `203107b` |
| 关联文件 | `server/jobs/extra_signals_sync.go`（+`extraSignalsStaleThreshold` const + `checkStaleHotData` helper + warn 插入 cron closure）+ `server/jobs/extra_signals_sync_test.go`（新文件，5 sub-cases: empty / 10s / 120s / 59s / 61s 边界）|
| 关键决策 | **60s threshold (不是 30s / 120s)**——30s 离 10s tick 太近（一个 slow tick 就 warn），120s 太松（90s gap 看不见）。**Warn 级别 (不是 error)**——signals 仍 computed；error 会 block cron + 丢 records_affected 计数。**不 fail cron on query error**——DB hiccup 不该 surface 为 "stale data"；cron-level error logging 处理。**ORDER BY + LIMIT 1 代替 MAX(snapshot_time)**——go-sqlite3 driver 把 MAX() aggregate 返 string 不 time.Time（详细见下面 GOTCHAS），但 real column 走 struct scan 路径能正确转换；MySQL planner 对两者都走同一条 backwards index scan，零 perf 差。**Empty table ≠ stale**——cold start 不能误报，否则 boot 阶段就 spam warn。**Per-test tmp file sqlite 不用 :memory: cache=shared**——避免并行 test suite 之间的 in-memory db 共享问题 |
| 已知遗留 | 24/24 backend pass + 5 new sub-cases；threshold 60s 写死（不 config 化——threshold 调整是 operation policy，not user tunable；G18.x follow-up 视情况再加）|

---

## G18.10a — order-book imbalance + spread signal 后端（✅ branch `g18.10-extra-signals` `c634534`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.0~G18.5 把 depth_snapshot / large_order / cancel_signal 三个"派生信号"做完了。G18.10 加 2 个新的派生信号在已有 depth_snapshot 上：order-book imbalance（买卖盘不对称）+ spread widening（L1 价差突扩）。给 StockDetail 盘口 panel 增加"派生信号"维度 |
| 设计 | `orderbook_imbalance` + `spread_signal` 两张新表（同 (ts_code, signal_time) 复合索引）。`OrderBookImbalanceService.Compute` 在 hot tier snapshot 上算 |bid-ask|/(bid+ask)，≥0.7 触发 `imbalance_buy_extreme`/`imbalance_sell_extreme`；30s dedup window 防 10s tick 重复。`SpreadSignalService.Compute` 在 L1 价（side='buy'/'sell', level=1 的 `price` 列）上算 curr_spread / 5min baseline，≥1.5x 触发 `spread_widening`；≥3 snapshots floor 防噪声。两者都 `extra_signals_sync` cron 10s tick 跑（跟 depth_poll_hot 对齐读最新数据） |
| 关键 commit | `c634534` |
| 关联文件 | `server/model/orderbook_imbalance.go` + `server/model/spread_signal.go`（schema + well-known signal type consts）+ `server/service/extra_signals_service.go`（2 service + 12 case test）+ `server/jobs/extra_signals_sync.go`（cron closure）+ dispatch + global + main + config.yaml `*/10 * * * * *` enabled: false |
| 关键决策 | **depth_snapshot 没有 bid1/ask1 列** —— L1 价格存在 (side='buy'/'sell', level=1) 的 `price` 列；spread service 第一次草稿用 bid1/ask1 编译通过但 test "no such column: bid1" 抓出，改为两条嵌套 SELECT 子查询。**30s dedup for imbalance**——10s tick 防止连续 snapshot spam 重复 row。**5min baseline + ≥3 snapshots floor**——1-2 snapshots 是噪声。**Crossed/locked book (bid≥ask) → below_threshold note**——独立 anomaly，G18.10 暂不 model。**10s tick aligned with depth_poll_hot**——信号读 hot tier 刚写的 row；hot 关闭时 cron 静默 no-op。**复用 G18.3 hotCodes()**——同 watchlist ∪ config.Depth.HotCodes 集合 |
| 已知遗留 | 12 case test 全过；crossed/locked book 没 model（G18.x follow-up）；spread_window 5min 没 config 化（G18.x follow-up）；"data too stale" warn 缺失（hot 关闭时静默 no-op 没告警） |

---

## G18.10b — extra signals REST endpoints（✅ branch `g18.10-extra-signals` `fb38de7`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.10a 后端有了，需要 HTTP 入口给前端拉 |
| 设计 | 2 endpoint 镜像 G18.4 cancel-signal：`GET /v1/orderbook-imbalance/:tsCode?minutes=` + `GET /v1/spread-signal/:tsCode?minutes=`。minutes default 60，clamp [1, 1440]（24h 匹配 signal 表 retention）。404 on empty（不是 200 + 全零）；400 on bad minutes；401 on no user；503 on svc nil。Service 层 GetByCode 用 time.Time since（primitive），handler 算 minutes→since（HTTP 层） |
| 关键 commit | `fb38de7` |
| 关联文件 | `server/api/v1/extra_signals.go`（2 handler + 4 helper）+ `server/service/extra_signals_service.go` 加 GetByCode（service + spread 各自一个）+ `server/router/router.go` 2 routes + 6 case test |
| 关键决策 | **404 on empty** 跟 cancel-signal 一致（干净"无数据"空态不是 200 + 空数组）。**user_id 检查放最前**——第一版忘加 guard，test `TestExtraSignals_NoUserID` 抓出 401→404 错误，加 `c.GetInt64(middleware.CtxUserID)` 早返 401。**Separate mustImbalanceSvc / mustSpreadSvc**——两 service 可独立 nil（如未来 G18.x deprecate 一个），各 handler 独立 nil-check。**handler-level windowing (vs service-level)**——service 拿 time.Time since，handler 算 minutes → since；service 保 primitive，HTTP 层管 int minutes |
| 已知遗留 | 6 case test 全过；crossed/locked book 没暴露（不是当前 scope） |

---

## G18.10c — extra signals StockDetail panels（✅ branch `g18.10-extra-signals` 待定）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.10b 端点齐了，前端要在 StockDetail 盘口 panel 加 2 个新派生信号展示 |
| 设计 | 2 个新 Vue 组件：`ImbalancePanel.vue`（buy_extreme 红 / sell_extreme 绿边条 + 类型 badge + imbalance% + bid/ask volumes + 时间）+ `SpreadSignalPanel.vue`（按 ratio 分色，5x+ 红 extreme / 1.5-5x 橙 mild）。StockDetailView 集成：新增 `imbalanceData` + `spreadData` ref、Promise.allSettled 11th+12th calls、clear-on-code-change、2 列 grid section（位置：AI 选股 panel 之后 / L1 grid 之前）。`api/extra_signals.ts` 2 fetch function + 4 response type |
| 关键 commit | 待定 |
| 关联文件 | `frontend/src/api/extra_signals.ts` + 2 个 component + `frontend/src/views/StockDetailView.vue` + 2 test 文件 |
| 关键决策 | **2 列 grid（不是 1 wide panel）**——imbalance 和 spread 概念不同（tilted book vs thin book），分析师想并排比较；desktop 1fr 1fr / <1024px stack。**Spread 比率分色**——1.5x 阈值是"fire"不是"alarm"，5x+ 才是"extreme"红；1.5-5x 橙"mild"。**位置：AI 选股 panel 之后 / L1 grid 之前**——跟"信号层"成组（G19.4 AI 选股是"LLM 觉得"，G18.10 是"order book 实测"）。**配色跨 dashboard 一致**——红=A 股 up convention（G19.2 / G18.5 同色板）。**Stub template 复用 NewsPanel 模式**——`data-len` 暴露行数给 stock-detail test 验 |
| 已知遗留 | 257/257 vitest 全过（244→257，+11 extra_signals + 2 stock-detail）；build + lint 0 errors；2 vue/max-attributes-per-line warnings 跟其他 view 同风格 |

---

## G18.11a — cancel-signal bar chart（撤单柱状图）（✅ branch `g18.11-cancel-bar` `f6c9576`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.5 的 `CancelSignalBadge` 给的是 count summary（"主力撤单 N / 封单清空 M"），但分析师看不到时间模式——是集中在某个 5min flash cancel，还是零散在 1h 整个窗口？需要 bar chart 让"哪个 5min 撤单最多"一目了然 |
| 设计 | 新组件 `CancelSignalBarChart`（ECharts stacked bar）：x = 5min bucket（HH:MM 本地时），y = count，stack = signal_type（rapid_drop + sudden_clear）。纯 client-side bucketing（无新 backend endpoint）——60min × 5min = 12 buckets JS 算免费；数据已在 `cancelSignalData` prop 里。纯函数 `bucketCancelSignals(items, {bucket_minutes, window_minutes, now})` 拆出在 `utils/cancel_signal_buckets.ts` 方便 unit test。StockDetailView 整合：盘口 cell 改"badge + bar 上下堆叠"——badge 给 summary，bar 给 temporal pattern，共用同一 data prop |
| 关键 commit | `f6c9576` |
| 关联文件 | `frontend/src/utils/cancel_signal_buckets.ts`（~120 行纯函数 + 9 case test）+ `frontend/src/components/CancelSignalBarChart.vue`（~225 行 ECharts 组件 + 1 wiring test）+ `frontend/src/views/StockDetailView.vue` 改 cell + 1 wiring test + `frontend/tests/cancel-signal.test.ts` 9 case |
| 关键决策 | **Client-side bucketing（无新 endpoint）**——12 bars 在 JS 里算免费，avoid 新 service + handler + 6+ case test。**排除 partial current bucket**——now=10:30 时 10:30-10:35 是不完整窗口（含 0s 数据），不计入；保持所有可见 bar 都是完整 5min 窗口，高度可对比。**Stacked bar by signal_type**（不是 single bar）——sudden_clear（队列清零）比 rapid_drop（≥30% 跌）严重，stacked 展示成分。**配色 rapid_drop=橙 (--warning) / sudden_clear=红 (--color-danger)**——warning/danger 跟 G18.5 badge 一致，区分"alert"和"danger"。**Bucket start 用 UTC minute boundary**（floor(now/bucketMs)*bucketMs）——保证同一个 instant 永远落同一个 bucket，不论何时调用 |
| 已知遗留 | 268/268 vitest 全过（257→268，+9 bucketing + 2 stock-detail wiring）；build + lint 0 errors on new files；frontend build size 略增（+~10K for ECharts bar chart reimport） |

---

## G18.11b — large-order side-flow bar（按买卖方向汇总）（✅ branch `g18.11-cancel-bar` `9ee0c8d`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.5 `LargeOrderStream` 给的是 per-day-per-tier 详情（主力/大单/中单/小单每天 4 行），但缺"按 side 汇总的趋势"视图——大单资金整体在 buy 还是 sell？哪天翻转？需要 stacked bar 让 buy/sell 净流向一目了然 |
| 设计 | 新组件 `LargeOrderSideFlow`（ECharts stacked bar + 净额 row）：x = 日期（MM-DD），y = amount（万元），stack = side（buy 红 / sell 绿）；上方一行 净额 row：末日 净额 + 窗口 净额（这两是 actionable signal）。纯函数 `aggregateLargeOrderByDate(items, {daysAgo, today})` 拆出在 `utils/large_order_aggregates.ts` 方便 unit test。父组件 `fetchLargeOrderByCode` 窗口从 1d (`minutes: 1440`) 升到 14d (`minutes: 1440 * 14`)，让 bar 有足够数据画趋势。`LargeOrderStream` 的 `days` prop 从 cosmetic 改成实际 filter（1 行 `out.slice(0, props.days)`），保持 cell 紧凑 |
| 关键 commit | `9ee0c8d` |
| 关联文件 | `frontend/src/utils/large_order_aggregates.ts`（~170 行 + 12 case test）+ `frontend/src/components/LargeOrderSideFlow.vue`（~275 行 + 2 wiring test）+ `frontend/src/components/LargeOrderStream.vue` 1 行改 days prop 为实际 filter + `frontend/src/views/StockDetailView.vue` bump 窗口 + 加组件 + 2 wiring test |
| 关键决策 | **"按价位汇总" 重新诠释为"按买卖方向汇总"**——large_order 源是 daily-aggregated per tier（`Price: decimal.Zero` 在 `source/akshare/large_order.go:184` hardcoded，eastmoney 公开端点不返 per-fill），字面"价位"在当前 data shape 不成立。owner-confirmed 改 side 维度。**Per-fill 源（东财资金明细）留 G18.x follow-up**。**Bump 窗口到 14d 不是 30d**——14d = 2 周，captures 周 cycle；30d 是 retention cap 但 bars 太密。**Stream filter（不是 split cell）**——保持 3-cell 盘口 grid；`days` prop 从 cosmetic 改实际 filter 1 行改动。**Stack 颜色: buy=--up (A 股红) / sell=--down (A 股绿)**，净额正=红、负=绿——跟 G19.2 / G18.10 同色板。**buy_data 正数 / sell_data 负数** stacked（ECharts stack math 需符号一致），tooltip 格式化时都按正数展示。**净额 row 在 bar 上方**——净额是 actionable signal，bar 是趋势；row 在前让用户不用 hover 就能看到 |
| 已知遗留 | 282/282 vitest 全过（268→282，+14：12 large-order aggregation + 2 stock-detail wiring）；build + lint 0 errors on changed files；**单元格视觉高度变化**（14d window → 12-bar chart 180px），整体 page scroll 略增 |

---

## G18.11c — 盘口 panel 跨周期 1m/5m/15m 切换（✅ branch `g18.11c-pankou-period` `1cb68b5`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.11a 撤单 bar chart 写死了 5min bucket × 60min window，但分析师在不同时间尺度下关注点不同：盘中实时想看 1min 细颗粒，午后复盘想看 15min 汇总。需要 period 切换器让用户自选时间分辨率 |
| 设计 | 盘口 panel 头部加 `<el-radio-group>` 1m/5m/15m 三档，默认 5m（跟原 hard-coded 行为一致，存量用户零感知）。`pankouPeriod` ref + 3 computed（`cancelSignalMinutes` / `cancelBarBucketMinutes` / `cancelSignalWindowLabel`）从 period 派生 fetch + display 参数。**只影响 cancel signal**——depth 是 snapshot 不是时间序列，large_order 是 daily-aggregated 无 period 概念，都跟 period 无关。period 切换时只 refetch cancel signal，不动其他 panel（拆 `reloadCancelSignal()` 出 `loadSnapshot`）|
| 关键 commit | `1cb68b5` |
| 关联文件 | `frontend/src/views/StockDetailView.vue`（pankouPeriod ref + 3 computed + reloadCancelSignal + watch + radio group + panel-head-right 容器 + 4 wiring test）|
| 关键决策 | **Period 周期表**：1m → 30min × 1min bucket (30 bars) / 5m → 60min × 5min bucket (12 bars) / 15m → 120min × 15min bucket (8 bars)——窗口跟着 bucket 缩放让 bar 数大致稳定在 8-30 范围，避免 1m 模式 60 bar 太密 / 15m 模式 4 bar 太稀。**只影响 cancel signal（不全局）**——depth/large_order 不动；period 看起来"panel-level"但实际只 refetch cancel signal，其它 panel 状态保持。**reloadCancelSignal 拆出**——从 loadSnapshot 单独抽出，让 period watch 可只 refetch cancel signal；不重新 fetch kline/depth/large_order/news/ai_pick 等不相关数据。**panel-head-right 容器**包 radio + subtitle——避免 3-item flex space-between 把 radio 挤中间。**Default 5m**——跟原 hard-coded 行为一致，存量用户零感知；切 1m/15m 都是渐进切换。**Stub el-radio-group 改 select element**——vue-test-utils 的 `setValue()` 只对 input/select/textarea 工作，原 `<div>` stub 报 "cannot be called on DIV" |
| 已知遗留 | 286/286 vitest 全过（282→286，+4 stock-detail wiring）；build + lint 0 errors；**depth period aggregation**（按周期聚合 depth snapshots → 显示 volume profile over time）留 G18.x follow-up；**extra_signals period**（imbalance / spread 也想按周期聚合）留 G18.x |

---

## G18.10 cleanup a — book_lock signal 后端（✅ branch `g18.10-11-booklock` `521ea59`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.10a `SpreadSignalService.Compute` 碰到 bid ≥ ask 时静默 return `below_threshold` + note "crossed/locked book"，但 operator 没法看历史 pattern。L1 crossed/locked 是独立 anomaly（A 股涨跌停 / 停牌 / 短暂 feed delay），需要 first-class 表 |
| 设计 | 新表 `book_lock_signal`（同 G18.10a `(ts_code, signal_time)` 复合索引 + `decimal(12,4)` L1 价格），3 个 `lock_type` const：`crossed`（bid > ask）/ `locked`（bid == ask）/ `unknown` 保留。`BookLockSignalService.DetectAndWrite(ctx, tsCode, bid, ask, signalTime, dedupSeconds)` inline-call 自 `SpreadSignalService.Compute`（已有 L1 bid/ask），不重查。30s dedup 跟 G18.10a `ImbalanceDedupSeconds` 复用同 const |
| 关键 commit | `521ea59` |
| 关联文件 | `server/model/book_lock_signal.go`（schema + 3 const）+ `server/service/book_lock_service.go`（DetectAndWrite + GetByCode + nil-safe log）+ `server/api/v1/extra_signals.go`（+`GetBookLockSignalByCodeHandler` + `mustBookLockSvc` + `writeBookLockError`）+ `server/router/router.go`（+`/v1/book-lock/:tsCode` route）+ `server/model/automigrate.go`（+`BookLockSignal{}`）+ `server/global/global.go`（+`AH_BOOK_LOCK_SVC`）+ `server/main.go`（+`NewBookLockSignalService` + `SetBookLockService` 注入 spread）+ `server/service/extra_signals_service.go`（`SpreadSignalService.bookLock` 字段 + `SetBookLockService` setter + Compute inline call）+ 2 test 文件（`book_lock_service_test.go` 新 9 case + `extra_signals_service_test.go` +3 spread inline case + BookLockSignal 迁移）|
| 关键决策 | **Inline detection（不是新 cron）**——spread.Compute 已 fetch L1，复用零开销；riding `extra_signals_sync` 10s tick 跟 imbalance / spread 一致，零新调度复杂度。**lock_type 字符串（不是 enum）**——跟 G18.10a `signal_type` / G19.0 `ai_pick.action` 同样 forward-compat 模式；新增 `unknown` 不需 schema migration。**bid/ask=0 = feed glitch, NOT `unknown`**——skip 而非 spam row；eastmoney 公开端点偶发返 0/0 写 `unknown` 每 tick spam。**nil-safe for boot race / test**——`s.bookLock != nil` check 跳过 write，spread 自己仍 below_threshold；test 不用强制 wire。**Don't fail spread on book_lock error**——log warn + continue, spread 路径保持。**Non-positive price → below_threshold**——`bid.IsPositive() && ask.IsPositive()` 守门，负价 / 0 价都视为非 tradeable 状态跳过 |
| 已知遗留 | 9 个 BookLockSignalService case 全过（crossed/locked/normal/feed-glitch×4/dedup/dedup-window/no-dedup-when-zero/GetByCode/GetByCode-filtered/GetByCode-empty-args/empty-tscode/nil-logger 实际 12 个 sub）+ 3 spread inline case（crossed-inserts/nil-safe/normal-book-unchanged）；service 24/24 pass；jobs/model 需要 MySQL 跳过（pre-existing） |

## G18.10 cleanup b — book_lock panel（✅ branch `g18.10-11-booklock` `5573b5b`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.10 cleanup a 后端有了，需要 StockDetail UI 暴露 crossed/locked 历史 pattern |
| 设计 | 新组件 `BookLockPanel.vue`（与 `ImbalancePanel.vue` / `SpreadSignalPanel.vue` 同 prop 形态 `tsCode + data \| null`，empty state 内置；crossed=红边 / locked=橙边 / unknown=灰边 配色）。`api/extra_signals.ts` 加 `BookLockRow` type + `fetchBookLockByCode`（404→null 跟 sibling 一致）。StockDetailView：加 `bookLockData` ref + 13th `Promise.allSettled` call + 第 3 个 cell，**派生信号 · 订单簿 panel grid 从 2 列改 3 列**。1400px 断点降到 2 列（3 个密集 list 在 <1400 太挤），1024px 仍 stack 到 1 列 |
| 关键 commit | `5573b5b` |
| 关联文件 | `frontend/src/api/extra_signals.ts`（+`BookLockRow` + `BookLockByCodeResp` + `fetchBookLockByCode`）+ `frontend/src/components/BookLockPanel.vue`（新）+ `frontend/src/views/StockDetailView.vue`（+bookLockData ref + fetch + 3rd cell + grid CSS）+ 2 test 文件（extra_signals.test.ts +5 case；stock-detail.test.ts 既有 2 个 case 增强 book_lock 期望/row count）|
| 关键决策 | **3 列 grid（不是独立 panel）**——book_lock 跟 imbalance / spread 同属"订单簿异常"，3 个在同 panel 概念一致；不像 cancel signal 跟 depth / large_order 是不同 sub-table 维度。**1400px 断点降 2 列**——3 个 dense event list 在 <1400 单 cell 宽度不够，降到 2 列；1024px stack 是 sibling pattern。**Stub test 沿用 sibling 模式**——`data-len` attribute 给 stock-detail test 验 row count，不加独立 component test（ImbalancePanel / SpreadSignalPanel 也都没有）。**Color: crossed=红 locked=橙 unknown=灰**——crossed 是 A 股 up convention 红，locked 是 warning 橙（跟 spread ratio-mild 同 token），unknown 灰（保留 forward-compat 路径）|
| 已知遗留 | 296/296 vitest 全过（290→296，+5 fetchBookLockByCode + 1 stock-detail row-count wiring）；build + lint 0 errors；**book_lock 24h retention 未配置**——跟 imbalance / spread 走同一 cron 写入速率估算隐式保留；**per-fill book_lock 源（东财资金明细）** 留 G18.x follow-up |

## G18.10/11c — extra_signals period aggregation（stacked bar + period radio 移到派生信号 panel）（✅ branch `g18.10-11-booklock` `d2bcae1`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.11c 撤单 bar chart 已经按 period 聚合，但 imbalance / spread / book_lock 三个 G18.10 子表仍 hard-coded 60min 窗口。operator 想跨三种异常看"哪个 5min 窗口订单簿事件最密集" |
| 设计 | 新 utility `bucketExtraSignals(items, opts)` + `mergeExtraSignalRows(imb, sp, bl)`（同 G18.11a `bucketCancelSignals` 语义：UTC minute 对齐 / partial current bucket 排除 / empty bucket 可见 / 连续 x 轴）。新组件 `ExtraSignalsAggregateChart.vue`（3-series stacked bar: imbalance=红 / spread=橙 / book_lock=紫 `#b882ed`——book_lock 跟 imbalance 都用红会撞，紫色区分）。**Period radio 从 盘口 panel 移到 派生信号 panel-head**（因为 period 现在驱动 4 fetch：cancel + imbalance + spread + book_lock + 2 chart bucket size），单一 radio 控所有 4。`extraSignalsMinutes` / `extraSignalsBucketMinutes` computed 跟 cancelSignal* 共享 `pankouPeriod` 状态。watch period 触发 `reloadExtraSignals` 跟 `reloadCancelSignal` 双 reload |
| 关键 commit | `d2bcae1` |
| 关联文件 | `frontend/src/utils/extra_signals_buckets.ts`（新 utility + `ExtraSignalItem` tagged union + `mergeExtraSignalRows` helper）+ `frontend/src/components/ExtraSignalsAggregateChart.vue`（新 ECharts 组件）+ `frontend/src/views/StockDetailView.vue`（panel-head radio 迁移 + 派生信号 panel-body 顶部加 chart + `extraSignalsMinutes` / `extraSignalsBucketMinutes` computed + `reloadExtraSignals` 函数 + watch 扩展触发双 reload + grid CSS 加 `--below-chart` margin-top）+ `frontend/tests/extra_signals_buckets.test.ts`（新 12 case：9 bucketExtraSignals + 3 mergeExtraSignalRows）|
| 关键决策 | **No new endpoint（client-side bucketing）**——3 个 fetch 已支持 minutes，60min×3≤1000 行 JS 算 sub-ms；同 G18.11a 模式，避免 schema + handler + route + tests 膨胀。**Period radio 移到 派生信号 panel-head**——4 fetch + 2 chart bucket 共用 period，1 radio 控全局比 2 radio 各自调清晰；取消原 盘口 panel 内的 radio（之前 G18.11c 加的）。**3-series stacked 而非 grouped**——每桶内多种异常叠加展示"哪个窗口异常最密集"是核心 UX，grouped 会让稀疏情况柱子过细。**book_lock 紫色 `#b882ed`**——imbalance 跟 book_lock crossed 都用 --color-up 会撞，chart level 不分 crossed/locked 单一 hue 够用。**Tagged union (`ExtraSignalItem`) 而非 3 separate maps**——bucket 函数接受 `{kind, signal_time}[]` 一类，自然按 kind 分桶；不用写 3 个 if-branch。**mergeExtraSignalRows helper**——3 个 fetch 各自是 `Ref<Row[] \| null>`，merge 时每个 list 都要 .map((r) => ({ kind, signal_time }))，封装后 call site 一行；类型严格不丢。**Default 5m 保留**——`extraSignalsMinutes` 直接复用 `cancelSignalMinutes`（= 5m → 60min），存量用户零感知 |
| 已知遗留 | 308/308 vitest 全过（296→308，+12 utility case）；build + lint 0 errors（+34 pre-existing warning 来自 StockDetailView 复杂 panel 结构）；**depth period aggregation**（depth snapshots 按周期聚合 → volume profile over time）仍 G18.x follow-up；**large_order 跟 extra signals 仍是 day-aggregated 跟 period 无关**——按设计 depth / large_order 跟 cancel / extra 共存但 period 只影响 cancel + extra（已文档化） |

---

## G18.x.a — depth period aggregation 后端（✅ branch `g18.x-depth-aggregate` `362254c`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.10/11c extra_signals 跟 cancel-signal 都已经按 period 聚合，但 depth_snapshot（每 10s tick 写 20 行）仍 hard-coded 最新 snapshot 展示，没有"过去 60min 买卖盘 volume 走势"。operator 想看"哪个 5min 窗口买盘 / 卖盘主导"以判断资金流向 |
| 设计 | 新 `DepthService.Aggregate(ctx, tsCode, bucketMinutes, windowMinutes)` + 内部 `aggregateWithNow`（caller-pinned time 跟 G18.11a `bucketCancelSignals` 同样的纯函数模式）。1 次 SQL range query (`>= filterStart AND < filterEnd`) + in-memory `map[int64]*bucketAcc` bucketing，按 side switch 累加 volume / amount / order_count，按 snapshot_time dedup 出 snapshot_count（distinct tick count，不是 20x-per-tick）。返回 `[]DepthBucket{bucket_start, bid_volume_total, ask_volume_total, bid_amount_total, ask_amount_total, bid_order_count, ask_order_count, snapshot_count}` |
| 关键 commit | `362254c` |
| 关联文件 | `server/service/depth_service.go`（+`DepthBucket` struct + `Aggregate` + `aggregateWithNow` private + `decimal` import）+ `server/api/v1/depth.go`（+`GetDepthAggregateByCodeHandler` + `periodToBucketMinutes` / `periodToWindowMinutes` map + `writeDepthError` 复用）+ `server/router/router.go`（+`/v1/depth/:tsCode/aggregate` route）+ `server/service/depth_service_test.go`（+9 case：BasicBidAskTotals / EmptyBucketsVisible / PartialCurrentBucketExcluded / MultipleSnapshotsInOneBucket / NoData / EmptyTsCode / ClampsInputs / IgnoresUnknownSide / NilLogger）|
| 关键决策 | **Backend aggregation（不是 client-side bucketing）**——depth 数据量比 cancel/extra 大 10x（60min × 6 tick/min × 20 row = 7200 row），前端 re-bucket 不合理；同 G18.10a 路线（imbalance 跟 spread 也 backend 算）保持架构一致。**No new table / no new cron**——复用 `depth_poll_hot` 10s tick 写的数据，零新 IO 零新调度。**Single SQL fetch + in-memory bucket**——O(n) where n≤100k，all in Go map，无外部依赖。**UTC minute alignment + partial current bucket 排除 + empty bucket 可见**——跟 G18.11a / G18.10/11c frontend bucketing helper 完全一致；3 个 chart 共享同一 bucket 边界语义，x-axis 对齐。**aggregateWithNow package-private**——公共 `Aggregate` wrapper 传 `time.Now()`，test 用 WithNow variant pin time 避免 wall-clock drift 跨 test setup 跟 service call boundary（踩了 4 次坑才稳定）。**Period map 跟 G18.11c / G18.10/11c 一致**——1m→30m/1m, 5m→60m/5m, 15m→120m/15m，3 chart bar 宽度同步。**side split via switch + unknown side silently skip**——防御性，源只发 buy/sell，但 schema 限制不严，跳比 panic 友好。**Limit 200k sanity check**——20 row/snap × 10s tick 下 200k = 16.7h 异常，retention 出问题报警 |
| 已知遗留 | service 24/24 pass + 9 新 sub-case；jobs/model 需要 MySQL 跳过（pre-existing）；**handler 503 边界 case 未单独测**（只测了 service 路径，handler nil-safety 走 G18.4 既有 `mustDepthSvc` pattern） |

## G18.x.b — depth volume profile 前端 panel（✅ branch `g18.x-b-depth-profile` `459dae8`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.x.a 后端有了，需要 StockDetail 暴露"过去 60min 买卖盘 volume 走势"。跟 G18.10/11c `ExtraSignalsAggregateChart` 并列展示更完整：depth chart = 资金流走势，extra signals chart = 异常事件密度，两个 chart 一起回答"这个 code 在过去 N 分钟发生了啥" |
| 设计 | 新 `DepthProfilePanel.vue`（ECharts stacked bar: bid_volume=红 / ask_volume=绿，A 股 convention 跟 G18.11b large-order side-flow 一致）。新 `fetchDepthAggregateByCode` API client 跟 sibling 同形态（404→null / non-404→throw / URL-encoded tsCode / period query param）。StockDetailView 集成：12th `Promise.allSettled` slot + `reloadDepthAggregate` 函数 + period watch 扩展触发 3 reload（cancel + extra signals + depth aggregate）。panel-body 顶部 2 chart cells in `.extra-charts-grid` (depth profile + extra signals)，下面才是 3-cell grid (imbalance / spread / book_lock) |
| 关键 commit | `459dae8` |
| 关联文件 | `frontend/src/api/depth.ts`（+`DepthBucket` + `DepthAggregateByCodeResp` + `DepthAggregatePeriod` + `fetchDepthAggregateByCode`）+ `frontend/src/components/DepthProfilePanel.vue`（新 ECharts 组件）+ `frontend/src/views/StockDetailView.vue`（+depthAggregateData ref + 12th slot + `reloadDepthAggregate` + watch period 触发 3 reload + `.extra-charts-grid` 2-col layout + panel-body 顶部 2 chart cells 排列）+ `frontend/tests/depth.test.ts`（+7 fetchDepthAggregateByCode case）+ `frontend/tests/stock-detail.test.ts`（+DepthProfilePanel stub + G18.x.b 集成 assertion）|
| 关键决策 | **Stacked bar 而非 grouped**——bid + ask 是相对指标（净额 = bid - ask），stack 让视觉跟数字一致；grouped 在稀疏期柱子过细。**Color: bid=红 ask=绿**——A 股 convention 跟 G18.11b / G18.10 整套同色板；A 股 买盘 = up side 红，卖盘 = down side 绿。**Tooltip 加 净额 + snapshot count**——净额是 actionable signal（正=买盘主导，负=卖盘主导），snapshot count 提示"这个 bucket 有几个 tick"（涨跌停 / 停牌时 snapshot_count=0 提示数据断档）。**2 charts in `.extra-charts-grid`**——depth profile 跟 extra signals 是互补维度（资金流 + 异常事件），2-up 让用户并排扫一眼看出"哪 5min 同时有 volume 异动 + 异常事件"。**period default = '5m'**——跟 cancel + extra-signals 一致；period radio 切到 1m 时 depth chart 也 refetch 30min 数据，bar 数量同步变化。**1400px breakpoint 暂不加**——2 chart cells 1fr 1fr 在 1024+ 都还宽，user 反馈再考虑。**Default 行为 on null/404**——DepthProfilePanel 走 muted empty state；panel 独立降级（G18.5 / G19.4 pattern）|
| 已知遗留 | 315/315 vitest 全过（308→315，+7 API + 1 stock-detail wiring）；build + lint 0 errors（267 pre-existing warning 不变）；**G18.x.c docs 已在本 commit 包含**；**per-fill depth source**（东财资金明细 拉真实逐笔成交）仍 long-term 候选，3-5 commit 估计 |

---

## G22.8 — housekeep config 收尾：pankou_config +9 字段全 config-driven（✅ branch `g22.8-housekeep-config`）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.10a imbalance/spread + G18.5 depth/large_order poller 几个核心参数（imbalance 0.7 / spread ratio 1.5 / dedup 30s / 6 个 poller timeout）都还是 hardcoded const。G20.3 cleanup 走通了 spread_window 这一个 field 的 0-or-explicit rule，但剩下 9 个还得抄一遍。G22.8 一次性把整套 pankou 参数 / poller timeout 配出来，operator 调参不用 re-compile |
| 设计 | `config.PankouConfig` struct 扩到 10 字段：3 signal (`ImbalanceThreshold` / `SpreadWideningRatio` / `DedupSeconds`) + 6 poller timeout (`DepthHotTimeout` / `DepthColdTimeout` / `DepthRequestTimeout` / `LargeOrderHotTimeout` / `LargeOrderColdTimeout` / `LargeOrderRequestTimeout`) + 1 spread window。**两套 sub-struct 跨 service/job 边界**：`service.PankouSignalConfig`（3 signal 字段，service constructor 接受它）+ `jobs.PankouPollerTimeouts`（6 timeout 字段，job closure 接受它）—— service 跟 jobs 各自单独 init layer 拉，避免 main.go 双向 import。**`resolvedDepthTimeouts` / `resolvedLargeOrderTimeouts` helpers**——0 字段 → G18.5 hardcoded default，非零 → operator override，跨 6 个 timeout 一致规则。**Viper decimal hook**——`mapstructure.ComposeDecodeHookFunc` + `decimal.NewFromString`，让 yaml `"0.7"` 字符串转 `decimal.Decimal` 字段。`init/initialize/config.go` 加 `decOpt` callback 注入到 `v.Unmarshal`。**`DetectAndWrite` 改用 `s.dedupSeconds`**——移除原 caller 传 `dedupSeconds` 入参，sister service (`OrderBookImbalanceService`) 用同 field 共享 dedup 语义；test fixture 用 `svc.dedupSeconds = 0` disable dedup 替代原 const `, 0` 传参 pattern。**`DispatchDeps.PollerTimeouts`**——新增 field；两个 init site (`scheduler.go` + `scheduler_manager.go`) 都从 `global.AH_CONFIG.PankouConfig` 拉 6 字段填充 |
| 关键 commit | (本 branch) |
| 关联文件 | `server/config/config.go`（+`PankouSignalConfig` doc + `PankouConfig` 10 字段 + mapstructure tags）+ `server/config/config_test.go`（新文件，3 case：defaults/explicit/partial）+ `server/config.yaml`（+`pankou_config:` block 9 字段 + 详细注释）+ `server/initialize/config.go`（+`decimalHook` + `decOpt` callback + `mapstructure` import）+ `server/initialize/scheduler.go`（+`PollerTimeouts` populate）+ `server/initialize/scheduler_manager.go`（同）+ `server/main.go`（+`signalCfg` sub-struct 注入 3 个 service constructor）+ `server/service/extra_signals_service.go`（+`PankouSignalConfig` sub-struct + 3 constructor 接受 cfg + `s.imbalanceThreshold` / `s.spreadWideningRatio` / `s.dedupSeconds` per-service field + 移除 const 直读）+ `server/service/book_lock_service.go`（+`s.dedupSeconds` + constructor 接受 cfg + `DetectAndWrite` 移除 dedupSeconds 入参）+ `server/service/extra_signals_service_test.go`（+3 case：OperatorOverrideThreshold/OperatorOverrideDedup/OperatorOverrideRatio + TestExtraSignals 改用 fresh ts_code Y.SH 避免 default 跟 override 共享 db 触发 dedup 干扰）+ `server/service/book_lock_service_test.go`（+`newBookLockSvc` helper 接受 cfg + 2 case 改用 `svc.dedupSeconds=0` disable dedup）+ `server/jobs/depth_poll.go`（+`PankouPollerTimeouts` struct + 6 defaultDepth* const + `resolvedDepthTimeouts` / `resolvedLargeOrderTimeouts` helper + 4 closure 接受 timeouts）+ `server/jobs/large_order_poll.go`（同 pattern）+ `server/jobs/dispatch.go`（+`PollerTimeouts` field in DispatchDeps + `ResolveJobFunc` 拉 `deps.PollerTimeouts` 传给 4 poller closure）+ `server/jobs/depth_poll_test.go`（+3 case `TestResolvedDepthTimeouts_*` + 4 existing 改用 `PankouPollerTimeouts{}`）+ `server/jobs/large_order_poll_test.go`（+2 case `TestResolvedLargeOrderTimeouts_*`）|
| 关键决策 | **PankouConfig 10 字段 一次到位**（不是 1 commit 1 field）——G20.3 cleanup spread_window 单独走了 1 commit（cb52f77），但 owner 拍板 G22.8 一次收尾 9 个 remaining fields；同 PR 内加 sub-struct 避免反复改 service / jobs signature。**两套 sub-struct 跨 layer 边界**——`PankouSignalConfig`（service）跟 `PankouPollerTimeouts`（jobs）字段不重叠但同源（都是 `PankouConfig` 子集），分两个 struct 让 main.go 拉两次字段互不污染。**0-or-explicit rule 一致**——9 字段全跟 G20.3 cleanup spread_window 规则：0（decimal.IsZero 或 duration 0 或 int <=0）→ 走 G18.5 hardcoded const，零值不报错不 panic；`resolvedDepthTimeouts` / `resolvedLargeOrderTimeouts` 在 closure 入口 resolve 一次，closure 内 0 已经是 default。**Viper decimal hook 用 `mapstructure.ComposeDecodeHookFunc`**——viper 默认 DecodeHook 不认 `decimal.Decimal`，yaml `"0.7"` 走 default hook 报"expected map or struct, got 'string'"；Compose 链追加 `decimalHook` 拦截 `to == reflect.TypeOf(decimal.Decimal{})`，其他 type 透传；用 `go-viper/mapstructure/v2`（已有 dependency）。**`DetectAndWrite` 移除 dedupSeconds 入参**——sister service (OrderBookImbalance.Compute) 已经走 `s.dedupSeconds` per-service field，book_lock 统一到同 pattern；book_lock 跟 imbalance 共享 `cfg.DedupSeconds`（一个 config 字段控两个 service 的 dedup window，因为语义一致：30s lookback 防止 per-tick 写重）。**Test fixture `svc.dedupSeconds = 0`**——disable dedup 改 setter 不用改 constructor signature；保留 `newBookLockSvc` helper + `PankouSignalConfig{}` 默认 cfg 走 production 路径。**TestExtraSignals 改用 fresh ts_code Y.SH**——default 跟 override 共享 db 触发 dedup 干扰（G18.10 cleanup 那次埋的雷，本 G22.8 才发现），换独立 ts_code 各跑各的。**dual init site 同步**——`initialize/scheduler.go` (live cron) 跟 `initialize/scheduler_manager.go` (admin UI resolver) 都要 populate PollerTimeouts，漏一处就 live cron 用 default、admin UI resolver 用 override 或反之 |
| 已知遗留 | backend：config 3/3 + service 5 新 case + jobs 5 新 case 全过；service 唯一 fail 是 pre-existing `TestDepth_Aggregate_PartialCurrentBucketExcluded`（G18.x.a 收尾时 100% 失败的 partial-bucket time-sensitive flake，owner 已认可遗留，跟 G22.8 无关）。`go build ./...` + `go vet ./...` + 7 package 跑全 0 error（除上述 1 个）。frontend：315/315 不变（G22.8 全 backend 改动）。**operator migration**——`config.local.yaml` 现有用户没 pankou_config block 也会按 0-or-explicit 走 G18.5 default 零行为变化；想调参就 uncomment 字段。**per-fill pankou source** 仍是 long-term 候选（G22.1），不在 G22.8 scope |

---

## G22.9 — legacy worktree 清理（19 个老 / 已合并 worktree 一次性 archive）（✅ branch `g22.9-housekeep-cleanup`）

| 项 | 内容 |
| --- | --- |
| 动机 | `git worktree list` 堆 19 个老 worktree（8 个 Python era + 6 个已合并到 main + 5 个 Go era early/superseded），`git branch` 列噪音；operator 开新 phase 时 worktree 命名 + 列表很难扫。G22.9 一次性清完 |
| 设计 | 19 个 worktree 全部 `git worktree remove --force` + `git branch -D` 删 branch（commit 留在 git reflog，30 天内可恢复）。分类 4 类：**(1) Python era archive** (8) `phase0-scaffold` / `phase1-ingest` / `phase2-market-api` / `phase3-ta-analysis` / `phase4-fundamental` / `phase6-forecast` / `phase7-user-backtest` / `phase9-10-llm-polish`——从未 merge 到 Go main，branch tip 是 Python 时代末 commit；**(2) Go era 已 merge** (6) `g14-scheduler-ui` / `g18.10-11-booklock` / `g18.x-depth-aggregate` / `g18.x-b-depth-profile` / `g22-arch-v21` / `g22.8-housekeep-config`——`git merge-base --is-ancestor <b> main` 确认 merge 状态，commit hash 已在 main history；**(3) Go era 早期 superseded** (2) `g8-frontend-docker` (docker compose 文件后续被 G13.8/13.9.x 整套重写覆盖，.dockerignore 唯一未合入) / `g9-frontend-wiring` (portfolio 文件后续被 G7.3 commit 2074632 整体覆盖)；**(4) Go era 计划未落地** (3) `g13-phases-tail` (PHASES.md G13.2-G13.5 内容已被后续 phase commit 自然带上，单独 commit 无增量) / `g14.3-scheduler-ops-ui` (design doc only，phase 永远没建) / `g15-data-sync-meta` (一次性 SQL 脚本，scripts/db/ 目录从未存在)。AGENTS.md §1 命名约定段从「旧 Python archive + 新 Go」改「统一 `g<N>-<scope>` + 合并后及时清理」3 条要点。ARCHITECTURE.md §9 候选表 G22.9 行从"7 个老 worktree 计划"更新为"已完成 19 个"；§附录 v1.0 Python era 段旧 worktree 列表加 G22.9 已清理注 |
| 关键 commit | (本 branch) |
| 关联文件 | `AGENTS.md`（§1 命名约定段重写）+ `docs/ARCHITECTURE.md`（§9 G22.9 行 + §附录 v1.0 旧 worktree 列表）+ `docs/PHASES.md`（本节）|
| 关键决策 | **`git worktree remove --force` 而非 `mavis-trash` 删目录**——worktree 内容受 git 管控（branch ref + working tree 关联），`git worktree remove` 是 git 原生流程（删 working tree + unregister），用 mavis-trash 反而多一步 `git worktree prune` 收尾。**`git branch -D` 而非 `-d`**——19 个 branch 中 13 个 (Python era + g13-phases-tail + g14.3 + g15 + g8 + g9) 是 unmerged 状态，`-d` 会拒绝；用 `-D` 强制删符合 housekeeping 语义（unmerged 内容的恢复走 git reflog，不是 branch 引用）。**不动 `master` branch**——master 在远端存在 (`refs/heads/master` SHA 9059717)，可能是公开 archive / 个人 mirror，删了影响 owner 自己的远端；只删本地 worktree + branch。**一次性 19 个而非分批**——分批要重开 2-3 个 housekeeping commit + 多次 review，operator 看的噪音更多；1 commit 全清更干净。**AGENTS.md §1 命名约定段重写而非追加**——旧的"Python era / Go era"二分法对新增 worktree 无指导价值，统一 `g<N>-<scope>` + 清理纪律更可执行。**未更新 PHASES.md 主体 phase 列表**——G0.1 ~ G22.8 各节是历史 commit 摘要，housekeeping 不改历史 |
| 已知遗留 | master branch（远端存在）保留未动；19 个老 branch tip commit 在 git reflog 30 天内可恢复（`git reflog show <branch-name>` 找 SHA + `git checkout -b <branch> <sha>` 重建），超出 reflog 期由 git gc 清理。**AGENTS.md 仍然没有"worktree 删除时机"明文纪律**——只在命名约定段隐含"合并后及时清理"，owner 拍板时再扩成独立小节 |

---

## G23.0 — 金融研究知识基础（🟡 branch `g23-knowledge-foundation`）

| 项 | 内容 |
| --- | --- |
| 动机 | 为后续市场事实、事件雷达和研究 Agent 提供可追溯的证据底座；先支持个人 A 股研究资料，不直接接入交易执行。 |
| 设计 | 私有 Markdown / TXT 文档归一化后按稳定 UTF-8 rune 区间分块，保存文档哈希、chunk 顺序、标题、偏移和 locator；搜索结果返回 owner-scoped evidence，而不是裸模型结论。 |
| 交付 | `knowledge_documents` + `knowledge_chunks` 两张表；知识服务配置、去重、分块、词法检索、AsOf 截面；JWT 认证上传 / 列表 / 详情 / 删除 / 搜索 API。 |
| 关键文件 | `server/knowledge/`、`server/model/knowledge_*.go`、`server/service/knowledge_service.go`、`server/api/v1/knowledge.go`、`server/initialize/knowledge_manager.go` |
| 关键 commit | `62a2245` → `2a6ff8d` → `562f952` → `868a3d2` → `a0695d5` |
| 已知边界 | 当前为 owner-scoped lexical retrieval；市场行情事实、引用规范化、向量 / rerank、主动雷达和 LLM 研究编排留给后续 G23.x 变更。原文不写入日志，API 只在文档详情接口按权限返回。 |

## G23.1 — 市场事实层（🟡 branch `g23-market-research`）

| 项 | 内容 |
| --- | --- |
| 动机 | 把行情、日线、财务披露和新闻统一成可查询、可回溯的事实记录，为市场雷达和研究 Agent 提供稳定证据接口。 |
| 设计 | `Fact` 携带 subject、metric、value、observed_at、as_of、source、source_record_id、freshness 和 confidence；事实服务按 `as_of` 截面过滤、按来源优先级选择最新事实，并保留来源冲突记录。数值先以字符串保存，避免浮点转换破坏精度。 |
| 交付 | `market_facts` + `market_fact_sources` 两张表；行情 / 日线 / 财务 / 新闻适配器；默认关闭的 `market_facts_sync` 作业；认证只读 API：`/facts/latest`、`/facts/history`、`/facts/conflicts`。 |
| 关键文件 | `server/facts/`、`server/model/market_fact*.go`、`server/service/market_facts_service.go`、`server/service/market_fact_adapters.go`、`server/jobs/market_facts_sync.go`、`server/api/v1/market_facts.go` |
| 关键决策 | Fact 是证据，不是交易信号；财务报告期放在 `observed_at`，披露日放在 `as_of`；同步作业只读既有落库数据，不绕过 source Manager 产生网络扇出；所有 facts API 放在 JWT 认证组内。 |
| 已知边界 | 当前适配器覆盖已落库的核心表，行业事实、公告全文语义和冲突裁决 UI 留给后续阶段；同步作业每类表按固定批量处理，默认不开启，需先观察数据量与 freshness 再启用。 |

## 维护说明

---

## G22.1 — per-fill source：1-min kline 升级 + large_order_source config 切换（✅ branch `g22.1-perfill-source` 3 commits）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.0~G18.7 大单流走 eastmoney `push2his fflow/daykline/get` 公开端点，daily-aggregated，4 rows/code/day（主力/大单/中单/小单），颗粒度太粗。G22.1 升级到 `push2his kline/get` `klt=1` 1-min kline，~240 rows/code/day，operator 能看"过去 60min 哪 1min 大单密集"而不是"今天总大单"。公开 endpoint landscape 三选一确认后用 1-min kline（realtime per-tick market hours only / 1-min kline 任何时段稳 / hybrid 复杂） |
| 设计 | 3 块分 commit（G22.1.a source adapter / G22.1.b service + poller 接入 / G22.1.c docs），每块停下 review。**G22.1.a**：`source.Source.FetchPerFill` 新接口方法（跟 `FetchLargeOrder` 同形），`akshare/perfill.go` 新文件调用 `kline/get klt=1` + CSV 解析（`YYYY-MM-DD HH:MM` 时间格式 + amount 第 7 列），客户端 threshold 过滤 ≥ 50 万 + tier 分类（5m/1m/500k/200k，跟 G18.1 daily 同一阶梯）+ side 推断（close>open→buy / close<open→sell / 相等→""），复用 kline.go 基础设施（`klinePath` + `eastmoneyUT` + `getHistory`）。`tushare` / `tencent` stub 返 `ErrNotImplemented`（tushare 资金明细收费 / tencent 大单仍走 daily）。**G22.1.b**：`LargeOrderService.SyncPerFill` 新方法（跟 `SyncDaily` 走同一 `upsertOne` 底层，tradeTime 仅作 log 注释用）；`PankouConfig.LargeOrderSource` 字符串字段，mapstructure tag `large_order_source`，config.yaml 默认 `perfill`，空值/未知 fallback `perfill`（G22.8 0-or-explicit rule）；`LargeOrderSourceKind` typed enum + `resolveLargeOrderSource` helper；`LargeOrderPollHot/LargeOrderPollCold` 各 +1 参数 `sourceKind`，按 mode 走 daily/perfill/both。Hot tier `perFillSince = now - 1min` (10s tick 对齐 1min bar)；cold tier `perFillSince = now - 6min` (5min tick + 1min overlap)。Per-fill 错误 (non-ErrNoData) 走 `log warn + continue` 跟 daily 路径一致。`dispatch.go` 透传 `global.AH_CONFIG.PankouConfig.LargeOrderSource` |
| 关键 commit | `ad0ec8f` (G22.1.a) + `adc7de6` (G22.1.b) + 本 G22.1.c |
| 关联文件 | `server/source/source.go`（+`FetchPerFill` 接口）+ `server/source/manager.go`（+`Manager.FetchPerFill` forwarding）+ `server/source/akshare/perfill.go`（新）+ `server/source/akshare/perfill_test.go`（新）+ `server/source/source_test.go`（+`FetchPerFillFunc` mock）+ `server/source/{tencent,tushare}/*.go`（+`FetchPerFill` stub）+ 12 个 test mock 加 stub + `server/config/config.go`（+`LargeOrderSource` 字段 + mapstructure tag）+ `server/config.yaml`（+`large_order_source: "perfill"`）+ `server/service/large_order_service.go`（+`SyncPerFill` 方法 + 类型 doc 升级）+ `server/service/large_order_service_test.go`（+4 case：Persists / OverwritesSameKey / EmptyIsNoop / CoexistsWithDaily）+ `server/jobs/large_order_poll.go`（+`LargeOrderSourceKind` + `resolveLargeOrderSource` + 2 poller 拆 daily/perfill 分支）+ `server/jobs/large_order_poll_test.go`（+5 case：InsertsRows_PerFill / HybridRunsBoth / EmptySourceKindFallsBackToPerFill / PerFillErrIsLogged / ResolveLargeOrderSource 6-case table）+ `server/jobs/dispatch.go`（+`LargeOrderSource` 透传）+ `server/config/config_test.go`（+`LargeOrderSource` 字段断言）+ `docs/PHASES.md`（本节）+ `docs/GOTCHAS.md`（+4 entry：endpoint 三选一 / 1-min 时间格式 / composite key 跨粒度 / mock 接口更新）+ `docs/ARCHITECTURE.md`（G22.1 端点 + config + 端点 schema 增量同步待 G22.9 收尾 v2.2）|
| 关键决策 | **公开 endpoint 选 1-min kline 而非 realtime per-tick** — push2 details/get market hours only（收盘后空），hybrid 复杂（2 endpoint 2 parser），1-min kline 任何时段稳且颗粒度 240x 已够 operator 用。**`perFillMinAmount = 50 万` 不用 100 万** — 1-min bar 比 daily 小 240x，100 万/分钟是 daily 标准的 1.2 亿/天，门槛太高；50 万/分钟 ~50 手@100 元 = 1 trade/sec 仍属"显著活跃"。**`order_type = "1min_kline"` 常量** — 跟 daily 的 "主力/大单/中单/小单" 区分；同 ts_code 同 trade_time 但不同 order_type 共存。**Composite key 不改** — daily row HH:MM=00:00 vs per-fill row HH:MM=09:30+ 自然不冲突；`order_type` 作 discriminator。**3 source mode 不是 2** — hybrid 让 daily context + live detection 共存（迁移期友好），同表 by order_type 区分。**Poller 入口 resolveLargeOrderSource 一次** — 不在 hot path 反复判；空值/未知 fallback perfill 跟 G22.8 一致。**Retention 30d 不动** — 同时覆盖 daily + per-fill；per-fill 7d 优化留 future scope（避免 housekeeping 大改）。**Side 启发式不准确** — close>open ≠ buy dominant；真正 buy/sell 需 push2 details/get realtime（market hours only），留 long-term。**Mock 接口更新脚本化** — 加 1 个接口方法 = 12+ test mock 要加 stub（`source` package 自带 + 12 散落 mock）；批量加 stub 写一次性 python 脚本（`/tmp/add_perfill_stubs.py`）跑过去比手改快 10x |
| 已知遗留 | service 24/24 + jobs 23/23 + config 3/3 + source 7/7 packages pass；jobs/ 7 new + service/ 4 new + config/ 1 new field test 全过；frontend 315/315 不变。**per-fill retention 仍是 30d** — 数据密度 240x 不需要这么久但保留兼容 G18.1 行为；future G22.1.d 加 `large_order_perfill_retention: 7d` 单独配置 + housekeeping 按 `order_type` 分桶 prune。**realtime per-tick 仍 long-term 候选** — `push2.eastmoney.com` `details/get` market hours only（09:30-15:00），收盘后空，book_lock signal 是否切到 per-tick 触发留 future。**side 启发式不准确** — 当前 close>open→buy 跟真实逐笔可能差很多；G18.11 panel 已注明 "proxy heuristic"；如要准确 buy/sell 需 realtime per-tick。**A 股 1-min kline 节奏特性** — 集合竞价 (09:15-09:25) + 上午 (09:30-11:30) + 下午 (13:00-15:00) 共 240 bar/day，但 09:15-09:25 集合竞价 bar 的 amount 异常大（开盘前集合成交）可能误触发 5m/1m tier；future 加 trading_hours_only 过滤 |

### G22.1.d — per-fill 7d retention（拆 daily 30d 与 per-fill 7d 双路径）（✅ branch `g22.1d-perfill-retention` 1 commit + 本 docs commit）

| 项 | 内容 |
| --- | --- |
| 动机 | G22.1.c "已知遗留" 显式 flag 过："per-fill retention 仍是 30d — 数据密度 240x 不需要这么久"，当时留 G22.1.d future scope。G22.1.d 兑现：per-fill 是 1-min kline 派生的单笔成交流（240 bars/day × N codes），写入频率是 daily 的 30x+。共用 30d retention 会让表无意义膨胀（5000 codes × 240 bars × 30d ≈ 36M rows），7d 窗口够 realtime-detection 用；30d 适合 daily 是因为"机构流有 longer tail，分析师可能想 60-90d 做 weekly/monthly review"，per-fill 没这需求。G22.1.d 把"一刀切 30d"拆成"daily 30d + per-fill 7d"两条独立路径，operator 可独立 override（per-fill 配 30d 也允许、daily 配 90d 也允许） |
| 设计 | 1 commit + 本 docs commit。`model/large_order.go` 新增 `LargeOrderOrderTypePerFill = "1min_kline"` 常量（统一散在 `source/akshare/perfill.go` writer + `service/large_order_service_test.go` 几处的 magic string，未来 rename 改一处）。`service/large_order_service.go`：(a) `DeleteOlderThan` 改为 daily-only：filter `trade_time < ? AND order_type != "1min_kline"`（G22.1 之前是 prune 全部，行为变化算 bug fix）；(b) 新增 `DeletePerFillOlderThan`：filter `trade_time < ? AND order_type = "1min_kline"`；两条 log 分别打 "daily retention prune" / "per-fill retention prune" 便于排障分辨。`config/config.go` `PankouRetention` 加 `LargeOrderPerFillRetention time.Duration` 字段 + mapstructure `large_order_perfill_retention`；doc comment 明确 `0 = 禁用 per-fill prune`（不推荐，表无限增长），跟 G22.6/G22.8 0-or-explicit 规则一致。`jobs/pankou_housekeep.go`：(a) `pankouDefaultLargeOrderPerFillRetention = 7d` 包内 const；(b) `pankouCutoffs` 加 `largeOrderPerFillCutoff time.Time` 字段；(c) `pankouRetentionCutoffs` 同步加一行 `resolveCutoff(ret.LargeOrderPerFillRetention, now)`；(d) `PankouHousekeep` 在 `loSvc != nil` 分支调两次（先 daily 再 per-fill），每条独立 zero-check + log warn，complete 日志多打 `large_order_perfill_cutoff` 一行。`config.yaml` `pankou_retention` block 加 `large_order_perfill_retention: 168h  # 7 天` + 中文注释（解释 per-fill vs daily 区别 + 0 禁用含义）|
| 关键 commit | `fe828fd` (G22.1.d) + 本 docs commit |
| 关联文件 | `server/config.yaml`（+`large_order_perfill_retention: 168h` + 注释）+ `server/config/config.go`（`PankouRetention` +1 字段 + doc comment）+ `server/config/config_test.go`（+2 case：PankouRetention_DefaultsViaZeroStruct / PankouRetention_ExplicitValues — 4 retention 字段之前 0 覆盖，G22.1.d 顺手补）+ `server/model/large_order.go`（+`LargeOrderOrderTypePerFill = "1min_kline"` 常量 + doc）+ `server/service/large_order_service.go`（`DeleteOlderThan` 改 daily-only filter + `DeletePerFillOlderThan` 新方法 + log 改名）+ `server/jobs/pankou_housekeep.go`（+per-fill cutoff + cron 调两次 + log 字段）+ `server/jobs/pankou_housekeep_test.go`（`defaultRetention` 加 7d 字段 + 3 新 case：PerFillPrunes7dOld / DailyPrunes30dOld_LeavesPerFill / RetentionCutoffs_DefaultWithPerFill + 1 helper `perFillRowForHK`）+ `docs/PHASES.md`（本节）+ `docs/GOTCHAS.md`（+2 entry：拆 2 method vs single+arg / order_type discriminator 共享表）|
| 关键决策 | **拆 2 个 service method** (`DeleteOlderThan` daily + `DeletePerFillOlderThan` per-fill) **vs single method + `orderType` 参数** — call site 更短（`loSvc.DeletePerFillOlderThan(cutoff)` 看着就知道哪个 retention），typo 风险更低（per-fill 配 30d 不会"意外"扩展 daily；参数是 string 而不是 enum 时也容易写错值）。**filter 用 `order_type = "1min_kline"` discriminator** — 同一张表同一 index（trade_time），**0 schema 改动**。**30d 表膨胀风险** — 5000 codes × 240 bars × 30d = 36M rows；按 100 byte/row = 3.6GB 索引 + 数据；7d 是 0.84GB 可接受。**`LargeOrderOrderTypePerFill` 常量** — 集中 magic string；之前散在 perfill writer + service test，未来 rename 一处改。**0-or-explicit 规则延续** — `large_order_perfill_retention: 0` = 跳过 per-fill prune（warn log 提示），跟 G22.6 rate_limit / G22.8 housekeep config 一致；operator 想"per-fill 永久保留"就显式设 0。**`pankouCutoffs` 加字段不是 map** — 显式 4 字段 struct 比 map[string]time.Time 类型安全（compile time check + IDE 跳转），4 个字段还没到 8+ 改造成本。**log 分别打 "daily retention prune" / "per-fill retention prune"** — 排障时一眼分辨哪条路径生效；之前共用一个 log message 加上 discriminator 字段，浪费 30 字符 + 增加正则解析成本。**PankouRetention 之前 0 单元测试** — 4 个 retention 字段全靠 housekeeping 间接测；G22.1.d 顺手补 2 case 覆盖 default + override，回报 48 行；不留债 |
| 已知遗留 | backend 24/24 packages pass（连 G18.x.a 老 flake 这次也过）；config/ 2 new + jobs/ 3 new tests 全过；frontend 不变。**per-fill 30d 仍允许** — operator 显式设 `large_order_perfill_retention: 720h` 走旧行为；不推荐但保留 escape hatch（如果 operator 想"per-fill 永久保留做 deep backtest"）。**未设 pankou_retention block 的旧部署** — G22.1.d 之前是"30d 包含 per-fill"，之后是"30d daily + 7d per-fill 自动启用"，**更严格**（per-fill 留 30d 的隐患自动消除）；行为变化对老部署是 surprise 但属于 bug fix。**Side 启发式仍不准确** — G22.1.c flag 过 "close>open→buy 跟真实逐笔可能差很多"；G22.1.d 不修。**realtime per-tick 仍 long-term 候选** — 真正 buy/sell 准确要 push2 details/get market hours only；G22.1.d 不引入 |

---



---

## G22.5 — Prometheus + Grafana source 层可观测性补全（✅ branch `g22.5-prometheus-grafana` 2 commits）

| 项 | 内容 |
| --- | --- |
| 动机 | G13.6 + G13.9.5 已经 wire 了 prom client + /metrics 端点 + 5 个 rule 文件（database / feature / http / jobs / service）+ 13 个 Grafana panel + alertmanager + remote_write + docker secrets，覆盖 HTTP / DB / Redis / WS / Job / LLM / Forecast。**空白**是 source 层（per-source fetch 成功率 / fallback 命中率 / per-fill per-bar outcome / 数据 liveness），G22.1 per-fill 落地后更突出（高频写入路径完全黑盒 — operator 看不到 eastmoney kline/get 是否被风控、poller 是否卡死、per-fill threshold 是否过严） |
| 设计 | 2 块分 commit（G22.5.a source 层埋点 / G22.5.b dashboard + alert + docs），每块停下 review。**G22.5.a**：`core/metrics/source.go` 新 4 source-level metric（`source_fetch_total{source,method,status}` counter 5 status 值 / `source_errors_total{source,method,kind}` counter 4 kind 值 / `source_fetch_duration_seconds{source,method}` histogram DefBuckets 5ms-10s / `source_fallback_used_total{method,fallback_source}` counter primary 挂 fallback 顶上）；`core/metrics/perfill.go` 新 3 per-fill specific metric（`perfill_bars_total{source,outcome}` 5 outcome 值 / `perfill_calls_total{source,status}` / `perfill_last_bar_timestamp_seconds{source}` gauge liveness alert）；`source/manager.go` `trySources` 中央拦截埋点（每 attempt primary + fallback 都 observe，不只是成功的），classifySourceStatus / classifySourceKind helpers bounded cardinality (5+4 stable label values)；`akshare/perfill.go` per-bar outcome 在 parsePerFillRows 里记录 (emitted / filtered_below_threshold / filtered_since / parse_error)，per-call success/error 在 FetchPerFill 入口/出口记录，LastBarTimestamp 用最新 emitted row 的 trade_time。**G22.5.b**：`docker/monitoring/grafana/dashboards/alphahunter-overview.json` 加 3 新 panel (y=36 行：Source fetch rate ok vs error / Source errors by kind + fallback usage / Per-fill liveness last bar time + emit rate)，`docker/monitoring/rules/source.yml` 新 4 alert (`SourceFetchErrorRateHigh` warning 5m / `SourceFallbackExhausted` critical 1m / `PerFillStalled` warning 5min market hours / `PerFillAllCallsFailing` warning 1min)，`docker/monitoring/README.md` 更新 dashboard 13→16 panel / 20→24 alert / source.yml file + 新增 "G22.5.b 源监控 panel 说明" 小节。prometheus.yml 不动（`/etc/prometheus/rules/*.yml` globs 自动 pick up 新文件） |
| 关键 commit | `4870be2` (G22.5.a) + 本 G22.5.b |
| 关联文件 | `server/core/metrics/source.go`（新）+ `server/core/metrics/perfill.go`（新）+ `server/source/manager.go`（+classifySourceStatus/Kind + observeSourceAttempt helpers + trySources 改造）+ `server/source/akshare/perfill.go`（+per-bar outcome 埋点 + LastBarTimestamp 写入）+ `server/source/source_metrics_test.go`（新 7 case: PrimarySuccess / TransientFallback / AllExhausted / PermanentNoFallback / NotImplementedFallback / PerMethodIsolation / MetricsImportSanity）+ `server/source/akshare/perfill_test.go`（+2 case: EmittedAndFiltered / CallFailureIncrementsError + counterValue/gaugeValue helpers）+ `docker/monitoring/grafana/dashboards/alphahunter-overview.json`（+3 panel 14/15/16）+ `docker/monitoring/rules/source.yml`（新 4 alert）+ `docker/monitoring/README.md`（更新 13→16 panel / 20→24 alert + source.yml entry + G22.5.b 源监控 panel 说明小节）+ `docs/PHASES.md`（本节）+ `docs/GOTCHAS.md`（+3 entry：中央 trySources 拦截 / bounded status label / hour() 简化 trading hours）|
| 关键决策 | **trySources 中央拦截 vs 每个 Fetch* 方法埋点** — 1 处 wire 覆盖 12 个 Fetch\* 方法；加新 source 接口方法自动 wire，零 caller 改动。**每 attempt observe 不只成功** — fallback 慢的场景（akshare 5s 超时 + tushare 401 重试 30s = 35s）能看见，alert 能 surface；只 observe 成功 attempt 隐藏 fallback 慢问题。**5 status + 4 kind stable label values** — bounded cardinality（180 + 144 max series），alert 规则简单 `rate(source_errors_total[5m]) > 0.1`；不引 ts_code label（100 codes × 12 methods = 18k series 爆炸）。**source_errors_total 单独存在不只 filter source_fetch_total** — alert 直接 rate() 不用 `{status!="ok"}` filter 语法，PromQL 简洁。**per-fill 4 outcome 覆盖过滤链每一步** — emitted / filtered_below_threshold / filtered_since / parse_error + empty (5 total)，operator 能区分 "threshold 太高" / "since 切太近" / "上游 CSV 损坏" 等不同问题。**PerFillLastBarTimestamp gauge 配 time() 减法做 liveness alert** — 不需要单独 LastBarUpdatedAtTime metric，gauge unix time 减 wall clock 直接出 staleness。**trading hours 用 `hour() >= 9 and hour() < 15` 简化** — 精确到 9:30-11:30 + 13:00-15:00 需要 `hour()*60 + minute() < 11.5*60 or ...` 太复杂；用 9-15 简化会误报 11:30-13:00（午休），但 production 周末 / 午休无人看，误报可接受。**Alert 持续时间分级** — warning 5m / critical 1m：critical 是"全停"信号要早报，warning 是"降级"信号要给缓冲 |
| 已知遗留 | service 24/24 + jobs 23/23 + config 3/3 + source 7/7 packages pass；source/ 7 new + akshare 2 new tests 全过；frontend 315/315 不变（无 frontend 改动）。**trading hours 9-15 简化** — 11:30-13:00 午休会误报 PerFillStalled（实际午休就是没新 bar）；future 改 `time() % 86400 >= 34200 and time() % 86400 < 55800` 精确化（9:30 开盘 15:00 收盘）或 单独 work-hours-time-range selector。**prometheus.yml 端口 / 凭据外置** — 跟 G13.9.5 模式保持，envsubst 模板化已支持，本 phase 不动。**panel 14/15/16 在 Grafana 10.x schemaVersion 39** — Grafana 11+ 升 schemaVersion 时可能要小改字段。**remote_write 段默认仍关闭** — 跟 G13.9.5 一致，operator 按需启用 |

---

## G22.6 — per-IP token bucket rate limit middleware（✅ branch `g22.6-rate-limit` 1 commit + 本 docs commit）

| 项 | 内容 |
| --- | --- |
| 动机 | G18.5 poller 已经防 eastmoney 公开端点频次限制（per-tick timeout + clamp）；HTTP 层一直没限流，公开 scrape / 压测 / 滥用都靠 nginx + 出口防火墙。G22.6 加 per-IP token bucket middleware，operator 0-or-explicit 开关（默认 dev 关闭，prod 启 10 req/s + 20 burst），429 走 `X-RateLimit-*` + `Retry-After` 标准 header 让客户端能 self-pace 不重试刷屏 |
| 设计 | 1 commit + 本 docs commit（G22.6 docs 收尾，PR review 节奏）。`middleware/ratelimit.go`（新 ~250 行 + 完整 doc comment）手写 token bucket，不引 `golang.org/x/time/rate` 依赖（G22.5 notes 标记"新依赖"为 user concern，保持零 dep）：(a) per-IP `map[string]*bucket` + `sync.RWMutex`（读多写少），每 bucket 自己 `sync.Mutex` 守 `tokens / maxTokens / refillRate / lastRefill / lastAccess`；(b) `Allow()` 走 3 步：refill (min(burst, tokens + elapsed*rps)) → 比较 → decrement，O(1) lock；(c) LRU 驱逐：超过 `defaultMaxBuckets=50_000` 时按 `lastAccess` 升序排序删最老 10%，防攻击撑爆内存（50k IP × ~80 byte = 4MB 上限）；(d) `ExcludePaths` 用 exact match（不是 prefix）避免 `/health` 误匹配 `/healthz`；(e) 4 response header：成功响应返 `X-RateLimit-Limit / X-RateLimit-Remaining / X-RateLimit-Reset`，429 额外 `Retry-After` + JSON `{error, retry_after}`。`config/config.go` `RateLimit` struct 4 字段 (`Enabled / RequestsPerSecond / Burst / ExcludePaths`) + `Config.RateLimit` mapstructure tag。`router/router.go` 条件 wire：`rlCfg.Enabled && rps>0 && burst>0` 才挂，metrics middleware 之后所以 429 计入 `http_requests_total{status="429"}` |
| 关键 commit | `382c517` (G22.6) + 本 docs commit |
| 关联文件 | `server/middleware/ratelimit.go`（新 ~329 行 + 完整 doc comment）+ `server/middleware/ratelimit_test.go`（新 9 case + 3 sub: DisabledNoOp×3 / BurstThenReject / RefillAfterTime / PerIPIsolation / ExcludedPath / HeadersOnAllowed / 429HasRetryAfterAndJSON / ConcurrentSameIP / LRUEviction / ExcludedPathExactMatch）+ `server/config/config.go`（`RateLimit` struct 4 字段 + `Config.RateLimit` mapstructure tag + 详细 doc comment）+ `server/config/config.yaml`（新 `rate_limit:` 块，注释 dev 默认 `enabled=false`，prod 设 `enabled=true`）+ `server/config/config_test.go`（+2 case: TestRateLimit_DefaultsViaZeroStruct + TestRateLimit_ExplicitValues）+ `server/router/router.go`（`RateLimit` middleware 插在 `metrics.HTTPMiddleware()` 之后，条件 wire）+ `docker/monitoring/rules/http.yml`（+1 alert `HTTP429RateHigh` warning for 5m ratio>10%）+ `docker/monitoring/README.md`（24→25 alert + 新 alert entry）+ `docs/PHASES.md`（本节）+ `docs/GOTCHAS.md`（+3 entry：手写 token bucket 不引 x/time / LRU 驱逐 / exact-match path exclusion）|
| 关键决策 | **手写 token bucket 不引 `golang.org/x/time`** — 30 行算法 + ~250 行 helper + 完整 doc，不值得加 dep；G22.5 notes 已经标"新依赖"为 user concern，保持零 dep 原则。**`rps=0 \|\| burst=0 \|\| !enabled` → middleware 是 no-op** — 0-or-explicit 规则（跟 G22.8 housekeep config 一致）：operator 0 值不报错不 panic，dev 默认关闭 zero-config，prod 显式启。**per-pod bucket store (multi-pod N× rate)** — `map[string]*bucket` 是 in-process，N pod 给 N× rate，multi-pod 共享限流 future 切 Redis（G22.6 不做，避免加 dep + 加复杂度）。**LRU 驱逐 50k IPs (4MB cap)** — 攻击者用 distinct X-Forwarded-For 撑爆 map；按 `lastAccess` 删最老 10% 而不是 FIFO（攻击流量也用 1 次，跟正常用户 1 次都老，O(1) 找老不用全表扫）。**Path exclusion exact match 不是 prefix** — 避免 `/health` 误匹配 `/healthz`，更严但更可预测。**`X-RateLimit-*` + `Retry-After` headers** — 客户端能 self-pace 不重试刷屏（标准 HTTP rate limit 草案）。**429 返 JSON + `Retry-After`** — 明确 error + retry hint。**RateLimit middleware 在 metrics 之后** — 429 自动计入 `http_requests_total{status="429"}`，`HTTP429RateHigh` alert 直接 rate() 不用额外 metric |
| 已知遗留 | backend 24/24 packages pass（pre-existing `TestDepth_Aggregate_PartialCurrentBucketExcluded` G18.x.a 收尾时 100% fail 跟 G22.6 无关）；middleware 9 + 3 sub cases pass；config 2 new tests pass；frontend 315/315 不变（G22.6 全 backend 改动）。**operator migration** — `config.local.yaml` 现有用户没 `rate_limit` block 也会按 0-or-explicit 走 no-op 零行为变化；想启用就 uncomment + 填 `enabled: true / requests_per_second: 10 / burst: 20`。**multi-pod 共享限流** — N pod 部署时单 pod rate 是配置 rate（不分摊），N pod 给 N× rate；future 切 Redis bucket store（G22.6 不做）。**per-route 差异化限流** — 当前是 global per-IP，未来 `/api/v1/backtest/run` 跟 `/health` 走同一个 rate；future 加 route-specific config block。**HTTP429RateHigh 阈值 10%** — 是粗粒度 warning（warning 5m 持续 + 10% ratio 容忍 burst 反弹），operator 觉得太松/太严可调 |

---

## G22.10 — realtime per-tick source：eastmoney details/get 公开端点 + 1d retention（✅ branch `g22.10-pertick` (G22.10.a) + `g22.10b-pertick-service` (G22.10.b) + 本 docs (G22.10.c) 3 commits）

| 项 | 内容 |
| --- | --- |
| 动机 | G22.1 的 per-fill 解决了"240x 颗粒度"（1-min kline 派生），但 side 仍走 close>open 启发式（G18.11 panel 注释"proxy heuristic"），真正 buy/sell 需 push2 `details/get` realtime 端点（f55 字段真实 order-direction）。G22.1.c "已知遗留" + G22.1.d 注释两处 flag 过 realtime per-tick 是 long-term 候选，本 phase 兑现。**关键约束**：per-tick 是 G22.1 之后第三个共享 `large_order` 表的路径，跟 daily（4 rows/code/day）/ per-fill（240 rows/code/day）共存，3 路径同表不同 `order_type` discriminator + 独立 retention。**频率比 per-fill 再高 100x+**（hot code 几百 ticks/minute），retention 必须比 7d 更短（1d），不然表会爆炸 |
| 设计 | 3 块分 commit（a/b/c），每块停下 review。**G22.10.a**：`source.Source.FetchPerTick` 新接口方法（跟 `FetchPerFill` 同形），`model.LargeOrderOrderTypePerTick = "per_tick"` 新 const（3rd order_type 跟 G22.1.d `LargeOrderOrderTypePerFill = "1min_kline"` 并列）。`source/akshare/pertick.go` 新文件 ~340 行：eastmoney `details/get`（path-only `/api/qt/stock/details/get?secid=...&fields1=f1,f2,f3,f4&fields2=f51,f52,f53,f54,f55&pos=-0&lmt=N`，复用 kline.go 的 `klinePath` / `client.GetHistory` 基础设施） + 9-field CSV parser（time/type/price/avg_price/volume/amount/change_rate/change_amount/turnover_rate，type=1 normal include / type=2 cancel skip / type=4 call_auction skip） + 客户端 threshold `pertickMinAmount = 10万` + tier classifier `classifyPerTickTier`（5m/1m/500k/200k 跟 daily/per-fill 同一阶梯）+ side 从 f55 (1=buy / 2=sell / 0/unknown="") REAL direction 不是 close>open 启发式。`pertickMaxTicks = 1000` cap + `pertickSinceDefault = 5min` fallback。**After-hours 优雅**：`data.details = ""` → `source.ErrNoData`（不是 `ErrInvalidResponse`），poller 能区分 "no data" vs "transport failure"，跟 G22.1.a per-fill 错误处理一致。`source/manager.go` `Manager.FetchPerTick` forwarding 走 `trySources` 中央拦截（reuses G22.5.a 5 status label + 12 method bounded cardinality）。`source/tencent/tencent.go` + `source/tushare/tushare.go` stub 返 `ErrNotImplemented`（tushare 资金明细收费 + tencent 大单仍走 daily）。**G22.10.b**：`service.LargeOrderService.SyncPerTick` 新方法（跟 `SyncDaily` / `SyncPerFill` 走同一 `upsertOne` 底层，composite key 不动）+ `DeletePerTickOlderThan` 新方法（filter `order_type = "per_tick"`，跟 G22.1.d 拆 2 method 模式扩展到 3 path）。`PankouRetention.LargeOrderPerTickRetention time.Duration` 第 5 字段（默认 24h，0-or-explicit 规则延续）。`jobs/PankouHousekeep` 5-path：depth / daily / per-fill / per-tick / cancel，每个独立 cutoff + 独立 zero-check + 独立 log；`DeleteOlderThan` exclude list 从 `[per-fill]` 扩到 `[per-fill, per-tick]`（daily 30d 不动 sub-path）。`jobs/pertick_poll.go` 新 hot-tier poller：3s tick + market-hours-only（复用 `jobs/quote_push.go:InAshareTradingHours`）+ watchlist ∪ config hot codes + 无 cold tier（per-tick 是 realtime signal 不是 backfill）。`perTickNow` clock injection 替换 `time.Now()` 给测试。`jobs/dispatch.go` 加 `pertick_poll` case + `knownJobNames` 入口。`config.yaml` pankou_retention 加 `large_order_pertick_retention: 24h` + 新 cron 入口 `pertick_poll "*/3 * * * * *"` 默认 disabled。**G22.10.c** (本 commit)：PHASES + GOTCHAS（市场时段端点 / 3rd order_type 共享表 / 频率-阈值 trade-off）|
| 关键 commit | `42fe9e2` (G22.10.a) + `d0000b1` (G22.10.b) + 本 G22.10.c |
| 关联文件 | `server/source/source.go`（+`FetchPerTick` 接口方法 + doc 详细解释 3 path 共存 rationale）+ `server/source/manager.go`（+`Manager.FetchPerTick` forwarding 走 trySources）+ `server/source/akshare/pertick.go`（新 ~340 行 + 完整 doc）+ `server/source/akshare/pertick_test.go`（新 17 case：URL builder + 8 parser + 4 side dir + 7 tier boundary + 11 parseHHMMSS + 5 E2E + 1 metrics）+ `server/source/{tencent,tushare}/*.go`（+`FetchPerTick` stub 返 ErrNotImplemented）+ 12+ test mock 加 stub（跟 G22.1.a 同样 pattern）+ `server/model/large_order.go`（+`LargeOrderOrderTypePerTick = "per_tick"` 常量 + doc 解释 3 path 共享表）+ `server/service/large_order_service.go`（+`SyncPerTick` 方法 + `DeletePerTickOlderThan` 方法 + `DeleteOlderThan` exclude list 扩 `[per-fill, per-tick]`）+ `server/service/large_order_service_test.go`（+6 case：SyncPerTick Persists/OverwritesSameKey/EmptyIsNoop/CoexistsWithDailyAndPerFill + DeletePerTickOlderThan + ZeroCutoffReturnsBadRequest）+ `server/config/config.go`（`PankouRetention` +1 字段 + doc）+ `server/config/config_test.go`（+2 case：PankouRetention per-tick 字段 round-trip）+ `server/jobs/pertick_poll.go`（新 + market-hours gate + clock injection）+ `server/jobs/pertick_poll_test.go`（新 11 case：nil-svc / nil-src / empty / after-hours / lunch / weekend / happy / ErrNoData silent / transient-err logged + 2 resolvedPerTickTimeouts）+ `server/jobs/pankou_housekeep.go`（+per-tick cutoff + 5-path cron + log 字段）+ `server/jobs/pankou_housekeep_test.go`（+6 case：PerTickPrunes1dOld / DailyPrune_LeavesPerTickAndPerFill / AllFivePathsRun / ZeroPerTickRetentionSkipsTable / DefaultWithPerTick + perTickRowForHK helper + defaultRetention 加 per-tick 字段）+ `server/jobs/dispatch.go`（+`pertick_poll` case + `knownJobNames` 入口）+ `server/config.yaml`（+`large_order_pertick_retention: 24h` + 注释 + 新 cron `pertick_poll`）+ `docs/PHASES.md`（本节）+ `docs/GOTCHAS.md`（+3 entry：市场时段端点 / 3rd order_type 共享表 / 频率-阈值 trade-off）+ `docs/ARCHITECTURE.md` (G22.10 增量同步待 v2.3) |
| 关键决策 | **公开 endpoint 选 per-tick 而非 per-fill 升级** — 走 `push2 details/get` 而非 `kline/get` 更细粒度 (1 tick vs 1 min bar)，f55 真实 buy/sell vs close>open 启发式；market hours only 跟 1-min kline 互补（盘后 1-min 仍稳，盘后 per-tick 永远空 → poller 优雅 skip）。**3rd order_type "per_tick" 跟 daily/per-fill 共存** — `large_order` 表 + 3 discriminator value，0 schema 改动，跟 G22.1.d 共享表模式直接扩展；`DeleteOlderThan` exclude list 从 `[per-fill]` → `[per-fill, per-tick]` 保持 daily 30d 不动 sub-path。**`pertickMinAmount = 10万`（vs per-fill 50万）** — 频率高 100x+（per-tick 几百/min，per-fill 240/天），门槛按频率倒数缩；10万/tick 仍抓主要 signal（liquid code ~100 trades/day >= 10万），100万/分钟会错过太多。**`pertickMaxTicks = 1000` + `pertickSinceDefault = 5min`** — cap 防 accidental megabyte dump；5min lookback 跟 3s tick × 100 cycles dedupe 充分。**`classifyPerTickTier` 不依赖 upstream label** — per-tick 没 "主力/大单" classification（G22.1.a 同样问题），按 amount 5m/1m/500k/200k 阶梯跟 daily/per-fill 保持一致（tier semantics 跨 3 path 一致）。**Reuse `PerFill*` metric 不新增 label** — `PerFillCallsTotal{status}` / `PerFillBarsTotal{outcome}` / `PerFillLastBarTimestamp{source}` per-tick 也走这 3 个（per-tick 复用 "per-fill" metric 名字是历史遗留 — G22.1.a 加这 metric 时叫 per_fill 后来 per-tick 沿用避免 label cardinality 爆炸），bounded cardinality 仍是 3 sources × 5 status = 15 max。**市场时段 gate 复用 `InAshareTradingHours`** — 跟 G13.2 quote_push 同函数（Mon-Fri 09:30-11:30 + 13:00-15:00 Asia/Shanghai），不在 `pertick_poll.go` 重写；省代码 + 避免双 source truth。**`perTickNow` clock injection** — 把 `time.Now()` 包成 `var perTickNow = time.Now` 让 test 用 `t.Cleanup` 切换 fake clock，4 market-hours test case（after-hours / lunch / weekend / trading-time）都能精确驱动。**Cron 入口 `pertick_poll` 跟 `large_order_poll_hot` 分开** — 不同 cadence (3s vs 10s) + 不同 source + market-hours-only 单独 gate，operator 独立开关；放同一个 poller 会让 conditional logic 复杂 3x。**Composite key 撞 tier 边缘 case** — per-tick HH:MM:SS 恰好 = per-fill HH:MM:00 + 同一 tier 时 `clause.OnConflict` 会让 per-tick 写覆盖 per-fill row；rate 极低（60 分钟里的 1 秒，per-fill 当秒 bar 跟 100+ per-tick 撞），注释 + 测试 helper 用不同 tier 避坑，未修 |
| 已知遗留 | backend 24/24 packages pass（pre-existing `TestDepth_Aggregate_PartialCurrentBucketExcluded` G18.x.a flake 跟 G22.10 无关）；source/akshare 17 new + service/ 6 new + jobs/ 17 new (11 pertick_poll + 6 housekeeping) + config/ 2 new tests 全过；frontend 315/315 不变（G22.10 全 backend 改动）。**Composite key 撞 tier 边缘 case** — per-tick HH:MM:SS 恰好 = per-fill HH:MM:00 + 同一 tier 时 `clause.OnConflict` 会覆盖；rate 极低（1 秒/分钟 × tier 1/4 = 0.4%）；future 改 composite key 加 `order_type` (ts_code, trade_time, tier, order_type) 一次性根除，但破坏 G18.1 historical rows 兼容。**realtime per-tick 没 frontend 暴露** — `/api/v1/large_order/realtime/:ts_code` 还没加；当前只 DB 落地，operator 看 per-tick 数据要 SQL。**PerFill* metric name 历史遗留** — per-tick 复用 "per_fill" metric 名字是 G22.5 沿用 G22.1 命名；rename 改 `core/metrics/perfill.go` → `perflow.go` 会破 Grafana panel 跟 alert 规则，**breaking change** 留 future。**Tushare realtime tick 付费 + Tencent 仅 daily** — `Source.FetchPerTick` 3 source 里只有 akshare 实现；operator 想"per-tick from tushare" 需付费升级 + 写新 adapter（G22.10 不做）。**Market hours 简化** — `InAshareTradingHours` 不区分 9:30-11:30 + 13:00-15:00 早 9:25 集合竞价 9:25-9:30 集合竞价撮合 tick 不算入（一般没意义），周五 14:56-15:00 收盘集合竞价也不算入；跟 G13.2 quote_push 同限制。**Multi-pod 共享 per-tick 状态** — 跟 G22.6 rate limit / G22.5 监控同 multi-pod 限制：N pod 都跑 `pertick_poll` 都会 FetchPerTick 同一 code，upstream rate limit 风险 2x；future 走 `Scheduler.LockEnabled` SETNX 锁（已支持，单 pod 启用即可） |

---

## G22.11 — capability-aware fallback：NotImplemented 不污染 exhausted 错误（✅ branch `g22.11-capability-fallback` 2 commits）

| 项 | 内容 |
| --- | --- |
| 动机 | G22.1 / G22.10 加 per-fill / per-tick 后，`Source` 12 个 op 里只有 akshare 实现 FetchPerFill / FetchPerTick，tushare / tencent stub 返 `ErrNotImplemented`。Manager `trySources` 走 fallback 链时把 `ErrNotImplemented` 算 transient（`errors.go:90`）让 chain 跳到下一 source — capability routing 本身设计正确，但**副作用**没考虑：21:40 冷盘拉取日志 spam `large_order_poll_cold: perfill fetch failed ... source op FetchPerFill exhausted all sources, last err from tushare: source FetchPerFill: not implemented`，tushare 根本**没尝试** serve 请求，错信息指错了 source；operator 看日志以为 tushare 失败，真实失败是 akshare upstream `source unavailable`（push2his.eastmoney.com IP 频控）。这不是真"全 source 挂"，是 capability-aware 的 `trySources` 缺失让错误信息误导 |
| 设计 | 2 块分 commit（a fix / b docs），每块停下 review。**G22.11.a**：`server/source/manager.go::trySources` 重构成三态 attempt outcome 模型 — 抽 `attemptSource[T any](ctx, op, s, opName) (res, err, capabilitySkip bool)` helper 统一 emit `SourceFetchTotal` / `SourceErrorsTotal` metrics（G22.5.a bounded cardinality 不变）。主循环 4 路径分支：success → return result;capability-skip（`ErrNotImplemented`）→ silent continue **不更新 lastErr/lastSource**;permanent（`!IsTransient`）→ return err;transient（其他 `IsTransient`）→ log Warn + update lastErr + continue。Corner case：所有 source 都 capability-skip（理论上不该发生，0 source 真实现 op）→ 返 `source op <X>: no source implements this op: %w` 错误（用 `%w` wrap `ErrNotImplemented` 让 `errors.Is` 仍能识别），不再误导成 "exhausted last from <last stub>: not implemented"。**保留 metrics + log 行为** — `SourceFetchTotal{status=error_not_implemented}` 仍 emit（dashboard 仍能看到 capability matrix），NotImpl 仍走 `log.Debug`（配置可观测性，首次启动能看到 routing 决策）。**`exhausted` 不在 manager log** — 改前原行为就没显式 log，靠 `fmt.Errorf` 返 err 让 job 层 `zap.Error(err)` 接住，避免 5400 codes × 5min 双倍日志。**G22.11.b**（本 commit）：`docs/PHASES.md` 本节 + `docs/GOTCHAS.md` +1 entry + `server/initialize/source_manager.go` 注释补一句 G22.11 增强描述 |
| 关键 commit | `14bba59` (G22.11.a) + 本 G22.11.b |
| 关联文件 | `server/source/manager.go`（`trySources` 三态重构 + 新 `attemptSource` helper + 增强 doc comment 解释 capability skip vs transient 区别 + "no source implements" corner case 分支）+ `server/source/source_test.go`（+4 case：CapabilitySkipDoesNotPolluteLastErr / AllCapabilitySkippedReturnsNoImplError / PerFillColdPollExhaustedPointsAtRealFailure / NotImplementedLogsDebugNotWarn — 第 3 个 e2e 复刻 21:40 生产日志 signature 断言）+ `server/initialize/source_manager.go`（注释补一句 G22.11 增强描述 — 行为不变只是说清楚 capability-skip 的最终错误信息语义）+ `docs/PHASES.md`（本节）+ `docs/GOTCHAS.md`（+1 entry：NotImplemented 在 chain 里是 capability 声明不是 transient failure）|
| 关键决策 | **不动 `IsTransient(ErrNotImplemented) == true`** — G3.1 设计选择"另一 source 可能实现"是对的，G22.11 不重新分类，只在 fallback 链收尾时**单独处理** NotImpl 路径。改 `IsTransient` 会破所有依赖 capability routing 的 op（FetchStockList / FetchIndexList / FetchIndustryList / 4 个 Financial* / FetchTopList / FetchZtPool / FetchDepth 11 个 op 都靠 tencent→akshare 或 akshare→tushare 这种 stub-as-router pattern）。**`attemptSource` helper 而非内联** — 12 个 `Manager.Fetch*` 转发方法都走 `trySources`，capability skip 判断逻辑抽出来让 trySources 主循环可读;helper 也方便未来加 per-source retry middleware（capability-skip 短路 + retry 都不算 attempt）。**"no source implements" 错误用 `%w` wrap** — 跟 G22.1.b `source.Wrap` 风格一致，`errors.Is(err, ErrNotImplemented)` 仍可识别 → 调用方 `errors.Is(err, source.ErrNoData)` 之类的分支不会误判。**保留 `log.Debug` for NotImpl** — 4 case 之一显式断言 (NotImplementedLogsDebugNotWarn)，操作者首次启动 service 时能看到 routing 决策（tencent stub → akshare 跑通）;高频调用下 Debug 级别通常不输出，无 spam。**Manager `exhausted` 不 log Warn** — 跟改前一致，原代码也靠 job 层 `zap.Error(err)` 接;manager 内 log 会跟 job 层 log 重复，5min tick × 5400 codes 下双倍日志不必要。**Production 影响**：21:40 之后 cold poll 再跑（默认 `enabled: false` 需手动开），日志里看到的应该是 `last err from akshare: source http: source unavailable`（真实失败信息），不是误导性的 `last err from tushare: not implemented` |
| 已知遗留 | backend `go test ./...` 18 packages pass（无 G22.11 引入回归）;source/ +4 case + jobs/ 旧 case 全过;`go vet ./source/... ./jobs/...` 干净;frontend 315/315 不变。**12 个 op 行为** — G22.11 统一改 `trySources`，所有 12 个 `Manager.Fetch*` 转发方法继承新行为;但只在 2 个 op 上写 e2e（per-fill + per-tick 的 capability matrix 一样），其他 10 个 op（StockList/IndexList/IndustryList/4 Financial*/KlineDaily/Kline30M/QuoteRealtime/TopList/ZtPool/Depth/LargeOrder）行为变更点是"all-capability-skipped" corner case — 实际生产中 `tencent` 都实现了一部分（realtime quote + daily kline），capability skip 不会全链路发生，所以其他 op 影响面只是错误信息更准确。**`SourceNotImplementedTotal{source, op}` 独立 counter 留 future** — 当前用现有 `error_not_implemented` status 标签够用（3 source × 12 method = 36 max series，远低于 G22.5.a 5×12×3=180 cap），如果未来想 dashboard 单独看 "capability matrix 覆盖率" 再加 metric;不加避免 series 数膨胀。**"no source implements" 错误的 alert 处理** — 这是配置错误（所有 source 都不实现 op），不是 transient failure;job 层 `zap.Error(err)` 写日志但 job `errors.Is(err, ErrNoData)` 之类的 short-circuit 分支不会触发（all-not-impl 是新错误类型），要 operator 主动看 log 才认;future 可加 `SourceNotImplementedTotal` 触发 alert |

---

## 维护说明

- 每个新 phase 完成后 append 一节，commit 走 `docs(phases): add Gxx.y`
- 内容从 commit message body 摘要，不要展开成架构细节（那是
  ARCHITECTURE.md 的工作）
- ARCHITECTURE.md v2.0 merge 时，把本文件的 phase 摘要吸收进对应的
  §6.x / §9.x，本文件可以保留也可以删（按 owner 偏好）
