# alphahunter · 项目级 Gotchas 集中地

> 本文档记录跨 phase / 跨模块的"踩过的坑"，目的是让后续 RD / QA / PM
> 一眼能看到，避免重复踩。
>
> **使用约定**：
> - 每条 gotcha 独立小节，配陷阱 / 触发条件 / 影响范围 / 修法 / 参考
> - **陷阱名字 = 检索关键词**（出错时用报错信息或现象搜）
> - 跨项目的通用 gotcha 写到 agent memory
>   （`~/.mavis/agents/<agent-name>/memory/MEMORY.md`），不重复在本文件
> - 本文件改动：commit 走 `docs(gotchas): add/fix <trap-name>`
> - 新发现的 gotcha 立刻 append，**别等**——延迟记录等于再踩

---

## GORM v2 zero-value 会跳过 default tag

**陷阱**：int / bool / string 的零值（0 / false / ""）配 `gorm:"default:X"`
tag 时，`db.Create()` 会跳过写入该列，让 DB 用 default 兜底。开发者
传 0 期望插入 0，实际插入的是 default 值。

**触发条件**：

```go
type Stock struct {
    IsActive int `gorm:"not null;default:1"`
}
db.Create(&Stock{IsActive: 0})  // 期望 INSERT VALUES(..., 0, ...)
// 实际：INSERT VALUES(..., 1, ...)
```

**alphahunter 影响范围**：

G1 阶段 model 含 `is_active int gorm:"...;default:1"` 字段的表全部
命中。G4.2 已踩（`model.Stock.is_active`），G5+ 大概率再次命中：

| Phase | 表 | 字段 | 是否已踩 |
| --- | --- | --- | --- |
| G1 / G4.2 | `stock` | `is_active` | ✅ 已踩（G4.2 service test） |
| G5 / G7 | `list` / `portfolio` / `watchlist` / ... | `is_active` | 提前避坑 |
| G7 | `user.is_active` / `strategy.is_active` | `is_active` | 待 G1 schema 落定后回填 |

**绕开（不动 model，测试侧 hack）**：

```go
// 1. Create 用 default（让 GORM 走 default 兜底）
if err := db.Create(&model.Stock{
    TSCode: "X.SZ", Symbol: "X", Name: "X", Market: "SZ",
}).Error; err != nil { ... }

// 2. 后置 UpdateColumn 强制覆盖成 0
if err := db.Model(&model.Stock{}).
    Where("ts_code = ?", "X.SZ").
    Update("is_active", 0).Error; err != nil { ... }
```

**根治（动 model，属于 G1 重构范围）**：

- 改 `*int` / `*bool` —— 零值变 nil，GORM 插入 NULL 或跳过 nil
- 改 `bool` —— false 是合法值，不歧义
- **不在 G4.x 动 model**（AGENTS.md §4 阶段与边界）

**排查路径（30 秒定位）**：

```go
db, _ := gorm.Open(sqlite.Open(dsn), &gorm.Config{
    Logger: logger.Default.LogMode(logger.Info),  // ← 临时打开
})
```

看实际 SQL：
- INSERT 是否带 `is_active` 列？不带 → 命中陷阱
- 带且 VALUES 是 default → schema 跟期望不一致（罕见）

**参考**：
- agent memory: `MEMORY.md "GORM v2 zero-value 会跳过 default tag (2026-06-28)"`
- commit: alphahunter `d88c466` (G4.2 market_service_test.go
  `TestListStocks_FilterIsActive`)

---

## 二次 `json.Marshal` 会把已 JSON-encoded 字符串再加引号转义

**陷阱**：model 字段（如 `BacktestRun.Metrics`、`AnalysisReport.Dashboard`）
持久化的是**已经是 JSON 字符串的** `string`，但 service 层重构时容易
写出 `json.Marshal(json.RawMessage(existingString))` 这种"再 marshal
一次"的代码 —— 出来的 bytes 会被 Go 当成"普通字符串"再编码一层，
变成 `"{...}"`（带外层引号），前端 `JSON.parse()` 解出来是字符串而不是对象。

**触发条件**：

```go
// service/backtest_service.go (G13.1 review 时发现，已修)
res, _ := s.executeBacktest(ctx, req)  // res.Run.Metrics 已经是 `{"total_return":0.25,...}` 字符串
db.Model(&row).Updates(map[string]interface{}{
    "metrics": json.Marshal(json.RawMessage(res.Run.Metrics)),  // ❌ 二次 marshal
})
// 实际写入：`metrics = "\"{...}\""`，前端解析得到 string，不是 Metrics
```

**alphahunter 影响范围**：

