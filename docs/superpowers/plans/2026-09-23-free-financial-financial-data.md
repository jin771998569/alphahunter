# 免费财务数据补齐 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 使用 BaoStock 和 AkShare 免费公开数据补齐现有四张财务表，并保证缺失数据、来源故障和重复同步都能被正确处理。

**Architecture:** 保持现有 `source.Source` 接口和 `financial_sync` 作业不变。AkShare adapter 负责三大原始报表，BaoStock adapter 负责季度比例指标，`source.Manager` 负责按能力和暂时性错误回退，现有 upsert 负责幂等落库。

**Tech Stack:** Go 1.22+、GORM、`encoding/json`、`shopspring/decimal`、BaoStock Go SDK、Eastmoney/AkShare HTTP 接口、`httptest`、SQLite 测试数据库。

---

## 文件与职责地图

- Create: `server/source/akshare/financial.go` — AkShare 三大报表请求、响应解析和模型映射。
- Create: `server/source/akshare/financial_test.go` — AkShare 报表 fixture、日期、数值和空值解析测试。
- Create: `server/source/baostock/financial.go` — BaoStock 三类季度指标查询、字段合并和模型映射。
- Create: `server/source/baostock/financial_test.go` — BaoStock 季度响应映射测试。
- Modify: `server/source/akshare/akshare.go` — 将四个财务方法接入新的 AkShare adapter。
- Modify: `server/source/baostock/baostock.go` — 将财务方法接入新的 BaoStock adapter。
- Modify: `server/source/manager_test.go` 或新增 `server/source/financial_manager_test.go` — 验证能力回退到 AkShare、指标由 BaoStock 返回。
- Modify: `server/jobs/financial_sync_test.go` — 验证四类数据可以通过现有作业完成 upsert，并保持缺失字段为 NULL。
- Modify: `server/README.md` 或相关数据源文档 — 补充免费财务数据源和运行限制。

不改数据库迁移、不新增业务 API、不引入收费依赖。

### Task 1: 锁定 AkShare 报表解析契约

**Files:**
- Create: `server/source/akshare/financial_test.go`

- [ ] **Step 1: 写失败测试，固定三张报表的输入和模型输出**

使用 `map[string]any` fixture，覆盖报告日期、股票代码、金额、EPS、同比和空值。测试文件定义 `reportDate` 辅助函数，将 `2006-01-02` 文本解析为 `time.Time`。测试调用计划中的纯函数：

```go
func reportDate(value string) time.Time {
	t, err := time.Parse("2006-01-02", value)
	if err != nil { panic(err) }
	return t
}

func TestParseBalanceReportSelectsRequestedPeriod(t *testing.T) {
	rows := []map[string]any{
		{"SECUCODE": "600519.SH", "REPORT_DATE": "2025-06-30", "TOTAL_ASSETS": "2,345.60", "TOTAL_LIABILITIES": "900.10", "TOTAL_EQUITY": "1,445.50"},
		{"SECUCODE": "600519.SH", "REPORT_DATE": "2025-03-31", "TOTAL_ASSETS": "2,100.00"},
	}
	got, err := parseAkBalanceRows("600519.SH", reportDate("2025-06-30"), rows)
	if err != nil { t.Fatal(err) }
	if len(got) != 1 || got[0].ReportDate.Format("2006-01-02") != "2025-06-30" { t.Fatalf("unexpected rows: %#v", got) }
	if got[0].TotalAssets.Decimal.String() != "2345.6" { t.Fatalf("unexpected assets: %s", got[0].TotalAssets.Decimal) }
}

func TestParseAkIncomeAndCashflowPreserveNulls(t *testing.T) {
	// "-" and nil become invalid NullDecimal; valid negative values remain valid.
}

func TestParseAkReportRejectsMissingKey(t *testing.T) {
	_, err := parseAkIncomeRows("600519.SH", reportDate("2025-06-30"), []map[string]any{{"NETPROFIT": "1"}})
	if !errors.Is(err, source.ErrInvalidResponse) { t.Fatalf("want invalid response, got %v", err) }
}
```

The actual fixture keys must be taken from the current official AkShare implementation and normalized through aliases in the implementation task; the test must assert the project model fields, not upstream field names.

