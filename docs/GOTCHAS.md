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

## LLM 输出的 dashboard JSON 经常裹在一段废话里

**陷阱**：G10.0+ 让 LLM 直接产 `DecisionDashboard` 结构化 JSON，但实际
**绝大多数**模型输出会在 JSON 外面包一层 prose（"Here you go: {…} 祝你
交易顺利"）或 code fence（`` ```json\n{…}\n``` ``）。直接 `json.Unmarshal`
第一次失败，重试同样的 prompt 第二次大概率又失败 —— 浪费 token。

**触发条件**：

```go
// server/service/prompt/builder.go (naive version)
var out model.DecisionDashboard
if err := json.Unmarshal([]byte(llmRaw), &out); err != nil {
    return err  // ← 10 次里 6 次在这儿挂
}
```

实际 raw 长这样：

```
Of course! Here's the dashboard based on today's analysis:

```json
{"date":"2026-07-04","action":"hold","confidence":0.78,...}
```

Hope this helps!
```

**alphahunter 影响范围**：

G10.0+ 的 `daily_analysis` job + `GET /api/v1/analyses/:id` 全部吃这个坑。
一次 parse fail 整条 cron 失败，`joblog` 落 `error` 记录。

**绕开（多层防御，按顺序试）**：

`server/service/prompt/builder.go:208` 的 `ParseDashboard` 已经实现了
**三层**防御，调用方直接复用即可：

```go
// 1. 原始 raw 直接 unmarshal（理想路径，命中率 ~10%）
// 2. stripCodeFence 去掉 ```json ... ``` 围栏后再试
// 3. extractJSONObject 找第一个 balanced {...} 子串再试（兜底）
// 全部失败 → 返回的 error 里带 truncate(raw, 200)，用于调试 model drift
dashboard, err := prompt.ParseDashboard(llmRaw)
```

**根治（改进 prompt）**：

在 prompt 里**明确要求**模型只产 JSON，**不要**任何 prose：

```yaml
system: |
  Output ONLY a single JSON object. Do not include any prose, greeting,
  closing remark, or markdown fences. The object MUST match this schema:
  { "date": "...", "action": "buy|hold|sell", "confidence": 0.0-1.0, ... }
```

但实测即使 prompt 写得再死，claude / gpt-4o 也会偶尔裹 prose —— **三层
防御是必须的，不是可选的**。

**排查路径（30 秒定位）**：

```bash
# 1. 看 job_log 最近的 daily_analysis error
SELECT name, status, error, started_at FROM job_log
WHERE name = 'daily_analysis' ORDER BY started_at DESC LIMIT 5;

# 2. error 字段含 "parse dashboard:" → 中招了
# 3. error 里 "(raw=%q)" 已经带了 raw 文本前 200 字符 → 直接看模型输出了啥
```

**参考**：

- `server/service/prompt/builder.go:208-220` (`ParseDashboard`)
- `server/model/decision_dashboard.go:87` (JSON 字段 schema)
- AGENTS.md §10 决策 dashboard 数据流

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
}
```

**alphahunter 影响范围**：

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