| 表 | 字段 | 是否有此风险 |
| --- | --- | --- |
| `backtest_runs` | `metrics` / `equity_curve` | ✅ G13.1 异步路径 UPDATE 时 |
| `analysis_reports` | `dashboard` | ✅ G10.2 已用三层 fence parser 规避，未踩 |
| `agent_conversations.messages` | JSON 字符串 | 间接相关，但走的是 JSON parse / stringify 链 |

**绕开**：

```go
// 直接写字符串，不要再 marshal
db.Model(&row).Updates(map[string]interface{}{
    "metrics": res.Run.Metrics,  // ✅ res.Run.Metrics 已经是 JSON 字符串
})
```

**根治**：

- 抽象一个 `JSONString` 类型，让"已经是合法 JSON 的字符串"在类型层面
  不可被二次 marshal —— 算 over-engineering，不做
- 单元测试里加一条断言：UPDATE 后的行 metrics 字段 `JSON.parse` 后是
  object 不是 string

**排查路径（30 秒定位）**：

1. SELECT 该行 metrics 字段 → `"{...}"`（带外层引号）→ 命中
2. 看 service 层是否有 `json.Marshal(...)` 在写入前
3. 也看 prompt builder / LLM 输出解析链路（`prompt/builder.go`）

**参考**：
- commit: alphahunter G13.1 `0112ee3`（executeAsyncRun 早期版本，已修正）

---

## SQLite shared-cache + 多 goroutine 写锁导致测试偶发 `database table is locked`

**陷阱**：SQLite 内存 + `cache=shared` 的多连接 GORM 测试，跑 N≥5 的
串行 INSERT 时，**worker goroutine 的 UPDATE 会跟主测试 goroutine 的
INSERT 抢同一张表的全局写锁**。SQLite 没有行锁，只有一个全局 writer，
且 `PRAGMA busy_timeout` 在 shared-cache 模式下行为不可靠 —— 即便设置
5 秒，依然偶发 "database table is locked" 错误。

**触发条件**：

```go
// service/backtest_service_test.go (G13.1)
db := gorm.Open(sqlite.Open("file:TestFoo?mode=memory&cache=shared"))
db.Exec("PRAGMA busy_timeout = 5000")  // 在 shared-cache 下基本无效

for i := 0; i < 5; i++ {
    svc.RunAsync(ctx, req)  // ← 后台 worker 启动后会调 UPDATE
    // 下一次 INSERT 偶发失败
}
```

**alphahunter 影响范围**：

- 任何 service 层 SQLite 内存测试，只要 worker / 后台 goroutine 跟
  主测试 goroutine 写同一张表
- G12.3 之前的同步回测没有 worker，所以踩不到；G13.1 异步路径
  **直接踩中**

**绕开（不依赖 SQLite 改 driver）**：

1. 测试用 N=1 + `waitForTerminal(t, db, id, 2*time.Second)` 轮询
   代替 N=5 串行 —— 验证核心 contract（WaitGroup 阻塞、worker
   状态机正确），不验证并发
2. 文档 / GOTCHAS 显式说明"并发 INSERT 测试在 SQLite 不可靠，
   生产 MySQL + autocommit 行锁下并发安全"

**根治（不在 G13.1 范围）**：

- CI 跑真实 MySQL（docker-compose 起 service 容器），SQLite 只跑
  单 goroutine 单元测试
- 或换 SQLite WAL + 严格 connection pool，GORM driver 层加 retry

**排查路径（30 秒定位）**：

1. 跑测试看到 `database table is locked` 报错
2. 看是否用了 `cache=shared` + 多个 goroutine 写同一张表
3. 简化测试到 N=1 + 轮询验证 contract

**参考**：
- commit: alphahunter G13.1 `0112ee3`（backtest_service_test.go 注释）

---

## 异步 worker 不能继承 handler 的 request context

**陷阱**：HTTP handler 收到 `POST /async-run` 后立刻返回 202，但 worker
goroutine 跑 5 秒才完成。如果 worker 用了 `c.Request.Context()` 作
为 background context，**handler 返回的瞬间 request ctx 被取消，
worker 立刻被 cancel** —— 跑一半的 kline fetch / engine 被打断，行
永远停在 `running`。

**触发条件**：

```go
// service/backtest_service.go (G13.1, 已修)
func (s *BacktestService) RunAsync(ctx context.Context, req RunRequest) (*model.BacktestRun, error) {
    // ← ctx 是 handler 的 request ctx
    row := &model.BacktestRun{Status: "pending", ...}
    s.db.WithContext(ctx).Create(row)

    go func() {
        // ❌ 直接用外层 ctx —— handler 返回后 ctx 取消
        s.executeBacktest(ctx, req)
    }()
}

// 正确：
go func() {
    bgCtx := context.Background()  // ✅ detached
    s.executeBacktest(bgCtx, req)
}()
```

