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

## WS hub `bus_type=redis` 切换前必须先确认 Redis 端可达

**陷阱**：G14.1 引入 `wshub.MessageBus` interface 切 `bus_type=redis` 时，
backend 启动时 `ws_hub_manager.go` 立即 `Subscribe(bus_channel)`。如果
Redis 端不可达（密码错 / 网络断 / channel 名拼错），**Subscribe 阻塞
init 流程**或悄无声息丢消息（取决于 driver 行为），不会有 panic，但
后续所有 tick 都不会跨 pod 推送。

**触发条件**：

```yaml
# config.yaml
ws:
  bus_type: "redis"
  bus_channel: "ws.quote"     # ← 拼写错也会"看似 OK"
# Redis 端 down 或密码错
```

**alphahunter 影响范围**：

- G14.1 之后所有 multi-replica 部署（G13.9.2 scale.sh 起 ≥2 副本）
- 单 pod 跑没事（`bus_type=inmemory` 默认）

**绕开**：

- 启动 backend 后 curl `/api/v1/health` 看 ws_hub status 字段：
  ```json
  {"ws_hub": {"bus_type": "redis", "subscribers": 0, "errors": 1}}
  ```
  `errors > 0` → Subscribe 失败
- `docker compose logs backend | grep wshub` 看启动时 bus 初始化日志
- dev 验：先起 redis 容器（`docker compose up -d redis`），再起 backend

**根治**：

启动时给 `ws.bus_type=redis` 加显式 health check：Subscribe 失败时返回
非 0 exit code（防止 backend 看似 OK 但 ws hub 实际静默死掉）。G14.1
未做（按 fail-open 同 G14.2 哲学：bus 不可用不阻塞 server 启动，由
monitor 告警后续补）。

**排查路径（30 秒定位）**：

```bash
# 1. 确认 Redis 可达
docker compose exec redis redis-cli ping
# 期望 PONG

# 2. 确认 channel 一致（backend subscribe + 推送都用同一个）
docker compose exec redis redis-cli pubsub channels '*'
# 期望含 ws.quote

# 3. backend 日志看 bus 初始化
docker compose logs backend | grep -i 'wshub\|bus\|subscribe'
```

**参考**：
- `server/core/wshub/bus.go`（InMemoryBus / RedisBus 实现）
- `server/initialize/ws_hub_manager.go`（启动时 Subscribe）
- G14.1 commit `474f05e`

---

## Redis SETNX 锁 fail-open 模式：Redis down 时多 pod 重复执行

**陷阱**：G14.2 jobs 加 Redis SETNX 锁防 multi-pod 重复跑 job。但当
Redis 不可达时 `lock.TryAcquire()` 走 fail-open：log warn + 直接允许
执行（**强制 proceed**），不阻塞 cron。设计哲学是"notify 重复比 cron
停更可接受"。

**触发条件**：

```go
// server/jobs/lock.go:RedisLock.TryAcquire
func (l *RedisLock) TryAcquire(ctx context.Context, key string, ttl time.Duration) (bool, error) {
    ok, err := l.client.SetNX(ctx, key, "1", ttl).Result()
    if err != nil {
        log.Warnf("redis lock unavailable, fail-open: %v", err)
        return true, nil   // ← fail-open：返回 true（不阻塞）
    }
    return ok, nil
}
```

**alphahunter 影响范围**：

- G14.2 之后所有 scheduler job（kline_sync / quote_sync / forecast_batch / ...）
- Redis down → 所有 multi-pod job 都重复跑

**绕开**：

- 监控 Redis 健康（G13.6.2 已加 `go_redis_pool_*` 指标；G13.7 alert
  还没覆盖 Redis-down，独立 alert 待补）
- 跑单 pod 时（`./scripts/scale.sh backend 1`）fail-open 不会触发重复
- 关键 job（forecast_batch）db 写入用 unique key 兜底（`predictions` 表
  ts_code + forecast_date 唯一约束）

**根治（关 fail-open，不推荐）**：

加 `lock.fail_open: false` config 开关，Redis down 时直接返回 error 不跑
job。生产场景更在乎"数据正确性"时考虑切。

**排查路径**：

```bash
# 1. 看 backend 日志是否有 fail-open warn
docker compose logs backend | grep 'fail-open'

# 2. 看 Redis 是否健康
docker compose exec redis redis-cli ping

# 3. 看 job 重复执行（DB 落库数量）
# 比如 predictions 表同 (ts_code, forecast_date) 多个 row → 锁没生效
mysql -e "SELECT ts_code, forecast_date, COUNT(*) FROM predictions GROUP BY 1,2 HAVING COUNT(*)>1"
```

**参考**：
- `server/jobs/lock.go:TryAcquire`（fail-open 逻辑）
- `server/jobs/lock_test.go`（mock Redis 失败 case）
- G14.2 commit `daf63cd`

---

## 后端 `GetKline` 不支持 `limit` 参数；前端必须 start/end + 自己截取

**陷阱**：前端 G15.2 调 `/v1/stocks/:tsCode/kline?period=daily&limit=60`
期望后端返回最近 60 个 daily bar。**但后端 `GetKline` handler 不读
`limit` 参数**，只接 `start` + `end` + `period`。前端传 `limit` 是
silent ignored，返回的是 start~end 范围内**所有** daily bar，可能数百个。

**触发条件**：

```bash
# 前端调（看似正确）
curl 'http://api/v1/stocks/600519.SH/kline?period=daily&limit=60'
# 后端实际：忽略 limit，返回 start~end 范围内所有 bar（可能 250+）
```

**alphahunter 影响范围**：

- G15.2 sparkline 接真数据（`api/sparkline.fetchSparkline`）
- 任何想"分页"取 K 线的客户端

**绕开（前端侧）**：

```ts
// fetchSparkline 实现：start = today - 90 days，前端 slice(-60)
const end = new Date()
const start = new Date()
start.setDate(start.getDate() - Math.ceil(points * 1.5))  // 60 → 90 天
const resp = await fetchKLine(code, {
  freq: 'daily',
  start: formatDate(start),
  end: formatDate(end),
})
return resp.points.map(p => p.close).slice(-points)  // ← 截取最后 60
```

**根治（后端侧）**：

`GetKline` handler 加 `limit` 解析（1-500，clamp），service 层
`getKlineDaily` 调 `db.Limit(N).Order("trade_date desc")`。owner 后续
如果要做"分页"再加。

**排查路径**：

```bash
# 1. 直接调后端看返回数量
curl 'http://api/v1/stocks/600519.SH/kline?period=daily' | jq '.count'
# 期望 < 60（如果 DB 只存 30 天 daily）；实际可能 250+

# 2. 看前端 network 请求
# 如果 start/end 是空 → fetchKLine 没传日期范围 → 拉全量
```

**参考**：
- `server/api/v1/market.go:GetKlineHandler`（start/end/period 解析，无 limit）
- `server/service/market_service.go:getKlineDaily`（无 limit 应用）
- G15.2 commit `dc329f0` + `frontend/src/api/sparkline.ts`

---

## tseslint flat config `recommended` 是 `files=ALL`，会覆盖 `.vue` 的 vue-eslint-parser

**陷阱**：G15.3 装 `typescript-eslint` 后用 `tseslint.configs.recommended`
配 ESLint v9 flat config。该 config 内部 `[0] base` 块 `files=ALL`，
设 `languageOptions.parser = tseslint.parser`，**会覆盖 `.vue` 文件的
`vue-eslint-parser`**。结果：所有 .vue 文件解析失败（`'>' expected`）。

**触发条件**：

```js
// eslint.config.js
import tseslint from 'typescript-eslint'
export default [
  ...pluginVue.configs['flat/recommended'],  // .vue 走 vue-eslint-parser
  ...tseslint.configs.recommended,            // ❌ base 是 files=ALL，覆盖 .vue parser
]
// 跑 eslint . → 16 个 .vue 文件报 "Parsing error: '>' expected"
```

**alphahunter 影响范围**：

- G15.3 ESLint v9 migration 阶段
- 任何想"在 Vue + TS 项目"用 tseslint recommended 的场景

**绕开（map 限范围到 .ts/.tsx）**：

```js
// eslint.config.js（正确写法）
...tseslint.configs.recommended.map((c) => ({
  ...c,
  files: ['**/*.ts', '**/*.tsx'],
})),
// .vue 走 vue-eslint-parser；<script lang="ts"> 内部 TS 走 tseslint parser
// （在下面单独配 parserOptions.parser）
{
  files: ['**/*.vue'],
  languageOptions: {
    parserOptions: {
      parser: tseslint.parser,
      extraFileExtensions: ['.vue'],
    },
  },
},
```

**根治**：

typescript-eslint v8 暂无"自动避让 .vue"选项；map + 单独 .vue block
是当前唯一干净写法。

**排查路径**：

```bash
# 1. 跑 eslint 看是否 16 个 .vue 文件都报 "Parsing error: '>' expected"
npx eslint . 2>&1 | grep "Parsing error" | wc -l

# 2. 看 .vue 用的 parser
# 跑 ESLINT_USE_FLAT_CONFIG=true npx eslint --print-config src/App.vue | jq '.parser'
# 期望含 "vue-eslint-parser"

# 3. 看 tseslint 用了哪个 config 块
node -e "const t = require('typescript-eslint'); console.log(t.configs.recommended.map(c => c.name))"
# 期望 ['typescript-eslint/base', 'typescript-eslint/eslint-recommended', 'typescript-eslint/recommended']
```

**参考**：
- `frontend/eslint.config.js`（正确写法参考）
- G15.3 commit `5175731`（含踩坑过程 commit message）

---

## 主题切换 FOUC：main.ts 加载前必须内联脚本设 data-theme

**陷阱**：G15.4 引入 light theme + sidebar 切换按钮。理论上 Pinia store
在 main.ts mount 时读 localStorage 设 data-theme 即可。但 main.ts 是
ES module 加载（async），HTML 解析到 `<script type="module">` 后**先**
画首帧（白底闪）**再**执行 main.ts，期间用户看到 dark → light 切换时的
"白屏闪烁"（FOUC，Flash of Unstyled Content）。

**触发条件**：

- 用户之前选 light theme → reload 页面
- main.ts 加载延迟（网络 / chunk 拆分 / first paint 之前）
- 用户看到"瞬间白屏 → 闪到深色 → 再切浅色"

**alphahunter 影响范围**：

- G15.4 light theme 引入后所有 theme-aware 页面
- 切 theme 时不闪（store 同步设），reload 时闪（main.ts 之前没设）

**绕开（内联脚本防 FOUC）**：

```html
<!-- frontend/index.html <head> 里 -->
<script>
  (function () {
    try {
      var stored = localStorage.getItem('alphahunter.theme');
      var theme = (stored === 'dark' || stored === 'light' || stored === 'system') ? stored : 'system';
      var resolved = theme;
      if (theme === 'system') {
        resolved = window.matchMedia('(prefers-color-scheme: light)').matches
          ? 'light' : 'dark';
      }
      document.documentElement.setAttribute('data-theme', resolved);
      document.documentElement.style.colorScheme = resolved;
    } catch (e) {
      document.documentElement.setAttribute('data-theme', 'dark');
    }
  })();
</script>
```

**根治**：

用 SSR（vite-plugin-ssr / Nuxt）把 theme 渲染到 server side，避免客户端
异步加载。alphahunter 是 SPA，短期不上 SSR。

**排查路径**：

```bash
# 1. DevTools Network 录 reload，看 main.ts chunk 加载时机
# 期望 main.ts 加载 < 100ms（首帧前）

# 2. Performance 录 reload，看 paint 时间
# 期望 FP (First Paint) 之前 data-theme 已设

# 3. 手动验证：disable JS → 看页面背景色
# DevTools → Settings → Disable JavaScript → reload
# 期望背景色 = 之前设的 theme（不是 dark 默认）
```

**参考**：
- `frontend/index.html`（内联脚本）
- `frontend/src/main.ts`（useThemeStore() 在 router 之前同步初始化）
- `frontend/src/stores/theme.ts`（`applyDomTheme` 同步写 data-theme）
- G15.4 commit `1154325`

---

## G16 行情同步：上游分页、历史域名、限速和作业状态必须成套处理

**陷阱**：

- Eastmoney 股票列表接口即使传入更大的 `pz`，单页仍可能最多返回 100 条；应以 `data.total` 为分页终点，并对分页结果按证券代码去重。未达到 `total` 前出现空页应视为上游异常，不能静默结束。
- 日 K 历史数据需走 `push2his.eastmoney.com`，并携带当前可用的 `ut`、`klt=101` 与 `fqt=1`；列表域名或过期令牌可能只返回空数据而没有明显 HTTP 错误。
- 全市场 K 线同步必须在每个股票请求启动前至少间隔 150ms，并为整次作业保留 30 分钟超时，避免短时间打爆上游或被限流。
- 部分股票失败时，已成功的数据仍应落库，但作业必须返回聚合错误；这样 `job_log` 才会标记为失败并保留失败证券明细，不能用“有部分成功”掩盖数据缺口。
- 调度器启用 `cron.WithSeconds()` 后使用 6 段 cron 表达式。分钟级任务首段必须写 `0`；首段写 `*` 会变成每秒执行，并可能形成重叠同步。

**触发条件**：新增或调整股票列表、历史行情、实时行情同步，或修改调度器 cron 配置时。

**影响范围**：`stock_list_sync`、`kline_sync`、`quote_sync`、调度任务持久化配置及 `job_log` 的成功/失败语义。

**绕开 / 根治**：

1. 股票列表按上游实际页容量翻页，以 `total` 校验完整性，合并后按代码去重。
2. 历史行情固定使用专用历史域名和已验证参数；上游空响应要返回可观测错误。
3. K 线作业采用 150ms 启动间隔、30 分钟超时和失败明细聚合，保留已成功批次。
4. 所有市场同步任务启用 `SkipIfStillRunning`，避免手动触发与定时触发重叠。
5. 对持久化的旧 quote cron 自动迁移为 `0 * * * * *`，并在新增 6 段表达式时检查秒字段。

**排查路径**：先查看最新 `job_log` 的状态、错误消息和处理数量，再核对 `stock`、`kline_daily`、`quote_realtime` 的总量、证券覆盖数与最新时间；不要只以 HTTP 200 或页面显示“WS 已连接”判断同步成功。

**参考**：G16 数据同步修复，提交 `30be4c5`、`013c9be`、`f3d2283`。

## G16 行情同步：上游分页、历史域名、限速和作业状态必须成套处理

**陷阱**：

- Eastmoney 股票列表接口即使传入更大的 `pz`，单页仍可能最多返回 100 条；应以 `data.total` 为分页终点，并对分页结果按证券代码去重。未达到 `total` 前出现空页应视为上游异常，不能静默结束。
- 日 K 历史数据需走 `push2his.eastmoney.com`，并携带当前可用的 `ut`、`klt=101` 与 `fqt=1`；列表域名或过期令牌可能只返回空数据而没有明显 HTTP 错误。
- 全市场 K 线同步必须在每个股票请求启动前至少间隔 150ms，并为整次作业保留 30 分钟超时，避免短时间打爆上游或被限流。
- 部分股票失败时，已成功的数据仍应落库，但作业必须返回聚合错误；这样 `job_log` 才会标记为失败并保留失败证券明细，不能用“有部分成功”掩盖数据缺口。
- 调度器启用 `cron.WithSeconds()` 后使用 6 段 cron 表达式。分钟级任务首段必须写 `0`；首段写 `*` 会变成每秒执行，并可能形成重叠同步。

**触发条件**：新增或调整股票列表、历史行情、实时行情同步，或修改调度器 cron 配置时。

**影响范围**：`stock_list_sync`、`kline_sync`、`quote_sync`、调度任务持久化配置及 `job_log` 的成功/失败语义。

**绕开 / 根治**：

1. 股票列表按上游实际页容量翻页，以 `total` 校验完整性，合并后按代码去重。
2. 历史行情固定使用专用历史域名和已验证参数；上游空响应要返回可观测错误。
3. K 线作业采用 150ms 启动间隔、30 分钟超时和失败明细聚合，保留已成功批次。
4. 所有市场同步任务启用 `SkipIfStillRunning`，避免手动触发与定时触发重叠。
5. 对持久化的旧 quote cron 自动迁移为 `0 * * * * *`，并在新增 6 段表达式时检查秒字段。

**排查路径**：先查看最新 `job_log` 的状态、错误消息和处理数量，再核对 `stock`、`kline_daily`、`quote_realtime` 的总量、证券覆盖数与最新时间；不要只以 HTTP 200 或页面显示“WS 已连接”判断同步成功。

**参考**：G16 数据同步修复，提交 `30be4c5`、`013c9be`、`f3d2283`。

---

## G16 筹码：百分比与小数的单位边界要在 service 层一处集中

**陷阱**：`KlineDaily.TurnoverRate` 存的是百分比（如 5.5 表示 5.5%），
而 `indicator.ChipBar.Turnover` 期望的是小数（如 0.055）。如果混用
单位，要么换手率被放大 100 倍（"5.5" 衰减成 `1 - 5.5 = -4.5` 意味着
历史筹码翻倍爆掉），要么几乎不衰减（0.055 当百分比 = 0.00055）。

**触发条件**：

- 新增读 `KlineDaily.TurnoverRate` 的 service / handler
- 写新的 indicator 计算（任何用换手率衰减的算法）
- 改 `service.ChipBarInput` 的 `turn / 100` 那一行

**影响范围**：

- 任何用换手率做加权 / 衰减的指标（G16 筹码分布，未来 G16.x 主力资金流 / 量价背离等都可能踩）

**绕开（最小侵入）**：

- 所有把 `KlineDaily.TurnoverRate` 转成小数的工作都走 `service.ChipBarInput` 一处；不要在 handler / job / 其它 service 里再写一遍 `* 0.01`
- 在 indicator 包内统一假设输入是小数（跟 `KlineDaily.Close / High / Low` 的 decimal 无关）；这是 indicator 的隐式 contract

**根治（未来 refactor）**：

- 把 `TurnoverRate` 改成 `*float64`（null = unknown）而不是 `decimal.NullDecimal`；或在 model 层加一个方法 `func (k *KlineDaily) TurnoverFraction() *float64` 把单位转换封进 model
- 在 GORM tag 写注释：`**stored as percentage (0..100), convert to fraction at the service boundary**`

**参考**：G16.1 `service/chip_service.go` 的 `ChipBarInput`，提交 `ec829dd`。

---

## G16 筹码：indicator 包零外部依赖是设计原则，不是巧合

**陷阱**：如果为了"省事"让 `indicator/chip.go` 直接 import `model.KlineDaily`
或 `decimal.NullDecimal`，会立刻炸掉三层：
1. 单元测试必须拉真 DB（GORM + decimal 都是强 DB 依赖）
2. 跨 DB 类型差异（MySQL `decimal(8,4)` vs SQLite NUMERIC，indicator 不该关心）
3. benchmark 必须走真实数据结构，sanity check 噪声大

**触发条件**：

- 改 `indicator/chip.go` 签名从 `[]ChipBar` 变 `[]model.KlineDaily`
- 在 indicator 包内 `import "alphahunter/model"` 或 `alphahunter/source`
- 在 indicator 单测里 `setupTestDB` 启动 GORM

**影响范围**：

- 整个 `server/indicator/` 包
- 任何未来纯算法包（如果破窗先例）

**绕开**：在 service 层做 `model → indicator value type` 转换（参考 `service.ChipBarInput`）。indicator 包**只**依赖 stdlib + 它自己内部的子包（`indicator/signal.go` / `pattern.go` 可互相 import）。

**根治**：

- 在 indicator 包的 doc comment 里钉一句"no I/O, no GORM, no globals"（已有部分）
- 未来加新算法包沿用同样约束：先定义纯值类型（如 `KlineBar` / `FeatureVec`），service 层做转换
- code review 时拦：indicator 包 import path 里出现 `alphahunter/model` / `alphahunter/source` / `gorm.io` / `sql` / `shopspring` 都拒

**参考**：G11 indicator 包 + G16.0 chip 包 doc comment，提交 `dbe0a99`。

---

## G16 筹码：多副本并发下 `CalculateAndUpsert` 存在写竞态

**陷阱**：`service.upsert` 走"先 SELECT 是否存在 → 不存在 Create / 存在 Save"
两段式，**不是 atomic**。G14.2 multi-replica 部署下，两个 pod 同一时间
跑 `chip_distribution_sync`（即使 G14.2 分布式锁兜底，锁 TTL 兜底失效
或 cron 触发跟手动触发重叠），可能都走到 SELECT → 都 NotFound → 都
Create → 同一 `(ts_code, as_of)` 出现两行。

**触发条件**：

- 部署 G13.9.2 multi-replica backend
- 同一交易日多个 pod 同时跑 chip distribution sync（或 cron + 手动触发重叠）
- DB 是 MySQL 但缺 unique index（`chip_distribution_results` 当前只有非唯一 composite `idx_cdr_code_asof`）

**影响范围**：

- `chip_distribution_results` 表可能多写一行，duplicate (ts_code, as_of)
- `GetLatest` 用 `ORDER BY as_of desc, id desc LIMIT 1` 两条都可能命中（id 不同），不可预测
- `chip_distribution_sync` job_log records_affected 虚高

**绕开（暂不根治）**：

- G14.2 分布式锁在锁有效期内是唯一保护；TTL 兜底时间够长（默认 1h）覆盖 chip 跑完（10 min 远小于 1h）
- `SkipIfStillRunning` 配置在 manual 触发路径已启用
- 自前**别**手动同时触发 `chip_distribution_sync` + 等 cron 触发

**根治（G16.7 计划）**：

- 给 `chip_distribution_results` 加 `UNIQUE (ts_code, as_of)` 索引（GORM tag 改 `uniqueIndex:uk_cdr_code_asof,priority:3`）
- service.upsert 改 `clause.OnConflict{Columns: [...], DoUpdates: ...}` 走 DB atomic upsert
- 测试：SQLite 加 `CREATE UNIQUE INDEX`（已有 `setup_test.go` 模式可参考），MySQL `db.AutoMigrate` 自动建

**参考**：G16.1 `service/chip_service.go` `upsert` 注释 + 提交 `ec829dd`；G16.3 `jobs/chip_distribution_sync.go` 锁语义，提交 `a1cf971`。

---

## G16 调度：`ResolveJobFunc` 顶部 `deps.Mgr == nil` 早 return 是隐藏 trap

**陷阱**：`jobs.ResolveJobFunc` 顶部 `if deps.Mgr == nil { return nil, false }` 早 return。这意味着任何**不直接用 source manager 的 service-only job**
（`forecast_batch` / `snapshot_daily` / `daily_analysis` / `chip_distribution_sync`）
在 `deps.Mgr` 为 nil 时都被挡，不会被注册到 cron。

生产环境 `main.go` 总在 `InitSourceManager` 之后调 `InitSchedulerConfigService`，所以**现状不会触发**。但如果未来出现：
- 测试场景里只 wire service 不 wire mgr
- 运维手动 disable 全部 data_source（`config.data_source.enabled = false`）
- 新增"零依赖"service-only job（无 source / 无 notify / 无 analysis）

这些路径下所有"service-only" job 会**静默不注册**，没有日志告警。

**触发条件**：

- 写新 job 时跟着 switch case 抄"deps.Mgr nil → skip"的模式，**没意识到这是个隐藏前置条件**
- `Initialize` 调用顺序改了，`AH_SOURCE_MGR` 在 `AH_*_SVC` 之前没建好

**影响范围**：

- `forecast_batch` / `snapshot_daily` / `daily_analysis` / `chip_distribution_sync` 四个 service-only job
- 任何未来同样模式的 job

**绕开（测试用）**：

- 写新 job 的 `ResolveJobFunc` 测试时，必须构造 `deps.Mgr` 哪怕是 nil（`ResolveJobFunc` 会早 return）。如果只想测"service 不为 nil 时 resolver 返 ok"，要在测试里 mock source.Manager（用 `source.NewManager(&mockSource{...}, nil, nil)`）

**根治（架构层 refactor，留 follow-up）**：

