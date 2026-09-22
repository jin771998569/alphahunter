# AI 选股 + 行业逻辑设计（G26）

日期：2026-09-22  
状态：DRAFT，待 owner review  
适用范围：alphahunter `server/`（Go）+ `frontend/src/`（Vue）；选股规则阈值对齐 [`docs/strategies/a-share-midterm-trend-v1.yaml`](../../strategies/a-share-midterm-trend-v1.yaml)  
警告：选股结果为研究辅助，不构成买卖建议。全体系 DRAFT，未回测、未实盘。

---

## 1. 目标与定位

给 alphahunter 补上"从全市场找出值得研究的股票"这条路径：**行业逻辑做上层（先选行业，再选股），量化因子做中层（打分排序），LLM 做终审（行业研判 + 个股点评）**，并把每次选股结果沉淀下来做收益归因，形成可复盘的闭环。

设计原则：

1. **AI 不凭空猜**——LLM 只对注入的行情/因子/新闻上下文做解读与排序，所有数字来自数据库，raw_response 留存可审计；
2. **规则先行、AI 复核**——硬过滤和打分是确定性的，LLM 负责"讲清楚为什么"和否决明显不合格的候选，token 成本可控（每日 ~1+N 次调用）；
3. **数据缺失自动降级**——不因某个数据源缺席而整体停摆，但 `stock.industry_code` 回填（G26.0）除外，它是行业层的前提，fail-fast；
4. **风格档案化（profile）**——默认档案对齐 v1 中线趋势 spec，阈值全部配置化，后续可加短线情绪档案而不动引擎。

## 2. 现状盘点（2026-09-22，代码已核实）

### 2.1 已有、可直接复用

| 能力 | 位置 | 在本设计中的角色 |
| --- | --- | --- |
| 申万行业树（`industry` 表，level/parent_code） | `server/model/industry.go` | 行业层骨架 |
| 日 K（含 `turnover_rate`/`adj_factor`/`amount`） | `kline_daily`，16:30 全市场同步 | 动量/趋势/换手因子原料 |
| 技术打分 CompositeScore ±100（12 信号 + 形态） | `server/indicator/signal.go`、`tech_analysis_service.go`（G11） | 个股趋势因子直接取用 |
| 筹码分布（`chip_distribution_results`：`profit_ratio`/`avg_cost`） | 每日 16:45 同步（enabled） | 个股筹码因子 |
| 龙虎榜 `top_list`（`net_amount`/`reason`）+ 周聚合 | `top_list_service.go`（G17/G25.2） | 行业资金热度 + 个股资金因子 |
| 涨停池 `zt_pool`（**`zt_reason` 题材、`zt_days` 连板**） | `zt_pool_service.go`（G17） | 行业题材热度核心原料 |
| 新闻（词表情绪 `sentiment`）+ 7 天窗口查询 | `news_aggregator.go`、G24.9 `GetByDate(asOf, days)` | 行业情绪维度 |
| 财务四表（`roe`/`np_parent_yoy`/`pe_ttm`/`debt_ratio`…，季度） | `financial_indicator`/`financial_income` 等 | 景气度维度 + 基本面硬过滤 |
| AI 选股壳子（`ai_pick` 表 + LLM 生成 + /ai-pick 前端） | `ai_pick_service.go`（G19） | AI 层落点：prompt 从"代码+日期"富化为完整上下文 |
| LLM Manager（mock 默认 + openai_compatible 模板） | `server/source/llm/` | 两段式研判的执行器 |
| 纸面交易归因链（`position.source='auto_ai_pick'` → win-rate） | `auto_trade_sync.go`（G20） | 评估闭环的下游挂点 |
| 全市场遍历模式（跳过/错误计数） | `forecast_service.RunOnce`（G13） | 漏斗引擎遍历 stock 表的模板 |
| `industry_snapshot` 表（pe_avg/pb_avg/change_pct_1d/5d/20d/net_inflow/top_stocks） | `server/model/forecast.go:65` | 行业快照落点，**当前无 writer**，G26.1 补 |

### 2.2 缺口（本设计要补的）