- [ ] **Step 2: Run the focused tests and verify RED**

Run: `go test ./source/akshare -run 'TestParseAk' -count=1`  
Expected: FAIL because the parser functions do not exist yet.

- [ ] **Step 3: Commit the failing test contract**

```bash
git add server/source/akshare/financial_test.go
git commit -m "test: define akshare financial report contract"
```

### Task 2: 实现 AkShare 三大报表解析和请求

**Files:**
- Create: `server/source/akshare/financial.go`
- Modify: `server/source/akshare/akshare.go:68-91`
- Test: `server/source/akshare/financial_test.go`

- [ ] **Step 1: 实现无网络的标准化 helper**

新增并保持以下职责边界：

```go
func parseAkBalanceRows(code string, period time.Time, rows []map[string]any) ([]model.FinancialBalance, error)
func parseAkIncomeRows(code string, period time.Time, rows []map[string]any) ([]model.FinancialIncome, error)
func parseAkCashflowRows(code string, period time.Time, rows []map[string]any) ([]model.FinancialCashflow, error)
func selectAkReportRow(code string, period time.Time, rows []map[string]any) (map[string]any, error)
func parseFinancialDecimal(v any) decimal.NullDecimal
func parseFinancialDate(v any) (time.Time, error)
```

`selectAkReportRow` 只接受代码匹配且 `REPORT_DATE` 精确匹配 `period` 的行；选择同日期有效字段最多的一行。`parseFinancialDecimal` 去掉千分位，识别 `-`、空字符串、`nil`、`N/A` 为空值，并保留合法负数。

- [ ] **Step 2: 实现三类字段 alias map 和模型映射**

维护来源字段到模型字段的集中映射，不在 job 中分散字符串判断。映射至少覆盖：

- balance：总资产、总负债、总权益、归母权益、资产负债率；
- income：总营业收入、营业收入、营业成本、营业利润、利润总额、净利润、归母净利润、归母净利润同比、基本 EPS；
- cashflow：经营活动净现金流、投资活动净现金流、筹资活动净现金流。

字段别名必须按实际响应 fixture 验证；未知字段忽略，缺失非关键字段保持 NULL。

- [ ] **Step 3: 实现两阶段 Eastmoney 请求**

使用现有 `Client.GetURL` 和 context：

1. 请求公司类型和报告日期列表；
2. 按 `REPORT_DATE` 请求对应报表详情；
3. 解码 JSON 的 `data`/`result` 记录；
4. 将没有目标报告返回为 `source.ErrNoData`；
5. 网络、超时和 5xx 转为 `source.ErrSourceUnavailable`；
6. JSON 或字段结构变化转为 `source.ErrInvalidResponse`。

请求函数只返回模型行，不能泄漏上游 response 结构：

```go
func (s *Source) FetchFinancialBalance(ctx context.Context, code string, period time.Time) ([]model.FinancialBalance, error)
func (s *Source) FetchFinancialIncome(ctx context.Context, code string, period time.Time) ([]model.FinancialIncome, error)
func (s *Source) FetchFinancialCashflow(ctx context.Context, code string, period time.Time) ([]model.FinancialCashflow, error)
```

- [ ] **Step 4: 接入 AkShare Source 方法并删除 not-implemented stub**

`server/source/akshare/akshare.go` 的三个原始报表方法调用 `financial.go` 中的实现；`FetchFinancialIndicator` 继续返回 `ErrNotImplemented`，让指标请求回退到 BaoStock。

- [ ] **Step 5: 添加 httptest 请求契约测试**

将 `Client` 的 base URL 注入能力限制在测试配置或小型内部请求函数中，使用 `httptest.Server` 返回报告日期和详情 fixture，断言：

- 发送的代码和报告日期正确；
- 目标报告被选中；
- 空响应映射为 `ErrNoData`；
- 非 JSON 响应映射为 `ErrInvalidResponse`；
- 网络失败映射为可回退的临时错误。

- [ ] **Step 6: 运行测试并确认 GREEN**

Run: `go test ./source/akshare -run 'Test(ParseAk|FetchFinancial)' -count=1`  
Expected: PASS。

- [ ] **Step 7: 提交 AkShare adapter**