- 把 `if deps.Mgr == nil` 移到 switch case 内部（按需检查）；`stock_list_sync` / `kline_sync` / `quote_sync` / `index_list_sync` / `industry_sync` / `financial_sync` 六个真用 mgr 的 case 各加一次，其他 case 删
- 或在 `DispatchDeps` 注释里钉一句："all jobs that don't read source.Manager must still document that nil-Mgr behavior in the resolver is a no-op skip, not a panic"

**参考**：G16.3 `jobs/chip_distribution_sync_test.go` 的 `TestDispatch_ChipSyncResolvesWhenSvcWired` 注释 + 提交 `a1cf971`；`jobs/dispatch.go:67-71` 顶部 guard。

---

## G17 上游 endpoint URL 是凭印象写的，dev 部署前必须手验

**陷阱**：G17.1 / G17.2a 接东方财富的两个端点都是**凭印象 + 通用 eastmoney 路径模板**写的，dev 第一次跑 `top_list_sync` / `zt_pool_sync` 大概率直接 `404` / `403` / 拿到非预期 schema。

- 实际写的是：
  - Top-list：`https://datacenter-web.eastmoney.com/api/data/v1/get?reportName=RPT_MUTUAL_STOCK_HOLDRANKS&columns=SECUCODE,...&filter=(TRADE_DATE='YYYY-MM-DD')&pageSize=1000`
  - Zt-pool：`https://push2his.eastmoney.com/api/qt/clist/get?pn=1&pz=500&fid=f3&po=1&fs=m:0+t:6,m:0+t:80,m:1+t:2,m:1+t:23&fields=f12,f14,f3,f2,f5,f6,f20`
- 真实部署时**至少有 3 个常变点**会破：
  1. datacenter / push2his 域名偶尔换子域（`datacenter-web` ↔ `datacenter` ↔ `datacenter.eastmoney.com`）
  2. `columns` 列表大小写、字段名（`SECUCODE` vs `SECURITY_CODE`）东方财富改过
  3. `RPT_MUTUAL_STOCK_HOLDRANKS` 报告名偶尔加版本号（`_v2` / `_2024`）

**触发条件**：

- G17.3 第一次在 dev / 真实环境跑 nightly job
- dev 部署时 owner 还没手验过 endpoint

**影响范围**：

- `top_list` / `zt_pool` 两张表为空 → 前端 G17.5 全空态
- 错误不会 fail job（`source.ErrNoData` 当 success-with-0-rows 返），所以**静默 0 数据**，不会触发 `job_log` 告警

**绕开**：

- dev 部署前**手动 curl** 这两个 URL 各一次（带真实日期），确认返回 JSON 结构跟 Go 解析对得上
- 如果 schema 改了，**只改 JSON unmarshal 的 `json:"..."` tag**，不要改字段名（会扩散到 model / service / API / 前端 TS interface）

**根治**：

- 写 `golden file` test：跑一次真实环境，把 response 落到 `testdata/top_list_sample.json` 之类的文件，unit test 跑 `httptest.NewServer` mock 这个 golden file（已有 `client.go` 的 `GetURL` 模式可复用）
- 加 `FetchTopList` / `FetchZtPool` 的 health check（在 cron job 启动时打一次 1-day 探针，失败就发 alert）

**参考**：G17.1 / G17.2a 提交 `19d26a5` / `3e17f03`；`source/akshare/stock_lhb.go:12-26`（URL hardcode 区），`source/akshare/stock_zt_pool.go:14-28`。

---

## G17.2b multi-replica upsert 竞态 — G16.7 升级时一并处理

**陷阱**：`service.TopListService.upsert` / `service.ZtPoolService.upsert` 走"先 SELECT 是否存在 → 不存在 Create / 存在 Save"两段式（**不是 atomic**），跟 G16.1 `ChipService.upsert` 同样的模式。G14.2 multi-replica 部署下，两个 pod 同一时间跑 nightly job（或 cron + 手动 trigger 重叠），可能都走到 SELECT → 都 NotFound → 都 Create → 同一 natural key 出现两行。

- `top_list` 当前只有非唯一 composite `idx_tl_code_date`（priority 1: ts_code, priority 2: net_buy_actor），缺 UNIQUE
- `zt_pool` 当前只有非唯一 composite `idx_zp_code_date`，缺 UNIQUE
- natural key：top_list = `(ts_code, trade_date, COALESCE(net_buy_actor, ''))`；zt_pool = `(ts_code, trade_date)`

**触发条件**：

- 部署 G13.9.2 multi-replica backend
- 同一交易日多个 pod 同时跑 `top_list_sync` / `zt_pool_sync`
- DB 是 MySQL 但缺 unique index

**影响范围**：

- `top_list` / `zt_pool` 表可能多写一行 duplicate
- `GetByDate` / `GetByCode` 用 `LIMIT N` 可能重复返回同一行
- nightly job `job_log.records_affected` 虚高

**绕开（暂不根治）**：

- G14.2 分布式锁 + `SkipIfStillRunning` 配置（同 G16 筹码）
- 自前**别**手动同时触发 top_list_sync / zt_pool_sync + 等 cron 触发

**根治（G16.7 计划 — 覆盖三张表）**：

- `top_list` 加 `UNIQUE INDEX uk_tl_code_date_actor (ts_code, trade_date, net_buy_actor)`，**注意 NULL 处理**：`net_buy_actor` 为 NULL 时 MySQL 视为不同值，多个 NULL 行不算重复；要么用 COALESCE 表达式索引（MySQL 8 functional index），要么把空 actor 改成空字符串
- `zt_pool` 加 `UNIQUE INDEX uk_zp_code_date (ts_code, trade_date)`
- 三张表（chip_distribution_results / top_list / zt_pool）一起改 `service.upsert` 走 `clause.OnConflict{Columns: [...], DoUpdates: ...}` DB atomic upsert
- 测试：SQLite 加 `CREATE UNIQUE INDEX`（已有 `setup_test.go` 模式），MySQL `db.AutoMigrate` 自动建

**参考**：G17.2b 提交 `383cc0d`；G16.7 已有 gotcha "G16 筹码：多副本并发下 `CalculateAndUpsert` 存在写竞态"，G17 这一波是同模式的 follow-up。

---

## G17 前端：`decimal.NullDecimal` wire 格式 — set=string，unset=omitted，不是 `null`

**陷阱**：Go 端 `model.TopList.Close` 是 `decimal.NullDecimal` 带 `json:"close,omitempty"`：

- 当 `Valid=true`：JSON 序列化为字符串（`"close": "1234.5600"`）
- 当 `Valid=false` 且 `Decimal=0`（即 zero value）：`omitempty` 触发，**字段直接从 JSON object 里消失**（不是 `"close": null`）

前端如果写 `interface { close: string | null }` 然后用 `row.close.toFixed(2)`，遇到 unset 行会 NPE 崩在 `.toFixed`。如果写 `close: number` 也不行 — 实际拿到的是字符串，得 `Number(row.close)`。

**触发条件**：

- 新接 G17 任何后端返回的 decimal 字段（top_list 的 close / amount / net_amount / l_buy / l_sell；zt_pool 的 price / amount / limit_amount / limit_count）
- 改 chip / financial / kline 的前端 TS interface 加新 decimal 字段

**影响范围**：

- G17.5 所有 top_list / zt_pool 页面 + panel
- 未来 G17.x 任何 decimal 字段前端渲染

**绕开**：

- 前端 interface 写 `close?: string | null`（`?` 处理 omitted，`| null` 处理万一后端改 tag）
- 渲染时统一走 `toNum(row.close)`（G17.5 已写好 helper，定义在 `api/top_list.ts` 和 `api/zt_pool.ts`，各一份避免循环 import），返 `number | null`
- UI `—` 兜底：`row.close == null ? '—' : fmtMoney(toNum(row.close))`

**根治（架构层 — 大改）**：

- 后端统一 `nullDecToFloatPtr` 把所有 decimal 字段转成 `*float64`（chip handler 已这么做，`api/v1/chip.go:131-141`），前端 interface 直接 `close: number` 但 unset 时是 `undefined`（`*float64` 序列化为缺失字段）
- 缺点：丢精度（float64 vs decimal 字符串），且 chip / top_list / zt_pool 三处不复用
- 更好的根治：保留 decimal 字符串，**前端用 zod / valibot 校验** wire schema 强制类型，编译期防 `null.toFixed()` 之类的 bug

**参考**：G17.5 提交 `ecb239f`；`frontend/src/api/top_list.ts:32-46` 的 `toNum` 实现；G16.2 chip handler 的 `nullDecToFloatPtr` 备选方案。

---

## G17 数据源 host 用 `var` 而非 `const`：test 模式让 httptest 替换

**陷阱**：G17.1 / G17.2a 的 `stockLHBDataCenterHost` / `stockZtPoolHost` 是**包级 `var`**（不是 `const`）：

```go
// source/akshare/stock_lhb.go
var stockLHBDataCenterHost = "https://datacenter-web.eastmoney.com"
```

这是**故意**的 — 单元测试里 `httptest.NewServer` 起一个 fake server，然后 `stockLHBDataCenterHost = ts.URL` 让 `FetchTopList` 走 fake server，**避免真实网络 + 真实 URL schema 漂移**。但用 `var` 本身有副作用：

- **不是并发安全**：两个测试并行跑（`t.Parallel()`）会互相覆盖 host
- **不是 const-exportable**：包外 test（`source/akshare_test`）能改但 IDE 类型提示看不到
- **test 结束必须恢复**：用 `defer func() { stockLHBDataCenterHost = old }()` 守住，否则 leak 到下一个 test

**触发条件**：

- 给 G17 任何新数据源加单测
- 改 `stockLHBDataCenterHost` / `stockZtPoolHost` 的值（看起来像 const 改起来很顺）
- 加 `t.Parallel()` 给 G17 source test（目前 G16 没用 Parallel，但 G17 可能引入）

**影响范围**：

- G17.1 / G17.2a 的 `_test.go` 已有这种模式（`stock_lhb_test.go` / `stock_zt_pool_test.go`），未来加 source adapter 必须沿用
- 任何用 `var` host 的包，**改值前先确认上一个 test 是否 defer 恢复**了

**绕开**：

- **别用 `t.Parallel()`** 在 G17 source test 里（host 是全局 var）
- `TestXxx` 开头：`oldHost := stockLHBDataCenterHost; defer func() { stockLHBDataCenterHost = oldHost }()`
- 改 `stockLHBDataCenterHost` 前用 `grep -rn "stockLHBDataCenterHost" server/` 确认没人在并行 test

**根治（架构层 refactor）**：

- 把 host 移到 `Client` struct 的字段（`Client{Host: "...", HTTPClient: ...}`），test 直接 `NewClient(WithHost(ts.URL))`，不走全局 var
- 这样 G16 的 `client.go` 也要一并改；先记 TODO 不动

**参考**：G17.1 / G17.2a 提交 `19d26a5` / `3e17f03`；`source/akshare/stock_lhb.go:11` / `source/akshare/stock_zt_pool.go:12`（var 声明），`source/akshare/stock_lhb_test.go`（defer 恢复 pattern）。

---

## G18 撤单信号不是真实撤单 — `ComputeSignals` 是 proxy heuristic

**陷阱**：G18.2 引入 `service.ComputeSignals(prev, curr, signalTime) []CancelSignal`，产出 `cancel_signal` 表里的 "rapid_drop" / "sudden_clear" 事件，**很多人下意识以为是真实撤单**（broker-internal Level-2 那种）。实际是**通过对相邻 5s 两个 depth snapshot 做 volume diff 推出来的代理信号**。

```go
// 简化版（G18.2 真实代码在 service/cancel_signal_service.go:138-202）
prevVol, ok := prevByKey[key{side, level, price}]
if !ok || prevVol.IsZero() { continue }  // 新出现的 level ≠ cancel
if currVol.IsZero() { signalType = "sudden_clear" }
else {
    drop := prevVol.Sub(currVol)
    if drop.IsNegative() { continue }   // 队列 refill ≠ cancel
    ratio := drop.Div(prevVol)
    if ratio.GreaterThanOrEqual(decimal.RequireFromString("0.30")) {
        signalType = "rapid_drop"
    }
}
```

**为什么不能拿真实撤单**：

- 公开源（eastmoney push2 / akshare / tushare）**不暴露** broker-internal 的 Level-2 撤单流
- L2 撤单只有持牌券商的 Level-2 行情终端能给（万得 L2 / 恒生 L2 / 各大券商的极速柜台），需要付费 + 单独鉴权
- 个人 / 公开爬虫拿不到 L2 全量撤单 — G18 的 cancel_signal 是公开源下**唯一可行的代理方案**

**触发条件**：

- 看 `cancel_signal` 表里有 "rapid_drop" 事件，**误以为真有某笔大单被撤了**
- 用 cancel_signal 做"庄家出货" / "主力撤退" 决策 — 实际只是 5s 间隔的 level volume 收缩
- 跟真实 L2 撤单做对比实验会得到 0 相关性 — 不是数据问题，是信号定义就不同

**alphahunter 影响范围**：

- `cancel_signal` 表**永远不要**跟"真实撤单"挂钩，docstring / commit message / 前端 `CancelSignalBadge` 文案必须用"撤单代理" / "撤单估算" / "level volume 收缩"这种措辞，不能只写"撤单"
- 30% 阈值是经验值（G18.2 设计时按"5s 内单档 volume 缩 30% 才算异常波动" 拍的头），false-positive 率待 dev 实盘校准
- 5s tick + cold tier 5min tick → cold tier 上**不能跑 ComputeSignals**（5min 间隔下任何正常波动都会被判成 rapid_drop / sudden_clear，false-positive 雪崩）。G18.3 故意只在 hot tier 跑就是这个原因

**绕开**：

- 任何对 `cancel_signal` 表的查询 / UI 展示都加 "代理信号" 前缀
- 决策时把 cancel_signal 当 **"该档位流动性短期内变化" 的弱信号** 用，不要当强信号
- 真要 L2 撤单 → 单独走付费行情接入（不在 alphahunter 当前 scope）

**根治（架构层 — 大改）**：

- 接付费 L2 行情源（万得 / 恒生）→ 加 `real_cancel_order` 表，schema 跟 `cancel_signal` 类似但 signal_type 换成 "broker_cancel" / "partial_cancel"，与 G18 的代理信号并存
- 接 L2 之前 keep 当前 proxy heuristic 即可 — G18.6 docs 把这个限制 call out 出来

**参考**：G18.2 提交 `78ed9b9`；`server/service/cancel_signal_service.go:107-202`（`ComputeSignals` 完整算法 + 阈值定义），`server/model/cancel_signal.go`（docstring 顶部明确"derived from depth diff, not real exchange 撤单"），`server/jobs/depth_poll.go:84-91`（只在 hot tier 调 ComputeSignals 的注释）。

---

## G18 hot/cold 两层轮询的带宽预算与决策

**陷阱**：G18.3 设计 5 个 cron job 时，最容易踩的是"全市场 5400 code × 5s tick" 的天真方案 — 直接超 eastmoney 限速 36 倍。

- eastmoney 公开源 push2 / push2his 实测限速 **~30 req/s**（实测略高 / 略低，看时段；burst 50 req/s 持续 5-10s 后会触发 429）
- 5400 code × 1 req / 5s = **1080 req/s** → 36x 超限
- 5400 code × 1 req / 5min = **18 req/s** → 安全

**G18.3 的两层架构**：

| Tier | Tick | 覆盖 | 带宽 | 算 cancel signal |
| --- | --- | --- | --- | --- |
| hot | 10s | watchlist ∪ config.hot_codes（50-200 code）| 5-20 req/s | ✅ 是 |
| cold | 5min | is_active=1 全集 5400 - hot set | 18 req/s | ❌ 否（5min 间隔下 false-positive 雪崩）|
| housekeep | hourly | 不发请求，只 prune | 0 | — |
| **合计** | | | **≤ 25 req/s** 安全余量 ~5 req/s | |

**触发条件**：

- G18.3 job 在 dev 第一次跑就 429 — 大概率是 `config.yaml` 5 个 job 全 `enabled: true`，且 hot_codes 配得太大（> 500）或全市场跑 depth 而 hot tier 实际等于全集
- 加新代码 / 新端点（WS push？Level-2 行情？）时，没算进 25 req/s 预算就直接超限

**alphahunter 影响范围**：

- `config.yaml` 5 个 job 默认全 `enabled: false` — operator 必须先配 watchlist / hot_codes 再打开
- 任何 G18+ 的新 source（WS push、Level-2）必须走 hot-only 路径，不能加进 cold 全集
- 多副本部署时（≥ 2 instance）每副本都跑同一组 job → 总带宽 × N，**需要 job-level 锁**（G16 已有 `dispatch.go` pattern 但 G18 还没接 — TODO）

**绕开**：

- dev 第一次开 G18.3 job 前：`config.yaml` 设 `enabled: true` 时**只开 hot tier 的 2 个**（depth_poll_hot + large_order_poll_hot），hot_codes 配 10-20 个常用大盘蓝筹跑通验证
- cold tier 第一次打开前确认 hot tier 跑稳了，否则冷数据全表空 + job_log 一直 success-with-0-rows 静默
- 5s tick 永远不要碰 — 实测 5400 / 5s = 1080 req/s 必超限，2160 / 5s 这种小改也没用

**根治（架构层 — 大改）**：

- 接付费行情源（万得 Level-2 / 恒生 L2）→ 单 endpoint 拿全市场 5400 code 不限速，hot/cold 区分可以重新设计
- 多副本 → 加 job-level 锁（G16 dispatch.go pattern 复制到 G18）
- 当前 keep 两层 + 25 req/s 预算

**参考**：G18.3 提交 `20f7335`；`server/jobs/depth_poll.go:17-33`（depthPollHotTimeout 90s / depthPollColdTimeout 30min / depthPollRequestTimeout 5s 三个 timeout 的取舍），`server/config.yaml`（5 个 job 全 enabled: false），`server/jobs/test_helpers.go`（hotCodes / activeCodes helper）。

---

## G18.5 depth_snapshot 唯一索引与 G16.7 service 层 ON CONFLICT 配对 — 一个漏改拖了 7 个 commit

**陷阱**：G16.7 提交 `f8b71c6` 给 `DepthService.InsertBatch` 加了 `clause.OnConflict{DoNothing: true}`，commit message body 显式列了 5 张表加 unique index（**含** `uk_ds_code_time_side_level` on depth_snapshot）。但实际 model 改动**只落了 4 张** — depth_snapshot.go 的 `idx_ds_code_time` 还是普通 composite index。

**为什么这是 bug**：

- GORM `OnConflict{DoNothing: true}` 在**没有 unique constraint / primary key 冲突目标**时是**静默 no-op** — 不会报错，INSERT 直接执行
- 5s 重复 poll 同一 (code, time, side, level) tuple → 没有 unique key → 每次都成功 INSERT 一行
- 1h 内同一 (code, level) 会有 720 行（5s × 720 = 1h）— `housekeep` 1h prune 之前 `depth_snapshot` 表会从 6.5M / 天膨胀到 936M / 天
- `GetLatest` 走 `WHERE snapshot_time = (SELECT MAX(...))` 仍能返正确结果（snapshot_time 唯一），但 disk / backup 成本爆炸

**触发条件**：

- G16.7 提交后**直接看 4 张 model diff 就 merge**，没核对 commit message 列的 5 张 vs 实际 diff 的 4 张
- G18.0~G18.4 期间深度 hot tier 跑了一段时间，dev 实盘没仔细看 `depth_snapshot` 表 row count 才暴露
- G18.5 finalization 复核 G18.0 schema 时手动 diff `f8b71c6` 的 commit message vs 实际改动才发现

**alphahunter 影响范围**：

- dev 第一次跑 `depth_poll_hot` 时如果开了 G18.0~G18.4 跑了一段时间，`SELECT COUNT(*) FROM depth_snapshot` 会爆 936M 行（理论值，实盘看跑了多久）
- `pankou_housekeep` 1h prune **救不回来**已经膨胀的表 — `DeleteOlderThan` 是按 `snapshot_time < cutoff` 删，不会主动 shrink 表 size
- `GetLatest` / `GetHistory` 查询性能被拖累（index 仍能命中，但扫描量级大 144x）

**绕开**：

- G18.5 commit `ec6cb29` 修了 — `server/model/depth_snapshot.go` 加 `uniqueIndex:uk_ds_code_time_side_level,priority:1/2/3/4`，docstring 也更新了
- G18 merge 之前**手动 verify**：`git show f8b71c6 -- server/model/depth_snapshot.go` 必须**有 diff**（之前是没有）
- dev 跑 G18.3 之前 `SELECT COUNT(*) FROM depth_snapshot` 是 0 才对，跑了 1h 之后看 row count 应该 ≈ 5400 × 20 × 720 / 5400 = 14400 行（1h × 1h prune） — 不是 936M

**根治（流程层 — 防同类问题）**：

- GORM migration 类 commit 必查 `commit message 列的 N 张表 vs 实际 diff 里的 N 张表` 一致性
- 写一个 pre-commit hook / CI check 扫 `clause.OnConflict` 引用 + 对应 model 是否有 uniqueIndex — 太重，**先记 TODO 不做**
- 类似问题发现**立刻 append gotcha + 修**，不延期

**参考**：G16.7 提交 `f8b71c6`（commit message 列了 5 张表，model diff 只 4 张）；G18.5 commit `ec6cb29`（补了 depth_snapshot 唯一索引 + 更新 docstring）；`server/model/depth_snapshot.go:22-39`（docstring 现在明确"G16.7 upgraded this to a UNIQUE composite index"），`server/service/depth_service.go:55-78`（`clause.OnConflict{DoNothing: true}` 真正依赖这个 unique index 才生效）。

---

## G18 source adapter 复用 G17 var-host pattern + f-code collision

**陷阱**：G18.1 `source/akshare/depth.go` 和 `large_order.go` 的 host（`stockDepthHost` / `stockFundFlowHost`）**沿用 G17.1 / G17.2a 的 `var` 而非 `const` 模式**。GOTCHAS.md 上一条 "G17 数据源 host 用 var 而非 const" 已详细讲过为什么 — 这里**不重复**，只 call out G18 的两个新变种。

**G18 特有的额外陷阱**：

1. **f-code collision**：eastmoney push2 的 f-code 集不是 1-to-1 唯一映射。
   - `f57` 同时表示 "bid4 volume" 和 "security code"（在不同 endpoint 复用同一个代号）
   - `f169` / `f167` 在不同 f-code 表里语义不同（"换手率" / "委比" / "量比" 都用这两个代号之一）
   - 当前 5 档 depth f-code 集 `f43,f44,f45,f46,f60,f51,f52,f57,f58,f107,f162,f167,f168,f169,f170` **实测能解出 5 档**，但不能保证 10 档
   - 加新 f-code 之前**先抓 10 档的真实 response**，对 f-code 表查"这个代号在 push2 / stock/get 里的实际语义"

2. **`secid` 编码 BJ 不分**：push2 不区分 BJ 证券交易所（北交所），所有 BJ code（`8XXXXX.BJ` / `4XXXXX.BJ`）都用 `0.XXXXXX` 跟 SZ 同前缀。**不写注释很容易写成 `2.XXXXXX` 或 `9.XXXXXX`（wind / tushare 的 BJ 编码）**。G18.1 `tsCodeToSecID` helper 显式处理了，但任何新加的 eastmoney endpoint 都要沿用这个 helper。

**触发条件**：

- G18.1 source test 在 `httptest.NewServer` 模式（var override host）下加 `t.Parallel()` — **禁**，跟 G17 同限制
- G18 加新 f-code 字段不加测试 — 必须每个新字段都跟一个 `httptest.NewServer` mock response 单测
- 把 BJ code `8XXXXX.BJ` 喂给新加的 endpoint 没显式 call `tsCodeToSecID` — 直接拼接会拿到 "1.8XXXXX"（默认 SH）或 "0.8XXXXX"（SZ），查不到

**alphahunter 影响范围**：

