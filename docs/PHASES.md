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

## G13.2 — WebSocket 实时行情推送（🟡 `g13-2-websocket` 本 worktree）

| 项 | 内容 |
| --- | --- |
| 动机 | HTTP 轮询只能手动刷新，个股详情页需要低延迟实时价更新 |
| 设计 | 单进程内存 `wshub.Hub` 管订阅，`/ws/market` + `/api/v1/ws/market` 双入口，`QuotePushTick` 按订阅代码周期拉 `source.FetchQuoteRealtime` 后 fanout |
| 关键 commit | `<pending>` |
| 关联文件 | `server/core/wshub/` `server/api/v1/market_ws.go` `server/jobs/quote_push.go` `server/initialize/ws_hub_manager.go` `server/main.go` `server/router/router.go` `frontend/src/composables/useWebSocket.ts` `frontend/src/views/StockDetailView.vue` `docs/GOTCHAS.md` |
| 关键决策 | v1 不做跨进程共享；多实例后续上 Redis pub/sub；推送 payload 转成浏览器友好 JSON，不暴露 `decimal.NullDecimal` / `sql.NullInt64` 内部结构 |
| 已知遗留 | 不含交易所节假日日历；`trading_hours_only` 只按工作日 + 交易时段判断；鉴权订阅后续接 G7 用户体系 |

---

## G13.x 候选（未启动）

见 ARCHITECTURE.md §9.2 候选清单（g13-arch-doc 重写后吸收）：

- G13.3 预测模型（sklearn 模型装载）
- G13.4 ...

---

## 维护说明

- 每个新 phase 完成后 append 一节，commit 走 `docs(phases): add Gxx.y`
- 内容从 commit message body 摘要，不要展开成架构细节（那是
  ARCHITECTURE.md 的工作）
- ARCHITECTURE.md v2.0 merge 时，把本文件的 phase 摘要吸收进对应的
  §6.x / §9.x，本文件可以保留也可以删（按 owner 偏好）