```bash
git add server/source/akshare/financial.go server/source/akshare/financial_test.go server/source/akshare/akshare.go
git commit -m "feat: add akshare financial report adapter"
```

### Task 3: 锁定 BaoStock 季度指标合并契约

**Files:**
- Create: `server/source/baostock/financial_test.go`

- [ ] **Step 1: 写 BaoStock fixture 测试**

构造 SDK `QuarterlyDataResponse`，验证按字段名索引而非固定列序映射：

```go
func TestMapBaoQuarterlyIndicators(t *testing.T) {
	profit := &sdk.QuarterlyDataResponse{
		Fields: []string{"code", "statDate", "roeAvg", "npMargin", "gpMargin"},
		Data: [][]string{{"sh.600519", "2025-06-30", "18.2", "32.1", "91.4"}},
	}
	balance := &sdk.QuarterlyDataResponse{
		Fields: []string{"code", "statDate", "currentRatio", "liabilityToAsset"},
		Data: [][]string{{"sh.600519", "2025-06-30", "1.8", "42.0"}},
	}
	got, err := mergeBaoIndicatorRows("600519.SH", reportDate("2025-06-30"), profit, balance, nil)
	if err != nil { t.Fatal(err) }
	if got[0].ROE.Decimal.String() != "18.2" || got[0].CurrentRatio.Decimal.String() != "1.8" { t.Fatalf("unexpected: %#v", got[0]) }
	if got[0].PeTTM.Valid || got[0].PB.Valid { t.Fatal("unsupported valuation fields must remain NULL") }
}
```

另测：报告日期不匹配返回 `ErrNoData`；某一个子查询为空时其他有效字段仍保留；全部没有有效字段时返回 `ErrNoData`；负数仍有效。

- [ ] **Step 2: 运行测试确认 RED**

Run: `go test ./source/baostock -run 'Test(MapBao|MergeBao)' -count=1`  
Expected: FAIL because the mapper does not exist yet。

- [ ] **Step 3: 提交 BaoStock 测试契约**

```bash
git add server/source/baostock/financial_test.go
git commit -m "test: define baostock financial indicator contract"
```

### Task 4: 实现 BaoStock 指标查询和合并

**Files:**
- Create: `server/source/baostock/financial.go`
- Modify: `server/source/baostock/baostock.go:233-243`
- Test: `server/source/baostock/financial_test.go`

- [ ] **Step 1: 实现按字段名取值的 mapper**

新增：

```go
func mergeBaoIndicatorRows(code string, period time.Time, profit, balance, dupont *sdk.QuarterlyDataResponse) ([]model.FinancialIndicator, error)
func mapBaoQuarterlyRow(response *sdk.QuarterlyDataResponse, period time.Time) (map[string]string, error)
func parseBaoDecimal(value string) decimal.NullDecimal
```

映射规则：

- `roeAvg` 或 `dupontROE` → ROE；
- `npMargin` → NetMargin；
- `gpMargin` → GrossMargin；
- `liabilityToAsset` → DebtRatio；
- `currentRatio` → CurrentRatio；
- `dupontAssetTurn` 与其他杜邦字段只在现有模型有对应列时保留，不能扩展数据库模型；
- `roa` 若当前 SDK 不直接提供则保持 NULL；
- PE、PB、PS、股息率始终保持 NULL。

不得使用 `Data[i]` 的固定下标读取字段，必须先建立 `Fields` 到列号的索引。

- [ ] **Step 2: 实现 `FetchFinancialIndicator` 的三次查询**

在现有 `withSession` 中调用：

```go
req := &sdk.QuarterlyDataRequest{
	Code: normalizeCode(tsCode),
	Year: period.Year(),
	Quarter: (int(period.Month())-1)/3 + 1,
}
profit, err := s.client.QueryProfitData(ctx, req)
balance, err := s.client.QueryBalanceData(ctx, req)
dupont, err := s.client.QueryDupontData(ctx, req)
```

每个请求都通过现有错误分类；查询响应的 `Fields`/`Data` 为空时只标记该子集缺失。合并后至少有一项有效指标才返回一行，否则返回 `ErrNoData`。

- [ ] **Step 3: 保持三大报表方法为能力跳过**

BaoStock 的 `FetchFinancialBalance`、`FetchFinancialIncome` 和 `FetchFinancialCashflow` 继续返回 `ErrNotImplemented`，避免把比例查询错误地当作金额报表。

