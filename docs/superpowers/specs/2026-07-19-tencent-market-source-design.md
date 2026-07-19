# 腾讯行情主数据源设计

## 背景

个股详情页对 `000001.SZ` 的实时行情和日 K 请求稳定返回 502。运行态证据显示：

- `kline_daily` 尚无该股票缓存，日 K 请求必须访问上游；
- Eastmoney 行情和历史域名对当前公网出口返回空连接；
- 页面建立 WebSocket 订阅后，开发配置会在周末、夜间每 3 秒继续请求行情，容易延长上游封禁；
- Tushare 当前未实现实时行情与 K 线能力，且本地账号还存在接口权限限制；
- 腾讯行情与前复权日 K 接口在同一运行环境下均返回 200 和有效数据。

因此，继续把 Eastmoney 作为实时行情和日 K 的首选源无法满足本地页面的可用性目标。

## 目标

1. 个股详情页的实时行情和日 K 首次请求直接使用腾讯，不再先访问 Eastmoney。
2. 保持现有前端 API、后端 Service 和数据库表结构不变。
3. 腾讯临时故障时仍允许现有来源链继续回退，避免单一供应商故障直接中断服务。
4. 默认只在 A 股交易时段执行 WebSocket 行情轮询，避免无订阅价值的夜间和周末高频请求。
5. 日 K 成功获取后继续写入 `kline_daily`，后续页面读取优先命中数据库。

## 非目标

- 不迁移股票目录、指数目录和行业分类的抓取实现；腾讯对这些能力返回 `ErrNotImplemented`，由现有 AkShare/Eastmoney 实现继续处理。
- 不改变财务数据链路；财务报表仍由 Tushare 负责。
- 不改变前端页面布局、请求路径或响应结构。
- 本次不新增交易日历；交易时段判断仍仅排除周末并使用固定连续竞价时间窗。
- 本次不实现腾讯 30 分钟 K 线；`30m` 继续回退到现有实现，避免把截图修复扩大成完整行情供应商迁移。

## 数据源拓扑

`source.Manager` 的顺序调整为：

1. `tencent`：主源，负责实时行情和前复权日 K；
2. `akshare`：第一回退，继续负责目录、指数、行业、30 分钟 K 线，并在腾讯临时故障时兜底行情能力；
3. `tushare`：第二回退，继续负责财务报表。

所有实现继续满足统一的 `source.Source` 接口。腾讯暂不支持的方法统一返回包装后的 `source.ErrNotImplemented`。该错误已被 Manager 视作可回退错误，因此不会阻断 AkShare 或 Tushare 的既有能力。

## 组件设计

### `source/tencent`

新增独立包，职责限定为腾讯 HTTP 协议与模型映射：

- `Source` 保存可并发复用的 `http.Client`、基础地址、User-Agent 与 logger；
- `FetchQuoteRealtime` 把 `000001.SZ`、`600519.SH`、北京市场代码转换为腾讯的 `sz000001`、`sh600519`、`bj...`，按固定批量大小请求 `qt.gtimg.cn`；
- `FetchKlineDaily` 请求 `web.ifzq.gtimg.cn/appstock/app/fqkline/get` 的 `qfqday` 数据；
- `HealthCheck` 使用轻量单股行情请求验证腾讯行情链路；
- HTTP 超时、网络失败、5xx、429、无数据和结构异常分别映射到现有 typed error；
- 解析逻辑拆成纯函数，使用固定响应样本进行测试，不依赖公网。

### 实时行情映射

腾讯 `qt.gtimg.cn` 返回 `~` 分隔文本。解析器只读取 ASCII 数值字段，因此无需为股票名称引入 GBK 解码依赖。关键字段映射：