- G18.1 / G18.3 期间所有 source 加单测都按 G17.1 gotcha 模式 `defer func() { stockDepthHost = old }()` 恢复
- 任何 G18+ 新加的 eastmoney endpoint 必须**先抓真实 response 再写 Go 解析**（G17 "URL 凭印象" gotcha 同模式）

**绕开**：

- 复用 G17 gotcha 的 defer 模式
- 加新 f-code 前：手动 curl 一次 push2 URL 拿真实 response，diff 已知 f-code 语义表
- BJ code 走 `tsCodeToSecID` 统一处理，不要内联 `secid = "0." + code` 这种 pattern

**根治**：跟 G17 gotcha 同 — 把 host 移到 `Client` struct 字段（`NewClient(WithHost(ts.URL))`），不走全局 var。**先记 TODO 不动**。

**参考**：G18.1 提交 `29385ad`；`server/source/akshare/depth.go:11-13`（var 声明 + 5 档 f-code 集注释），`server/source/akshare/large_order.go:12-14`，`server/source/akshare/client.go`（`tsCodeToSecID` helper）；G17 var-host gotcha 上一条。

---

## [占位] 更多 gotcha 待 append

新发现直接加在下方，按"陷阱 / 触发条件 / 影响范围 / 修法 / 参考"五段写。

---

## G19 AI 选股 `ai_pick` DATE 列 + DSN loc=Local 一起掉坑：直接 WHERE 比较会差 8 小时

**陷阱**：G19.1 dev verify 时 POST 写一行 pick_date=2026-07-22T00:00:00Z（UTC），GET ?date=2026-07-22 返 404，DB 里确实有这一行。直观看是 timezone 问题，根因比这深一层。

`alphahunter.config.db.dsn` 是 `...?loc=Local`，Go-MySQL-driver 把 MySQL DATE 列读回时给 time.Time 加 `+08:00` 后缀（因为 loc=Local = CST）；但 INSERT 走 GORM，service 传 UTC 时间写进去时序列化出来是 `2026-07-22 00:00:00`（DATE 列无时区）。**读取和写入的 wire format 不对称**：

- INSERT: GORM 把 `time.Time` 按 UTC 序列化成 `2026-07-22 00:00:00+00:00`，driver 把它转成 MySQL DATE `2026-07-22`
- SELECT: MySQL 返 `2026-07-22`，driver 按 loc=Local 加 `+08:00` 后缀 = `2026-07-22 00:00:00+08:00`

service 用 GORM `Where("pick_date = ?", t)` 时，Go 把 `t`（带 `+08:00` 后缀）传给 driver，driver 在 wire 上序列化时跟 DB 里的 DATE 值比较 — **绝对时间相差 8 小时**（`+08:00` 时间表示的同一时刻比 `+00:00` 表示的早 8h）。所以 `pick_date = 2026-07-22T00:00:00+08:00` 跟 `pick_date = 2026-07-22T00:00:00Z`（被 MySQL 解释为 `2026-07-22 00:00:00+00:00`）不是同一行。

**触发条件**：
- G19.1 写完服务 + handler 第一次 dev verify
- 任何 type:date / type:datetime 列在 DSN `loc=Local` 下用 GORM 写 time.Time
- 把写时区改成 UTC 也不行 — read path 还是 +08:00

**alphahunter 影响范围**：
- G19 ai_pick 表所有日期查询（GetByDate / GetByCode / GetLatestByCode）
- 任何后续 Gxx 加 type:date 列的服务 — 同样坑
- MySQL 是 DSN loc=Local，SQLite 是 in-memory 都受影响

**绕开**：

```go
// 错的（time.Time 注入 → driver 跟 DATE 比较时差 8h）
.Where("pick_date = ?", asOf)  // asOf 是 time.Time

// 对的 1: range query + 字符串参数（MySQL/SQLite 都兼容）
//   MySQL: pick_date >= '2026-07-22' AND pick_date < '2026-07-23'
//     → DATE vs string 字面量比较，MySQL 自动转 datetime→date
//   SQLite: 走 lexicographic prefix text 比较
.Where("pick_date >= ? AND pick_date < ?",
    startOfDay.Format("2006-01-02"),
    endOfDay.Format("2006-01-02"),
)

// 对的 2: 用 DATE_FORMAT (MySQL only — SQLite 会报 no such function)
.Where("DATE_FORMAT(pick_date, '%Y-%m-%d') = ?", dateStr)
```

G19.1 用了"对的 1"修法：service 内部把 input 转成 `YYYY-MM-DD` 字符串，range query 两端用字符串。SQLite / MySQL 都吃。

handler default 同步改 `startOfTodayUTC()`（不是 `startOfTodayLocal()`）— 即使 DSN loc=Local，handler 显式传 UTC 后 service 内部再 normalize 一次，杜绝所有 timezone 漂移。

**根治（架构层 refactor — 大改）**：
- DSN 改 `loc=UTC`，所有 time.Time round-trip 都走 UTC，整个 codebase 不再有 +08:00 后缀漂移。**缺点**：影响所有现存 query（kline / chip / financial / top_list / zt_pool），每个 query 都要验 date 比较还是 datetime 比较。G19.1 阶段不动 — G19.x 留 TODO。
- 或者：GORM 启用 `NowFunc: func() time.Time { return time.Now().UTC() }` 配 `loc=UTC` 的 DSN，混合模式 — write path UTC，read path 也 UTC，但 mysql connection 还是 +08:00
- 再或者：所有 type:date 列改成 type:datetime + 半精度字符串（`"2026-07-22"`）独立存，query 永远是字符串比较 — 工程量较大，G19.x 不做

**参考**：G19.1 提交 `36afaae` 完整 dev verify log + 修法 + 后续 fix-up；`server/service/ai_pick_service.go:197-249` GetByDate / GetByCode 范围查询实现；`server/api/v1/ai_pick.go:152-163` startOfTodayUTC 注释 + 用法；相关 G16.7 之前的 "SQLite timezone round-trip" gotcha 是同根问题但表现不同（SQLite 是 datetime ↔ time.Time 内部序列化问题，MySQL 是 DATE 列 round-trip suffix 问题）。

---

## G19 AI 选股 MockLLM 不返 JSON — dev 上 action="unknown" 是预期

**陷阱**：G19.0 / G19.1 写完后 dev verify 看到 ai_pick 表里新行 action='unknown'、confidence=0、reason=''，以为 LLM 调用坏了。**实际是 MockLLM 故意只 echo 用户 prompt，不返 JSON**。

G19.0 service 用 `parsePickResponse` 解析 LLM 响应：
- 干净的 `{"action":"buy","confidence":0.7,"reason":"..."}` → 正常解析
- ` ```json ... ``` ` wrapper → 剥掉 fence 再 parse
- 任意非 JSON 文本（包括 echo 出来的 prompt）→ 报 parse 错，但 **不 fail 整个调用** — 仍然把行持久化：`action='unknown'`、`confidence=0`、raw_response 完整保留

dev 上跑的 `MockConfig.FixedResponse` 留空时，`MockProvider.Chat` 把 EchoPrefix + 用户最后一条 message 当回包：
```
echo: "[mock] Stock code: 600519.SH\nTrade date: 2026-07-22"
```

这个字符串不是 JSON，所以 parse 失败，row 写入但 action='unknown'。**这是预期行为**，不是 bug。

**触发条件**：
- 第一次 dev 跑 `POST /v1/ai-pick/generate` 或 cron 触发
- Mock LLM 配在 config.yaml 里（`llm.providers[].type=mock` + `enabled=true` 是默认）
- 没配 OpenAI-compatible 真 LLM（`type=openai_compatible` + api_key）

**影响范围**：
- G19 ai_pick 表的 action/confidence 字段全是 'unknown' / 0
- 前端 `AIPickView` 的 action badge 全是 'unknown'（默认 border）
- `CancelSignalBadge` (G18) 跟这个无关 — 它根本不用 LLM

**绕开**：
- **dev 看 dashboard 是否正常**：raw_response 应该有 `[mock] ...` echo 文本；card 显示 "（无理由 — LLM 可能未返回有效 JSON）" 灰字 — 这是预期
- **真要 LLM 返 JSON**：config.local.yaml 配 openai_compatible provider：
  ```yaml
  llm:
    default_provider: openai_default
    providers:
      - name: openai_default
        type: openai_compatible
        enabled: true
        base_url: "https://api.deepseek.com/v1"  # 或 OpenAI / 任何兼容
        api_key: "sk-..."
        model: "deepseek-chat"  # 或 gpt-4o-mini
        timeout: 60
  ```
  Mock LLM 是 `enabled=false` / 不写，config 启动就跳过；openai provider 真发请求
- **CI 跑测试**：service test 已经用 `MockConfig.FixedResponse` 模拟 JSON 响应（`ai_pick_service_test.go` 14 个 case 全过），所以 CI 完全独立

**根治**：无。Mock provider 设计就是 deterministic echo — 它的价值就是 dev 不烧 API quota 又能让 LLM pipeline 跑通。要真 LLM 返 JSON，配真 provider（也是 0 代码改动）。

**参考**：G19.0 提交 `61d3b29` `parsePickResponse` + `MockConfig.FixedResponse` 文档；G19.1 提交 `36afaae` dev verify 章节「mock LLM 让 action=unknown 是预期行为」；`server/source/llm/mock.go:82-100` Chat 实现 + `server/service/ai_pick_service.go:155-178` 解析 + bad-JSON 持久化逻辑。

---

## G21 NewsService vs NewsAggregator 是 sibling 不复用 —— 同源不同 stage

**陷阱**：G21.0 写 NewsService 时容易想"反正都是 news 相关，复用 G10.6 NewsAggregator 那个 `RecentNews()` 不就行了？"，然后踩一堆类型不对齐的坑。

**两者差异**（同 `news.Provider` impl，但 service 层完全独立）：

| 维度 | `NewsAggregator` (G10.6) | `NewsService` (G21.0) |
| --- | --- | --- |
| 消费者 | `AnalysisService` (G10.3) LLM prompt context | G21.3 dashboard + StockDetail panel |
| 返 shape | `[]prompt.NewsItem` | `[]model.News` |
| PubTime 类型 | RFC3339 字符串（给 LLM 看） | `time.Time`（DB 原生）|
| Summary 字段 | **无**（G10.6 provider 都没返这个字段，prompt 也不需要）| **有**（G21 dashboard 卡片要显示）|
| Sentiment 字段 | 已 score（aggregator 内部算）| **未 score**（service 不重复算，由 sync job 一次性算 + 持久化）|
| 排序 | newest-first + 截 limit | DB 索引顺序 + 业务 limit |
| 错误处理 | log warn + continue + dedup in-mem | DB-level ON CONFLICT dedup |

G21.2 news_sync cron 如果走 `Aggregator.RecentNews()` 返的 `prompt.NewsItem`：

```go
// 看起来很合理，实际 broken
items, _ := agg.RecentNews(ctx, code, since, 30)
for _, item := range items {
    row := model.News{
        PubTime: ???,  // item.PubTime 是字符串 "2026-07-22T10:00:00Z"
                       // 要 ParseInLocation + 8h 时区对齐再写 DB
        Summary: ???,  // item 没有 Summary 字段
    }
}
```

PubTime 要重新 parse，丢失原始精度；Summary 直接是零值，UI 显示空；Sentiment 双重计算（aggregator 算过 + service 跳 by 字段重算）。

**绕开**：

- G21.2 news_sync 直接 `agg.Providers()` 拿 raw provider list + 逐 provider `Fetch(ctx, code, since, 30)` + **自己** `ScoreSentiment` + `FromProviderItem` 拼 `model.News`
- NewsAggregator / NewsService / news_sync job 三者代码上不互相 import：aggregator 只 import `news.Provider` + `prompt.NewsItem`；service 只 import `model.News` + `gorm`；job 同时 import 两个但不 import 对方的 service 方法

**根治**：schema-driven。两者底层数据同源（`news.News`），但 stage 不同：

- Aggregator stage = "scored items for LLM prompt"（volatile，per-call，丢也无妨）
- NewsService stage = "persisted rows in DB"（durable，cron-fed，dashboard 消费）

未来如果觉得"两套 News 类型浪费" → 加 `news.Raw` 共享 struct + 两边各自 envelope（aggregator 加 score，service 加 DB 字段）。但目前不痛，不做。

**参考**：G21.0 提交 `80efa34` `service/news_service.go` docstring 顶部；G21.2 提交 `567a7b7` `jobs/news_sync.go:88-138` 走 `agg.Providers()` + 独立 ScoreSentiment；G10.6 提交（`server/service/news_aggregator.go:54-94`）`RecentNews` 返回类型与 NewsService 的差异；`alphahunter/model/news.go:42-49` schema 注释里"same `news.Provider` impls, but services don't share types"。

---

## G21 Sentiment 是 MVP word-list —— 不是真 sentiment

**陷阱**：G21.2 写完 dev 验证，看到 `news.sentiment` 字段 90% 是 `neutral`、剩 10% 偶尔 `positive` / `negative`，以为 sentiment scoring 写挂了。**实际是 21 个 positive + 21 个 negative 中文词词频统计**（`server/service/news_aggregator.go:96-114`），新闻标题通常没有这些词，落到 neutral 是预期。

```go
var positiveWords = []string{
    "增长", "上涨", "突破", "盈利", "超预期", "利好", "提升",
    "新高", "扩张", "中标", "签约", "订单", "回购", "增持",
    "扭亏", "改善", "增长", "复苏", "受益", "提振",
}
// ... negativeWords 21 个
func scoreSentiment(text string) string {
    pos, neg := 0, 0
    for _, w := range positiveWords {
        if strings.Contains(text, w) { pos++ }
    }
    // ... 同 neg
    switch {
    case pos > neg: return "positive"
    case neg > pos: return "negative"
    default:        return "neutral"
    }
}
```

**局限**：

- **没否定语义**：`"不会增长"` / `"非利好"` / `"扭亏无望"` 全部 positive = "增长" 计 1 分 → 错
- **没上下文**：`"市场担忧增长能否持续"` → "增长" 触发 + 担忧 = 1 positive（实际是 mixed）
- **没强度**：长标题多触发几个词就 +1，跟"3 个 positive 词"是同等级，跟真实 sentiment 强度不挂钩
- **不分行业**：`"产能扩张"` 制造业 positive；钢铁业 `产能扩张` 实际是产能过剩利空。同词不同向
- **21 个词覆盖太薄**：股市情绪词少说几百，"白马股" / "主力" / "出货" / "洗盘" / "护盘" / "派息" / "除权" / "大宗交易" 都没在表里
- **G10.6 时代写的 5 年前的 list**，没维护过

**触发条件**：

- dev 跑 G21.2 cron 后看 `news` 表，绝大多数行 `sentiment='neutral'`
- 极少 `positive` / `negative`，而且没明显规律
- 用 sentiment 做"利好新闻密度" / "利空新闻密度" 决策 → 数据噪声太大

**alphahunter 影响范围**：

- G21.3 dashboard 的 sentiment badge 颜色 90% 是灰（neutral），用户感觉"配色没用上"
- 未来 G21.x 想做"利好新闻数" metric / LLM prompt 加 news sentiment 上下文时，**这个 word-list 不够用**

**绕开（短期）**：

- **UI 不要单看 sentiment 颜色**：把 sentiment 当 hint，正面新闻看 title 关键词 + source 权重
- **scoring 当 "今天有没有触发词" 的弱信号**用，不要当 "这条新闻是利好还是利空" 的强信号
- **扩展词表**（G21.4 之前可手动加）：`positiveWords` 加 "护盘"/"中标"/"增持"/"回购" 之类高频；`negativeWords` 加 "出货"/"减持"/"套现"/"质押" 之类
- **词表分类做细**：把制造业 / 消费 / 金融 / 科技的词分开，行业 switch

**根治（架构层 — 中改）**：

- **接 LLM 做 sentiment scoring**：每个 Fetched news 调一次 LLM（`"判断下列新闻标题是利好 / 利空 / 中性：[title]"`），成本约 ¥0.001/title × 30 title × 50 code = ¥1.5/day
- **接 ML 模型**（如果未来有 finbert 类中文金融 sentiment 模型）：pre-trained → 批量 inference，比 LLM 便宜 100x
- **混合**：word-list 做 fast path（< 0.1ms / title），低置信度（score ≤ 1）的回退到 LLM
- **DB schema 不动**：G21.0 故意把 sentiment 留 string 字段，不强制三选一 — 接 LLM/ML 之后直接写新值（前向兼容）

**参考**：G10.6 提交 `news_aggregator.go:96-114` word-list 定义；G21.2 提交 `567a7b7` `news_sync.go:114-115` 在 job 里调 `service.ScoreSentiment`；`server/service/news_aggregator.go:141-157` `ScoreSentiment` 公开函数 + G21.2 commit message 解释重命名原因。

---

## G20 `position_transaction.source_pick_id` 不加 FK — ai_pick 实际 immutable，FK 只强制 join 没收益

**陷阱**：G20.0 设计 `position_transaction.source_pick_id` (nullable bigint) 时容易下意识加 `FOREIGN KEY (source_pick_id) REFERENCES ai_pick(id)` ——"数据完整性嘛"。**实际上 FK 在这个场景下零收益**：

- ai_pick 行是 LLM 调用的产物，**immutable by design**（G19.0 docstring 顶部明确 `RawResponse` + `Action` + `Confidence` 写入后不变；G19.5 docs 把这个性质写进 contract）。换言之"ai_pick 行被改了 / 被删了"在 alphahunter 任何已知的 code path 下都不会发生。
- 强约束的 FK 在 immutable 引用上**唯一的作用**是：阻止 ai_pick 表被人工 SQL 删除（运维 / 调试场景）。而 ai_pick 的"永久日志"性质正是分析师做 win-rate 分析的 ground truth —— 删 ai_pick 意味着丢历史信号。
- 强约束的 FK 在 mutable 引用上**唯一的作用**是：阻止 transaction.source_pick_id 指向不存在的 ai_pick.id。immutable 引用根本不需要这个保护。

**触发条件**：

- G20.x 想加新 source 类型（'auto_fundamental' / 'auto_technical'），对应 source_pick_id 也要加 FK。**多 source 多 FK = schema 复杂**。
- 分析师写 JOIN 拿"所有 auto-trade 关联的 ai_pick 信号"——用 `LEFT JOIN ai_pick ON ai_pick.id = position_transaction.source_pick_id WHERE source = 'auto_ai_pick'`，如果 ai_pick.id 跟 source_pick_id 失配，LEFT JOIN 返 NULL 行（让分析师知道"这条 trade 的源 pick 找不到了"）。**有 FK 时这个失配不可能发生**（FK 保证了引用存在），但反过来：FK 强制让运维事故的恢复路径走"DROP CONSTRAINT → DELETE → 重建"，是更重的代价。
- 跨 schema 迁移（G20.x 后期如果把 ai_pick 移到独立 schema 或 cold storage 归档）—— FK 跨 schema 引用需要 explicit setup，跟 GORM AutoMigrate 冲突。

**alphahunter 影响范围**：

- 未来 G20.3 win-rate analyst JOIN：`SELECT pt.ts_code, pt.action, pt.price, ap.pick_time, ap.confidence, ap.reason FROM position_transaction pt LEFT JOIN ai_pick ap ON ap.id = pt.source_pick_id WHERE pt.source = 'auto_ai_pick' AND pt.trans_date >= ?`
- LEFT JOIN 返 NULL 行的概率：实际**接近 0**（除非手工 SQL 删了 ai_pick 行），但 schema 留了"软失败"路径

**绕开**：

- 任何对 `position_transaction.source_pick_id` 的查询都用 LEFT JOIN（不是 INNER JOIN），失配行也保留
- 运维事故恢复（误删 ai_pick 行）时，ad-hoc 写 SQL 修复而不是 alter table 加 FK

**根治（架构层 — 不做）**：

- 加 FK：纯减法（失去 LEFT JOIN 软失败路径 + 加 schema 迁移负担），零收益（ai_pick immutable 已有应用层保护）
- 加 trigger：BEFORE DELETE ON ai_pick RAISE EXCEPTION（数据库层保护 immutable 性质）——更激进的 immutable 保护路线，需要权衡 query 性能

**参考**：G20.0 提交 `3540a52` model 注释解释"no FK"；`server/model/user.go:84-95` PositionTransaction docstring 明确 source_pick_id 行为；G19.0 提交 `61d3b29` `server/model/ai_pick.go:38-50` ai_pick immutable 性质声明。

---

## G20.1 10% 固定仓位 + 不部分卖 — 简化分析但牺牲了资金利用率

**陷阱**：G20.1 design 时容易想"10% 太死板，让用户配"或者"部分卖让 sell 信号更灵活"。**这两个 flexible option 都污染了 win-rate 分析**。

**10% 固定仓位**的代价：
- 资金利用率低：5 个 buy signal 同一天到 → 5 × 10% = 50% 部署，剩 50% 闲置。如果用户改 initial_cash 到 ¥5M 想"加速跑" → 5 × ¥500k = ¥2.5M 闲置，跑 1 年的 paper trade 跟 ¥1M 跑半年的 paper trade 等价，浪费时间
- 大票买不动：¥1M × 10% = ¥100k 仓位，茅台 ¥1500/股 → 666 股 → round down to 600 股 = ¥90k。宁德时代 ¥200 → 500 股 = ¥100k 刚好。**小票（< ¥10）** 1 lot 也要 ¥1k，10% 都买得起；**大票（> ¥1000）** 10% 买不到 1 lot 永远 skip
- 不会"满仓"：1 个 buy 不会部署 100% 资金 → 跟"等比例模拟真盘"有偏差

**不部分卖**的代价：
- 一个 sell 信号 = 清仓。如果 buy 时 10% × ¥1M = ¥100k → 1000 股茅台，sell 一次清仓 1000 股 — 一次性 P&L 波动大
- 真实操盘：很多策略用 partial sell 分批出（先卖 30% 试水，再 30%，最后 40%）。G20.1 完全不模拟这个
- 单笔 trade 的 realized_pl 跟"全部一次清"绑定，没办法分析"先平一半 + 让另一半飞"是否更优

**为什么还这么做**：

- **Win-rate 分析目标**：分析师想回答"AI 信号方向对不对"，不是"AI 仓位管理好不好"。**信号胜率跟仓位管理正交**——分开测才清楚
- 仓位自适应会让"信号胜率"统计里混入"仓位效应"（"signal 5 of 10 right, but you made 2x because position sizing worked"）
- 部分卖会让"单 signal 收益"分布变成 bimodal（清仓 vs partial），统计特征不稳定
- 简化意味着 G20.2 cron 5min 内跑完 200 hot codes，1min 内跑完 50；复杂化（仓位自适应 + partial sell + 滑点 + 手续费）→ ~1 周工作量
- 未来 G20.4 可以叠 "假设你按 X 策略做仓位管理" 的 post-hoc analysis 模拟，不需要改 cron 写表路径

**触发条件**：

- 看到 G20 paper trade records_affected < 实际 picks 数量（部分 skip 因为 0 lot）→ 想"调高仓位比例" 之前先想：是不是价太高买不动？初始资金够不够？
- 看到 G20 单笔 trade realized_pl 一次性 +20% → 想"部分卖能不能 +30%" 之前先想：win-rate 分析依赖"信号方向 × 完整仓位"的简单映射，加 partial sell 让分析变 multi-axis

**alphahunter 影响范围**：

- G20 模拟盘 → 真实信号胜率分析（默认：所有 buy signal → 10% 仓位 → 不部分卖）
- G20.3 dashboard 展示的"总收益曲线"会跟实盘不同步（实盘仓位自适应 + 真实滑点）—— 这是 **feature 不是 bug**，模拟盘就该是"信号方向"的清晰读数
- 真实操盘（用户在 broker 端）跟 paper trade 的资金分配不同，但**信号 vs 仓位管理分开测**对长期调优更有价值

**绕开（短期）**：

- 想加仓位灵活：先跑 30 天 G20 默认看 baseline 胜率，再开"varying position"的实验组
- 想部分卖：同上，跑 baseline 全平 vs 50% 平对比 30 天

