# 免费数据源替换设计

## 状态

`DRAFT`：已获用户确认设计方向，等待进入实现计划。

## 背景

当前数据源管理器在 `server/initialize/source_manager.go` 中注册了腾讯、AkShare、Tushare。腾讯负责实时行情和日线，AkShare负责股票目录、行业、盘口及逐笔数据，Tushare作为市场与财务能力的末级回退。

当前问题有两层：

1. AkShare 的 Eastmoney 上游不可用时，股票列表与行业分类同步失败，导致 `stock.industry_code` 覆盖率为 0，行业选股流水线被质量门禁阻断。
2. Tushare 的部分基础面、资金和财务接口需要积分或单独权限，不能作为“全免费”数据采集链路。

## 目标

1. 运行时彻底移除 Tushare，不再读取或发送 Tushare token。
2. 使用免费 BaoStock 补足股票列表、行业分类和历史日线；财务维度按免费源实际能力接入，不再回退收费接口。
3. 保留腾讯实时行情与 AkShare 的盘口、逐笔增强能力。
4. AkShare、盘口或逐笔数据不可用时，不阻塞基础同步和 AI 选股；缺失数据必须显式记录并降低结果可信度。
5. 让行业分类覆盖率恢复到质量门禁要求，支持继续执行行业快照、筛选和 AI 复核。

## 非目标

- 不承诺免费源提供 Level-2 撤单、完整逐笔历史或稳定的分钟级全市场数据。
- 不用直接调用 Eastmoney 的另一个 URL 冒充独立数据源；AkShare 当前已经依赖 Eastmoney，这样不能形成真正的故障隔离。
- 不在本次变更中实现实盘交易或交易建议。
- 不删除历史文档中的历史事实，但运行文档和架构说明必须反映 Tushare 已移除。

## 方案比较

### 方案 A：完全移除 Tushare，接入 BaoStock（选定）

- 基础目录、行业、历史日线和可用财务能力由 BaoStock 提供。
- 腾讯负责实时行情。
- AkShare 只负责其独有或增强能力。
- 优点：满足免费要求，职责清晰，AkShare 故障不会让基础链路停摆。
- 代价：需要新增 BaoStock 协议适配和字段映射；BaoStock 行业分类需要转换为项目内部稳定编码。

### 方案 B：保留 Tushare 但默认关闭

- 代码仍保留 Tushare，只通过配置控制。
- 优点：改动小。
- 缺点：运行时仍存在收费入口，不符合“去掉收费接口的数据采集”的目标，也容易因旧配置被误启用。

### 方案 C：只使用 AkShare + 腾讯，并接受基础面缺失

- 不接入新的基础源，遇到 AkShare 故障时使用上次缓存。
- 优点：实现成本最低。
- 缺点：无法可靠完成首次行业回填，当前 0% 覆盖问题仍会存在，不适合 AI 选股基础链路。

## 目标数据源拓扑

采用按能力路由，而不是对所有方法使用一套固定优先级：

| 能力 | 主源 | 免费回退 | 缺失策略 |
| --- | --- | --- | --- |
| 股票列表 | BaoStock | AkShare | 保留最近一次成功快照，失败任务告警 |
| 行业分类 | BaoStock | AkShare、证监会公开分类 | 低频同步，覆盖率不足时阻止行业筛选 |
| 历史日线 | 腾讯 | BaoStock、AkShare | 缺失日期留痕，不补造数据 |
| 实时行情 | 腾讯 | AkShare | 单次请求失败可降级 |
| 五档盘口 | AkShare | 无稳定免费替代 | 标记 `no_data`，不阻塞筛选 |
| 逐笔 / 1 分钟大单 | AkShare | 无稳定免费替代 | 标记 `no_data`，不阻塞筛选 |
| 季度基本面 | 免费源可用能力 | 无 | 未支持维度显式标记缺失，权重重分配并降低置信度 |

Tushare 不再出现在任何运行时回退链路中。