**alphahunter 影响范围**：

- 任何 service / worker goroutine 都不应继承 HTTP request ctx
- G13.1 是第一个真正启 worker goroutine 的 service，**先在这里踩，
  写好规范**

**绕开**：

- 启 goroutine 时**强制** `context.Background()` 或带 timeout 的
  `context.WithTimeout(context.Background(), 5*time.Minute)`
- 在 `executeAsyncRun` 入口明确注释 "使用 background ctx —— caller
  ctx 已取消"

**根治**：

- 引入 "long-running task ctx" 工厂函数，统一所有 worker 的 ctx
  来源，避免每个 service 重复判断
- 暂不在 G13.1 范围（一次只解决一个）

**排查路径（30 秒定位）**：

1. 行永远 `status='running'`，`finished_at` 为 NULL
2. 看 worker goroutine 启动处的 ctx 来源
3. 验证 `defer cancel()` 是否被过早调用

**参考**：
- commit: alphahunter G13.1 `0112ee3`（executeAsyncRun 注释
  "The background context is used because the caller's request
  context has already been cancelled by the time this runs"）

---

## graceful shutdown 必须 scheduler 先停，再 drain worker，最后 srv.Shutdown

**陷阱**：关停顺序错了会丢数据：

1. **srv.Shutdown 在前**：HTTP 关闭，正在 POST 的 client 拿到
   `connection closed`，但 worker 还在写 DB —— 如果 client 不知道
   job_id，永远查不到结果
2. **scheduler.Stop 在 worker drain 之后**：scheduler 关掉了，但
   已经在跑的 worker 没等，进程退出时 worker goroutine 被 OS kill，
   row 永远 `status='running'`

**触发条件**：

```go
// main.go (G13.1, 已修)
quit := <-quitCh
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()

// ✅ 正确顺序
if sched != nil { sched.Stop(ctx) }              // 1. scheduler 先停
if svc := global.AH_BACKTEST_SVC; svc != nil {
    svc.Wait()                                    // 2. drain in-flight workers
}
srv.Shutdown(ctx)                                 // 3. HTTP 最后关
```

**alphahunter 影响范围**：

- G3 scheduler 阶段已经有 scheduler.Stop，**顺序的 contract 没文档化**
- G13.1 加 worker drain 后顺序变成 3 步，每步的 rationale 都要可读

**绕开**：

- 固定三段式写顺序（注释里写明）
- 每加一个新 subsystem（worker / queue / cache warmer）都遵循同样顺序

**根治**：

- 抽象 `Lifecycle` interface（Start/Stop），每个 subsystem 实现，
  main.go 统一编排
- 暂不做（G13.x 累积到一定规模再抽象）

**排查路径（30 秒定位）**：

1. SIGTERM 后 row 永远 `running` → drain 顺序错了
2. SIGTERM 后 client 拿到 `connection closed` → srv.Shutdown 在前了

**参考**：
- commit: alphahunter G13.1 `9417475`（main.go graceful shutdown 注释）

---

## GORM AutoMigrate 加列幂等，但要求列在 struct 里 + 不删列

**陷阱**：GORM AutoMigrate 对**加列**幂等（已存在的表 ALTER TABLE ADD
COLUMN 不会重复执行），但**删列不删**（struct 里去掉字段，DB 列还在），
且**类型变更不自动迁移**。所以 model 加新字段时直接加进 struct 即可
—— G13.1 给 `BacktestRun` 加 `status` / `started_at` / `finished_at` /
`error_message` 时，存量 `backtest_runs` 表在第一次 AutoMigrate 时自动
ALTER 新列，老行的 status 走 default `'success'`，started_at /
finished_at / error_message 为 NULL —— 0 数据迁移脚本。

**触发条件**：

```go
// model/backtest.go (G13.1)
type BacktestRun struct {
    // ... G12.3 字段
    Status       string         `gorm:"column:status;size:16;not null;default:'success'"`
    StartedAt    *time.Time     `gorm:"column:started_at"`
    FinishedAt   *time.Time     `gorm:"column:finished_at"`
    ErrorMessage sql.NullString `gorm:"column:error_message;type:text"`
}

// server/main.go 的 AutoMigrate 列表已经有 BacktestRun ——
// 第一次启动 G13.1 代码时 GORM 自动 ALTER TABLE backtest_runs
// ADD COLUMN status VARCHAR(16) NOT NULL DEFAULT 'success',
// ADD COLUMN started_at DATETIME(3), ...
```