**根治（架构层 — 中改）**：

- 加 `auto_trade_strategy` config：固定 4-5 个策略（fixed_fraction / equal_weight / kelly / vol_adjusted / momentum），G20 cron 按 strategy 字段写不同 source（如 'auto_ai_pick_ff' / 'auto_ai_pick_ew'）做 A/B
- partial sell：trade schema 加 `phase` 列（'main' / 'partial_50' / 'exit'），sell signal 拆成 2-3 笔 partial transaction
- 都比 G20.1 当前设计贵 3-5x 实施量 + 跨策略分析的统计方法

**参考**：G20.1 提交 `26abe61` package doc 解释 why-fixed-10% / why-no-partial-sell；`server/service/auto_trade_service.go:1-50` + `executeBuy` / `executeSell` 注释；G20.4 docs G20.1 section 关键决策。

---

## G20.3 WinRate 404 on empty 跟 "0 signals / 0 wins" 200 看起来都 OK —— 但后者会被分析师误读为 "100% 胜率"

**陷阱**：G20.3a 设计 `GET /v1/paper-trade/win-rate` 时第一反应是"empty 时返 200 + 全零 JSON"（最 REST 友好的方式），但**实际上 0/0 胜率 100% 是误导**：

```json
// "restful" but misleading
{
  "total_signals": 0,
  "wins": 0,
  "losses": 0,
  "holds": 0,
  "win_rate": "0.0000",     // ← NaN-ish; division by zero skipped
  "avg_pnl_pct": "0.0000",
  "by_action": {}
}
```

分析师扫一眼 dashboard："胜率 0%"——**但这是因为还没有 auto-trade**，不是真胜率差。如果返 `win_rate = "1.0000"` 反而更糟："AI 100% 胜率！"——operator 看一眼就关掉 cron 不再投资，**漏掉真实信号**。

**陷阱触发条件**：

- 第一次部署 / dev 起来后没开 `ai_pick_sync` + `auto_trade_sync` cron，paper portfolio 是空的
- 跨周末 / 节假日 / kline_sync 拉数据失败的几天，`source='auto_ai_pick'` 的 transactions 还没落库
- 某 ts_code 因为价格太高 / quote 缺失 / 0 lot 被 skip（参 G20.1 "Insufficient cash"），但 ai_pick 行还在——WinRate 只 walk 已落库的 tx，**这部分 ai_pick 不计入**
- 用户改了 N=1（默认 5）然后问"为什么我那个老 signal 没在 win rate 里"——N=1 只看 1 个交易日窗口，老 signal 的 N+1 日 close 还没拉

**alphahunter 影响范围**：

- `frontend/src/views/PaperTradeView.vue` WinRate 404 → 渲染 "暂无 AI 自动交易胜率数据" 空态 + hint "开启 G20.2 auto_trade_sync cron"
- 200 + 0/0 → 渲染"0% 胜率"红字，**误读为"AI 信号全错"**
- 200 + 0/0 + 1 holds → 渲染"100% 胜率 (1 总)"，**误读为"AI 完美"**

**绕开**：

- **后端**：`TotalSignals == 0` 返 404（不是 200 + 全零），让前端 404 → null → "no signal history" 空态
- **前端**：`fetchPaperTradeWinRate` 在 404 时返 null（不是空对象），UI 区分"无数据" vs "0% 胜率"
- **dashboard 文案**："胜率 ({{days}} 天)" + sub-label "{{wins}} 赢 / {{losses}} 输 / {{total_signals}} 总"——**always 显示 total_signals**，避免误读

**根治（架构层 — 不做）**：

- 200 + explicit `"empty": true` 字段而不是 404：增加 client 端处理代码（parse empty flag），跟其他 API 4xx/5xx 模式不一致
- 客户端永远不渲染 0 signals："全屏 loading 动画" UX 上过重
- pre-compute 的"placeholder" 0/0 数据：需要 cron 写一份"expected default" 行，复杂

**参考**：G20.3a 提交 `aa9ef77` `service/paper_trade_service.go:212-217` `TotalSignals == 0 → nil` 返回；`api/v1/paper_trade.go:55-62` 404 映射；`frontend/src/api/paper_trade.ts:104-108` 404 → null；`PaperTradeView.vue:154-159` + `:267-270` `winRate.value == null → '—'` 渲染。

---

## G20.3 EquityCurve 沪深 300 fallback 静默 — bench 拿不到数据时只返 0 不报错

**陷阱**：G20.3a `EquityCurve` 实现时，公开 API 上拿不到 沪深 300 (000300.SH) kline 是**很常见的**（kline_sync 没跑、dev 没配置、节假日等）。`benchKline` 函数会**静默返空 map**（不是 error）：

```go
if len(klines) == 0 {
    return map[time.Time]decimal.Decimal{}, nil
}
```

为什么这么做：

- EquityCurve 的核心价值是 paper portfolio 自己的曲线，bench 是 secondary
- bench 拿不到不应该让整个 endpoint fail
- 公开源 kline 经常缺，let it fail silently 优于 noise

**但**这导致 3 个隐藏 gotcha：

1. **dev 上看不到 bench 不知道为啥**——"为什么我的图只有 1 条线？配置错了吗？" 一开始我也觉得是 bug
2. **kline_sync 跑过但 000300.SH 没在 watchlist**——kline_sync 同步的是 user-configured codes（`config.kline.codes` 默认是 watchlist），如果 `000300.SH` 不在 watchlist 就永远没 kline
3. **真要排查时不知道 bench 来自哪里**——`benchKline` 没 log "no kline data for 000300.SH"，operator 看不到提示

**绕开（短期）**：

- **Operator 看到 1-line 图就检查**：`SELECT COUNT(*) FROM kline_daily WHERE ts_code='000300.SH' AND trade_date > NOW() - INTERVAL 30 DAY`，如果是 0 就在 `config.kline.codes` 加 `000300.SH` 然后 `UPDATE scheduler_jobs SET enabled=1 WHERE name='kline_sync'`
- **dev 想立刻看到 bench**：手动 `INSERT INTO kline_daily` 一行 (000300.SH, 2026-XX-XX, ...)，重启 server
- **未来 G20.4 改进**：`benchKline` 在 kline 为空时打一条 info log（"no 沪深 300 kline data, paper series only"），让 operator 知道

**根治（架构层 — 视情况）**：

- 把 000300.SH 加入 `config.kline.codes` 默认值（跟 watchlist 一起同步）—— 简单但需要 owner 决定
- 加一个 `PaperTradeService.benchSource` 配置项支持自定义 bench index（不只是 000300.SH）—— 给"我对标中证 500"或者"我对标创业板"的用户开
- 把 `benchKline` 的"无数据"情况加 info-level log + metric counter (`paper_trade_bench_missing_total`)，让监控能报警

**参考**：G20.3a 提交 `aa9ef77` `service/paper_trade_service.go:317-334` `benchKline` 静默返回 + 注释 "no kline data"; `PaperTrade.EquityCurve:345-348` 调用方 `log.Warn` 但 bench 缺失不 fail; `api/v1/paper_trade.go:96-100` 200 always 返 points（可能全 0）。

---

## G18.10 depth_snapshot 没有 bid1/ask1 列 —— L1 价格在 (side='buy'/'sell', level=1) 的 `price` 列

**陷阱**：G18.10a 第一次草稿写 spread.Compute 时下意识假设 depth_snapshot 有 `bid1` + `ask1` 两列（"L1 单独存多正常"），结果编译过、test 跑出 "no such column: bid1" 才发现。

**G18.0 schema 实际情况**（`server/model/depth_snapshot.go:37-47`）：

```go
type DepthSnapshot struct {
    TSCode       string
    SnapshotTime time.Time
    Side         string            // "buy" / "sell"
    Level        int               // 1, 2, 3, ...
    Price        decimal.Decimal   // ← L1 价格在这里
    Volume       decimal.Decimal
    OrderCount   int
    CreatedAt    time.Time
}
```

`Side='buy' AND Level=1` 那一行的 `Price` 字段就是 L1 bid；`Side='sell' AND Level=1` 那一行的 `Price` 字段就是 L1 ask。**没有 `bid1` / `ask1` 列**。Volume + OrderCount 是该档位的总单数（不是 L1 专属）。

**为什么这么设计**：

- 公开源 eastmoney / akshare 都把 L1 bid/ask 当成"L1 档位的两个 side"返回，不是单独的 bid1/ask1 字段
- schema 跟着源格式走：源用 (side, level) 二元组 + price + volume 表示一个档位
- 想要 L1 mid 价？查 `side='buy' AND level=1` 的 Price + `side='sell' AND level=1` 的 Price，average 即可
- 加 bid1/ask1 列会 redundant（跟 `side='buy'/'sell' AND level=1` 的 Price 重复）又让所有 INSERT/SELECT 多一次 NULL 处理

**陷阱触发条件**：

- G18.10a spread.Compute 第一次草稿：
  ```go
  SELECT bid1, ask1 FROM depth_snapshot WHERE ts_code = ? AND level = 1
  ```
  编译过（schema 解析没问题），test 报 "no such column: bid1"
- 未来 G18.x follow-up 要做"top-of-book microstructure"分析时：直接读 level=1 的两个 side row
- 数据迁移 / cross-table 关联时：记住这字段命名

**alphahunter 影响范围**：

- `service/extra_signals_service.go:242-258` spread.Compute 用嵌套子查询拿 bid1/ask1：
  ```sql
  SELECT
    (SELECT price FROM depth_snapshot WHERE ts_code = ? AND side = 'buy' AND level = 1 ...) AS bid1,
    (SELECT price FROM depth_snapshot WHERE ts_code = ? AND side = 'sell' AND level = 1 ...) AS ask1
  ```
- 任何 "L1 mid / L1 spread / top-of-book imbalance" 的 SQL 都得用 `side IN ('buy', 'sell') AND level = 1` 然后 group by side
- depth_panel / depth_chart 前端组件（图、买卖档位）都按 (side, level) 二元组理解

**绕开**：

- 写任何新 spread / order-book microstructure SQL 时，**第一句"depth_snapshot 有 bid1/ask1 列吗"先看 schema**：没有，要从 `side='buy' AND level=1` 和 `side='sell' AND level=1` 的 `Price` 字段读
- 在 service 层封装一个 `getL1BestBidAsk(ctx, db, tsCode, snapshotTime) (bid, ask, err)` helper —— G18.10a 第一次没封装，结果 spread.Compute 写了 18 行嵌套 SQL；G18.x follow-up 应该把这个抽出来

**根治（架构层 — 不做）**：

- 加 `bid1` / `ask1` 列：需要 ALTER TABLE + migration script + 处理 NULL（部分 snapshot 缺某 side）+ AutoMigrate 不支持列 drop。代价远超收益
- 改 schema 用 `kind ENUM('bid1','ask1','bid2','ask2',...)`：更糟，lose 了 (side, level) 二元组的 extendability
- 保留现状：原 schema 跟源格式一致，查询稍微多一两句 SQL 但语义清晰

**参考**：G18.0 提交 `f08f00c` `server/model/depth_snapshot.go:14-46` 注释解释 source format mapping；G18.10a 提交 `c634534` `service/extra_signals_service.go:241-258` nested SELECT 实际查询；`tests/extra_signals_service_test.go` `setL1Prices` helper 演示 test-side 写法。

---

## G18.10 spread_signal crossed/locked book 没 model —— bid≥ask 是独立 anomaly

**陷阱**：G18.10a spread.Compute 写边界条件时考虑了一个 case：bid >= ask 时 spread = `(ask - bid) / mid` 变成 ≤ 0。**"negative spread" 没物理意义**——这意味着 L1 订单簿 crossed（bidder 愿意买 ≥ asker 愿意卖）或 locked（bid = ask）：

- **Crossed book**：bid 100.05 > ask 100.00，意味着 L1 应该在 100.00~100.05 之间撮合。理论上不会持续，因为一旦出现就触发撮合把价格推到 100.05。但实际可能因为延迟 / 数据源 / 节流等原因短暂出现
- **Locked book**：bid 100.00 = ask 100.00，价差是 0。常见于高波动 / 暂停 / 节前

**G18.10 处理**：spread.Compute 检测到 bid ≥ ask 时返 `Action='below_threshold'` + note `"crossed/locked book: bid=... ask=..."`，**不写 spread_signal 也不报错**。

**为什么不 model**：

- 跟 spread widening 不同的 anomaly 类别——spread 关心"流动性"（价格离散度），crossed/locked 关心"市场状态"（撮合是否发生）
- 公开源数据质量差异：eastmoney / akshare 偶尔返 crossed book（feed 延迟）；这跟"spread 突然扩大"是两个不同信号，不该混到 spread_widening 里
- 单独 model 一个 "book_lock" 或 "book_cross" 信号需要新的表 + cron + endpoint + panel，工程量比 spread_widening 大
- 现在 below_threshold + note 让 operator 看得到异常（log warn + UI 显式渲染），但不在 cron 里噪

**陷阱触发条件**：

- Operator 看到 spread_signal 表长时间没新行 → 怀疑 cron 没跑或 data 不更新 → **实际上 crossed/locked book 在 dev / 公开源常态存在**（不是 bug）
- "spread 是 0 的日子" 通常意味着 locked book（高波动 / 暂停），不是 "spread 算法错了"
- G18.x follow-up 加 book_lock 信号时不要把 locked book 当 spread_widening 算（语义污染）

**alphahunter 影响范围**：

- `service/extra_signals_service.go:268-273` crossed/locked check + below_threshold return
- `tests/extra_signals_service_test.go:TestSpread_CrossedBook` 验证：bid=100, ask=99 时返 below_threshold（不写 row）

**绕开**：

- 排查 spread_signal 空时：先看 `quote_realtime.bid1 / ask1` 是不是真正常（如果 quote_realtime 也 crossed/locked，源数据问题；如果 quote 正常但 spread 算出来 0，是 cancel_signal / large_order 缺的 deeper 问题）
- Operator-facing 提示：UI 渲染 spread row 缺失时显式说"可能是 crossed/locked book 或 cron 未跑"（未来 G18.x follow-up：panel 加 "spread signal empty" hint）

**根治（架构层 — 视情况）**：

- 加 `book_lock` 信号：表 `book_lock_signal`（ts_code, signal_time, lock_type, duration_seconds），spread.Compute 检到 bid ≥ ask 时额外写一行；新 cron `book_lock_sync`（10s tick，hot tier）；新 endpoint `GET /v1/book-lock/:tsCode?minutes=`；新 panel `BookLockPanel`（StockDetail 加一列）。约 1-2 commit
- 升级 spread_signal schema 加 `book_state ENUM('normal','crossed','locked')`：不需要新表新 cron 但需改 schema + service + UI 颜色
- 都不痛不痒，目前 below_threshold + note 够用

**参考**：G18.10a 提交 `c634534` `service/extra_signals_service.go:268-273` crossed/locked check + below_threshold；`tests/extra_signals_service_test.go:TestSpread_CrossedBook` test case；G18.0 提交 `f08f00c` depth_snapshot schema 注释解释 source format mapping（crossed book 是公开源常态）。

---

## G18.11 large_order `price` 永远是 0 —— daily-aggregated per tier，per-fill 数据没暴露

**陷阱**：G18.11b 第一次收到 user spec "大单按价位汇总"时下意识按字面理解（"按 price level 汇总成 view"），结果看 `server/source/akshare/large_order.go:184` 才发现 `Price: decimal.Zero` 是 hardcoded 的——eastmoney 公开端点不返 per-fill 数据。

**实际情况**（`server/source/akshare/large_order.go:160-195`）：

```go
func parseFundFlowRows(tsCode string, tradeDate time.Time, data map[string]any) ([]model.LargeOrder, error) {
    // ...
    for _, t := range fundFlowTiers {
        // ...net 跟 amount 都不带 price
        rows = append(rows, model.LargeOrder{
            TSCode:    tsCode,
            TradeTime: tradeDate,
            Side:      inferSideFromNet(net),
            Price:     decimal.Zero,        // ← 永远是 0
            Volume:    decimal.Zero,        // ← 也永远是 0
            Amount:    amount,              // 唯一有效字段
            Tier:      tier,
            OrderType: t.label,
        })
    }
}
```

**为什么这么设计**：

- eastmoney `push2his` 端点的 stock_fund_flow 字段（f51-f64）只返 per-tier 净额 + 成交额，**没有 per-fill 详情**（无价格、无逐笔）
- akshare 的 `stock_individual_fund_flow` 是 daily aggregate wrapper，每天每 tier 一行
- 想要 per-fill 数据需要 `资金明细` 端点（券商 Level-2 数据），公开源不暴露
- G18.0 schema 留了 `price` / `volume` 字段是 forward-looking：等 G18.x 加 per-fill source 时直接填

**陷阱触发条件**：

- G18.11b 第一次草稿：想按 price level 汇总成 bar chart，data 里全是 0
- 任何"按价位"分析需求：当前 schema 不支持
- Operator 看到 large_order 表里 `price=0` 不一定是 bug（公开源常态），但要看是不是 source path 异常

**alphahunter 影响范围**：

- `server/model/large_order.go:34-46` schema 的 `price` / `volume` 字段在 daily-aggregate path 永远是 0
- `server/source/akshare/large_order.go:184-185` hardcode 0（带注释解释 source 没数据）
- `frontend/src/components/LargeOrderStream.vue` 不会显示 price/volume（它只显示 amount + tier + side）
- **"按价位汇总"在当前 data shape 不成立**

**绕开**：

- 任何"大单维度"汇总需求先看 schema 实际有数据的字段：`ts_code` / `trade_time` (date) / `side` (buy/sell) / `tier` / `order_type` / `amount` —— 没有 price/volume
- G18.11b 重新诠释成"按 side 汇总"（owner-confirmed）
- G18.x 想做"按价位"先要 per-fill source 接入（东财资金明细 + 实时拉取，~3-5 commit 工作量）

**根治（架构层 — 视情况）**：

- 加 per-fill source（东财资金明细）→ schema 现有字段直接用，cron 拉逐笔，service 加新方法处理逐笔 vs 聚合双数据源—— 工作量大但解锁 per-fill 全部能力
- 加 `price_avg decimal(12,4)` 列到 large_order 表，akshare source 改用 `quote_realtime.latest` 填入——能拿到 daily average price（不是 per-fill），但能支撑"按价段汇总"
- 都不痛不痒，目前 daily-aggregate per side 维度已够用

**参考**：G18.0 提交（schema 加 price/volume 字段为 forward-looking）`server/model/large_order.go:39-40`；G18.1 提交（akshare source）`server/source/akshare/large_order.go:184-185` hardcode 0 + 注释；G18.11b 提交 `9ee0c8d` 决定走 side 维度而非价位。

---

## G18.11 period 切换器只影响 cancel signal —— depth / large_order 跟 period 无关

**陷阱**：G18.11c 第一次写盘口 panel 顶部 period radio 时下意识想"这 panel 下的所有 cell 都该跟着 period 变"——但实际上 depth 和 large_order 的 data shape 决定了它们跟 period 完全无关。

**为什么**：

- **depth（十档深度）**：`fetchDepthByCode` 返的是**最新 snapshot**（20 行：2 side × 10 level），**不是时间序列**。Period 聚合会改 ladder 语义（每个 level 变成 N 个 snapshot 的平均/最大/求和），跟现有 G18.5 `DepthLadderChart` 的"实时档位快照"展示模式冲突。需要单独的 `DepthProfile` 视图（按 price level 看 volume 分布 over time），是 G18.x follow-up
- **large_order**：源是 `daily-aggregated per tier`，每行代表"今天 主力/大单/中单/小单 的总成交"。Period 是分钟/小时级别，daily-aggregated 数据**没有 minute-level 粒度可聚合**。G18.11b 已经 bump 窗口到 14d，period 在 large_order 这边没意义
- **extra_signals（imbalance / spread）**：cron 10s tick 写，理论上可以按 period 聚合（30s 1min/150s 5min...），但 G18.10 才刚做完，先稳一波不引入 period 维度。等 G18.x follow-up
- **cancel_signal**：每事件一行，10s tick 写，**完美适配** period 聚合（按 minute/hour bucket 切）。G18.11a 的 bucketing 函数 + G18.11c 的 radio 切换器 + period watch 完整链路

**陷阱触发条件**：

- G18.11c 第一次草稿：想让所有 panel 在 period 切换时都重新 fetch，结果发现 depth/large_order 没合适的 endpoint 接受 period 参数
- User 看 period radio 时可能误以为它影响整个 3-cell 盘口，实际只有最右 cell（cancel signal）跟着变
- G18.x 想加 depth period 聚合时需要新 endpoint（`/v1/depth/profile?period=5m`）+ 新组件，跟当前 radio 是分开的 UX

**alphahunter 影响范围**：

- `frontend/src/views/StockDetailView.vue` period watch 只触发 `reloadCancelSignal()`，不调用 depth/large_order refetch
- `frontend/src/components/CancelSignalBadge` / `CancelSignalBarChart` 的 `minutes` / `bucketMinutes` 跟 period 联动
- `frontend/src/components/DepthLadderChart` / `LargeOrderStream` / `LargeOrderSideFlow` 完全无视 period

**绕开**：

- 看 period 切换效果时：只看盘口 cell 最右一列（撤单代理），其它两列不响应
- 想给 depth 加 period 维度：G18.x follow-up（`DepthProfile.vue` + 新 endpoint + 不在当前 radio 范围）
- 想给 large_order 加 period 维度：先要 per-fill source 接入（见前一个 gotcha）

**根治（架构层 — 视情况）**：

- 给 period radio 加 tooltip 说明"仅影响撤单代理视图"——避免 user 误以为影响整个盘口
- 拆成 2 个 radio（depth period + cancel-signal period）—— 但增加 UI 复杂度
- 维持现状（period radio 仅 cancel signal）—— 简单但 user 可能困惑

**参考**：G18.11c 提交 `1cb68b5` `frontend/src/views/StockDetailView.vue` period watch 只 refetch cancel signal；G18.5 提交（depth ladder）`frontend/src/components/DepthLadderChart.vue` 注释说明是 snapshot 不是时间序列；G18.11b 提交（large_order）`9ee0c8d` bump 窗口但无 period 联动。

---

## G20.3 ext paper-trade filter 用 subquery（不是 JOIN）—— 保持 ORDER BY plan 稳定

**陷阱**：G20.3 ext 加 min_confidence filter 时，第一版用 `JOIN ai_pick ON position_transaction.source_pick_id = ai_pick.id WHERE ai_pick.confidence >= ?` 思路写 SQL。但这样改会让 ORDER BY 计划的 column 顺序变化（多表 JOIN 之后 planner 选 index 策略不同），SQLite 和 MySQL 的执行计划都变得更难预测。

**alphahunter 的实际选择**（`server/service/paper_trade_service.go:218-235`）：

```sql
SELECT pt.action, pt.ts_code, pt.price AS entry_price, pt.trans_date
FROM position_transaction pt
WHERE pt.portfolio_id = ?                -- 单表 WHERE，ORDER BY 锁定
  AND pt.source = 'auto_ai_pick'
  AND pt.source_pick_id IS NOT NULL
  AND pt.source_pick_id IN (              -- subquery filter
    SELECT id FROM ai_pick WHERE confidence >= ?
  )
ORDER BY pt.source_pick_id ASC, pt.trans_date ASC
```

**为什么选 subquery 不选 JOIN**：

- subquery 形式下，planner 仍然把 `position_transaction` 当主表，`(portfolio_id, source, source_pick_id)` 的复合索引能直接覆盖 WHERE + ORDER BY，不需要重新评估多表 join order
- JOIN 形式下，planner 看到 `ai_pick` 表参与 WHERE，会考虑先扫 `ai_pick` 再 join `position_transaction`，execution plan 不可控
- SQLite 和 MySQL 对 subquery 形式表现一致（都做 IN 半连接优化）；对 JOIN 形式 planner 差异大

**陷阱触发条件**：