1. **`stock.industry_code` 从未被写入**——`source/akshare/stock.go` 的 `mapStockRow` 只写 ts_code/symbol/name/market，eastmoney clist 接口本身有行业字段（f100）但没请求。后果：`GET /industry/:code/stocks`（`industry_service.go:66` 按 `stock.industry_code = ?` 过滤）恒为空。**这是行业层的硬前提，G26.0 修复。**
2. **无全市场筛选引擎**——现有 `GeneratePick`/`RunPipeline`/`Analyze` 全是个股按需调用；`ai_pick_sync` 候选池只有 watchlist ∪ hot_codes。
3. **`industry_snapshot` 无写入方**——表在 `automigrate.go` 里，没有任何 job/service 写它。
4. **prompt 贫血**——`buildPickPrompt` 只有两行（code + date），代码注释明确富化是后续工作。
5. **无评估闭环**——pick 没有回填 T+n 实际收益的逻辑。
6. **数据源缺口**（不在 G26 范围内解决，见 §9 降级）：北向资金、融资融券、概念板块、每日估值快照（实时行情无 PE/PB/市值字段）。

## 3. 总体架构：四层漏斗 + 评估闭环

```text
全市场 ~5400 只
   │
   │ ① 候选池硬过滤（规则，默认对齐 v1 spec stock_filter）
   │    流动性 / 剔除 ST·次新 / 基本面红线
   ▼  ~500-900 只
   │
   │ ② 行业强度层（industry_snapshot_sync job，每日）
   │    五维度加权打分 → 跨行业排名 → top N 行业
   ▼  top 10 行业内的成分股
   │
   │ ③ 个股因子层（screen 引擎）
   │    趋势 / 相对行业强度 / 筹码 / 资金 / 基本面质量 → 综合分排序
   ▼  候选清单 20~50 只（screen_run / screen_result 落库，可回溯）
   │
   │ ④ AI 层（两段式 LLM）
   │    (a) 行业研判：每日 1 次，top 行业快照 → stance/drivers/risks
   │    (b) 个股终审：每候选 1 次，富化版 ai_pick（复用 G19 表与前端）
   ▼  当日 pick 清单（action / confidence / 带行业逻辑的 reason）
   │
   │ ⑤ 评估闭环（pick_evaluation_sync job）
   │    T+1 / T+5 / T+20 实际收益与超额回填 → 胜率统计 → 权重调参依据
   ▼
```

执行编排（盘后 job 链，依赖已就绪的既有 job 时间）：

```text
16:30 kline_sync → 16:45 top_list_sync / chip_distribution_sync
→ 17:00 zt_pool_sync
→ 17:15 industry_snapshot_sync（新）
→ 17:45 screen_run_sync（新：硬过滤 + 行业排名 + 个股打分）
→ 18:00 ai_pick_sync（改造：候选池 = screen_result；prompt 富化）
→ 18:05 pick_evaluation_sync（新：回填已到期的历史 pick）
```

## 4. 行业逻辑设计（核心）

### 4.1 行业强度分

对每个申万一级行业（G26 首期用一级 31 个；二级作分散度参考，见 §12 开放问题 5）：

```text
Strength(i) = 0.35·Momentum(i) + 0.20·ThemeHeat(i) + 0.15·Capital(i)
            + 0.10·Sentiment(i) + 0.20·Prosperity(i) − 0.15·Crowding(i)
```

每个维度先算原始值，再做**跨行业 z-score 后映射到 [0,100]**（稳健起见用 median/MAD，行业数量只有 31，对离群行业不敏感）。权重进配置（§8），上式为默认值。某维度数据缺失 → 该维度置 nil，其余维度按剩余权重**比例重分摊**，不硬编码兜底分。

### 4.2 维度定义与数据来源映射