**alphahunter 影响范围**：

- **任何 phase 升级加 model 字段**，优先用 AutoMigrate，不要写 alembic
- 注意：删字段 / 改类型 / 重命名 = 写迁移脚本，不是 AutoMigrate 能干的

**绕开**：

- 加列：直接改 struct，AutoMigrate 自动加
- 删列：写 `ALTER TABLE ... DROP COLUMN ...` 显式迁移；GORM 不做
- 改类型：写显式 `ALTER TABLE ... MODIFY COLUMN ...`；GORM 不做
- 重命名：写显式迁移；GORM 不会把 `OldName` 自动 rename 成 `NewName`

**排查路径（30 秒定位）**：

1. 启动后看到 `ALTER TABLE` SQL → AutoMigrate 在跑
2. 表里没新列 → struct 字段忘了加 `gorm:"column:xxx"` tag
3. 默认值不对 → 检查 struct tag 的 `default:X` 是否带引号（string
   默认值要 `'x'`，int 不带）

**参考**：
- 已有 G12.6 那条 `MySQL ensureDatabase bootstrap 模式` gotcha
- AutoMigrate 列表：`server/main.go:71-89`

---

## WebSocket 升级连接不归 `srv.Shutdown` 管

**陷阱**：gorilla/websocket upgrade 后底层连接已 hijack，`net/http.Server.Shutdown`
不会再负责关闭这些连接。只写 `srv.Shutdown(ctx)` 会让浏览器 WS 连接挂到进程退出，
quote ticker 也可能继续往 hub 广播。

**触发条件**：

```go
// main.go (G13.2)
conn, _ := upgrader.Upgrade(c.Writer, c.Request, nil)
go client.WritePump()
client.ReadPump(...)

// ❌ 关停时只做：
srv.Shutdown(ctx)
```

**alphahunter 影响范围**：

- G13.2 `GET /ws/market` 实时行情连接
- 以后所有 WebSocket / SSE / hijacked connection 都同理

**绕开**：

```go
// ✅ shutdown 顺序里显式停 ticker + hub
if wsCancel != nil { wsCancel() } // QuotePushTick ctx done
if wsHub != nil { wsHub.Stop() }  // Hub closeAll clients
srv.Shutdown(ctx)
```

`Hub.Run(ctx)` 退出前必须 `closeAll()`，否则只有 ticker 停了，客户端连接仍活着。

**排查路径（30 秒定位）**：

1. SIGTERM 后浏览器 WS 面板迟迟不 close
2. 看 main.go shutdown 是否只有 `srv.Shutdown`
3. 看 hub.Stop / ctx cancel 是否会 close live clients，而不是只停 runloop

**参考**：
- G13.2 `server/core/wshub/hub.go` `closeAll()`
- G13.2 `server/main.go` WebSocket shutdown 注释

---

## Vite proxy 端口跨时代漂移

**陷阱**：前端 `vite.config.ts` 的 dev-server 代理端口必须严格对齐后端
**真实**监听端口；Python era 用 `:8000`（FastAPI uvicorn 默认），Go era 用
`:8888`。前后端启动顺序的"看不见的错位"导致 `npm run dev` 后所有 `/api/*`
请求拿到 `ECONNREFUSED` 或 proxy 报 `504 connect failed`，**UI 不报错只显示
空数据**，排查方向容易跑偏到 API 客户端或 Axios 拦截器。

**触发条件**：

```ts
// frontend/vite.config.ts (Python era)
server: {
  proxy: {
    '/api': { target: 'http://localhost:8000', changeOrigin: true },  // ← 旧
  },
},
```

切到 Go era 后没改 proxy target → 全 `ECONNREFUSED`。

**alphahunter 影响范围**：

| Phase | 时点 | 端口 | 状态 |
| --- | --- | --- | --- |
| Python era (≤2026-06) | FastAPI uvicorn | `:8000` | 已废 |
| G0.3+ | Gin server | `:8888` | 当前默认（AGENTS.md §3.2） |

任何新 worktree 在切到新 phase 后第一次跑前端联调都会撞一次。

**绕开（临时）**：

```ts
// frontend/vite.config.ts
proxy: { '/api': { target: 'http://localhost:8888', changeOrigin: true } }
```

改完必须 `npm run dev` 重启（Vite HMR 不重载 server.proxy）。

**根治（写在文档里）**：

AGENTS.md §3.2「后端代理」段已经把 `:8888` 钉死，新人按文档走不踩。
**务必在 PR 描述里写「Vite proxy 端口检查」**，明确告诉 reviewer 已对齐
8888。