- 任何"按 X 过滤同时保持 Y 排序"的 SQL 需求：先考虑 subquery WHERE，再考虑 JOIN
- 性能敏感场景：subquery 形式可以保证走主表索引，JOIN 形式可能让 planner 选错 path
- 跨 DB 兼容性需求：subquery 比 JOIN 在 SQLite/MySQL/PostgreSQL 之间更可移植

**alphahunter 影响范围**：

- `service/paper_trade_service.go:218-235`（WinRate）
- `service/paper_trade_service.go:388-398`（EquityCurve 用 `NOT (... IN (...))` 反向 NOT EXISTS 形式）
- 任何未来要加 "filter auto-trades by X" 的 SQL 都按 subquery 模式

**绕开**：

- 写带 filter + 排序的 SQL 时，**第一版用 subquery 不用 JOIN**——能跑通后再看 query plan 决定是否要 JOIN 优化
- 验证：`EXPLAIN` 你的 SQL，确认 subquery 走了半连接优化（MySQL `EXPLAIN` 看 `type=ref` + `possible_keys` 命中；SQLite `EXPLAIN QUERY PLAN` 看 `SEARCH ... USING INDEX`）
- 不要 join 后再用 `DISTINCT` 去重——distinct 是 plan killer

**根治（架构层 — 视情况）**：

- 改用 LEFT JOIN + IS NULL 反连接模式（MySQL 老 DBA 偏好）——但 plan 同样难控
- 把 `source_pick_id` 加 `INDEX` + `confidence` 加 composite index——subquery 更快但 schema 复杂
- 维持现状：subquery 形式 + 现有 index 已覆盖

**参考**：G20.3 ext 提交 `348b9bd` `server/service/paper_trade_service.go:218-235` 实际 SQL；MySQL 8 docs "Optimizing Subqueries with Semijoin Transformations"；G18.10a 提交（同样 subquery 模式用于 cancel_signal 30s dedup）`service/extra_signals_service.go:147`。

---

## G20.3 cleanup go-sqlite3 MAX(snapshot_time) 返 string 不 time.Time —— 用 ORDER BY + LIMIT 1 代替

**陷阱**：G20.3 cleanup b 写 `checkStaleHotData` 时下意识用 `SELECT MAX(snapshot_time) FROM depth_snapshot` 配 `var t time.Time; db.Raw(...).Scan(&t)`。MySQL 上 work，go-sqlite3 driver 上 fail，错误信息：

```
sql: Scan error on column index 0, name "MAX(snapshot_time)":
  unsupported Scan, storing driver.Value type string
  into type *time.Time
```

测试环境（sqlite in-memory）爆，生产环境（MySQL）silent pass。两边行为不一致，**测试不能 catch 真实 bug**。

**根因**：go-sqlite3 driver 返回的 MAX() aggregate 是 `string` 类型（`"2026-07-24 16:30:29.251374+08:00"`），GORM 的 Scan 不知道怎么把 string 转 time.Time（它对 REAL table column 有 converter，对 aggregate 表达式没有）。MySQL driver 返 `time.Time` 直接，所以 MySQL 上 work。

**alphahunter 的实际选择**（`server/jobs/extra_signals_sync.go:171-188`）：

```go
// 不用 MAX()，用 ORDER BY + LIMIT 1
err := db.Raw(`
    SELECT snapshot_time FROM depth_snapshot
    ORDER BY snapshot_time DESC LIMIT 1
`).Scan(&rows).Error
```

**为什么 work**：

- `snapshot_time` 这里是 REAL table column，driver 有正确的 `time.Time` converter
- MySQL planner 看到 `ORDER BY snapshot_time DESC LIMIT 1` + 有 `(ts_code, snapshot_time)` 索引 → 直接走 backwards index scan，性能跟 MAX() 等价
- SQLite planner 同理
- 跨 backend 一致

**陷阱触发条件**：

- 任何在测试用 sqlite / 生产用 MySQL 的项目，**扫 aggregate 表达式到 time.Time 都是 footgun**
- 类似的 aggregate 还有 `MIN() / COUNT() / SUM()` of timestamps —— 全部要小心
- 不仅是 time.Time，扫 aggregate 到 `decimal.Decimal` / `int64` 也可能有同样的 driver 差异

**alphahunter 影响范围**：

- `server/jobs/extra_signals_sync.go:171-188`（checkStaleHotData）
- 任何未来写 `SELECT MAX(some_time_col)` 到 `var t time.Time` 的代码

**绕开**：

- 写扫 time.Time 的 SQL 时，**先看 column 是 real column 还是 aggregate**：
  - real column → 任何 backend 都能 Scan
  - aggregate → 用 `ORDER BY ... LIMIT 1` 子查询形式（`SELECT col FROM (SELECT col FROM t ORDER BY col DESC LIMIT 1) AS x`），scan 仍走 real column 路径
- 或者：scan 到 `string` 然后 `time.Parse(...)`——但跨 backend string 格式可能不同
- 或者：用 ORM 的 `db.Model(&Model{}).Select("MAX(col)").Scan(&result)` 而不是 Raw——GORM 走 Model 路径会用 column tag 推断 type

**根治（架构层 — 视情况）**：

- 写一个通用 helper `maxTimeFromDB(ctx, db, table, col) (time.Time, error)` 内部用 `ORDER BY DESC LIMIT 1` —— 复用避免下次再踩
- 给 sqlite driver 装 custom time converter（注册 `time.Time` 的 Scanner）——可以但维护成本
- 维持现状（用 ORDER BY 代替 MAX）——跨 backend 一致 + 零额外依赖

**参考**：G20.3 cleanup 提交 `203107b` `server/jobs/extra_signals_sync.go:171-188` ORDER BY 形式；G18.10a 提交（同样在 sqlite + MySQL 都 work 的多列 struct scan 模式）`service/extra_signals_service.go:141-150`；go-sqlite3 issue #395 "Driver returns string for time columns when scanning aggregates"。




## G18.10 cleanup book_lock 是 inline-detect on spread path —— 不是新 cron 也不是新表独立路径

**陷阱**：考虑给 book_lock 信号加独立 cron + 独立 service，看起来"职责清晰"——book_lock 跟 spread 是两种不同 anomaly。但实际：

- book_lock 触发条件（`bid >= ask`）跟 spread.Compute 的 L1 read 是**同一份数据**——spread.Compute 已经 fetch 了 bid/ask，加 book_lock 写在 spread 内是 zero IO
- 独立 cron 意味着每个 hot tick 重新扫同一批 depth_snapshot 找 L1 bid/ask——重复 IO
- 独立 service + 独立 handler 意味着 operator 看 dashboard 要看 3 个 panel（imbalance / spread / book_lock）各自的状态——心智成本高

**alphahunter 的实际选择**（`server/service/extra_signals_service.go:264-282` `SpreadSignalService.Compute`）：

```go
if !curr.Ask1.GreaterThan(curr.Bid1) {
    // G18.10 cleanup: book_lock signal — inline call
    if s.bookLock != nil {
        blResult, blErr := s.bookLock.DetectAndWrite(ctx, tsCode, curr.Bid1, curr.Ask1, signalTime, ImbalanceDedupSeconds)
        if blErr != nil {
            // Don't fail spread on book_lock error — log warn + continue
            s.log.Warn("book_lock: write failed (non-fatal)", ...)
        } else if blResult.Action == "inserted" {
            note = fmt.Sprintf("%s; book_lock inserted (id=%d)", note, blResult.SignalID)
        }
    }
    return ComputeResult{Action: "below_threshold", Note: note}, nil
}
```

**关键设计点**：

- **Inline detect（不新 cron）**——spread.Compute 已 fetch L1，复用零开销；`extra_signals_sync` 10s tick 一次覆盖 3 个 signal。**没新调度复杂度**。
- **Setter 注入**（`SetBookLockService`）——main.go 在两个 service 都构造完后才 wire spread.SetBookLockService(bookLock)。**让 spread 可单独测试**（不 wire 时 bookLock=nil，nil-safe 路径走通）。
- **Don't fail spread on book_lock error**——book_lock 写失败只 log warn；spread 仍 return below_threshold。spread 是主路径，book_lock 是次要事件，error 不应阻塞主路径。
- **Same 30s dedup**——复用 `ImbalanceDedupSeconds = 30` const，跨 3 signal 一致；3 个 tick 写一次匹配 10s tick cadence。
- **lock_type 字符串**（`crossed` / `locked` / `unknown`）——不是 enum，forward-compat 跟 G18.10a signal_type / G19.0 ai_pick.action 同模式。
- **Non-positive bid/ask = feed glitch, NOT `unknown`**——bid=0 / ask=0 / negative 全部视为 data feed 问题（eastmoney 公开端点偶发返 0/0），不写 `unknown` row（避免每 tick spam 一行）。`bid.IsPositive() && ask.IsPositive()` 守门。

**反例（不要这样做）**：

- 写 `book_lock_sync` cron 独立跑——重 IO + 时序错位（spread 跟 book_lock 可能写到不同 hot tick 上）
- 把 book_lock 检测塞进 `OrderBookImbalanceService`——服务职责混乱，imbalance 跟 book_lock 是不同 anomaly
- 用 enum + GORM `autoMigrate` 加列加 const——string 是 forward-compat 首选

**何时该改成独立 cron / 独立 service**：

- 如果 book_lock 检测需要 access 其他 signal 的历史（比如需要看 imbalance 趋势判断 crossed book 是否持续）——那时 book_lock 自己跑独立 pipeline 合理
- 如果 book_lock 要加新维度（比如 duration_seconds 持续时间）需要独立状态——inline 没地方放
- 目前没有这些需求，inline 是最小且正确的选择

**参考**：G18.10 cleanup a 提交 `521ea59` `server/service/book_lock_service.go:DetectAndWrite` + `server/service/extra_signals_service.go:268-282` inline call；nil-safe 测试 `TestSpread_BookLockInline_NilSafe` 验证 boot race / unwired 情况；G18.10a 提交 `c634534` `service/extra_signals_service.go:266-272` 是 inline 触发的原始版（只 return below_threshold note，book_lock signal 待 cleanup）。

---

## G18.10/11c Period radio 移到 派生信号 panel-head —— 1 radio 控 4 fetch + 2 chart 而非 2 radio 各自

**陷阱**：G18.11c 已经把 period radio 加在 盘口 panel-head，只影响 cancel signal（depth / large_order 跟 period 无关）。G18.10/11c 加 extra_signals period 聚合时考虑两个 layout：

- **方案 A**：保留 盘口 radio + 派生信号 panel 也加一个独立 radio——2 个 radio 看起来 panel-level 隔离，但用户要分别调 2 个
- **方案 B**：把 radio 移到 派生信号 panel-head，让它驱动 4 fetch（cancel + imbalance + spread + book_lock）+ 2 chart（cancel bar + extra aggregate）的窗口 + bucket size——1 radio 全局控制

**alphahunter 的实际选择**：方案 B。理由：

- **Period 是时间维度的全局状态**——4 个 signal 都是订单簿异常，operator 在不同时间尺度下关注点一致（1m 盘中细颗粒 / 5m 默认 / 15m 午后汇总）。1 radio 4 fetch 跟单一心智模型一致
- **0 fetch duplication**——不重复 wire，4 fetch 共享 `pankouPeriod` state，watch period 触发 `reloadCancelSignal + reloadExtraSignals` 2 个并行 reload
- **Bucket size 同步**——`extraSignalsBucketMinutes` 跟 `cancelBarBucketMinutes` 共享同一 computed（=`pankouPeriod` 派生），2 个 chart bar 宽度永远对齐，视觉一致
- **panel-head-right 容器**——radio + subtitle flex space-between，避免 3-item 把 radio 挤中间（跟 G18.11c 同样的 CSS pattern，迁移零成本）
- **Default 5m 保留**——`pankouPeriod` 默认值不变；`extraSignalsMinutes = cancelSignalMinutes`（=60min@5m），存量用户零感知

**反例（不要这样做）**：

- 派生信号 panel 加自己的 radio，period state 跟 盘口 独立——用户切 1m 时 4 个 fetch 窗口不一致，operator 困惑
- 2 radio 放在 StockDetail 顶部一个全局 toolbar——破坏 panel 隔离，每个 panel 的 fetch 入口都看 toolbar 找 control 心智成本高
- 派 3 个 radio（cancel / imbalance+spread / book_lock）——过度细分，1m/5m/15m 选哪个是 operator 单一意图

**何时该改回 panel-local radio**：

- 4 个 signal 行为开始分化（比如 cancel signal 在 1m 频率下 noise 太大，operator 想 cancel 锁 5m 但 extra signals 切 1m）——那时 2 radio 各自调合理
- 新加 signal 跟现有 4 个 period 语义不同（按 tick / 按 5min）——新 radio 独立

**参考**：G18.10/11c 提交 `d2bcae1` `frontend/src/views/StockDetailView.vue:110-118` `extraSignalsMinutes` / `extraSignalsBucketMinutes` computed（共享 cancelSignal*）+ `:420-440` `reloadExtraSignals` 函数 + `:451-456` watch period 触发双 reload + `:733-759` 派生信号 panel-head radio 迁移；G18.11c 提交 `1cb68b5` 是 period radio 原始 盘口 panel-head 位置（迁移前的 anchor）。

---

## G18.x.a Backend aggregation for time-bucketed metrics — when NOT to client-side bucket

**陷阱**：G18.11a (cancel-signal bar chart) + G18.10/11c (extra-signals bar chart) 都用 client-side bucketing（`bucketCancelSignals` / `bucketExtraSignals` 纯 JS 工具，no new endpoint）。G18.x.a (depth volume profile) 想沿用同样模式，但实际数据量让 client-side 不可行。

**对比**：

| 项 | cancel-signal | extra-signals (3 kinds) | depth-aggregate |
| --- | --- | --- | --- |
| Window × rate × row | 60min × ~2 event/min × 1 row = ~120 row | 60min × ~2 event/min × 3 row = ~360 row | 60min × 6 tick/min × 20 row = **7200 row** |
| 1 天 window | ~2880 row | ~8640 row | **~172k row** |
| Client-side bucketing | OK, sub-ms | OK, sub-ms | **JS 解析 ~172k 行的 decimal string, ~50ms+** — period 切换每次都卡 |

**alphahunter 的实际选择**（G18.x.a）：跟 G18.10a (imbalance / spread) 一样 **backend aggregation**，不引入新 endpoint 也无法 client-side bucketing。`DepthService.Aggregate` 在 Go 服务端单次 SQL range query + in-memory map bucketing，O(n) where n≤100k。

**反例（不要这样做）**：

- 跟 G18.11a 一样 client-side 写个 `bucketDepthSnapshots(items, opts)` utility，前端 1 天窗口 172k row 解析 → period 切换每次都卡
- 加 server-side pre-aggregated table（`depth_volume_5m` 之类） + 写 cron → 写放大 5min 一次，operator 调 1m period 时还要重算
- 让前端自己算 1h window 然后 client-side bucket sub-bucket（1m / 5m / 15m）— 增加网络带宽 + 客户端解析负担，period 切换仍有 ~5ms lag

**何时该 backend aggregation**：

- 单 code × window × rate × row > 5000 — client-side 解析开始痛
- 数据已经 server-side 持久化（depth_snapshot 已有 G18.1 / G18.3 写入路径）— 复用零额外 IO
- 多 chart 共享同一 aggregation（`G18.10/11c + G18.x.a + G18.x.b` 都 5min bucket）— server-side 统一算一次，多 chart 复用

**何时 client-side bucketing 更合适**：

- 数据量小（cancel / extra signals 那种 ~100 row / window）
- 需要 sub-bucket 灵活性（前端按需切更细颗粒）—— backend 给 1m window，前端 bucket 5s / 30s 都可以
- 多个 client (web / mobile / CLI) 都消费——client-side bucketing 一次写好

**参考**：G18.x.a 提交 `362254c` `server/service/depth_service.go:241-396` `Aggregate` + `aggregateWithNow`；G18.11a 提交 `f6c9576` `frontend/src/utils/cancel_signal_buckets.ts` 跟 G18.10/11c 提交 `d2bcae1` `frontend/src/utils/extra_signals_buckets.ts` 是 client-side 模式的两个 anchor。

## G18.x.a 时间敏感 Go test 必须 caller-pinned now —— 跟 G18.11a `bucketCancelSignals(now)` 同模式

**陷阱**：G18.x.a `DepthService.Aggregate` 内部用 `time.Now()` 算 partial-current-bucket 边界 + SQL range filter。写 test 时如果 fixture 用 `time.Date(2026, 7, 22, 10, 14, ...)` 这种 hard-coded 时间戳，跟 service 内的 `time.Now()` 差几年，SQL `WHERE snapshot_time >= ?` 永远不 match，bucket 返回 0。

**踩坑顺序**（浪费了 ~30min debug）：
1. fixture 用 `time.Date(2026, 7, 22, ...)` 跟 service `time.Now()` 差几年 → 0 bucket
2. 改 `time.Now().Truncate(time.Minute)` 但 wall clock 在跑 test 跨过 minute boundary → 偶发 0 bucket
3. 改 `time.Now().Add(30s).Truncate(5*time.Minute)` 想稳定 → 但 seed -2m / -4m 偶尔落 partial bucket
4. 最后方案：service 加 private `aggregateWithNow(ctx, tsCode, b, w, now time.Time)`，public `Aggregate` 委托它传 `time.Now()`，test 直接调 WithNow 传 test-anchor 同一个 now

**alphahunter 的实际选择**（`server/service/depth_service.go:241-262`）：

```go
// 公共 wrapper —— 真实场景
func (s *DepthService) Aggregate(ctx, tsCode, b, w) {
    return s.aggregateWithNow(ctx, tsCode, b, w, time.Now())
}

// 私有 testable variant —— caller-pinned time
func (s *DepthService) aggregateWithNow(ctx, tsCode, b, w, now time.Time) {
    // 内部所有 now.X() 都用 caller 传的 now
    ...
}
```

**关键设计点**：

- **公共 API 不变** —— handler 仍调 `Aggregate` 不感知 underlying WithNow
- **private 暴露给同 package 的 test** —— Go 私有跨 package 不允许，但同 package test 可见，零额外 export
- **aggregateWithNow 不写文档** —— test-only API, 注释清楚"tests use this directly with a fixed now"
- **避免 `Build context.WithValue` 传 now** —— 加 context 噪音，handler 不需要知道
- **避免 mock clock (e.g. clockwork)** —— 加依赖, 现在方案零依赖

**反例（不要这样做）**：

- **让 test 跟 service 共享 `time.Now()`** —— wall clock 在 test setup / service call 之间跨 minute boundary 时偶发 flake
- **加 global `var NowFunc = time.Now` testable hook** —— 全局可变状态，并发 test 互相污染
- **给 service 加 `SetClock(c Clock)` 注入** —— 简单事情复杂化, 需要新 interface + 实现

**何时 caller-pinned now 必要**：

- 服务内有 `time.Now()` 用法 + 部分逻辑依赖 wall clock 跨 minute/hour 边界（partial-bucket / window / dedup / TTL 之类的判断）
- test 写 fixture 用相对时间（`time.Now().Add(-X*time.Minute)`）但 service 内有独立 `time.Now()` —— 两边不同步
- 偶尔 flake（test 在 minute 边界跨过时失败，平时通过）—— 100% 命中

**何时不需要**：

- service 内部全部用 caller 传参（API handler 传 time.Time）—— test 直接传固定值
- fixture 用 `time.Date(...)` 跟 service 同步（需要 service 接受 now 参数或者全局锚点）
- 测试不需要测时间相关逻辑（只测纯计算）

**参考**：G18.x.a 提交 `362254c` `server/service/depth_service.go:241-262` Aggregate + aggregateWithNow 双签名；G18.11a 提交 `f6c9576` `frontend/src/utils/cancel_signal_buckets.ts:69-72` `bucketCancelSignals(items, { ..., now })` 是同模式在 JS 端的实现（caller-pinned now 防止 chart x-axis 跨 second/minute 漂移）。G18.20.3 cleanup `203107b` 同样模式用 `ORDER BY ... LIMIT 1` 代替 `MAX()` 解决 sqlite 跨 backend 时间 round-trip 问题。

## G18.x.b 2 chart side-by-side 在 panel 顶部 — 共享 period radio 但分 panel 隔离职责

**陷阱**：G18.10/11c `ExtraSignalsAggregateChart`（3-series stacked bar：imbalance / spread / book_lock 异常事件密度）已经在 派生信号 panel-body 顶部。G18.x.b 加 `DepthProfilePanel`（bid/ask volume profile）时考虑 2 种 layout：
- **方案 A**：depth profile 加到现有 chart 旁边 — 2 chart 并排在 panel 顶部，下面 3 cells
- **方案 B**：depth profile 开新 panel（在派生信号 跟 资讯 之间）—— 完全独立

**alphahunter 的实际选择**：方案 A。理由：
- **共享 period state** — depth 跟 extra signals 都用 `pankouPeriod`（1m/5m/15m），1 radio 控 4 fetch + 3 chart（cancel + extra signals + depth aggregate），不再加新 control
- **概念互补** — depth profile = 资金流走势，extra signals = 异常事件密度，两个 chart 一起回答"这个 code 在过去 N 分钟发生了啥"，逻辑上属于"派生信号"panel
- **避免 panel 数量膨胀** — StockDetail 现在 5 个 panel，再加就滚动更长
- **可视化密度** — panel 顶部 2 chart 横排（1024+ width），下面 3 cell，下面是其他 panel，1 屏内可看完

**反例（不要这样做）**：

- 开新 panel "盘口 volume profile" —— 跟 派生信号 重叠概念，operator 切 2 panel 看相关数据
- 把 depth profile 跟 large-order 放一起（都 volume 类）—— large_order 是 day-aggregated 跟 period 无关，period radio 影响 depth 但不影响 large_order，跨 panel 状态联动容易误读
- 用 1 chart 4-series 整合 depth + extra signals —— book_lock 跟 imbalance 紫色 + 红色，bid 红色，全堆一起视觉过载

**何时该拆 panel**：

- chart 数量 ≥ 4，panel-body 太长（2 charts + 3 cells + extra annotations 已接近 1000px 高度）
- chart 概念分属不同决策层（资金流 = 跟单决策 vs 异常事件 = 风控告警）— 拆 panel 让用户按决策上下文切换
- 2 chart 的 period state 开始分化（depth 想 1m，extra signals 想 5m）— 拆 panel + 拆 radio

**参考**：G18.x.b 提交 `459dae8` `frontend/src/views/StockDetailView.vue:798-874` panel-body 顶部 `.extra-charts-grid` 2 chart layout + `reloadDepthAggregate` 函数 + watch period 触发 3 reload；G18.10/11c 提交 `d2bcae1` `frontend/src/views/StockDetailView.vue:798-812` 既有 `ExtraSignalsAggregateChart` 位置（迁移前是 1 chart 单 top，迁移后变 2 chart 左 depth 右 extra）。

## Viper mapstructure DecodeHook 必须显式支持 shopspring/decimal.Decimal

**陷阱**：viper 默认 DecodeHook 不认 `decimal.Decimal` 类型，yaml 里写 `imbalance_threshold: "0.7"`（decimal 必须 string 不能裸 float 否则 yaml 精度爆炸），`v.Unmarshal(&cfg)` 直接 panic：
```
unmarshal config failed: 1 error(s) decoding:
* cannot decode 'string' into struct field PankouConfig.imbalance_threshold of type decimal.Decimal
```
or
```
expected a map or struct, got 'string'
```

**触发条件**：
- 任何 `config.go` struct 含 `decimal.Decimal` 字段（mapstructure tag 标了 yaml key）
- `v.Unmarshal(&global.AH_CONFIG)` 不带 DecodeHook 注入
- G22.8 之前 PankouRetention 等 struct 全是 `time.Duration` / `int` / `bool` / `string` —— 不会踩

**alphahunter 影响范围**：G22.8 起的 `PankouConfig.ImbalanceThreshold` / `PankouConfig.SpreadWideningRatio` 是首个 decimal 字段，后续 G22+ 任何 model 想加 money/pct 字段 config-driven 都会撞。

**修法**（`server/initialize/config.go`）：