| 维度 | 原始值 | 数据来源（均已存在） | 说明 |
| --- | --- | --- | --- |
| **Momentum 动量 0.35** | 成分股收益中位数 − 全市场收益中位数（5d/20d/60d 三档，内部权重 0.2/0.5/0.3）；加成项：行业等权收盘线 > MA20 且 MA20 上行（+10 分） | `kline_daily` 按 `stock.industry_code` 聚合（等权中位，复权用 `adj_factor`） | 对应 overlay 的"申万二级行业指数站上 MA20"思想的等权近似（无行业指数行情源） |
| **ThemeHeat 题材 0.20** | 近 5 日行业内涨停家数/成分数（log1p 缩放）+ 连板高度 bonus（`max(zt_days)`）+ 涨停题材词与行业名命中 bonus | `zt_pool.zt_reason` / `zt_days` / `trade_date`；映射见 §4.3 | 抓热点主维度 |
| **Capital 资金 0.15** | 首选：行业 5 日主力净流入合计 / 行业 5 日成交额；降级：龙虎榜净买合计 / 行业 5 日成交额 | 首选需 `perfill` 落表（G26.2 可选增强，`source/akshare/perfill.go` 已有封装）；降级用 `top_list.net_amount`（已有） | 策略 spec capital_flow 的行业级近似 |
| **Sentiment 情绪 0.10** | 近 7 日行业新闻净情绪率 =（正 − 负）/ 总条数 | `news.sentiment` + `stock.industry_code` 反查行业（G24.9 已有 7 天窗口查询） | news_sync 当前 disabled，缺失则维度置 nil |
| **Prosperity 景气 0.20** | 成分股最新报告期：净利同比中位数（0.5）+ 营收同比中位数（0.3）+ ROE 中位数（0.2） | `financial_income.np_parent_yoy`、`financial_indicator.roe`（tushare 源） | token 为空或行业成分覆盖率 < 30% → 维度置 nil 重分摊 |
| **Crowding 拥挤惩罚 0.15** | 行业 20 日换手率在全行业的分位 > 0.9，或近 5 日涨停家数/成分数 > 15% → 惩罚分线性叠加 | `kline_daily.turnover_rate`、`zt_pool` | 防追高拥挤行业，只罚不加 |

### 4.3 题材→行业映射（已知弱项，明示处理）

`zt_reason` 是自由文本（"华为概念""机器人+军工"等），申万行业是另一套体系，映射不可能全覆盖。处理：

1. 首选确定性映射：涨停股本身有 `stock.industry_code`，**涨停家数/连板高度按个股归属行业直接聚合，不依赖文本解析**；
2. `zt_reason` 文本只作 bonus（词表命中行业名/别名），映射表放 `config.yaml` 或静态 map，初期覆盖不追求完整；
3. 已知弱项写入 §11：题材驱动的跨行业主题行情（如"低空经济"横跨军工/机械/通信）会被归属到个股所在行业，主题热度被稀释——这正是 LLM 行业研判（§6）要靠 narrative 补的部分。

### 4.4 输出

每日每行业一行写 `industry_snapshot`（表已有，G26.1 加列）：既有字段（pe_avg/pb_avg/change_pct_1d/5d/20d/net_inflow/top_stocks）+ 新增维度分与总分列（§7.1）。`top_stocks` 存行业内综合分前 5。排名与全量分数经 API 暴露（G26.4）。

## 5. 个股因子设计（行业内选股）

仅对 **top N 行业的成分股**（且已过硬过滤）计算，综合分：

```text
StockScore = 0.35·Trend + 0.20·RelStrength + 0.15·Chip
           + 0.15·Capital + 0.15·FundQuality − 0.10·ChaseHigh 惩罚
```

| 因子 | 原始值 | 来源 |
| --- | --- | --- |
| Trend 趋势 | G11 `CompositeScore/100`（±1 归一）+ 布尔 `close>MA20>MA60`（+） | `tech_analysis_results`（已有 API），或漏斗内直接调 `indicator` 包避免依赖落库结果 |
| RelStrength 相对强度 | 个股 20d 收益 − 所属行业中位 20d 收益 | `kline_daily` |
| Chip 筹码 | `profit_ratio` 在 [0.3, 0.7] 区间满分，向两端线性衰减（获利过低=套牢区，过高=兑现风险）；价格距 `avg_cost` 偏离作参考 | `chip_distribution_results` |
| Capital 资金 | 近 5 日龙虎榜净买 / 5 日均成交额；近 5 日涨停次数 | `top_list`、`zt_pool` |
| FundQuality 基本面 | 过硬过滤后不再加分，仅红线扣分：`debt_ratio` 超阈值、商誉/净资产超阈值、最新净利同比 < −30% | 财务四表 |
| ChaseHigh 位置惩罚 | `close / max(high_60d)` > 0.95 或 20 日换手分位 > 0.9 | `kline_daily` |