**排查路径（30 秒定位）**：

```bash
# 1. 后端到底在哪？
lsof -iTCP:8888 -sTCP:LISTEN 2>/dev/null | head -3
lsof -iTCP:8000 -sTCP:LISTEN 2>/dev/null | head -3

# 2. 后端 curl 直连
curl -s http://localhost:8888/health   # Go era 应返回 200 + ok

# 3. 前端浏览器 Network 看 /api/* 实际请求
#   状态码 ENOTFOUND / ECONNREFUSED → proxy 端口错
#   状态码 404 + html → proxy 通了但路由没注册（另查 router.go）
#   状态码 200 + 空 body → 后端通了，前端 API 客户端解析错
```

**参考**：
- `frontend/vite.config.ts:32`（Go era 真实端口）
- AGENTS.md §3.2
- commit: alphahunter `9224cf0` `fix(frontend): Vite proxy port`

---

## MySQL 自动建库的 DSN bootstrap 模式

**陷阱**：alphahunter 启动时如果 `mysql.dsn` 指定的 database 不存在，
**不会**直接报错退，而是先 parse DSN → strip DBName → 用裸 server DSN
连接 → 手动跑 `CREATE DATABASE IF NOT EXISTS` → 再用全 DSN 连一次。
这跟 `go-sql-driver/mysql` 的 `?createDatabaseIfNotExist=true` native
option 是两套机制，开发者直觉以为 GORM 帮你兜底，但实际兜底来自
`ensureDatabase()`。

**触发条件**：

```go
// server/initialize/gorm.go:96 ensureDatabase
func ensureDatabase(dsn string) error {
    cfg, _ := goMysql.ParseDSN(dsn)
    if cfg.DBName == "" {
        return fmt.Errorf("dsn has no database name; cannot auto-create")
    }
    cfg.DBName = ""                                         // ← 裸 server
    bootstrapDSN := cfg.FormatDSN()
    conn, _ := sql.Open("mysql", bootstrapDSN)
    defer conn.Close()
    conn.SetConnMaxLifetime(10 * time.Second)
    if err := conn.Ping(); err != nil { ... }
    stmt := fmt.Sprintf(
        "CREATE DATABASE IF NOT EXISTS `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci",
        dbName,
    )
    conn.Exec(stmt)                                         // ← 手动建库
    // 再用全 DSN 连一次
}
```

G12.6 引入并启用。任何新 phase + 新 DB（如 G5 / G7）的 local dev 流程都依赖
它，包括：

- `make run` / `go run .`（开发）
- `docker compose up`（CI / 生产）
- 备份恢复场景（旧 DB 名被改了）

**绕开（target 端处理）**：

- 用户权限不足（实际开发用户是 root，无所谓）
- dsn 含 `?charset=utf8mb4&parseTime=True&loc=Local` → bootstrap DSN 仍带
  这些参数；DSN 里**别**带 `multiStatements=true` 之类敏感项，免得在
  bootstrap 时被回放
- dsn 中 DBName 含反引号 → 被 ReplaceAll 兜底，安全

**根治（关掉自动建库，不推荐）**：

目前 **没有** `db.skip_init: true` 这个 config 开关。如果未来想要，得手
动 disable `ensureDatabase` 调用，并在文档里说清楚"DB 必须预先建好"。

**排查路径（30 秒定位）**：

启动报 `create database "alphahunter": Error 1044: Access denied` → 用户的
CREATE 权限被回收，**不是** GORM 也不是 `?createDatabaseIfNotExist` 的锅：

```bash
# 1. 用 root 跑一次 ensureDatabase 看 bootstrap DSN 能不能连
mysql -h 127.0.0.1 -P 3306 -uroot -p \
      -e "CREATE DATABASE IF NOT EXISTS alphahunter CHARACTER SET utf8mb4;"

# 2. 启动 server 看 logs（应含 "database ensured"）
go run . 2>&1 | grep -i 'database ensured'
```

如果 `2.` 没打日志，说明 `ensureDatabase` 根本没被调用 → 那大概率是
`cfg.db_name` 为空，请检查 `config.yaml` 的 `mysql.dbname`。

**参考**：
- `server/initialize/gorm.go:82-134` (`ensureDatabase`)
- `server/initialize/gorm.go:18-23`（导入说明）
- ARCH §3.1 启动顺序第 6 步

---

## [占位] 更多 gotcha 待 append

新发现直接加在下方，按"陷阱 / 触发条件 / 影响范围 / 修法 / 参考"五段写。