```go
import "github.com/go-viper/mapstructure/v2"
import "github.com/shopspring/decimal"

decimalHook := func(from, to reflect.Type, data any) (any, error) {
    if to != reflect.TypeOf(decimal.Decimal{}) {
        return data, nil
    }
    s, ok := data.(string)
    if !ok {
        return data, fmt.Errorf("decimal hook: expected string, got %T", data)
    }
    return decimal.NewFromString(s)
}
decOpt := func(d *mapstructure.DecoderConfig) {
    d.DecodeHook = mapstructure.ComposeDecodeHookFunc(
        d.DecodeHook,  // 保留 viper 默认 hook (time.Duration / string-to-int 等)
        decimalHook,
    )
}
if err := v.Unmarshal(&global.AH_CONFIG, decOpt); err != nil { ... }
```

**关键细节**：
- **`mapstructure.ComposeDecodeHookFunc` 不要用 `d.DecodeHook = decimalHook`** —— 会覆盖 viper 默认 hook（`time.Duration` 跟 string-to-int 都是默认 hook 处理的，丢了就 spread_window / depth_hot_timeout 等 `time.Duration` 字段全部报错）
- **用 `go-viper/mapstructure/v2`（不是 `mitchellh/mapstructure`）** —— viper 1.21 默认 import v2，混 v1 / v2 编译错
- **decimal 字段 yaml 写 string `"0.7"` 不能写 float `0.7`** —— yaml 1.1 把 `0.7` 解析成 float64，decimal.NewFromString 期望 string；且 float 精度丢（`0.7` 实际是 `0.69999999999999996`）

**排查路径**：
1. 启动 panic "cannot decode 'string' into" → 命中本陷阱
2. `v.Unmarshal` 不带 `decOpt` → 缺少 hook 注入
3. 写 `d.DecodeHook = decimalHook`（不 Compose）→ 丢默认 hook，其他字段连环报错

**参考**：G22.8 branch `g22.8-housekeep-config` `server/initialize/config.go:78-101` decimal hook 注入 + `server/config/config.go:247-265` PankouConfig 10 字段 + `server/config/config_test.go` 3 case（defaults/explicit/partial）。

## PankouConfig 0-or-explicit rule — 9 字段跨 4 service/job 一致应用

**陷阱**：G20.3 cleanup 给 `PankouConfig.SpreadWindow` 立了"0 = G18.5 default / 非零 = override"规则，但 G22.8 一次性扩 9 字段时容易在 service 跟 job 各自单独实现"0 fallback"逻辑，散落在多个 if 分支里。

**alphahunter 的实际选择**（G22.8）：**helper 集中 + closure 入口 resolve 一次**：
- `jobs/resolvedDepthTimeouts(cfg) (hot, cold, request time.Duration)` —— 3 field 0 → G18.5 const
- `jobs/resolvedLargeOrderTimeouts(cfg) (hot, cold, request time.Duration)` —— 3 field 0 → G18.5 const
- `service.NewOrderBookImbalanceService` / `NewSpreadSignalService` / `NewBookLockSignalService` —— constructor 内部 resolve cfg field

调用 pattern：
```go
func DepthPollHot(svc, cancelSvc, src, db, log, timeouts PankouPollerTimeouts) func() (int, error) {
    hotTimeout, _, reqTimeout := resolvedDepthTimeouts(timeouts)  // ← 入口 resolve 一次
    return func() (int, error) {
        ctx, cancel := context.WithTimeout(context.Background(), hotTimeout)
        // ... closure 内 hotTimeout 已经是 effective value，0 不会是 0
    }
}
```

**关键细节**：
- **`IsZero()` 不是 `== nil`** —— `decimal.Decimal` 的零值是 `"0"`（不是 nil），`cfg.ImbalanceThreshold.IsZero()` 是正确判断；`cfg.SpreadWideningRatio.IsZero()` 同理
- **int 字段用 `<= 0`** —— `cfg.DedupSeconds` 是 int，operator 写 -1 也 fallback 到 const（防御负数）
- **`time.Duration` 字段用 `== 0`** —— `time.Duration` 是 `int64` 别名，0 等同 `0*time.Nanosecond`；`0 == time.Duration(0)` 是 `true`；直接判等
- **不要在 closure 内部反复判 0** —— `resolvedDepthTimeouts` 在 closure factory 调用一次，结果传给 inner func；hot path 一次 ctx.WithTimeout 0 fallback 不可能发生

**反例（不要这样做）**：
```go
// ❌ 散落 if fallback
func (s *Service) Compute(...) {
    if s.imbalanceThreshold.IsZero() {
        s.imbalanceThreshold, _ = decimal.NewFromString(ImbalanceThreshold)
    }
    // 每个 use site 都写一遍，operator override 改完 service 跟 const 不一致
}

// ❌ closure 内部重复判 0
return func() (int, error) {
    hot := timeouts.DepthHotTimeout
    if hot == 0 { hot = defaultDepthHotTimeout }
    ctx, cancel := context.WithTimeout(..., hot)
    // ... hot 在 hot path 每次调用都判
}
```

**何时不需要 helper**：
- 字段数量 1（直接 inline 判 0 + fallback）
- 字段在 caller 已知非零（operator 必须显式传，无 default 路径）
- struct 没用上 G18.5 const 作 fallback

**何时需要 helper**：
- 同 struct 多个 0-or-explicit field（3+ 个，如 PankouPollerTimeouts 6 个）
- field 跨多个 closure / service 共享（DepthPollHot + DepthPollCold + LargeOrderPollHot + LargeOrderPollCold 都拉同一 struct）
- 0 路径有 const 默认值（不是空跑 / 不是 panic）

**参考**：G22.8 branch `g22.8-housekeep-config` `server/jobs/depth_poll.go:60-93` `resolvedDepthTimeouts` + `resolvedLargeOrderTimeouts` helpers + 6 default const；`server/service/extra_signals_service.go:122-144` `NewOrderBookImbalanceService` 入口 resolve pattern。

## DispatchDeps 多 init site 同步：operator config 改一处全 site 生效

**陷阱**：G22.8 给 `jobs.DispatchDeps` 加 `PollerTimeouts PankouPollerTimeouts` 字段，operator 在 config.yaml 改了 `depth_hot_timeout: 120s`，期望 live cron 跟 admin UI re-registration 都用新值。但 `DispatchDeps` 在两处构造：
- `initialize/scheduler.go:73` —— live cron 启动时
- `initialize/scheduler_manager.go:53` —— admin UI resolver

**任一处漏 populate PollerTimeouts** → 一个走 config override、一个走 zero-value G18.5 default，operator 切 config 后行为不一致（admin UI re-registration 用 default，live cron 第一次启动用 override；或反之）。

**alphahunter 的实际选择**：两处 init site 都从 `global.AH_CONFIG.PankouConfig` 拉同一组 6 字段填充，注释明确"same wiring as initialize/scheduler.go"，避免单边改：
```go
// initialize/scheduler.go (live cron)
deps := jobs.DispatchDeps{
    Mgr: mgr, DB: db, ...
    PollerTimeouts: jobs.PankouPollerTimeouts{
        DepthHotTimeout:          global.AH_CONFIG.PankouConfig.DepthHotTimeout,
        DepthColdTimeout:         global.AH_CONFIG.PankouConfig.DepthColdTimeout,
        // ... 6 字段
    },
}

// initialize/scheduler_manager.go (admin UI resolver) — 同 pattern + 注释 "same wiring as initialize/scheduler.go"
```

**关键细节**：
- **不要写 `populatePollerTimeouts(&deps)` helper** —— helper 藏 6 字段映射，code review 看不出"两处 init site 同步"；inline 6 字段映射看着重复但暴露所有耦合点
- **init site 加新字段时，cross-check 两处都加** —— grep `jobs.DispatchDeps{` 找所有 init site，每个都 review
- **Test 覆盖两个 init site** —— `TestScheduler_BuildJobFuncRecognizesG4Jobs` 这种 indirect test 只过 live cron；admin UI resolver 没 direct test，新字段加进来需要手动 verify

**反例（不要这样做）**：
```go
// ❌ 单边改：live cron 用 config，admin UI resolver 漏 PollerTimeouts
// initialize/scheduler.go
deps := jobs.DispatchDeps{ ..., PollerTimeouts: jobs.PankouPollerTimeouts{...} }
// initialize/scheduler_manager.go ← 漏！
deps := jobs.DispatchDeps{ ..., /* PollerTimeouts 缺省 zero-value */ }
// 结果：operator 改 depth_hot_timeout: 120s, live cron 走 120s, admin UI re-registration 走 90s default
```

**何时需要双 site 同步**：
- `jobs.DispatchDeps` / 类似 deps struct 跨多个 init site 构造
- 任何 config-driven field 加进 deps struct（spread_window / poller_timeouts / lock_ttl 等）
- admin UI re-registration 路径有独立 resolver（vs 只用 live cron 一次注册）

**何时不需要**：
- deps struct 只在一个 init site 构造（live cron only，admin UI 走 DB 直接读）
- config 改完需要 server restart 才生效（viper WatchConfig 没启用），单点就够

**参考**：G22.8 branch `g22.8-housekeep-config` `server/initialize/scheduler.go:73-95` live cron 填充 + `server/initialize/scheduler_manager.go:53-72` admin UI resolver 同步填充 + `server/jobs/dispatch.go:23-39` DispatchDeps struct 新 field。

## Eastmoney 公开 endpoint 3 选 1：fflow/daykline / kline/get / details/get

**陷阱**：eastmoney push2 / push2his 公开 endpoint 有 3 套"大单流"相关接口，颗粒度 + 时段限制 + 公开可达性完全不同。G22.1 选错 endpoint 会让 phase 完全不工作（market hours only、空数据、限速等）。

**3 套 endpoint 行为对比**：

| Endpoint | Host | 颗粒度 | 时段限制 | 公开可达 | 用途 |
| --- | --- | --- | --- | --- | --- |
| `fflow/daykline/get` | push2his | daily-aggregated | 任何时段 | ✅ 稳 | G18.0~G18.7 daily 主力/大单/中单/小单 |
| `kline/get?klt=1` | push2his | 1-min kline | 任何时段 | ✅ 稳 | G22.1 1-min bar proxy per-fill |
| `kline/get?klt=101` | push2his | daily kline (OHLCV) | 任何时段 | ✅ 稳 | G18.0 daily bar |
| `kline/get?klt=30` | push2his | 30-min kline | 任何时段 | ✅ 稳 | G18.0 30-min intraday |
| `details/get?pos=-N,-1` | push2 (realtime) | 逐笔 (per-tick) | **market hours only** | ⚠️ 收盘后空 | 真正的 per-fill，但 09:30-15:00 才有数据 |
| `details/get?secid=...&date=` | push2his | 逐笔 historical | **不可用** | ❌ 始终空 | 公开端点屏蔽，付费数据 |

**alphahunter G22.1 选 `kline/get?klt=1` (push2his) 的理由**：
- 任何时段可达（不依赖 market hours，cron 9-15 跑都稳）
- 公开端点稳定（`fflow/daykline/get` 同样的 host，限速 30 req/s host-wide 跟 sibling 一致）
- 颗粒度 240x（1 trading day = 240 minute bars vs 4 daily tier rows）
- 1-min bar amount 可作 per-fill proxy（threshold 50 万过滤后 1 row/bar）

**反例（不要这样做）**：
- **realtime `push2 details/get` (market hours only)** — 收盘后返 `"details":[]`，冷启 cron 9-15 跑都稳但 15:00 后 cron tick 永远空
- **historical `push2his details/get?date=YYYYMMDD`** — 公开端点屏蔽，永远返空（"full":1 但 details=[]）
- **hybrid（1-min kline + realtime per-tick）** — 2 endpoint 2 parser 2 composite key 维护 2x，service 层要 merge / dedup 两路，迁移期复杂度 2x

**何时用 daily / realtime / 1-min**：
- **daily `fflow/daykline/get`** — daily context 报告（"今天主力净流入 5 亿"），G18.1 daily 路径
- **realtime `push2 details/get`** — 真正逐笔 buy/sell（fund-flow order 起源方向 + 真实 ticks），市场微观结构分析，留 long-term
- **1-min kline `push2his kline/get klt=1`** — 颗粒度 + 时段 + 稳定性三方权衡最佳，G22.1 per-fill 默认

**参考**：G22.1.a commit `ad0ec8f` `server/source/akshare/perfill.go:32-67` doc comment 三套 endpoint 对比；G22.1.a 决策记录在 G22 arch v2.1 §9 G22.1 候选行。

## 1-min kline CSV 时间格式 `YYYY-MM-DD HH:MM` 不是 `YYYY-MM-DD`

**陷阱**：eastmoney `kline/get` 返回的 CSV row 第一个字段是日期时间，但 klt=1 (1-min) vs klt=101 (daily) 格式不同：
- klt=101 (daily) — `2026-07-28` (10 chars)
- klt=1 (1-min) — `2026-07-28 09:30` (16 chars, 空格分隔)

直接用 `time.Parse("2006-01-02", parts[0])` 解析 1-min 格式 → `parsing time "2026-07-28 09:30" as "2006-01-02": cannot parse "09:30"` 错误，row 全部 skipped 静默丢失。

**alphahunter 影响范围**：G22.1 `parsePerFillRows` 第一次踩到（kline.go `parseKlineDailyRow` 走 klt=101 用 `2006-01-02` layout，perfill.go 必须用 `2006-01-02 15:04` layout）。

**修法**：

```go
// kline.go:179 — daily kline, 10 chars
date, err := time.Parse("2006-01-02", parts[0])
// klt=101 only

// perfill.go:NNN — 1-min kline, 16 chars
barTime, err := time.ParseInLocation("2006-01-02 15:04", parts[0], time.Local)
// klt=1 only
```

**关键细节**：
- **`time.ParseInLocation` 不是 `time.Parse`** — 1-min kline 解析是本地时间（`09:30` 是 Asia/Shanghai 09:30），`time.Parse` 默认 UTC 解析会偏移 8h，bar 跨日错误
- **`time.Local` 是 process-local TZ** — 假设 server 跑在 Asia/Shanghai TZ（docker / k8s 部署通常设 `TZ=Asia/Shanghai`）；如要严格跨 TZ 兼容，pass `time.FixedZone("CST", 8*3600)` 显式
- **klt=5 (5-min) / klt=15 (15-min) / klt=30 / klt=60** 也用 `2006-01-02 15:04` layout（G22.x 未来可加 per-period 切换；当前 G22.1 只 klt=1）
- **silent skip on parse err** — `continue` 而非返回错误，单行 malformed 不影响整批；G18.0 `parseKlineDailyRow` 同 pattern

**排查路径**：
1. `FetchPerFill` 返空但 upstream 200 OK + 有 klines → parse 失败 silent skip
2. 加 `s.log.Debug("perfill: skipped row", zap.String("row", line))` 看 skipped 数
3. row 第一个字段 16 chars 含空格 → 命中本陷阱

**反例（不要这样做）**：
```go
// ❌ 复刻 kline.go 写法，klt=1 时返 "cannot parse 09:30"
date, err := time.Parse("2006-01-02", parts[0])
// ❌ 不指定 TZ，server TZ=UTC 时 09:30 解析成 01:30（偏移 8h）
barTime, err := time.Parse("2006-01-02 15:04", parts[0])
```

**何时需要关注**：
- 新 source adapter 解析 eastmoney `kline/get` 任何 klt 都涉及
- 任何"分钟级"时间字段（不只是 1-min，5/15/30/60-min 同 pattern）
- 跨 TZ 部署（UTC server + Asia/Shanghai 数据）— 显式 `time.FixedZone`

**参考**：G22.1.a commit `ad0ec8f` `server/source/akshare/perfill.go:165-170` `parsePerFillRows` 时间解析；对比 `server/source/akshare/kline.go:179` `parseKlineDailyRow` daily 写法。

## Composite unique key 跨数据源粒度共存 by trade_time + order_type

**陷阱**：model schema 设计时 composite unique key 决定"哪些 row 在同一表不冲突"。G22.1 之前 large_order 表的 unique key `(ts_code, trade_time, tier)` 假设 trade_time 单一粒度（daily=YYYY-MM-DD midnight）。G22.1 加 1-min kline 写入后，trade_time 变成 YYYY-MM-DD HH:MM 多种粒度。

**alphahunter 的实际选择**：key **不改**，daily row (HH:MM=00:00) 跟 per-fill row (HH:MM=09:30+) 在同一 ts_code + tier 下自然不冲突（同分钟不重复）。`order_type` 字段作数据源 discriminator：
- daily row: `order_type = "主力"` / `"大单"` / `"中单"` / `"小单"`
- per-fill row: `order_type = "1min_kline"`

下游消费方（API / panel / housekeeping）按 `order_type` 区分两路 row。

**为什么 unique key 不加 `order_type` 进 key**：
- 同一 ts_code + trade_time + tier + order_type 不会同时有 2 路（同一来源不会写两次）— 加 order_type 进 unique key 是冗余
- 加 order_type 进 unique key 会让 G18.1 历史的 daily row 跟 G22.1 per-fill row 用不同 unique key 索引，query plan 退化
- 复合 key 越短越快 `(ts_code, trade_time, tier)` vs `(ts_code, trade_time, tier, order_type)`

**反例（不要这样做）**：
- **新表 per_fill_large_order 独立存** — 拆表破坏 panel JOIN / 单 query 看 daily + per-fill；G18.11 panel 一次拿两路 row 比拆表更省
- **加 order_type 进 unique key** — 索引冗余、query 慢、迁移期 ALTER TABLE 锁表
- **per-fill row 改写 daily row**（"用 per-fill 覆盖 daily amount"）— 破坏 G18.1 既有数据完整性；hybrid mode 两个并存才对

**何时该拆表 / 改 key**：
- 同一 (ts_code, trade_time, tier) 真有冲突（多个 per-fill 写同一分钟同 tier）→ 用 sequence ID / 复合 (ts_code, trade_time, tier, side) 拆
- 数据源 2 路 row 字段差异大（不是 order_type 一字段能区分）→ 拆表
- query pattern 永远只查 1 路（panel 永远只显示 daily）→ 拆表

**参考**：G22.1.b commit `adc7de6` `server/service/large_order_service_test.go` `TestLargeOrder_SyncPerFill_CoexistsWithDaily` 验证 daily HH:MM=00:00 + per-fill HH:MM=09:35 同 ts_code 共存 2 rows；`server/service/large_order_service.go:46-90` `SyncDaily` + `SyncPerFill` 共用 `upsertOne` 路径，order_type 字段在 row 上自带。

## Source 接口加 1 方法 = 12+ test mock 加 stub

**陷阱**：`source.Source` 接口被 3 个 prod 实现（akshare / baostock / tencent）+ 1 个 source 包自带 mock + 12+ test mock 实现，跨 jobs/api/service/initialize 4 个 package。任何接口方法新增都要更新 12+ mock 让编译通过，漏 1 个 = `*fakeXxxSource does not implement source.Source (missing method Yyy)` 编译错。

**alphahunter G22.1 真实情况**：
- G22.1.a 加 `FetchPerFill` 接口方法 = 12+ mock 加 stub：
  - `server/source/source_test.go`（source 包自带 mock）
  - `server/source/tencent/tencent.go` + `tencent_test.go`
  - `server/source/baostock/baostock.go` + `baostock` tests
  - 9 个 jobs test mock：`depth_poll_test.go` / `financial_sync_test.go` / `index_list_sync_test.go` / `industry_sync_test.go` / `kline_sync_test.go` / `large_order_poll_test.go` / `quote_push_test.go` / `quote_sync_test.go` / `top_list_sync_test.go` / `zt_pool_sync_test.go`
  - 2 个跨包 mock：`api/v1/market_test.go` / `service/market_service_test.go`

**alphahunter 的实际选择**：批量加 stub 用一次性 Python 脚本（`/tmp/add_perfill_stubs.py`），跑过去比手改快 10x：

```python
#!/usr/bin/env python3
"""Insert FetchPerFill stub after each FetchLargeOrder method in a Go test file."""
import re
from pathlib import Path
files = [...]  # 12 file paths
PATTERN = re.compile(
    r"^(func \([^)]+\) FetchLargeOrder\([^)]*\)[^{]*\{)\n((?:.*\n)*?)\}\n",
    re.MULTILINE,
)
for fpath in files:
    src = Path(fpath).read_text()
    # Insert (RECV) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) { return nil, source.ErrNotImplemented }
    # after each FetchLargeOrder
    ...
```

**关键细节**：
- **stub 返 `source.ErrNotImplemented`** — 跟 baostock / tencent prod 实现一致（"this source doesn't support this method"），不会被 caller 误以为真数据
- **用 regex 找 `func (RECV) FetchLargeOrder(... { ... }` 整段**，插 stub 在 `}` 后，避免破坏方法体（有些 mock 内有 if-else 分支）
- **re.sub + re.finditer + reverse insert** — 一次 pass 多文件，10x speedup vs 手改
- **写完跑 `go vet ./...` 验证编译** — 漏 1 个 mock 立刻暴露

**反例（不要这样做）**：
- **手改 12 个文件** — 10+ 分钟，regex 改 1 次
- **删 mock 不实现新方法**（`var _ source.Source = (*mockSource)(nil)` 删掉）— 编译错时掩盖问题不暴露
- **`ErrNotImplemented` 改 `nil, nil`** — 静默返空，caller 无法区分"source 不支持"和"source 暂时无数据"，会反复重试

**何时需要批量 stub 脚本**：
- 接口新增 1+ 方法 + 跨 ≥5 个 test mock
- mock stub 内容高度一致（都是 `return nil, ErrNotImplemented`）
- 写 regex / Python 一次比手改 12 个文件快

**何时手改**：
- 接口新增 1 方法 + 仅 1-2 个 mock 受影响
- mock stub 内容不一致（部分有逻辑分支）
- 临时 dev hack，懒得写脚本

**参考**：G22.1.a 临时脚本 `/tmp/add_perfill_stubs.py`（25 行 Python）批量加 12 个 mock stub；commit `ad0ec8f` 20 files changed 包含 12 mock stub + 3 prod impl + 1 source mock + 2 新文件。

## Prometheus 源层埋点：trySources 中央拦截 vs 每个 Fetch\* 方法埋点

**陷阱**：source.Manager 暴露 12 个 Fetch\* 方法（FetchStockList / FetchKlineDaily / FetchDepth / FetchLargeOrder / FetchPerFill / FetchTopList / ...），每个都过 `trySources` 通用 helper。如果在每个 Fetch\* 方法里手写 `metrics.SourceFetchTotal.WithLabelValues(...).Inc()` 会有 12 处重复 + 新增接口方法时漏埋点。

**alphahunter 的实际选择**：G22.5.a 在 `trySources` 中央拦截，1 处埋点覆盖所有 12 个 Fetch\* 方法 + 未来新增的接口方法（只要走 `trySources` 自动 wire）。

```go
// source/manager.go trySources — 1 wire 覆盖 12 Fetch* 方法
func trySources[T any](...) (T, error) {
    // ... 每 attempt (primary + 每个 fallback) 都 observe
    start := time.Now()
    res, err := op(ctx, primary)
    observeSourceAttempt(opName, primary.Name(), time.Since(start), err)
    // ... 同 pattern for each fallback
    metrics.SourceFetchTotal.WithLabelValues(lastSource, opName, "error_exhausted").Inc()
}

func observeSourceAttempt(opName, sourceName string, dur time.Duration, err error) {
    status := classifySourceStatus(err)
    metrics.SourceFetchTotal.WithLabelValues(sourceName, opName, status).Inc()
    metrics.SourceFetchDurationSeconds.WithLabelValues(sourceName, opName).Observe(dur.Seconds())
    if err != nil {
        kind := classifySourceKind(err)
        if kind != "" {
            metrics.SourceErrorsTotal.WithLabelValues(sourceName, opName, kind).Inc()
        }
    }
}
```

