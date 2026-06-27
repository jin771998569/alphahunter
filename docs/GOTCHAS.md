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

## [占位] 更多 gotcha 待 append

新发现直接加在下方，按"陷阱 / 触发条件 / 影响范围 / 修法 / 参考"五段写。