| 腾讯索引 | 含义 | `QuoteRealtime` |
| --- | --- | --- |
| 2 | 股票代码 | `TSCode`（使用请求映射恢复后缀） |
| 3 | 最新价 | `Price` |
| 4 | 昨收 | `PreClose` |
| 5 | 今开 | `Open` |
| 6 | 成交量（手） | `Vol` |
| 9/10 | 买一价/量 | `Bid1` / `Bid1Vol` |
| 19/20 | 卖一价/量 | `Ask1` / `Ask1Vol` |
| 30 | 行情时间 | `SnapshotTime` |
| 33/34 | 最高/最低 | `High` / `Low` |
| 37 | 成交额（万元） | `Amount`，转换为元 |

缺失值、`-` 和非数字字段映射为无效 `NullDecimal`，单条坏记录被跳过；全部记录无效时返回 `ErrInvalidResponse` 或 `ErrNoData`，不构造零价格假数据。

### 日 K 映射

腾讯 `qfqday` 行结构为：

`[date, open, close, high, low, volume, ...optional fields]`

映射到 `KlineDaily` 的日期、OHLC 与成交量。响应没有稳定提供的成交额、换手率、复权因子和前收盘时，这些字段保持无效值；`ChangePct` 通过相邻交易日收盘价计算，第一条保持无效。若用户提供 `start` 或 `end`，在解析完成后按包含边界过滤。请求条数按日期跨度估算并设上限，零日期默认获取约五年数据，维持现有 Service 合约。

### WebSocket 轮询保护

将 `server/config.yaml` 的 `ws.trading_hours_only` 默认值改为 `true`。`jobs.InAshareTradingHours` 的现有测试覆盖周末、午休和边界时间；新增配置/装配测试确认默认配置实际传入 QuotePush。用户仍可在 `config.local.yaml` 显式改回 `false` 做离线调试，但默认配置不再全天轮询。

## 数据流

1. 页面调用现有 `/api/v1/stocks/quote` 与 `/api/v1/stocks/:code/kline`。
2. `MarketService` 保持不变；日 K 先查数据库，缓存为空时调用 Manager。
3. Manager 首先调用腾讯：
   - 成功则直接返回；
   - 临时错误则按顺序回退 AkShare、Tushare；
   - 不支持的方法通过 `ErrNotImplemented` 继续回退。
4. 日 K 返回后由 MarketService 写回 `kline_daily`。
5. 页面收到与当前完全相同的 JSON 结构，不需要前端兼容分支。

## 错误处理与日志

- 日志记录 provider、operation、HTTP 状态和结果条数，不记录完整响应或任何 token。
- 上游错误继续由 Service 映射为统一 API 错误，避免把内部 URL 暴露给前端。
- Manager 日志应明确显示 `source=tencent` 成功，或显示从腾讯回退到哪个来源。
- 腾讯返回部分股票时，返回有效记录；完全无有效记录时返回 typed error。
- 日 K 数据结构异常不写入数据库。

## 测试策略

1. 腾讯包单元测试：代码映射、批量行情解析、缺失字段、坏记录、日 K 解析、日期过滤、HTTP 状态和超时错误映射。
2. Manager/初始化测试：主源名称为 `tencent`，回退顺序为 `akshare`、`tushare`，不支持能力能继续回退。
3. 配置测试：默认 `trading_hours_only=true`；QuotePush 在周末不会请求上游。
4. 回归测试：完整 `go test ./...`、`go vet ./...`、`go build ./...`，以及前端测试、类型检查、Lint 和构建。
5. 运行态测试：在本地主分支服务上请求 `000001.SZ`，实时行情返回 200，日 K 返回非空并写入数据库；刷新页面后错误提示消失，图表与 Level-1 数据有值。

## 验收标准

- `GET /api/v1/stocks/quote?codes=000001.SZ` 返回 200 且 `items` 非空；
- `GET /api/v1/stocks/000001.SZ/kline?period=daily` 返回 200 且 `items` 非空；
- 腾讯是 Manager 报告的 primary，AkShare 与 Tushare 保留为有序 fallback；
- 周末打开个股页不会触发每 3 秒的上游行情请求；
- 页面不再显示“实时行情加载失败”和“K 线加载失败”；
- 不提交本地 token、私密配置或运行日志。