**关键细节**：
- **每 attempt observe（不只是成功的）** — fallback 慢的场景（akshare 5s 超时 + tushare 401 重试 30s = 35s）能 surface，alert 能 catch；只 observe 成功 attempt 隐藏 fallback 慢问题
- **`opName` 用调用方传 hardcode 字符串**（不是 reflect 拿函数名）—— 字符串比 reflection 快、Prometheus label 更稳（避免函数签名改了 label 跟着变）
- **`error_exhausted` 在 trySources 末尾单独 emit 一次** —— 不是每次 attempt 的 status，而是 "all fallbacks tried, all failed" 的 final 状态，alert 区分 "primary 挂了" vs "all sources down"
- **Status / kind 分两张表（`source_fetch_total` 跟 `source_errors_total`）** — errors_total 单独存在不 filter fetch_total，alert 规则 `rate(source_errors_total[5m]) > 0.1` 比 `rate(source_fetch_total{status!="ok"}[5m]) > 0.1` 简洁

**反例（不要这样做）**：
```go
// ❌ 每个 Fetch* 方法手写埋点
func (m *Manager) FetchStockList(ctx context.Context) ([]model.Stock, error) {
    start := time.Now()
    res, err := trySources(ctx, "FetchStockList", m.primary, m.fallback, m.log, ...)
    metrics.SourceFetchTotal.WithLabelValues("akshare", "FetchStockList", "ok").Inc()
    metrics.SourceFetchDurationSeconds.WithLabelValues("akshare", "FetchStockList").Observe(time.Since(start).Seconds())
    return res, err
}
// 12 个方法 12 处重复 + 新增 Fetch* 方法易漏

// ❌ 只 observe 成功 attempt
if err == nil {
    metrics.SourceFetchTotal.WithLabelValues(sourceName, opName, "ok").Inc()
}
// fallback 慢的 latency 不被记录，alert 失效
```

**何时该每个 Fetch\* 方法手写埋点**：
- 不同 Fetch\* 方法 metric label 维度不同（per-ts_code / per-symbol / per-period 等）
- per-call 错误处理差异大（不是统一 fallback 流程）
- 极少数 Fetch\* 方法（< 5 个）+ 没有 helper 共享

**何时该中央拦截**：
- 12+ 个 Fetch\* 方法都走同一 fallback 流程
- metric label 维度统一（source + method + status）
- 新增 Fetch\* 方法是常态（G22.1 加了 FetchPerFill，未来可能加 FetchOption 等）

**参考**：G22.5.a commit `4870be2` `server/source/manager.go:127-235` `trySources` + `observeSourceAttempt` + `classifySourceStatus/Kind`；7 new tests in `server/source/source_metrics_test.go` 验证 5 个 status / 4 个 kind / fallback 路径。

## Bounded cardinality：metric label 取值集合必须有限且已知

**陷阱**：Prometheus 指标 label 取值集合无限（如 ts_code / user_id / order_id）会让 series 数量爆炸（label cardinality explosion），prometheus 内存 / 查询 / dashboard 加载时间全部爆炸。G22.5.a 早期如果把 `ts_code` 加进 source_fetch_total label，100 hot codes × 12 methods × 5 status = 6000 series × 3 sources = 18k series，单 backend pod 内存 + 100%。

**alphahunter 的实际选择**：
- `source_fetch_total{source, method, status}` — 3 + 12 + 5 = 180 max series
- `source_errors_total{source, method, kind}` — 3 + 12 + 4 = 144 max series
- `perfill_bars_total{source, outcome}` — 3 + 5 = 15 max series
- `perfill_last_bar_timestamp_seconds{source}` — 3 series

**关键规则**：
- **每个 label 的取值集合在 schema 阶段就要 bounded** — `source` 是 3 个 fixed string（akshare / baostock / tencent），`method` 是固定的 12 个接口方法名，`status` 是 5 个稳定 enum 值
- **不要把业务实体 ID 加 label**（ts_code / user_id / order_id / symbol）— 走 SQL / job_logs 查，不要走 metrics
- **加新 status / kind 值要改 label enum + alert 规则 + dashboard 表达式** — 三处必须同步，breaking change
- **per-ts_code 错误率走 job_logs 表** — 想看 "600519.SH 这次 fetch 失败原因" 直接 SQL `SELECT * FROM job_log WHERE error LIKE '%600519%'`

**反例（不要这样做）**：
```go
// ❌ 加 ts_code label
metrics.SourceFetchTotal.WithLabelValues(sourceName, opName, tsCode, status).Inc()
// 100 codes × 12 methods × 5 status = 6000 series × 3 sources = 18k
// 加上 raw time series + 高频 scrape 内存爆炸

// ❌ 加 user_id label（"哪个 user 触发的 fetch"）
metrics.SourceFetchTotal.WithLabelValues(sourceName, opName, userID, status).Inc()
// user_id 10k+ 取值 → 720k series，单 pod 立即 OOM
```

**何时可以加业务 ID label**：
- 业务实体数 < 100（< 100 series）
- 业务实体数有 hard cap（如 enum 表 only 5-10 个值）
- 实体 ID 用 hash bucket（`floor(user_id / 1000)` 之类）粗化

**何时不能加**：
- 实体数无 upper bound（user / order / trade 个数持续增长）
- 查询不需要按实体 ID 切分（"过去 5m 全部 fetch 错误率"就够）

**反例补救**：
- 发现 series 爆炸 → 改 schema 删 label → 等 prometheus retention 自然清理（默认 30d）
- 用 `metric_relabel_configs` 在 prometheus.yml 删 label（drop / labeldrop）
- 加 `sample_limit` 防止 OOM（每个 metric series 上限）

**参考**：G22.5.a commit `4870be2` `server/core/metrics/source.go:11-39` + `server/core/metrics/perfill.go:18-30` 头部 comment 显式列 cardinality 数学（3×12×5=180 + 3×12×4=144 + 3×5=15 + 3 = 342 max total series）；`server/core/metrics/middleware.go:23-31` G13.6.1 早期 HTTPMiddleware 文档已警告"c.FullPath() 必须用 route 不要用 raw URL"，同类问题。

## Trading hours 用 `hour() >= 9 and hour() < 15` 简化的 trade-off

**陷阱**：per-fill 1-min kline 在 A 股 market hours（9:30-11:30 + 13:00-15:00）才有新 bar；其他时段（午休 11:30-13:00 / 收盘后 / 周末 / 节假日）持续 stale 是正常的。alert `time() - perfill_last_bar_timestamp_seconds > 300` 必须在 market hours 才报，否则周末永远在 fire。

**alphahunter G22.5.b 实际选择**：用 Prometheus 内置 `hour()` 函数做简化判断：
```promql
(time() - perfill_last_bar_timestamp_seconds) > 300
and on () (hour() >= 9 and hour() < 15)
```

**为什么这样**：
- **server 跑 Asia/Shanghai TZ**（docker / k8s 部署 `TZ=Asia/Shanghai`）—— `hour()` 跟 wall clock 一致
- **9 ≤ hour < 15 覆盖 9:00-15:00** —— 包含 9:15-9:30 集合竞价（实际有数据）+ 9:30-11:30 上午 + 13:00-15:00 下午（午休 11:30-13:00 误报可接受）
- **无需 `minute()`** —— Prometheus `hour()` 是 0-23 int，跟 minute 组合会让表达式更复杂但精度收益小（午休 1.5h 误报本来就该由 alert silencing 处理）

**关键细节**：
- **`hour()` 是 server local time** —— 不是 UTC。如果 server 跑 UTC TZ，9 ≤ hour < 15 实际是 Asia/Shanghai 17:00-23:00 + 16:00 / 09:00，跟 market hours 错位 8h
- **周末 / 节假日 stale 是预期的** —— `day_of_week()` 加进去会让表达式更长；G22.5.b 接受周末 stale 不报（hour() 9-15 已经过滤掉），节假日（中国法定假日）目前会误报；future 维护中国节假日表 + alert silencing
- **午休误报 1.5h** —— 11:30-13:00 期间 poller 正常运行但没新 bar，alert 可能 fire 但 alertmanager 4h repeat_interval + 5m group_wait 不会刷屏（rule group_wait 5m + for 2m = 7m 错过午休后 bar 就来了 alert 就消）

**反例（不要这样做）**：
```promql
// ❌ 完全不带 trading hours 过滤
(time() - perfill_last_bar_timestamp_seconds) > 300
// 周末 / 节假日 / 收盘后全 fire，alert 刷屏

// ❌ UTC time 算 hour（如果 server 跑 UTC）
hour() >= 1 and hour() < 7
// 算的是 UTC 1:00-7:00，对应 Asia/Shanghai 9:00-15:00 OK
// 但这需要 operator 知道 server TZ 是 UTC，文档没说就踩坑

// ❌ 精确到分钟（过度设计）
time() % 86400 >= 34200 and time() % 86400 < 55800
// 34200s = 9.5h, 55800s = 15.5h 包含集合竞价到收盘
// 表达式太复杂，加 alert 注释也比对简单 hour() 难
```

**何时需要精确化**：
- Production 部署到多 TZ（K8s 多 region / GCP multi-region）—— server TZ 不固定，hour() 不可靠，要用 prometheus `time()` + TZ 偏移
- alert 误报率变高（节假日 + 午休累计每天 > 5 次）—— 投资节假日表 + alert silencing
- 真的需要区分集合竞价 / 上午 / 下午 / 收盘 4 个时段 —— 写自定义 time-range selector

**何时简化够用**：
- 单 TZ 部署（一个 dev box 或一台 server）
- 误报次数 < 5/day 接受
- alert route 设了 inhibit / silence（午休 / 节假日静默）

**参考**：G22.5.b commit (本) `docker/monitoring/rules/source.yml:67-95` PerFillStalled / PerFillAllCallsFailing 两个 alert 都用 `and on () (hour() >= 9 and hour() < 15)`；G22.5.b docs 加 G22.5.b 源监控 panel 说明小节。

## per-IP rate limit 手写 token bucket 不引 `golang.org/x/time`，~250 行可接受

**陷阱**：`golang.org/x/time/rate` 是 Go 生态事实标准的 token bucket，但每加一个 dep 都拖一个 module version 锁 + 升级 audit。G22.5 notes 已经标记"新依赖"为 user concern。

**alphahunter G22.6 选择手写**：
- `middleware/ratelimit.go` ~329 行（含完整 doc comment + helper）
- 算法本身 ~30 行：`Allow()` 走 refill → compare → decrement 3 步 O(1) lock
- 多出来的 ~300 行是 per-bucket `sync.Mutex` + LRU 驱逐 + header 注入 + 9 case tests

**何时该用手写**：
- 算法标准（token bucket / leaky bucket / sliding window）且 < 50 行
- 项目已经把"零新依赖"当原则（每次加 dep 要走 upgrade audit）
- 算法周边复杂度（LRU / per-IP map / header 注入）比算法本身大很多（手写能一起控）

**何时该用 lib**：
- 算法复杂（sliding window log + adaptive burst + 分布式协调）
- 已经被 battle-tested（`x/time/rate` 在 k8s/etcd 都有用）
- 项目不在意 dep 数量（典型应用层 service，不在意 infra audit）

**反例（不要这样做）**：
```go
// ❌ token bucket 写 1 行就够时，引入 lib
import "golang.org/x/time/rate"
limiter := rate.NewLimiter(rate.Limit(10), 20)
// 然后发现 per-IP map / LRU 还要自己写 200 行 —— 跟引 lib 之前差不多
```

**参考**：G22.6 `server/middleware/ratelimit.go:1-50` 头部 doc + `Allow()` 算法（lines 80-130）+ 9 + 3 sub cases tests。

## LRU 驱逐 token bucket map：50k IP × 80 byte = 4MB 内存上限

**陷阱**：per-IP `map[string]*bucket` 攻击者用 distinct `X-Forwarded-For` header 可以无限撑爆 map。Go map 单 entry 指针 + string header ~ 24 byte，bucket struct ~ 50 byte，总 ~80 byte / entry。100 万 IP = 80MB，10M IP = 800MB，backend pod OOM。

**alphahunter G22.6 解法**：
```go
const (
    defaultMaxBuckets = 50_000  // 50k IP × 80 byte ≈ 4MB
    evictionFraction  = 0.1     // 删最老 10%
)

func (l *rateLimiter) evictIfNeeded() {
    if len(l.buckets) <= defaultMaxBuckets { return }
    // 按 lastAccess 升序排序，删前 10%
    sorted := make([]*bucket, 0, len(l.buckets))
    for _, b := range l.buckets { sorted = append(sorted, b) }
    sort.Slice(sorted, func(i, j int) bool {
        return sorted[i].lastAccess < sorted[j].lastAccess
    })
    toEvict := int(float64(len(sorted)) * evictionFraction)
    // ... delete from map ...
}
```

**关键设计点**：
- **LRU 不是 FIFO** — 攻击流量和正常用户流量都用 1 次，按访问时间排等价；但 LRU 在并发场景下不需额外状态（FIFO 需要 enqueue time + 排序），lastAccess 已经是 bucket 必填字段
- **驱逐阈值 50k + 删 10%** — 阈值给攻击者 retry 空间（不会每次请求都触发驱逐），删 10% 避免一次驱逐太多 O(n log n) 卡顿
- **驱逐是 O(n log n) 但 infrequent** — 50k 满了才触发，触发后变 45k，下次 50k 再触发，~10% 请求频率；不优化就 O(n) 扫描后 sort，反正 infrequent
- **4MB 上限** — 即使攻击者打满也只吃 4MB，后端 pod 内存不会因为 rate limit 自身爆掉

**反例**：
```go
// ❌ 无上限 map
buckets := map[string]*bucket{}
// 攻击者用 distinct X-Forwarded-For 撑爆内存

// ❌ TTL 驱逐
// 攻击者每个 IP 1ms 一次请求，永远不超时
```

**何时需要更复杂**：
- 多 pod 共享限流 → 切 Redis store（G22.6 不做，避免加 dep）
- 区分攻击 / 正常用户 → 滑窗 + score（per-IP risk score）
- 业务区分 → 不同 route 不同 bucket

**参考**：G22.6 `server/middleware/ratelimit.go` `evictIfNeeded()` + `defaultMaxBuckets` 常量 + 9 case test 包含 `LRUEviction` 验证 50k 满后正确驱逐。

## HTTP path exclusion 走 exact match 不是 prefix，避免 `/health` 误匹配 `/healthz`

**陷阱**：用 `strings.HasPrefix(path, "/health")` 排除健康检查路径看似合理，但 `HasPrefix("/healthz", "/health") == true` —— 攻击者或者调试用的 `/healthz` `/healthcheck` 都被无差别绕过 rate limit。

**alphahunter G22.6 选择 exact match**：
```go
func isExcluded(path string, excludes []string) bool {
    for _, e := range excludes {
        if path == e { return true }  // exact match, no prefix
    }
    return false
}

// config.local.yaml
rate_limit:
  enabled: true
  exclude_paths: ["/health"]  // 只排除 /health 本身，/healthz 仍然 rate limit
```

**关键设计点**：
- **exact match = explicit allowlist** — operator 加什么就放什么，没有"前缀意外" 
- **prefix match = implicit allowlist with footgun** — 1 个字符写错放过一票路径
- **Gin router `c.FullPath()` 不是 `c.Request.URL.Path`** — 用了 route pattern（`/api/v1/backtest/runs/:id`）而不是 raw URL（`/api/v1/backtest/runs/123`），前缀匹配更难写对

**反例**：
```yaml
# ❌ 看着像 exclude /health，实际 exclude /health* 全部
exclude_paths: ["/health"]
# 配合 prefix match: /healthz /healthcheck /health-monitor 全过
```

**何时 prefix match 合理**：
- 整组 API 都要排除（`/internal/*` 全过）
- path 设计本身就有 hierarchy（`/api/v1/*` 全过）—— 但要写 `^/api/v1/.*$` regex 而不是 prefix
- 配合 `c.FullPath()` 排除整个 route group（Gin `Group.Use` middleware）

**何时 exact match 合理**：
- exclude 列表很短（< 10 个 path）
- 路径命名没强约定（个人项目 / dev tool）
- 安全敏感（rate limit 本身就是反滥用工具，exclude 一定要 conservative）

**参考**：G22.6 `server/middleware/ratelimit.go` `isExcluded()` + test `ExcludedPathExactMatch` 验证 `/healthz` 不被 `/health` exclude 误放。

## 共享表的多个 retention 路径：拆 2 个 service method，**不**用 single method + enum 参数

**陷阱**：一张表被多条 retention 路径 prune（daily 30d + per-fill 7d 共存 `large_order` 表）时，**单一 `DeleteOlderThan(cutoff, orderType)` 看起来更 DRY**，但实际有 3 个隐患：
1. **typo 风险**：string 参数写错 `order_type`（`"1min_kline"` vs `"1min_kLine"`）gorm 不会报错，静默 prune 0 rows
2. **call site 噪声**：每次 housekeeping 调用要传第二个参数 + 注释 "这个 retention 路径是 per-fill"
3. **operator 改 retention 时容易混淆**：per-fill retention = 30d vs daily retention = 30d 哪个生效？看 cron 调用哪个 method 一目了然，看 method 内 if-else 嵌套难

**alphahunter G22.1.d 拆 2 个 method**：
```go
// daily-only: filter 排除 per-fill
func (s *LargeOrderService) DeleteOlderThan(ctx, cutoff) (int64, error) {
    res := s.db.Where("trade_time < ? AND order_type != ?", cutoff, model.LargeOrderOrderTypePerFill).Delete(...)
    // log: "large_order daily retention prune"
}

// per-fill-only: filter 只保留 per-fill
func (s *LargeOrderService) DeletePerFillOlderThan(ctx, cutoff) (int64, error) {
    res := s.db.Where("trade_time < ? AND order_type = ?", cutoff, model.LargeOrderOrderTypePerFill).Delete(...)
    // log: "large_order per-fill retention prune"
}
```

**何时用 single method + enum 参数**：
- 路径数量 ≥ 3 且每个路径的 service 层逻辑差异大（不是单纯 filter 不同）
- 共享 helper（事务 / 错误处理 / log 格式）覆盖 50%+ 代码
- 想要 polymorphic 调用 (`prune(cutoff, ANY)` 调所有路径)

**何时拆 2+ method**（alphahunter G22.1.d 选这条）：
- 路径数量 2-3（daily + per-fill 两种）
- 各路径逻辑简单（一个 WHERE filter 差异 + log message）
- typo 风险是优先级 #1 concern（operator 配 retention 时是高频操作）
- 共享代码 < 30% — 拆了反而清晰

**反例**：
```go
// ❌ single method + string orderType 参数
func (s *LargeOrderService) DeleteOlderThan(ctx, cutoff time.Time, orderType string) (int64, error) {
    if orderType == "" {
        // prune all — 危险！operator typo 0 = wipe everything
    } else {
        res := s.db.Where("trade_time < ? AND order_type = ?", cutoff, orderType).Delete(...)
    }
}

// cron 调用
deleted, err := loSvc.DeleteOlderThan(ctx, perFillCutoff, "1min_kline")
// ^ string 散在 cron 跟 model writer 两处，rename 改两处
// ^ "1min_kline" 写错静默成功（gorm 0 rows affected 不报错）
```

**关键设计点**：
- **method 名字包含 retention path** — `DeletePerFillOlderThan` 看着就知道是 per-fill
- **order_type 用 typed const**（`model.LargeOrderOrderTypePerFill`）不是裸 string — 改 magic string 一处
- **每条路径单独 log message** — 排障一眼分辨哪条生效
- **不共用 helper 函数** — 30 行重复 > 5 行 helper + 1 个 string 参数

**参考**：alphahunter G22.1.d `server/service/large_order_service.go` `DeleteOlderThan` + `DeletePerFillOlderThan` + 2 个 `pankou_housekeep_test.go` case（PerFillPrunes7dOld / DailyPrunes30dOld_LeavesPerFill）验证两条路径互不干扰。

## 共享表按 discriminator column 切多 retention 路径：0 schema 改动

**陷阱**：同一张表被多个 retention window 管理（daily 30d + per-fill 7d）时，**容易想"分两张表"（`large_order_daily` + `large_order_perfill`）**，理由是 "schema 干净 + index 独立"。**实际上不需要**：
- 分表 → 写代码变 2 套 model / 2 个 repo method / 2 个 cron / 2 套 API
- GORM 跨表 join / union 要写 raw SQL
- analyst 查 "全量大单" 要 union 两表
- 跨表 referential integrity 麻烦（fetch_history 写 daily + per-fill 要事务跨表）

**alphahunter G22.1.d discriminator column 方案**：
```sql
-- 同一张 large_order 表
CREATE TABLE large_order (
    id BIGINT PRIMARY KEY AUTO_INCREMENT,
    ts_code VARCHAR(16) NOT NULL,
    trade_time DATETIME NOT NULL,
    side VARCHAR(4) NOT NULL,
    amount DECIMAL(20,4) NOT NULL,
    order_type VARCHAR(16) NOT NULL DEFAULT 'unknown',  -- ← discriminator
    -- 唯一索引 (ts_code, trade_time, order_type) 允许 daily 00:00 + per-fill 09:30 共存
    UNIQUE KEY uk_lo_code_time_tier (ts_code, trade_time, order_type)
);
```

**关键点**：
- **discriminator column 跟 composite key 一起进 unique index** — 让 daily row HH:MM=00:00 跟 per-fill row HH:MM=09:30+ 共存（不冲突）
- **DELETE 路径用 `order_type = X` 走**：`WHERE trade_time < ? AND order_type = '1min_kline'`
- **不共用 helper 也不分 method-only** — 2 个 service method + discriminator filter（见上一条 gotcha）
- **改 "daily" 跟 "per-fill" 的语义不需 DDL** — 加新路径只要新增 discriminator value + 新 method + 新 cron 调用

**何时分表**：
- 表行数差异巨大（daily 1M / per-fill 30M，per-fill 表 archive 慢）
- retention 策略完全不同（per-fill 7d 走 tiered storage，daily 30d 走 hot）
- query pattern 完全不重叠（永远不 union / join）
- 跨语言 / 跨团队 ownership（一个 team 只看 daily，另一个只 per-fill）

**何时共享表 + discriminator**（alphahunter G22.1.d 选这条）：
- 行数差异 < 10x
- retention 数量 ≤ 3
- query pattern 偶尔要 union（"全量大单" 报表）
- 改 retention 不应触发 DDL（避免 AutoMigrate drift）

**反例**：
```go
// ❌ 分表 "干净"，但代码量翻倍
type LargeOrderDaily struct {...}   // 复制 5 个字段
type LargeOrderPerFill struct {...}  // 复制 5 个字段
// 2 套 repo / 2 套 service / 2 套 cron / 2 套 API
// analyst 查 "全部大单" 要 UNION ALL + 写 raw SQL
// 未来加 "block trade" 第 3 路径要再 DDL + 再 1 套代码
```

**参考**：alphahunter G22.1.d 共享 `large_order` 表 + `order_type` discriminator；`server/jobs/pankou_housekeep.go` cron 调 2 个 method 走 2 条 WHERE filter；G22.1.b writer (`source/akshare/perfill.go:274`) 写 `"1min_kline"` 跟 model 常量 `LargeOrderOrderTypePerFill` 一致。


## Eastmoney 公开端点：market-hours-only 跟全天端点的 retention 策略差很多

**陷阱**：选 eastmoney 公开端点（push2 / push2his）拉大单流时，**market hours 边界决定数据 coverage 跟 retention 策略**：

| 端点 | URL | 频率 | market hours | retention 默认 |
| --- | --- | --- | --- | --- |
| `fflow/daykline/get` | push2his | daily (4 rows/code/day) | **全天稳** | 30d |
| `kline/get klt=1` | push2his | 1-min kline (240 rows/code/day) | **全天稳** | 7d |
| `details/get?pos=-N,-1` | push2 (realtime) | per-tick (几百/min/code) | **⚠️ 09:30-11:30 + 13:00-15:00** | 1d |