## 行业分类规范化

BaoStock 与 Eastmoney 的行业名称和编码体系不能直接混用。项目内部增加或复用以下信息：

- `industry_taxonomy`：例如 `SW_LEVEL_1` 或 `CSRC`。
- `industry_code`：项目内部稳定编码，例如 `SW1:<normalized_name>`。
- `industry_name`：源返回的展示名称。
- `industry_source`：`baostock`、`akshare` 或 `csrc`。
- `industry_updated_at`：分类生效或采集时间。

首期只要求稳定的一层行业分组，先解除行业覆盖率门禁；二级、三级申万映射作为后续增强，不把不同源的代码直接当作同一主键。

## 代码与配置边界

### 数据源层

- 新增 `server/source/baostock/`，实现 `source.Source` 中基础目录、行业、日线；未确认字段契约的财务方法明确返回 `ErrNotImplemented`，不伪造字段。
- 采用 Go 适配层，不引入 Python 运行时依赖。
- 对不支持的能力返回 `source.ErrNotImplemented`，让 Manager 走正确的能力路由。

### 初始化层

- `server/initialize/source_manager.go` 删除 Tushare import、构造和回退注册。
- 增加 BaoStock 初始化和健康检查。
- 记录实际数据源拓扑，健康接口不再出现 Tushare。

### 调度层

- `stock_list_sync`、`industry_sync` 和 `kline_sync` 通过免费源运行。
- `financial_sync` 改为只调用 BaoStock；若某个财务维度不支持，记录 warning 并跳过该维度，不再尝试付费源。
- `perfill`、`pertick` 和盘口任务保持可选；上游不可用时写入可观测的 `no_data`/失败原因。

### 配置与文档

- 从正式配置中移除 `data_source.tushare_token`。
- 清理 Tushare 相关注释、活动架构文档和 source health 说明。
- 保留历史变更记录，但明确标注其为历史实现。

## 缓存、失败和数据质量

1. 基础目录和行业分类同步成功后保留本地 MySQL 快照；上游短时失败不清空旧数据。
2. 同步任务必须区分：成功、使用缓存、无数据、上游不可用、字段解析失败。
3. 行业覆盖率低于 90% 时，`industry_snapshot_sync` 和行业筛选继续 fail-fast，不写入部分成功快照。
4. AI 提示词必须携带数据源、数据时间和缺失维度；不能让模型把缺失数据当成零值。
5. 任何免费源的数据都只用于个人研究，保留来源和更新时间，避免把免费接口误认为交易级 SLA。

## 测试与验收

### 单元测试

- BaoStock 响应解析、分页、字段映射和行业规范化。
- Manager 在 BaoStock 成功时不会调用 AkShare 或 Tushare。
- AkShare 暂时不可用时，股票列表和行业分类仍可由 BaoStock完成。
- 不支持的盘口/逐笔能力返回 `ErrNotImplemented` 或 `ErrNoData`，不伪造记录。
- 财务缺失时权重重分配和 AI 证据缺失标记正确。

### 集成验收

- `go test ./...`、`go vet ./...` 通过。
- 启动日志和 `/api/v1/system/sources` 不再包含 Tushare。
- `stock_list_sync` 能写入股票目录和行业字段。
- 活跃股票行业覆盖率达到至少 90%。
- 按顺序执行 `industry_snapshot_sync`、`screen_run_sync`、`ai_pick_sync`，不依赖付费 token。
- 关闭或阻断 AkShare 后，基础列表和行业同步仍能成功；盘口增强任务只记录降级状态。

## 发布顺序

1. 先新增 BaoStock 适配器和测试。
2. 切换免费数据源拓扑并移除 Tushare 注册。
3. 移除收费配置与运行时调用。
4. 执行股票列表和行业回填。
5. 验证行业覆盖率后再执行行业快照、筛选和 AI 复核。
6. 最后更新运行文档和健康检查说明。