- [ ] **Step 4: 运行 BaoStock 测试**

Run: `go test ./source/baostock -run 'Test(MapBao|MergeBao|FetchFinancialIndicator)' -count=1`  
Expected: PASS。

- [ ] **Step 5: 提交 BaoStock adapter**

```bash
git add server/source/baostock/financial.go server/source/baostock/financial_test.go server/source/baostock/baostock.go
git commit -m "feat: add baostock financial indicator adapter"
```

### Task 5: 验证 Manager 回退和财务同步落库

**Files:**
- Create or Modify: `server/source/financial_manager_test.go`
- Modify: `server/jobs/financial_sync_test.go`

- [ ] **Step 1: 写 Manager 回退测试**

使用两个最小 fake source：第一个对原始报表返回 `ErrNotImplemented`，第二个返回带金额的模型行。断言 `Manager.FetchFinancialBalance`、`FetchFinancialIncome` 和 `FetchFinancialCashflow` 返回第二个 source 的结果；指标请求断言 BaoStock fake 的结果被返回。

- [ ] **Step 2: 写同步落库测试**

在现有 SQLite 测试数据库中创建四张财务表和股票数据，fake source 返回：

- balance 的总资产和总负债；
- income 的营业收入、净利润和 EPS；
- cashflow 的 CFO、CFI、CFF；
- indicator 的 ROE、毛利率和流动比率，PE/PB 保持无效。

运行一次 `FinancialSync`，查询四张表断言金额和指标正确；运行第二次断言总记录数不增加。

- [ ] **Step 3: 写缺失字段和失败隔离测试**

断言：

- 空金额不会被写成 `0`；
- 一只股票返回 `ErrSourceUnavailable` 不阻断下一只股票；
- `ErrNoData` 只计入可选缺失，不把整个任务标为失败；
- 解析错误不会写入缺少主键的行。

- [ ] **Step 4: 运行 job 和 source 测试**

Run: `go test ./source/... ./jobs/... -run 'Financial|Manager|Source' -count=1`  
Expected: PASS。

- [ ] **Step 5: 提交回退和同步验证**

```bash
git add server/source/financial_manager_test.go server/jobs/financial_sync_test.go
git commit -m "test: verify free financial source fallback"
```

### Task 6: 更新文档并完成全量验证

**Files:**
- Modify: `server/README.md` 或当前数据源说明文档
- Modify: `docs/superpowers/specs/2026-09-23-free-financial-financial-data-design.md`（仅在实现产生已确认行为差异时更新）

- [ ] **Step 1: 更新运行说明**

说明：

- 财务原始报表来自 AkShare 公开接口；
- 季度比例指标来自 BaoStock；
- 两者都可能出现无数据或暂时不可用；
- 缺失字段会保持 NULL；
- 第一版不会调用收费数据源。

- [ ] **Step 2: 检查格式和变更**

Run: `gofmt -w server/source/akshare/financial.go server/source/akshare/financial_test.go server/source/baostock/financial.go server/source/baostock/financial_test.go server/source/financial_manager_test.go server/jobs/financial_sync_test.go`  
Run: `git diff --check`  
Expected: 无格式错误、无空白错误。

- [ ] **Step 3: 运行完整验证**

Run: `go test ./...`  
Expected: PASS。

Run: `go vet ./...`  
Expected: PASS。

Run: `go build ./...`  
Expected: PASS。

- [ ] **Step 4: 提交文档和最终实现**

```bash
git add server/README.md docs/superpowers/specs/2026-09-23-free-financial-financial-data-design.md
git commit -m "docs: describe free financial data sources"
```

## 计划自检

- 设计中的四张表均有对应实现或测试任务；
- AkShare 三张原始报表和 BaoStock 指标的来源边界明确；
- Manager 回退、NULL 语义、幂等 upsert、失败隔离和全量验证均有任务覆盖；
- 计划未新增数据库表、收费依赖或对外 API；
- 未使用占位标记或未定义的函数名作为实施步骤；
- 如实际 AkShare 响应字段与官方实现不同，只能通过已有 alias map 和 fixture 修正，不能把上游字段泄漏到业务层。