**alphahunter G22.10 选 per-tick 端点**（`details/get`）是因为 f55 字段给真实 buy/sell（vs G22.1 close>open 启发式）。但 market hours only 意味着：
- 盘后 cron tick 永远 `details = ""` → 永远返 `ErrNoData`（不是 `ErrInvalidResponse`）
- per-tick 写入频率跟 market hours 强耦合 — 09:30 开盘 burst，11:30-13:00 静默，15:00 收盘后 0
- alert "stale per-tick" 必须 mask 11:30-13:00 跟 15:00-09:30（午休 + 盘后），不然 false positive 一堆

**alphahunter G22.10.b 应对**：
1. poller 入口加 `InAshareTradingHours` gate（复用 `jobs/quote_push.go:InAshareTradingHours`），盘后整 tick skip 节省 HTTP + log spam
2. `ErrNoData` 走 silent skip（per-code log level 静默，不 warn）
3. retention 1d 是合理默认 — per-tick 是 realtime signal 不是 backfill；operator 想"7d per-tick backfill"就显式设 `large_order_pertick_retention: 168h`
4. **`PerFillStalled` alert**（G22.5.a 加的）需要 trading hours mask，否则午休/盘后 false positive

**何时用 market-hours-only 端点**：
- 真实逐笔 direction（buy/sell）必需 — push2 details/get f55 是唯一公开源
- 微观结构分析（order book imbalance / order flow toxicity）
- 实时 signal 检测（盘后 0 数据是 expected 不是 "stalled"）

**何时用全天端点（1-min kline / daily）**：
- 历史 backfill 必须（per-tick 没历史，realtime only）
- cron 跨时段不间断跑（凌晨 cron tick 也要有数据）
- retention 拉长（per-fill 7d 包含盘后分钟 bar，per-tick 1d 仅盘内）

**反例**：
```go
// ❌ 拿 push2 details/get 跑 backfill 7 天前数据
rows, _ := src.FetchPerTick(ctx, tsCode, now.AddDate(0, 0, -7))
// 永远 0 rows — details/get 屏蔽历史 query，公开端点只 publish 当天
// (push2his details/get?date= 公开端点屏蔽，永远返空 "full":1 但 details=[])
```

**参考**：alphahunter G22.10 PHASES §"G22.10 — realtime per-tick source" + G22.1 PHASES（选 1-min kline 而非 per-tick 的 rationale "market hours only"）+ G22.5.a `PerFillStalled` alert trading hours mask 限制。

## 共享表第 3 路径：discriminator column 模式从 N=2 扩到 N=3+ 仍 0 schema 改动

**陷阱**：G22.1.d 加了 daily + per-fill 双路径（`order_type` 2 value），G22.10.b 加 per-tick 第 3 路径 — 容易想"现在表更复杂了，是不是该分表了"。**仍然不需要**：
- `large_order` 表 + 3 discriminator value（`主力/大单/中单/小单/unknown` + `1min_kline` + `per_tick`）
- composite key `(ts_code, trade_time, tier)` 仍 work（per-tick HH:MM:SS 跟 per-fill HH:MM:00 几乎不撞 + tier 区分）
- retention 3 path cron 走 3 个 service method + 3 个 const filter

**alphahunter G22.10.b 扩展**：
```go
// G22.1.d: 2 path (daily + per-fill)
DeleteOlderThan(ctx, cutoff)         // filter: order_type != "1min_kline"
DeletePerFillOlderThan(ctx, cutoff)  // filter: order_type = "1min_kline"

// G22.10.b: 3 path (daily + per-fill + per-tick) — 0 schema 改动
DeleteOlderThan(ctx, cutoff)              // filter: order_type != "1min_kline" AND order_type != "per_tick"
DeletePerFillOlderThan(ctx, cutoff)       // filter: order_type = "1min_kline"
DeletePerTickOlderThan(ctx, cutoff)       // filter: order_type = "per_tick"
// ^ DeleteOlderThan 的 exclude list 从 [per-fill] → [per-fill, per-tick]
// ^ 3 method 各自独立 zero-guard + log message
```

**关键点**：
- **N=3 时 DeleteOlderThan exclude list 用 AND 链而不是嵌套 if** — `order_type != X AND order_type != Y` 走单 SQL query，比 service 层 `if path=="per-fill" {} else if path=="per-tick" {}` 快 10x（少 2 次 round-trip）
- **加 N+1 path 仍 0 schema 改动** — 只要新 discriminator value + 新 service method + 新 cron 调用，跟 G22.1.d 模式直接复制
- **3 method 名字包含 retention path** — `DeletePerFillOlderThan` / `DeletePerTickOlderThan` 看着就知道是哪个 path，typo guard 跟 G22.1.d 一致
- **discriminator 跟随 composite key 进 unique index** — `(ts_code, trade_time, tier)` 已经够区分 3 path（trade_time 颗粒度不同 daily/per-fill/per-tick 几乎不撞 + tier 区分 amount 量级），**不**需要 `(ts_code, trade_time, tier, order_type)` 4 元 key

**何时改 composite key 加 `order_type`**（alphahunter G22.10 **不**做）：
- 撞 tier 边缘 case 频次 > 0.1% （alphahunter G22.10 估算 ~0.4%）
- 想完全消除 ON CONFLICT 覆盖风险
- 接受 breaking change：G18.1 historical rows 跟 G22.1 / G22.10 新 rows 不再共享 unique index，要重新建表 + backfill

**何时 N=4+ 考虑分表**：
- 4+ path 各自 retention 策略差异大（不是单纯 filter 不同）
- 4+ path 各自 query pattern 完全不同（永不 union）
- 表行数差异 > 100x（1 path 10M vs 另一 path 1B）

**反例**：
```go
// ❌ 嵌套 if 处理多 path
func (s *LargeOrderService) DeleteOlderThan(ctx, cutoff, path string) {
    switch path {
    case "perfill":
        res := s.db.Where("order_type = ?", "1min_kline").Delete(...)
    case "pertick":
        res := s.db.Where("order_type = ?", "per_tick").Delete(...)
    default:
        res := s.db.Where("order_type NOT IN (?, ?)", "1min_kline", "per_tick").Delete(...)
    }
}
// 3 method × 1 SQL call 跟 1 method × 1 SQL call 性能差 ~3x
// service 内部 if-else 嵌套让 operator 改 retention 时多一层 trace
```

**参考**：alphahunter G22.10.b `server/service/large_order_service.go` `DeleteOlderThan` + `DeletePerFillOlderThan` + `DeletePerTickOlderThan` 3 method + `DeleteOlderThan` exclude list `[per-fill, per-tick]`；G22.1.d `pankou_housekeep.go` cron 5-path（depth + daily + per-fill + per-tick + cancel）模式直接扩展；G22.1.d GOTCHAS "共享表按 discriminator column 切多 retention 路径：0 schema 改动" 是 N=2 版本，本 entry 是 N=3 扩展。

## per-tick 频率-阈值 trade-off：高频数据源门槛按频率倒数缩

**陷阱**：per-tick 跟 per-fill / daily 同样用 50 万 / 100 万门槛会导致 per-tick 写入几乎为 0（高频但每笔小），或 per-fill 写入太多（低频但每笔聚合）。**门槛应该跟数据源频率成反比**：
- daily (4 rows/code/day) → 100 万 (大资金 / 主力)
- per-fill (240 rows/code/day) → 50 万 (中资金 / 大单)
- per-tick (几百 rows/code/min) → 10 万 (显著活跃 / 频繁交易)

**alphahunter G22.10.a 选 10 万**：
- liquid A-share code (e.g. 600519.SH) 每天 ~100 trades >= 10万，足够看"频繁交易"信号
- 1 万门槛会让 liquid code 写几千 rows/day 进 `large_order` 表，30d 30M rows 单 code 直接炸
- 50 万门槛（per-fill 同）会让 per-tick 几乎 0 写入（per-tick 单笔平均 30-50 万，50 万门槛会过滤 80%）

**alphahunter G22.10 频率-阈值表**：

| 路径 | 频率 | 门槛 | 写入 rows/code/day | 1d retention rows | 30d retention rows |
| --- | --- | --- | --- | --- | --- |
| daily | 4/day | 100 万 | 4 | 4 | 120 |
| per-fill | 240/day | 50 万 | 50-100 | 50-100 | 7d=350-700（避免 30d 5k+） |
| per-tick | 几百/min | 10 万 | 50-200 | 50-200 | 1d=50-200（避免 30d 1.5k-6k） |

**经验公式**（粗估）：
```
threshold ≈ baseline_threshold × (per_fill_freq / per_tick_freq)
         ≈ 50万 × (240/day ÷ 100/min)
         ≈ 50万 × 0.04
         ≈ 2万
```
alphahunter G22.10 选 10 万（比经验值高 5x 留 buffer） — 1万会噪声太多，10万仍能抓主要 signal。

**关键点**：
- **门槛跟频率倒数缩** — 频率高 100x → 门槛缩 5-10x（不是 100x，因为高频有冗余 — 同一笔交易会被 5+ 个 1-min bar 反映，但 per-tick 是 1 row 1 trade 不冗余）
- **per-tick 是单笔不是聚合** — per-fill 是 1-min bar amount (聚合 60+ tick)，per-tick 是单 trade amount；同样门槛 per-tick 写会少 60x
- **retention 长度跟写入频率成反比** — 频率高 100x → retention 缩 7-30x（30d → 1d，7d → 7d 不动）

**何时用 per-tick 高频路径**（alphahunter G22.10 适用场景）：
- 实时 microstructure 分析（order flow / order book imbalance / 主力追踪）
- 短线进出信号（< 5min 决策窗口）
- 大单跟随（看到 50万+ 大单立即 follow）

**何时 per-fill 就够**（不用上 per-tick）：
- 5min - 60min 决策窗口（per-fill 1-min bar 颗粒度够）
- 日内 pattern 识别（"11:00 拉 / 14:00 砸"pattern）
- 历史 backfill（per-tick 没历史，只能"看当天"）

**反例**：
```yaml
# ❌ per-tick 跟 per-fill 同门槛
pankou_config:
  per_fill_min_amount: "500000"   # 50万
  per_tick_min_amount: "500000"   # 50万 (应该 10万)
# 后果: per-tick 写入 0 rows (高频但每笔 < 50万)
# 实际: 600519.SH 单 trade 平均 30-50万, 50万门槛过滤 60-80% trades
```

**参考**：alphahunter G22.10.a `server/source/akshare/pertick.go` `pertickMinAmount = "100000"` (10万) + doc "lower than per-fill (50万) because per-tick is 100x+ more frequent"；G22.1.a `server/source/akshare/perfill.go` `perfillMinAmount = "500000"` (50万)；G18.1 daily 用 eastmoney upstream label "主力/大单/中单/小单" 不直接走 amount threshold。

## NotImplemented 在 fallback chain 是 capability 声明，不是 transient failure

**陷阱**：当一个 `Source` op 只有部分 source 实现时（alphahunter G22.1 + G22.10 后 FetchPerFill / FetchPerTick 只 akshare 实现，tushare / tencent stub 返 `ErrNotImplemented`），Manager `trySources` 把 `ErrNotImplemented` 算 transient（`errors.go:90`）让 chain 跳到下一 source — **capability routing** 本身设计正确。但副作用是：最后的 `exhausted all sources, last err from <X>: not implemented` 错误信息**误导** — `<X>` 根本没尝试 serve 请求。

**alphahunter G22.11 21:40 实际生产日志**（operator 当时疑惑为什么 cold poll 失败指向 tushare）：
```
large_order_poll_cold: perfill fetch failed
  source op FetchPerFill exhausted all sources,
  last err from tushare: source FetchPerFill: not implemented
```
真实失败是 akshare upstream `source http: source unavailable`（push2his.eastmoney.com IP 频控），不是 tushare stub。tushare 一直返 `ErrNotImplemented`，从来**没**尝试 serve。

**G22.11 修法**：`trySources` 重构成三态 attempt outcome 模型 — 抽 `attemptSource[T any]()` helper，主循环 4 路径分支（success / capability-skip / permanent / transient），`capability-skip`（`ErrNotImplemented`）silent continue **不更新 lastErr / lastSource**。修复后 21:40 场景错误信息变成：
```
source op FetchPerFill exhausted all sources,
last err from akshare: source FetchPerFill:source http: source unavailable
```
operator 一眼看出是 akshare upstream 失败。

**关键点**：
- **不动 `IsTransient(ErrNotImplemented) == true`** — G3.1 "另一 source 可能实现" 的设计是对的；G22.11 不重新分类，只在 chain 收尾时单独处理。改 `IsTransient` 会破 11 个依赖 capability routing 的 op（StockList / IndexList / IndustryList / 4 Financial* / TopList / ZtPool / Depth / LargeOrder / QuoteRealtime 全靠 stub-as-router 跳 source）
- **"no source implements" 错误用 `%w` wrap `ErrNotImplemented`** — 跟 `source.Wrap` 风格一致，`errors.Is(err, ErrNotImplemented)` 仍能识别，job 层 `errors.Is(err, ErrNoData)` 之类的分支不会误判
- **保留 `SourceFetchTotal{status=error_not_implemented}` metrics** — dashboard 仍能看到 capability matrix（3 source × 12 method = 36 series，远低于 G22.5.a 180 cap）
- **NotImpl 仍走 `log.Debug`** — 配置可观测性，首次启动 service 时 operator 能看到 routing 决策；高频调用下 Debug 通常不输出
- **Manager `exhausted` 不 log Warn** — 改前原行为，靠 `fmt.Errorf` 返 err 让 job 层 `zap.Error(err)` 接住，避免 5400 codes × 5min 双倍日志

**何时用三态 attempt outcome 模型**（任何 Go 项目用 fallback chain 都适用）：
- 多个 source 实现同一 op 的不同子集（capability matrix 非全 1）
- 想区分"真失败"（upstream 出问题）vs "声明不支持"（capability skip）
- 错误信息要帮 operator 排障（不能误导成"最后那个 source 挂了"）

**何时仍把 NotImpl 算 transient**（alphahunter 旧 G3.1 行为仍适用）：
- 不知道哪个 source 实现什么 op（冷启动 probe 不可行）
- capability skip 跟 transient fail 区分不重要（错误信息接受误导）
- 想简单一行 `IsTransient` 检查而不是 trySources 显式分支

**反例**：
```go
// ❌ 把 NotImpl 算 transient，让 lastErr 被 trailing stub 覆盖
if !IsTransient(err) { return zero, err }  // IsTransient(ErrNotImpl) == true
lastErr = err
// 后果: "exhausted last from tushare: not implemented" 误导 operator
```

**参考**：alphahunter G22.11.a `server/source/manager.go:trySources` 三态 attempt outcome 模型 + `attemptSource[T any]()` helper + 4 个 test case（`TestManager_CapabilitySkipDoesNotPolluteLastErr` / `TestManager_AllCapabilitySkippedReturnsNoImplError` / `TestManager_PerFillColdPollExhaustedPointsAtRealFailure` / `TestManager_NotImplementedLogsDebugNotWarn`）；G22.5.a `core/metrics/source.go` 5 status label + 12 method bounded cardinality 不变。

## G24.x MySQL 拒绝 LIMIT 嵌在 IN 子查询里（ER 1235）—— 先 Pluck 再 IN

**陷阱**：写"最近 N 天"查询时下意识把去重日期塞进 LIMIT 子查询：

```go
// ❌ sqlite 上 work，MySQL 上 ER 1235
db.Table("top_list AS t").
    Where("t.trade_date IN (?)", db.Table("top_list").
        Select("DISTINCT trade_date").
        Where("ts_code = ?", tsCode).
        Order("trade_date desc").
        Limit(days)).
```

本地测试（sqlite in-memory）全绿，生产 / mysql8_dev（MySQL）报：

```
Error 1235 (42000): This version of MySQL doesn't yet support
'LIMIT & IN/ALL/ANY/SOME subquery'
```

又是"测试不能 catch 真实 bug"型 gotcha——API 一上 MySQL 就 500。

**根因**：MySQL 全版本（含 8.0）在 parser 层硬性禁止 IN/ALL/ANY/SOME 子查询带 LIMIT，不是版本新旧问题。**不带 LIMIT** 的 IN 子查询完全合法（如 `paper_trade_service` 的 confidence 过滤），所以只有部分调用点炸，更容易漏。

**alphahunter 的实际选择**（zt_pool `cc89478` → top_list `7e48cf8` → chip+large_order `f52de1e`）：把"最近 N 个 distinct 日期"先 Pluck 成 `[]time.Time`，再用 `IN ?` 展开切片：

```go
var recentDates []time.Time
db.Table("top_list").
    Select("DISTINCT trade_date").
    Where("ts_code = ?", tsCode).
    Order("trade_date desc").
    Limit(days).
    Pluck("trade_date", &recentDates)
// 空结果提前 return 空 slice，然后：
db.Table("top_list AS t").Where("t.trade_date IN ?", recentDates)...
```

两条查询都扫 real column，跨 backend 一致；trade_date / trade_time 均 time.Time，Pluck 类型安全。

**回归防护**：每个 service 一个 DryRun 测试（`Test*_DoesNotUseLimitedInSubquery`），断言生成的 SQL 不出现 `IN (SELECT`——一旦有人改回子查询写法，dry-run 日志立刻命中断言。

**绕开**：

- 写 `IN (subquery)` 前先看子查询链上有没有 `Limit(`——有就必须拆成两条查询
- MySQL 官方 workaround 是再包一层派生表 `IN (SELECT * FROM (SELECT ... LIMIT n) AS x)`，多一层嵌套可读性差，alphahunter 没采用

## G24.4 后端 decimal 全部序列化成 JSON 字符串 — 前端 `.toFixed` 一碰就整页冻结

**陷阱**：GORM model 里价格 / 百分比 / 量额字段大量使用 `decimal.Decimal` /
`NullDecimal`（或 string），GORM 序列化后 wire 格式是 **JSON 字符串**
（`"price":"1257.12"`、`"change_pct":"-0.7174"`），不是 number。前端
TS 接口却声明成 `number | null`，TypeScript 查不出来（编译期不校验
运行时类型），视图一调 `.toFixed` 直接 TypeError。

**触发条件**：Vue 模板渲染期间 computed / formatter 抛异常 → 该组件
渲染中断且 **DOM 停留在上一次成功渲染**。行情看板的表现是：store 里
数据其实拿到了（Pinia devtools 可见），但页面永久停在"等待同步 / —"，
且只有 unhandledrejection 里有孤零零一条 `v.toFixed is not a function`。

**影响范围**：`/stocks/quote`、`/stocks/:code/kline` 的全部数值字段；
依赖它们的 DashboardView / IndustryView / StockDetailView。

**修法**（G24.4 采用双层）：

1. wire → domain 边界强转：`api/market.ts` 的 `toNum()` + `coerceQuote()`，
   kline 映射同样过一遍；`change_pct` wire 里没有，用 `price/pre_close` 现算
2. 视图 fmt 函数入参放宽为 `unknown`，内部先过 `toNumber()` 兜底

**绕开**：新增行情类接口时，前端 wire 类型一律在 api 层映射，**不要**把
后端 JSON 直接 `as` 成领域类型。

## G24.4 encoding/json 拒绝 NaN — `c.JSON` 失败后 gin 返回 200 + 空 body

**陷阱**：指标 warmup 段的 NaN（MA20 前 19 根无值）是**合法业务值**，
但 Go `encoding/json` 不能序列化 NaN。handler 里 `c.JSON(200, result)`
在状态码已写出后 marshal 失败 → 客户端收到 **HTTP 200 + Content-Length: 0**。
同一个 NaN 还会让 `indicator_payload`（MySQL JSON 列）upsert 塞进空串
而报 `Error 3140 Invalid JSON text`。

**触发条件**：`/api/v1/analysis/:ts_code` 自 G11.4 起对所有输入都命中
（MA20 warmup 无阈值可言）；前端拿到空 body 解析失败 → 页面永远空态，
且后端日志只有 `errors: json: unsupported value: NaN` 一行。

**修法**（G24.4）：`service.Series` 类型自定义 `MarshalJSON`，NaN/±Inf
→ `null`（ECharts 原生断点跳过，语义不变）。见
`service/tech_analysis_service.go`；回归测试
`TestRunPipeline_ResultJSONSerializable`。

**绕开**：

- 任何"先 `c.JSON(status, x)` 后才发现 x 序列化不了"的 handler 都有同类
  风险；新 indicator 字段一律走 `Series`，不要再引入裸 `[]float64`
- 调试这类问题先看 gin logger 的 `"errors"` 字段，size=0 的 200 十有八九
  是 render error

## G24.2/G24.3 需要登录态的路由必须挂在 `authed` 组 — handler 兜底 401 会放大成"被登出"

**陷阱**：handler 顶部检查 `c.GetInt64(middleware.CtxUserID) == 0 → 401`
是兜底防御；但 `CtxUserID` 只有 `middleware.Auth` 会写。路由一旦挂在
无 Auth 的 `apiV1` 根组（漏挂 / 迁移到一半），**带有效 token 也永远
401**，且报错文案是 handler 的 `no-user` 而不是中间件的
`missing or invalid Authorization header`。

**影响范围**：G24.2 paper-trade、G24.3 extra-signals 两次同型 bug。
前端彼时的 401 拦截器还会清 session 踢回 /login——单个后端路由挂错
放大成"用户被强制登出"（G24.4 起前端先探测 `/auth/me` 再决定是否丢会话）。

**修法**：见 `router/router.go` 的 `authed` 组；`router_test.go` 有共享
helper 断言敏感路由全部注册在 authed 组内。

**绕开**：新 handler 要读 `CtxUserID`，路由注册必须走 `authed := apiV1.Group("", middleware.Auth(...))`；review 时看到
`"no-user"` 401 先查挂载，不是查前端有没有带 token。

## G25.1 `omitempty` 的 JSON 数组字段 — 前端直接 `.length` 会炸

**陷阱**：Go 结构体 `[]SignalSummary` 配 `json:"patterns,omitempty"` 时，
**空切片不序列化**，wire 上整个字段缺失。TS interface 若声明成
`patterns: SignalSummary[]`（非可选），前端 `data.patterns.length` 编译期
不报错、运行时 `undefined.length` 直接 TypeError。

**触发条件**：`service.TechAnalysisResult.Signals / Patterns` 都是
omitempty。某只股票恰好没有任何形态（或信号）时，含该字段的渲染路径
全部命中。g25.1 在 /tech 自选股速览表踩过：单只 `patterns` 缺失 →
`loadWatchlist` 整个 map 回调抛错 → 页面静默显示空态。

**影响范围**：所有消费 TechAnalysisResult（及未来任何 omitempty 数组）
的视图。老版 /tech 顶栏 `data.patterns.length` 是同一颗雷。

**修法**：前端 interface 声明成可选（`patterns?:`），消费处一律
`data.patterns?.length ?? 0` / `(data.patterns ?? [])`。

**绕开**：新写 DTO 时先看 wire 实际长什么样再定 TS 类型；拿不准就
`curl` 一把真实响应（多找几只数据少的股票——空值组合最容易在冷门票上
出现）。调试同类"静默空态"先临时把 catch 里的吞错改成 dump 到 DOM，
别猜。

## G25.1 同源 POST 会带 Origin header — dev 换端口撞后端 CORS 白名单 403

**陷阱**：vite dev server 换端口（3001/3002…）后，浏览器发的**同源
POST**（`Content-Type: application/json`）会带 `Origin:
http://localhost:300N`；vite 代理原样转发（`changeOrigin` 只改 Host 不改
Origin），gin-contrib/cors 发现 Origin 不在 `cors_origins` 白名单 → 直接
403。同源 GET 不带 Origin，所以表现为"列表能加载、提交必 403"的迷惑
组合（config.yaml G7.8 注释的同族坑）。

**触发条件**：多 worktree 并行开发 / 3000 被占被迫换端口 / 起第二个
后端实例联调时。

**修法**（G25.1）：vite 代理统一剥掉 Origin header——
`vite.config.ts` 的 `/api` proxy 加 `configure: (p) => p.on('proxyReq',
(req) => req.removeHeader('origin'))`。任何 dev 端口都不再受白名单
约束。

**绕开**：dev 联调出现"只有 POST 403"先查这条，再查后端 CORS 配置；
不要往 cors_origins 里无限追加端口。