**硬过滤（漏斗第①层，profile 默认值对齐 v1 spec）**：

- `avg_amount_20d ≥ 5 亿`、换手率 20 日均值 ∈ [1%, 15%]；
- 剔除 ST/*ST/退市整理、上市 < 60 交易日；
- 盈利为正（财务数据缺失时**跳过该条并在 screen_run 记 warning**，不 fail）；
- 市值、PE 分位、OCF/净利、商誉等 v1 spec 条件：`financial_indicator`/`financial_balance` 有数则执行，无数跳过（同为降级语义）。

## 6. AI 层设计（两段式）

### 6.1 Segment A：行业研判（每日 1 次调用）

```text
system: 你是 A 股行业研究员。基于给定的行业强度快照（动量/题材/资金/情绪/景气
        各维度分、代表涨停题材、代表个股），对每个行业输出研判。约束：
        1) 判断只能基于输入数据，禁止引用输入之外的信息；
        2) 题材跨行业的主题行情可在 narrative 中点出，但不得作为独立行业输出。
        输出 JSON 数组：[{"industry_code","industry_name",
          "stance":"strong|neutral|weak","drivers":["…"],"risks":["…"],
          "narrative":"80字内"}]
user:   当日大盘状态（沪深300 周线 MA20 上下、20d 动量正负——对齐 spec market_filter）
        + top 10 行业快照表（维度分 + 涨停题材样例 + 龙虎榜净买 + 新闻标题样例）
```

落库：新建 `industry_review`（或存 `analysis_reports` 复用），G26.3 定。下游：注入每个候选的个股终审 prompt。

### 6.2 Segment B：个股终审（每候选 1 次，复用 G19 `ai_pick`）

改造 `ai_pick_service.go`：`PickInput` 增加 `Context *PickContext`，`buildPickPrompt` 从两行升级为因子卡拼装（不加表，`context` 摘要可序列化进现有 `raw_response` 相邻的新列或直接拼 prompt，G26.3 定）：

```text
system: 你是 A 股选股分析师，按中线趋势风格终审候选股。约束：
        1) reason 必须先讲行业逻辑（引用给定行业研判），再讲个股逻辑；
        2) 只能基于输入数据；
        3) 输出 JSON {"action":"buy|sell|hold","confidence":0-1,"reason":"中文≤120字"}
        风格提示：优先 close>MA20>MA60、相对行业强势、获利盘 30%~70%、
        无基本面红线；位置接近 60 日高点或行业拥挤时降低 confidence。
user:   个股因子卡（§5 各因子值 + 关键 K 线摘要 20d）
        + 所属行业研判（stance/drivers/risks/narrative）
        + 近 3 条新闻（标题 + 情绪）
        + 硬过滤通过项摘要
```

`action/confidence/reason` 照旧写 `ai_pick` 表（G19.4 前端 badge、G20 auto_trade 归因链零改动继续工作）；`screen_result.ai_pick_id` 关联本轮生成记录。

### 6.3 成本与失败语义

- 真实 provider 下每日 ≈ 1 + N（20~50）次调用、~10 万 tokens 内；当前默认 mock 零成本，mock 输出的 pick 照常落库（`provider_name=mock`，前端可辨）。
- Segment A 失败 → Segment B 仍可跑（prompt 里行业研判块缺省，并在 reason 生成时缺失引用提示）；全部失败 → 当日 screen_result 保留，pick 标记 failed，不阻塞评估闭环（评估只依赖 pick 行存在）。

## 7. 数据模型设计（DDL 草案）

### 7.1 `industry_snapshot` 加列（G26.1，AutoMigrate 追加，旧行 NULL 兼容）

```sql
ALTER TABLE industry_snapshot ADD COLUMN theme_heat      DECIMAL(8,4) NULL;
ALTER TABLE industry_snapshot ADD COLUMN sentiment       DECIMAL(8,4) NULL;
ALTER TABLE industry_snapshot ADD COLUMN prosperity      DECIMAL(8,4) NULL;
ALTER TABLE industry_snapshot ADD COLUMN crowding        DECIMAL(8,4) NULL;
ALTER TABLE industry_snapshot ADD COLUMN strength_score  DECIMAL(8,4) NULL;
ALTER TABLE industry_snapshot ADD COLUMN extra           JSON NULL;  -- 维度原始值/重分摊记录
```

### 7.2 新表 `screen_run` / `screen_result`（G26.2）

```sql
CREATE TABLE screen_run (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  run_date DATE NOT NULL,
  profile VARCHAR(32) NOT NULL DEFAULT 'midterm_v1',
  universe_count INT NOT NULL,          -- 全市场有效股票数
  filter_passed_count INT NOT NULL,     -- 硬过滤后
  top_industries JSON NULL,             -- [{industry_code, strength, rank}]
  status VARCHAR(16) NOT NULL,          -- running|done|failed
  warnings JSON NULL,                   -- 降级/warning 记录（如财务缺失跳过条数）
  error TEXT NULL,
  created_at DATETIME NOT NULL,
  UNIQUE KEY uk_sr_date_profile (run_date, profile)
);

CREATE TABLE screen_result (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  run_id BIGINT NOT NULL,
  run_date DATE NOT NULL,
  ts_code VARCHAR(12) NOT NULL,
  industry_code VARCHAR(32) NOT NULL,
  factor_scores JSON NOT NULL,          -- {trend, rel_strength, chip, capital, fund, chase_high}
  composite_score DECIMAL(8,4) NOT NULL,
  rank_in_run INT NOT NULL,
  entered_ai BOOL NOT NULL DEFAULT FALSE,  -- 是否送 LLM 终审（top candidates_max）
  ai_pick_id BIGINT NULL,
  KEY idx_sres_run (run_id), KEY idx_sres_date (run_date)
);
```

### 7.3 新表 `pick_evaluation`（G26.5）

```sql
CREATE TABLE pick_evaluation (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  pick_id BIGINT NOT NULL,              -- → ai_pick.id
  ts_code VARCHAR(12) NOT NULL,
  horizon INT NOT NULL,                 -- 1|5|20（交易日）
  entry_close DECIMAL(12,4) NOT NULL,   -- pick 当日收盘
  eval_close DECIMAL(12,4) NOT NULL,
  actual_return DECIMAL(10,6) NOT NULL,
  benchmark_return DECIMAL(10,6) NOT NULL,  -- 000300.SH 同窗口
  excess_return DECIMAL(10,6) NOT NULL,
  evaluated_at DATETIME NOT NULL,
  UNIQUE KEY uk_pe_pick_horizon (pick_id, horizon)
);
```

## 8. 配置设计（`config.yaml` 新增块）

```yaml
ai_selection:
  profile: midterm_v1
  industry:
    top_n: 10
    weights: {momentum: 0.35, theme: 0.20, capital: 0.15, sentiment: 0.10, prosperity: 0.20}
    crowding_penalty: 0.15
    turnover_pctile_cap: 0.90       # 拥挤阈值
  stock:
    candidates_max: 50
    weights: {trend: 0.35, rel_strength: 0.20, chip: 0.15, capital: 0.15, fund: 0.15}
    chase_high_penalty: 0.10
  stock_filter:                      # 对齐 docs/strategies v1 spec
    avg_amount_20d_min: 5.0e8
    turnover_20d_range: [0.01, 0.15]
    exclude_st: true
    min_list_days: 60
    profit_ttm_positive: true        # 财务缺失时跳过并记 warning
  llm:
    industry_review: true
    enrich_pick: true
  jobs:
    industry_snapshot_sync: "15 17 * * 1-5"
    screen_run_sync: "45 17 * * 1-5"
    pick_evaluation_sync: "5 18 * * 1-5"
```

job 均默认 disabled（沿 G17+ 惯例），`ai_pick_sync` 时间从 17:30 挪到 18:00。

## 9. 数据缺口与降级策略

| 缺口 | 影响 | 处理 |
| --- | --- | --- |
| `stock.industry_code` 空 | 行业层全空 | **G26.0 修复 + 回填；回填完成前 screen 拒绝运行（fail-fast）** |
| tushare token 为空 → 财务四表空 | 景气维度、基本面硬过滤、FundQuality | 维度置 nil 权重重分摊；硬过滤相关条目跳过 + warning；**配置 token 后自动恢复，无代码改动** |
| 北向 / 融资融券无源 | spec capital_flow 4 信号只覆盖 2~3 项 | 不做替代源；记 known_weaknesses，量级影响写进复盘 |
| 主力资金流未落表 | Capital 维度精度 | G26.2 可选增强：`source/akshare/perfill.go` 已有 fflow 封装，落 `stock_fund_flow` 日表；未落表前用龙虎榜净买近似 |
| news_sync disabled | Sentiment 维度 | 置 nil；开启 job 即恢复 |
| 概念板块无源 | 主题行情归属稀释 | 不新建体系；靠 zt_reason bonus + LLM narrative 补（§4.3） |
| LLM provider=mock | pick 无真实研判 | 照常落库，`provider_name=mock` 前端可辨；评估闭环照常运行（评的是流程不是模型） |

## 10. 实施分块（G26.0 → G26.5，每块独立 worktree + owner review）

| 块 | 内容 | 预估 | 验收 |
| --- | --- | --- | --- |
| **G26.0** | akshare clist 请求加 f100，`mapStockRow` 写 `industry`/`industry_code`；一次性 `stock_industry_backfill` job；修复后验证 `GET /industry/:code/stocks` 非空 | 0.5d | 回填后行业成分查询返回数据；stock_list_sync 增量不再丢行业 |
| **G26.1** | `industry_snapshot` 加列；`industry_strength_service`（§4 打分 + z-score/重分摊纯函数）；`industry_snapshot_sync` job；单测覆盖归一化/降级/拥挤惩罚 | 1d | 31 行业每日有分；维度缺失时重分摊正确 |
| **G26.2** | `screen_run`/`screen_result` 表；screen 引擎（硬过滤 → 行业 top N → 个股因子 → 排序）；`screen_run_sync` job + fail-fast 语义；可选 perfill 落表 | 1.5d | 漏斗各级计数落 screen_run；候选 20~50 只 |
| **G26.3** | Segment A 行业研判 service；`buildPickPrompt` 富化（因子卡/行业研判/新闻）；`ai_pick_sync` 候选池切换为 screen_result | 1d | pick.reason 引用行业逻辑；mock 下全链路可跑 |
| **G26.4** | API：`GET /screen/runs`、`GET /screen/runs/:id`、行业快照榜；前端 `/screener` 选股工作台（行业热力榜 + 候选清单 + 因子卡抽屉 + AI 点评），菜单入"研究"组 | 1.5d | 页面可看当日榜单与历史 run |
| **G26.5** | `pick_evaluation` 表 + 回填 job；/ai-pick 页加 T+1/5/20 胜率小节 | 1d | 历史 pick 超额收益可查；胜率统计正确 |

## 11. 风险与已知弱项

- **权重未经验证**：0.35/0.20/… 全是经验拍定，未回测。G26.5 闭环先在 paper 层面积样本，调参前样本量对齐 v1 spec monitoring 原则（>100 笔）。
- **题材归属稀释**（§4.3）：跨行业主题行情会被拆散到个股所属行业。
- **等权行业线 ≠ 行业指数**：无行业指数行情源，动量用成分股中位数近似，大市值行业与指数会有偏差。
- **LLM 幻觉**：prompt 硬约束"只基于输入数据" + raw_response 全量留存；pick 不直接驱动真实下单（auto_trade 仅纸面组合）。
- **漏斗自相关**：动量选行业 + 趋势选股天然偏动量风格，震荡市与风格切换期会集体失效（与 v1 spec known_weaknesses 同源）。
- **数据质量依赖**：zt_reason/news sentiment 均为粗糙信号，只作权重 ≤0.2 的辅维度。

## 12. 开放问题（owner 拍板）

1. 候选池首期直接全市场，还是先"自选 ∪ 热门"过渡一版？（设计按全市场，可配 `universe` 收窄）
2. tushare token 何时配置？（景气维度 + 基本面硬过滤解锁的前置）
3. G26.2 是否顺带把主力资金流落表？（影响 Capital 维度精度，约 +0.5d）
4. 前端新开 `/screener` 还是改造 `/ai-pick`？（设计按新页，/ai-pick 保留为 pick 历史视图）
5. 行业粒度首期申万一级（31 个）top 10，二级是否进 G26.2？（二级 130 个打分更细但题材稀释更重，建议后续再加）
