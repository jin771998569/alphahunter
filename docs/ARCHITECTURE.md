# alphahunter · 架构设计 v1.0

> 项目代号：`alphahunter`
> 文档版本：v1.0
> 适用人群：项目 owner / 后续协作者 / AI 编码 agent

---

## 0. 文档地图

- §1 项目定位
- §2 技术栈选型（带理由）
- §3 系统架构图
- §4 项目目录结构
- §5 数据库 Schema（MySQL 核心表）
- §6 核心模块设计
- §7 API 设计
- §8 性能 / 安全
- §9 实施路线图（分块迭代）
- §10 风险 & 待确认事项
- §11 交付物 & 文档链接

---

## 1. 项目定位

| 维度       | 定位                                                     |
| ---------- | -------------------------------------------------------- |
| 类型       | **个人量化研究 + 投研辅助系统**（B 端量化平台、交易执行不在首期） |
| 核心能力   | 数据采集、行业分析、AI 预测、回测、可视化、报告生成      |
| 数据范围   | A 股为主，港股/美股/ETF/指数作扩展                       |
| 用户       | 项目 owner 本人（个人研究）+ 后续可对外开放             |

**核心功能（首期）**：
1. A 股全市场行情采集（实时 + 历史）
2. 个股技术面 + 基本面综合分析
3. 行业 / 板块分析
4. AI 涨跌预测（短期 + 中期）
5. 自选股 + 投资组合跟踪
6. 策略回测

**显式不在首期**：实盘交易接口（监管 + 合规复杂）、多账户、社交化、新闻舆情深度爬取。

---

## 2. 技术栈选型

### 2.1 后端

| 组件        | 选型                                                  | 理由                                                |
| ----------- | ----------------------------------------------------- | --------------------------------------------------- |
| 语言        | **Python 3.14**                                       | 项目已用                                            |
| Web 框架    | **FastAPI**                                           | 异步高性能，自动 OpenAPI 文档                       |
| ORM         | **SQLAlchemy 2.0（async）**                           | 项目已用                                            |
| 迁移        | **alembic**                                           | 项目已用                                            |
| 验证        | **Pydantic v2**                                       | 项目已用                                            |
| 数据库      | **MySQL 8.0**                                         | 显式要求                                            |
| 缓存        | **Redis 7**                                           | 行情快照 / 热点缓存 / 限流计数                     |
| 任务调度    | **APScheduler 3.x**（轻量，首选）+ 预留 Celery 升级路径 | 单一服务起步，避免引入消息队列                      |
| 数据源 SDK  | **akshare**（主）+ **tushare pro**（备）              | akshare 免费中文活跃；tushare 积分制更稳定         |
| 实时推送    | **WebSocket**（FastAPI 原生 + 前端 ws）               | 行情实时性                                          |
| AI / ML     | **scikit-learn**（基线 RF/XGB）+ **PyTorch**（LSTM/Transformer 进阶）<br>+ **pandas-ta**（技术指标库） | 分层：先用 sklearn 出活，PyTorch 做长期             |
| LLM 增强    | **Mavis skill**（stock-investment-advisor / stock-financial-analysis） | 行业分析 + 报告生成，**不引入 LLM API 依赖**       |
| 日志        | **loguru**                                            | 比 stdlib 简单                                      |
| 配置        | **pydantic-settings**                                 | 类型安全，跟 FastAPI 一致                          |
| HTTP 客户端 | **httpx**（async）                                    | 跟 FastAPI 异步一致                                 |
| 测试        | **pytest + pytest-asyncio + httpx AsyncClient**       | 项目已用                                            |
| 依赖管理    | **uv**（推荐）或 poetry                               | 2025 后 GitHub 增长最快的 Python 包管理器           |

### 2.2 前端

| 组件         | 选型                                                          | 理由                                        |
| ------------ | ------------------------------------------------------------- | ------------------------------------------- |
| 框架         | **Vue 3.5+ + TypeScript 5.x + Vite 6**                        | 项目已用                                    |
| 状态管理     | **Pinia**                                                     | 项目已用                                    |
| 路由         | **Vue Router 4**                                              | 标配                                        |
| HTTP         | **Axios**（拦截器统一错误处理）                               | 业界标准                                    |
| 实时         | **原生 WebSocket**（封装 composable）                         | 不引 socket.io 增加复杂度                  |
| UI 库        | **Element Plus**（管理后台风格）                              | 生态最熟，跟 aiops-guard 一致              |
| 图表         | **ECharts 5 + vue-echarts**                                   | 股票标配，K线 / 行业饼图 / 热力图全能      |
| K 线         | **ECharts candlestick**（统一栈），KLineChart 作为备选         | 跟 ECharts 统一栈优先                      |
| 工具         | **VueUse** + **dayjs** + **@vueuse/core**                     | 标配                                        |
| 测试         | **vitest + @vue/test-utils**                                  | 项目已用                                    |
| 类型检查     | **vue-tsc**                                                   | 项目已用                                    |

### 2.3 基础设施

| 组件       | 选型                                |
| ---------- | ----------------------------------- |
| 部署       | Docker + docker-compose（首期）     |
| 反向代理   | Nginx                               |
| 监控       | Prometheus + Grafana（中期加）      |
| 版本控制   | Git（worktree 分支隔离）            |
| CI         | GitHub Actions（可选）              |

---

## 3. 系统架构

### 3.1 总体架构图

```
┌──────────────────────────────────────────────────────────────────┐
│                    Frontend (Vue 3 + TS)                          │
│   ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐         │
│   │ 行情看板  │  │ 个股分析  │  │ 行业分析  │  │ 策略回测  │         │
│   └─────┬────┘  └─────┬────┘  └─────┬────┘  └─────┬────┘         │
│         │ HTTP/REST   │             │             │              │
│         │ WebSocket   │             │             │              │
└─────────┼─────────────┼─────────────┼─────────────┼───────────────┘
          │             │             │             │
          ▼             ▼             ▼             ▼
┌──────────────────────────────────────────────────────────────────┐
│                     FastAPI Application                           │
│  ┌─────────┐ ┌─────────┐ ┌─────────┐ ┌─────────┐ ┌─────────┐   │
│  │ Auth    │ │Market   │ │Analysis │ │Forecast │ │Portfolio│   │
│  │ Module  │ │ Module  │ │ Module  │ │ Module  │ │ Module  │   │
│  └─────────┘ └─────────┘ └─────────┘ └─────────┘ └─────────┘   │
│                                                                   │
│  ┌────────────────────────────────────────────────────────────┐ │
│  │              Domain Services (业务逻辑层)                    │ │
│  └────────────────────────────────────────────────────────────┘ │
│  ┌──────────────┐  ┌──────────────┐  ┌─────────────────────┐    │
│  │ Data Ingest  │  │ Scheduler    │  │ AI/ML Pipeline      │    │
│  │ Service      │  │ (APScheduler)│  │ (sklearn + PyTorch) │    │
│  └──────┬───────┘  └──────┬───────┘  └──────────┬──────────┘    │
└─────────┼─────────────────┼─────────────────────┼───────────────┘
          │                 │                     │
          ▼                 ▼                     ▼
┌──────────────────┐ ┌──────────────┐ ┌──────────────────────────┐
│ External APIs    │ │   Redis      │ │   Model Artifacts        │
│ - akshare        │ │  - 行情快照  │ │   (model_registry/)      │
│ - tushare pro    │ │  - 热点缓存  │ │                          │
│                  │ │  - 限流计数  │ │                          │
└──────────────────┘ └──────┬───────┘ └──────────────────────────┘
                            │
                            ▼
                  ┌──────────────────┐
                  │     MySQL 8.0    │
                  │  - 元数据         │
                  │  - K线历史        │
                  │  - 财务数据       │
                  │  - 预测结果       │
                  │  - 任务日志       │
                  └──────────────────┘
```

### 3.2 数据流

**实时数据流**：
```
akshare/tdx → 采集 Worker (asyncio) → Redis Pub/Sub
                                    → FastAPI WebSocket → Frontend
```

**离线数据流**：
```
akshare → APScheduler(每日 15:30 收盘后) → MySQL → 特征工程 → ML 训练 → 模型产物
```

**预测流**：
```
用户请求 → FastAPI → 拉取实时行情 + 历史特征 → 模型推理 → 返回预测 + 解释
```

---

## 4. 项目目录结构

```
alphahunter/                          # 项目根
├── backend/                          # Python 后端
│   ├── src/
│   │   └── alphahunter/              # 主包（避免 import 冲突）
│   │       ├── main.py               # FastAPI 入口
│   │       ├── config.py             # pydantic-settings
│   │       ├── core/                 # 基础设施
│   │       │   ├── db.py             # SQLAlchemy async engine
│   │       │   ├── redis.py          # Redis client
│   │       │   ├── scheduler.py      # APScheduler
│   │       │   ├── logging.py
│   │       │   └── exceptions.py
│   │       ├── models/               # SQLAlchemy ORM
│   │       │   ├── base.py
│   │       │   ├── stock.py          # 股票元数据
│   │       │   ├── kline.py          # K 线
│   │       │   ├── financial.py      # 财务
│   │       │   ├── industry.py       # 行业
│   │       │   ├── prediction.py     # 预测
│   │       │   ├── portfolio.py      # 组合
│   │       │   └── user.py           # 用户
│   │       ├── schemas/              # Pydantic v2 schemas
│   │       │   ├── stock.py
│   │       │   ├── kline.py
│   │       │   └── ...
│   │       ├── api/                  # FastAPI 路由
│   │       │   ├── v1/
│   │       │   │   ├── auth.py
│   │       │   │   ├── market.py
│   │       │   │   ├── stock.py
│   │       │   │   ├── analysis.py
│   │       │   │   ├── forecast.py
│   │       │   │   ├── portfolio.py
│   │       │   │   └── backtest.py
│   │       │   └── ws/
│   │       │       └── market.py     # WebSocket
│   │       ├── services/             # 业务服务
│   │       │   ├── ingest/           # 数据采集
│   │       │   │   ├── akshare_client.py
│   │       │   │   ├── tushare_client.py
│   │       │   │   └── sync_tasks.py
│   │       │   ├── market/           # 行情服务
│   │       │   ├── analysis/         # 分析服务
│   │       │   │   ├── technical.py
│   │       │   │   ├── fundamental.py
│   │       │   │   └── industry.py
│   │       │   ├── forecast/         # 预测服务
│   │       │   │   ├── features.py
│   │       │   │   ├── models/
│   │       │   │   │   ├── baseline_rf.py
│   │       │   │   │   └── lstm.py
│   │       │   │   └── inference.py
│   │       │   ├── backtest/         # 回测
│   │       │   └── llm/              # LLM 增强
│   │       │       └── advisor.py    # 调 stock-* skills
│   │       └── utils/
│   ├── alembic/                      # 数据库迁移
│   │   ├── env.py
│   │   └── versions/
│   ├── tests/                        # pytest
│   │   ├── conftest.py
│   │   ├── test_api/
│   │   ├── test_services/
│   │   └── test_models/
│   ├── scripts/                      # 运维脚本
│   │   ├── init_db.py
│   │   └── backfill_history.py
│   ├── pyproject.toml                # 用 uv
│   ├── .env.example
│   └── README.md
│
├── frontend/                         # Vue 3 前端
│   ├── src/
│   │   ├── main.ts
│   │   ├── App.vue
│   │   ├── api/                      # Axios 封装
│   │   │   ├── http.ts
│   │   │   ├── market.ts
│   │   │   └── ...
│   │   ├── stores/                   # Pinia
│   │   │   ├── auth.ts
│   │   │   ├── market.ts
│   │   │   └── watchlist.ts
│   │   ├── composables/              # 组合式函数
│   │   │   ├── useWebSocket.ts
│   │   │   └── useChart.ts
│   │   ├── views/
│   │   │   ├── DashboardView.vue
│   │   │   ├── StockDetailView.vue
│   │   │   ├── IndustryView.vue
│   │   │   ├── ForecastView.vue
│   │   │   ├── PortfolioView.vue
│   │   │   └── BacktestView.vue
│   │   ├── components/
│   │   │   ├── KLineChart.vue
│   │   │   ├── IndustryPie.vue
│   │   │   ├── PredictionCard.vue
│   │   │   └── ...
│   │   ├── router/
│   │   ├── types/                    # TS 类型
│   │   └── utils/
│   ├── package.json
│   ├── vite.config.ts
│   ├── tsconfig.json
│   └── index.html
│
├── docker/                           # Docker 配置
│   ├── backend.Dockerfile
│   ├── frontend.Dockerfile
│   ├── nginx.conf
│   └── docker-compose.yml
│
├── docs/                             # 项目文档
│   ├── ARCHITECTURE.md               # 本文档
│   ├── API.md
│   ├── DATA-SOURCES.md
│   └── RUNBOOK.md
│
├── .gitignore
├── .editorconfig
├── README.md
└── LICENSE
```

---

## 5. 数据库 Schema（MySQL 核心表）

> 主键策略：**自增 BIGINT** + 业务唯一键（`ts_code`）联合唯一约束
> 时间字段：**DATETIME(3)** 毫秒精度，K 线用 **DATE**（按天）
> 字符集：**utf8mb4 / utf8mb4_0900_ai_ci**

### 5.1 元数据表

```sql
-- 股票基础信息
CREATE TABLE stock (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  ts_code         VARCHAR(16) NOT NULL UNIQUE COMMENT 'Tushare 代码，如 600519.SH',
  symbol          VARCHAR(8)  NOT NULL COMMENT '数字代码',
  name            VARCHAR(64) NOT NULL COMMENT '股票名称',
  industry        VARCHAR(64)          COMMENT '所属行业（申万/中信）',
  industry_code   VARCHAR(32)          COMMENT '行业代码',
  market          ENUM('SH','SZ','BJ','HK','US') NOT NULL,
  list_date       DATE                 COMMENT '上市日期',
  delist_date     DATE                 COMMENT '退市日期',
  is_active       TINYINT(1) DEFAULT 1,
  extra           JSON                 COMMENT 'akshare 扩展字段',
  created_at      DATETIME(3) DEFAULT CURRENT_TIMESTAMP(3),
  updated_at      DATETIME(3) DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  INDEX idx_industry (industry_code),
  INDEX idx_market (market, is_active)
) ENGINE=InnoDB COMMENT='股票元数据';

-- 行业分类（申万二级）
CREATE TABLE industry (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  code            VARCHAR(32) NOT NULL UNIQUE,
  name            VARCHAR(64) NOT NULL,
  level           TINYINT     NOT NULL COMMENT '1=一级 2=二级 3=三级',
  parent_code     VARCHAR(32)          COMMENT '父级行业',
  INDEX idx_parent (parent_code)
) ENGINE=InnoDB COMMENT='行业分类';

-- 指数基础信息
CREATE TABLE index_basic (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  ts_code         VARCHAR(16) NOT NULL UNIQUE,
  name            VARCHAR(64) NOT NULL,
  market          VARCHAR(8),
  publisher       VARCHAR(32) COMMENT '发布方：中证/申万/国证',
  category        VARCHAR(32) COMMENT '指数类别',
  list_date       DATE,
  is_active       TINYINT(1) DEFAULT 1
) ENGINE=InnoDB;
```

### 5.2 K 线 / 行情表

```sql
-- 日 K 线（按 ts_code + trade_date 唯一）
CREATE TABLE kline_daily (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  ts_code         VARCHAR(16) NOT NULL,
  trade_date      DATE        NOT NULL,
  open            DECIMAL(12,4),
  high            DECIMAL(12,4),
  low             DECIMAL(12,4),
  close           DECIMAL(12,4),
  pre_close       DECIMAL(12,4),
  change_pct      DECIMAL(8,4),
  vol             DECIMAL(20,4) COMMENT '成交量（手）',
  amount          DECIMAL(20,4) COMMENT '成交额（元）',
  turnover_rate   DECIMAL(8,4)  COMMENT '换手率 %',
  adj_factor      DECIMAL(12,6) COMMENT '复权因子',
  UNIQUE KEY uk_code_date (ts_code, trade_date),
  INDEX idx_date (trade_date)
) ENGINE=InnoDB COMMENT='日 K 线';

-- 30 分钟 K 线（做短线 / 预测用）
CREATE TABLE kline_30m (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  ts_code         VARCHAR(16) NOT NULL,
  trade_time      DATETIME    NOT NULL,
  open            DECIMAL(12,4),
  high            DECIMAL(12,4),
  low             DECIMAL(12,4),
  close           DECIMAL(12,4),
  vol             DECIMAL(20,4),
  amount          DECIMAL(20,4),
  UNIQUE KEY uk_code_time (ts_code, trade_time),
  INDEX idx_time (trade_time)
) ENGINE=InnoDB COMMENT='30 分钟 K 线';

-- 实时行情快照（保留 1 天，迁回 kline_daily 后可清）
CREATE TABLE quote_realtime (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  ts_code         VARCHAR(16) NOT NULL,
  snapshot_time   DATETIME(3) NOT NULL,
  price           DECIMAL(12,4),
  open            DECIMAL(12,4),
  high            DECIMAL(12,4),
  low             DECIMAL(12,4),
  pre_close       DECIMAL(12,4),
  vol             DECIMAL(20,4),
  amount          DECIMAL(20,4),
  bid1            DECIMAL(12,4), ask1 DECIMAL(12,4),
  bid1_vol        INT, ask1_vol INT,
  INDEX idx_code_time (ts_code, snapshot_time)
) ENGINE=InnoDB COMMENT='实时快照（短期保留）';
```

### 5.3 财务 / 基本面表

```sql
-- 利润表（按股票 + 报告期）
CREATE TABLE financial_income (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  ts_code         VARCHAR(16) NOT NULL,
  report_date     DATE        NOT NULL COMMENT '报告期',
  announce_date   DATE                 COMMENT '公告日',
  total_revenue   DECIMAL(20,4),
  revenue         DECIMAL(20,4),
  op_cost         DECIMAL(20,4),
  op_profit       DECIMAL(20,4),
  total_profit    DECIMAL(20,4),
  net_profit      DECIMAL(20,4),
  np_parent       DECIMAL(20,4) COMMENT '归母净利润',
  np_parent_yoy   DECIMAL(8,4),
  eps             DECIMAL(10,4),
  UNIQUE KEY uk_code_report (ts_code, report_date),
  INDEX idx_report (report_date)
) ENGINE=InnoDB COMMENT='利润表';

-- 资产负债表
CREATE TABLE financial_balance (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  ts_code         VARCHAR(16) NOT NULL,
  report_date     DATE        NOT NULL,
  total_assets    DECIMAL(20,4),
  total_liab      DECIMAL(20,4),
  total_equity    DECIMAL(20,4),
  equity_parent   DECIMAL(20,4),
  debt_ratio      DECIMAL(8,4),
  UNIQUE KEY uk_code_report (ts_code, report_date)
) ENGINE=InnoDB;

-- 现金流量表
CREATE TABLE financial_cashflow (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  ts_code         VARCHAR(16) NOT NULL,
  report_date     DATE        NOT NULL,
  cfo             DECIMAL(20,4) COMMENT '经营活动现金流净额',
  cfi             DECIMAL(20,4) COMMENT '投资活动现金流净额',
  cff             DECIMAL(20,4) COMMENT '筹资活动现金流净额',
  UNIQUE KEY uk_code_report (ts_code, report_date)
) ENGINE=InnoDB;

-- 关键财务指标（汇总）
CREATE TABLE financial_indicator (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  ts_code         VARCHAR(16) NOT NULL,
  report_date     DATE        NOT NULL,
  roe             DECIMAL(8,4),
  roa             DECIMAL(8,4),
  gross_margin    DECIMAL(8,4),
  net_margin      DECIMAL(8,4),
  debt_ratio      DECIMAL(8,4),
  current_ratio   DECIMAL(8,4),
  pe_ttm          DECIMAL(10,4),
  pb              DECIMAL(8,4),
  ps_ttm          DECIMAL(10,4),
  dividend_yield  DECIMAL(8,4),
  UNIQUE KEY uk_code_report (ts_code, report_date)
) ENGINE=InnoDB;
```

### 5.4 AI 预测 / 分析结果表

```sql
-- 预测结果（每次推理一条）
CREATE TABLE prediction (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  ts_code         VARCHAR(16) NOT NULL,
  model_name      VARCHAR(64) NOT NULL COMMENT '模型标识，如 rf_v1, lstm_v1',
  predict_date    DATE        NOT NULL COMMENT '预测日（生成日期）',
  target_date     DATE        NOT NULL COMMENT '预测的目标日',
  horizon         TINYINT     NOT NULL COMMENT '预测周期 1=次日 5=5日 20=20日',
  direction       TINYINT     NOT NULL COMMENT '1=涨 0=跌/平',
  prob_up         DECIMAL(5,4) COMMENT '上涨概率',
  prob_down       DECIMAL(5,4),
  predicted_return DECIMAL(8,4) COMMENT '预测涨跌幅',
  confidence      DECIMAL(5,4),
  features        JSON        COMMENT '入参特征快照',
  is_actual_filled TINYINT(1) DEFAULT 0 COMMENT '实际值是否已回填',
  actual_return   DECIMAL(8,4) COMMENT '实际涨跌幅（回填）',
  INDEX idx_code_predict (ts_code, predict_date DESC),
  INDEX idx_model_date (model_name, predict_date DESC)
) ENGINE=InnoDB COMMENT='预测结果';

-- 模型训练记录
CREATE TABLE model_training (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  model_name      VARCHAR(64) NOT NULL,
  version         VARCHAR(32) NOT NULL,
  train_start     DATE,
  train_end       DATE,
  metrics         JSON        COMMENT '训练指标 {acc, f1, mse, ...}',
  params          JSON,
  artifact_path   VARCHAR(255) COMMENT '模型文件路径',
  status          ENUM('training','success','failed') DEFAULT 'training',
  started_at      DATETIME(3),
  finished_at     DATETIME(3),
  INDEX idx_model (model_name, version)
) ENGINE=InnoDB;

-- 行业分析快照
CREATE TABLE industry_snapshot (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  industry_code   VARCHAR(32) NOT NULL,
  snapshot_date   DATE        NOT NULL,
  pe_avg          DECIMAL(10,4),
  pb_avg          DECIMAL(8,4),
  change_pct_1d   DECIMAL(8,4),
  change_pct_5d   DECIMAL(8,4),
  change_pct_20d  DECIMAL(8,4),
  net_inflow      DECIMAL(20,4) COMMENT '主力净流入',
  top_stocks      JSON        COMMENT '领涨股 [{ts_code, change_pct}, ...]',
  UNIQUE KEY uk_industry_date (industry_code, snapshot_date)
) ENGINE=InnoDB;
```

### 5.5 用户 / 自选 / 组合

```sql
-- 用户
CREATE TABLE user (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  username        VARCHAR(32) NOT NULL UNIQUE,
  email           VARCHAR(128) UNIQUE,
  password_hash   VARCHAR(255) NOT NULL,
  is_active       TINYINT(1) DEFAULT 1,
  created_at      DATETIME(3) DEFAULT CURRENT_TIMESTAMP(3)
) ENGINE=InnoDB;

-- 自选股
CREATE TABLE watchlist (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  user_id         BIGINT NOT NULL,
  ts_code         VARCHAR(16) NOT NULL,
  group_name      VARCHAR(32) DEFAULT 'default',
  sort_order      INT DEFAULT 0,
  note            VARCHAR(255),
  created_at      DATETIME(3) DEFAULT CURRENT_TIMESTAMP(3),
  UNIQUE KEY uk_user_code_group (user_id, ts_code, group_name)
) ENGINE=InnoDB;

-- 投资组合
CREATE TABLE portfolio (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  user_id         BIGINT NOT NULL,
  name            VARCHAR(64) NOT NULL,
  initial_cash    DECIMAL(20,4) DEFAULT 0,
  created_at      DATETIME(3) DEFAULT CURRENT_TIMESTAMP(3)
) ENGINE=InnoDB;

-- 持仓
CREATE TABLE position (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  portfolio_id    BIGINT NOT NULL,
  ts_code         VARCHAR(16) NOT NULL,
  shares          INT NOT NULL,
  avg_cost        DECIMAL(12,4) NOT NULL,
  open_date       DATE,
  UNIQUE KEY uk_port_code (portfolio_id, ts_code)
) ENGINE=InnoDB;

-- 任务执行日志
CREATE TABLE job_log (
  id              BIGINT PRIMARY KEY AUTO_INCREMENT,
  job_name        VARCHAR(64) NOT NULL,
  status          ENUM('running','success','failed') NOT NULL,
  started_at      DATETIME(3) NOT NULL,
  finished_at     DATETIME(3),
  records_affected INT DEFAULT 0,
  error_message   TEXT,
  INDEX idx_job_time (job_name, started_at DESC)
) ENGINE=InnoDB COMMENT='调度任务日志';
```

---

## 6. 核心模块设计

### 6.1 数据采集服务（Ingest Service）

```python
# 关键抽象：统一的数据源接口
class DataSource(Protocol):
    async def get_stock_list(self) -> list[StockMeta]: ...
    async def get_kline_daily(self, ts_code: str, start: date, end: date) -> list[KLine]: ...
    async def get_realtime_quote(self, ts_codes: list[str]) -> list[Quote]: ...
    async def get_financial(self, ts_code: str) -> list[FinancialReport]: ...
    async def get_industry(self) -> list[Industry]: ...

# 实现
class AkshareSource: ...
class TushareSource: ...  # token 鉴权版
```

**采集策略**：
- 股票列表：每周日 0 点全量同步
- K 线历史：首次启动全量回填（按 ts_code 增量），后续每日 16:00 增量
- 实时行情：交易时段每 3 秒拉一次，发布到 Redis Pub/Sub
- 财务数据：每季度财报披露日后 7 天内增量同步
- 失败重试：指数退避 3 次，错误入 `job_log` 表

### 6.2 技术分析服务

```python
# 基于 pandas-ta
async def compute_indicators(ts_code: str, indicators: list[str], period: int = 120) -> pd.DataFrame:
    """计算技术指标：MA / EMA / MACD / RSI / KDJ / BOLL / 成交量等"""

async def detect_patterns(df: pd.DataFrame) -> list[Pattern]:
    """形态识别：头肩顶、双底、三角整理、金叉死叉"""

async def score_signal(indicators: pd.DataFrame) -> SignalScore:
    """综合评分：-100 ~ +100，>30 强烈买入 <-30 强烈卖出"""
```

### 6.3 AI 预测服务

**双轨方案**：

**轨 1：基线（sklearn，1-2 周可上线）**
- 特征：技术指标（MA/MACD/RSI/KDJ/BOLL）+ 量价（换手率/量比/资金流）+ 基本面（PE/PB/ROE/同比）
- 模型：**Random Forest**（基线，可解释）+ **XGBoost**（进阶）
- 输出：上涨/下跌分类 + 概率 + 预测涨跌幅
- 训练：按月滚动重训，回填历史 accuracy

**轨 2：深度学习（PyTorch，1-2 月）**
- 模型：LSTM（30 日序列 → 次日涨跌）→ Transformer（中期）
- 特征：原始 OHLCV + 序列化的技术指标 + 资金流序列
- 输出：方向 + 概率 + 置信区间

**模型管理**：
- 模型文件存 `model_registry/{model_name}/{version}/`
- 训练记录入 `model_training` 表
- 推理服务统一入口 `ForecastService.predict(ts_code, horizon) -> PredictionResult`

### 6.4 LLM 增强（行业分析 / 报告生成）

复用已有 skills：
- `stock-investment-advisor` —— 投资建议
- `stock-financial-analysis` —— 财务/技术综合分析

集成方式：**后端调用 skill 文本 prompt**，把当前股票/行业数据塞进 prompt 让 skill 出报告（不引入 LLM API 依赖，靠 Mavis 编排）。

### 6.5 回测服务（首期最简版）

```python
class BacktestEngine:
    def run(self, strategy: Strategy, start: date, end: date,
            universe: list[str], initial_cash: float) -> BacktestResult: ...

class Strategy(Protocol):
    def on_bar(self, context: Context, bar: Bar) -> Signal: ...
```

**首期策略模板**：双均线 / MACD / 海龟 / 布林带
**性能指标**：年化收益、最大回撤、夏普、胜率、盈亏比

### 6.6 WebSocket 实时推送

```
客户端 → /ws/market?codes=600519.SH,000001.SZ
服务端 → 订阅 Redis Pub/Sub
定时器（asyncio task）→ 拉 akshare 实时 → publish
服务端 → 推送给订阅了该 code 的客户端
```

---

## 7. API 设计（REST 关键端点）

```
# 认证
POST   /api/v1/auth/login
POST   /api/v1/auth/register

# 行情
GET    /api/v1/market/realtime?codes=600519.SH,000001.SZ
GET    /api/v1/market/indices
GET    /api/v1/market/sectors

# 股票
GET    /api/v1/stocks                       # 列表（分页+筛选）
GET    /api/v1/stocks/{ts_code}             # 详情
GET    /api/v1/stocks/{ts_code}/kline       # K 线（日/30m/5m）
GET    /api/v1/stocks/{ts_code}/indicators  # 技术指标
GET    /api/v1/stocks/{ts_code}/financial   # 财务三表
GET    /api/v1/stocks/{ts_code}/chip        # 筹码分布

# 分析
GET    /api/v1/analysis/{ts_code}           # 综合分析（技术+基本面）
GET    /api/v1/industry/{code}              # 行业分析
GET    /api/v1/industry/{code}/stocks       # 行业内股票

# 预测
GET    /api/v1/forecast/{ts_code}           # 预测
GET    /api/v1/forecast/rank?horizon=1      # 涨跌概率排行

# 投资组合
GET    /api/v1/portfolio                    # 我的组合
POST   /api/v1/portfolio                    # 新建
GET    /api/v1/portfolio/{id}
POST   /api/v1/portfolio/{id}/positions
DELETE /api/v1/portfolio/{id}/positions/{code}

# 自选股
GET    /api/v1/watchlist
POST   /api/v1/watchlist
DELETE /api/v1/watchlist/{code}

# 回测
POST   /api/v1/backtest                     # 启动回测
GET    /api/v1/backtest/{id}                # 查结果

# 报告
POST   /api/v1/report/{ts_code}             # 生成 LLM 报告
GET    /api/v1/report/{id}

# WebSocket
WS     /ws/market?codes=...
WS     /ws/job/{job_id}                     # 长任务进度
```

---

## 8. 性能 / 安全

| 维度       | 方案                                                                 |
| ---------- | -------------------------------------------------------------------- |
| 接口限流   | slowapi（基于 Redis 计数），单 IP 60 req/min                         |
| 鉴权       | JWT（access 30min + refresh 7d）                                     |
| CORS       | 开发 `*`，生产收敛到前端域名                                         |
| SQL 注入   | SQLAlchemy 参数化，alembic 管理 schema                              |
| 敏感配置   | .env 注入，**不提交**（.gitignore 覆盖）                            |
| 行情缓存   | Redis 缓存实时行情 3s TTL                                            |
| 历史查询   | MySQL 索引 + 大结果集分页                                            |
| 大数据量   | 财务/日 K 按月分区（PARTITION BY RANGE，年度滚动）                   |
| 异步处理   | 长任务（回测/训练）走 APScheduler + 任务 ID 轮询                    |

---

## 9. 实施路线图（分块迭代，跟你 worktree 习惯对齐）

> 每一块 = 一个独立 commit / PR，方便你 review。
> Python 主包路径：`src/alphahunter/`

### Phase 0：脚手架（半天）— **第一个 commit**
- [ ] 项目骨架（`backend/` `frontend/` `docker/` `docs/`）
- [ ] FastAPI hello world + `/health`
- [ ] Vue 3 hello world + 路由占位
- [ ] `docker-compose.yml` 起 MySQL + Redis
- [ ] `pyproject.toml`（uv）+ `package.json` + `.env.example`
- [ ] alembic 初始化
- [ ] `AGENTS.md` / `README.md` / `.gitignore` / `.editorconfig`

### Phase 1：数据采集（1–2 天）
- [ ] `stock` / `industry` / `index_basic` 表 + 迁移
- [ ] akshare 客户端封装（`AkshareClient`）：stock list + K 线 + 财务
- [ ] tushare 客户端封装（`TushareClient`，token 鉴权版）
- [ ] APScheduler 任务（每日 15:30 / 周末全量）
- [ ] `job_log` 任务日志表 + 失败重试
- [ ] pytest：akshare mock + 解析逻辑测试

### Phase 2：行情 API（1 天）
- [ ] K 线查询 API（支持日/30m/5m + 复权）
- [ ] 实时行情 API（Redis 3s TTL 缓存）
- [ ] 指数 / 板块列表 API
- [ ] WebSocket 推送（订阅制，按 code 路由）
- [ ] 前端：Dashboard 实时行情看板

### Phase 3：技术面分析（1–2 天）
- [ ] `kline_daily` / `kline_30m` 表 + 迁移
- [ ] 技术指标计算（MA/EMA/MACD/RSI/KDJ/BOLL/CCI）
- [ ] 形态识别（金叉死叉、头肩、双底）
- [ ] 综合信号评分（-100 ~ +100）
- [ ] API：`/stocks/{code}/indicators`
- [ ] 前端：个股详情页 + K 线图 + 指标叠加

### Phase 4：基本面分析（1–2 天）
- [ ] `financial_income` / `_balance` / `_cashflow` / `_indicator` 表 + 迁移
- [ ] 财务数据采集（akshare `stock_financial_*`）
- [ ] 杜邦分析 / ROE / 毛利率趋势
- [ ] 行业对比 / 同行业排名
- [ ] API：`/stocks/{code}/financial` + `/analysis/{code}`
- [ ] 前端：基本面面板（卡片 + 趋势图）

### Phase 5：行业分析（1 天）
- [ ] `industry` 表 + 申万行业映射
- [ ] 行业行情聚合（按行业代码加权平均）
- [ ] 板块涨跌排行 / 资金流入榜
- [ ] 行业成分股 + 龙头识别
- [ ] API：`/industry/{code}` + `/industry/{code}/stocks`
- [ ] 前端：行业页面（饼图 + 热力图 + 排行）

### Phase 6：AI 预测（核心，3–5 天）
**基线轨（sklearn）**：
- [ ] 特征工程模块（30+ 特征：技术 + 量价 + 基本面）
- [ ] Random Forest 涨跌分类器
- [ ] XGBoost 回归器（预测涨跌幅）
- [ ] 交叉验证 + 指标记录（acc / f1 / mse）
- [ ] 模型训练 API + `model_training` 表
- [ ] 推理 API：`/forecast/{code}?horizon=1|5|20`

**进阶轨（PyTorch，可选延后）**：
- [ ] LSTM（30 日序列 → 次日涨跌）
- [ ] Transformer（中期预测）
- [ ] 训练 pipeline + 模型注册表

**前后端**：
- [ ] 前端：预测卡片（涨跌概率 + 置信度 + 解释）
- [ ] 前端：预测排行（每日 Top 20 看涨 / 看跌）

### Phase 7：自选股 + 投资组合（1–2 天）
- [ ] `user` / `watchlist` / `portfolio` / `position` 表
- [ ] 简单 JWT 鉴权（access + refresh）
- [ ] 自选股分组 + 拖拽排序
- [ ] 持仓管理（增删 + 成本计算）
- [ ] 组合收益跟踪（市值 / 浮动盈亏 / 收益率）
- [ ] 前端：自选股页 + 组合页

### Phase 8：回测引擎（3–5 天）
- [ ] 回测框架 core（事件驱动，支持日频 / 30m 频）
- [ ] 内置策略：双均线 / MACD / 海龟 / 布林带
- [ ] 性能指标：年化 / 最大回撤 / 夏普 / 胜率 / 盈亏比
- [ ] 回测 API（异步任务 + 进度查询 WS）
- [ ] 前端：策略编辑器 + 回测结果可视化

### Phase 9：LLM 增强报告（1–2 天）
- [ ] 集成 `stock-investment-advisor` skill（投资建议）
- [ ] 集成 `stock-financial-analysis` skill（综合分析）
- [ ] 报告模板（结构化 JSON 输出 → Markdown / PDF）
- [ ] API：`/report/{code}` 生成 + 缓存
- [ ] 前端：报告页（可下载 / 分享）

### Phase 10：上线 & 打磨（持续）
- [ ] 完整 pytest 覆盖（>80%）
- [ ] vitest + vue-tsc 静态检查全过
- [ ] Docker 镜像 + 部署文档
- [ ] 监控（Prometheus + Grafana）
- [ ] 限流 / 日志 / 异常告警

---

## 10. 风险 & 待确认事项

### 风险（提前打预防针）
| 风险                       | 应对                                                                              |
| -------------------------- | --------------------------------------------------------------------------------- |
| akshare 频繁调用被封       | 加限流 + 本地缓存 + 失败重试退避；中后期切 tushare                                 |
| 实时行情延迟               | akshare 是聚合源，秒级延迟可接受；高频需求后期换券商 L2                            |
| AI 预测准确率天花板         | 明示"参考信号"非"交易信号"；UI 强调不确定性                                       |
| 数据合规                   | 仅做分析，**不接入实盘交易接口**（首期）                                          |
| 单兵开发节奏               | 用 worktree 分块，每块 < 1 天可 review                                            |

### 需要你拍板的点（建议先点头再开干）
1. **项目代号**：`alphahunter` ✅ 已定
2. **包名**：`src/alphahunter/`（跟项目同名）—— 确认？
3. **数据库**：`MySQL 8.0` —— 字符集 `utf8mb4`，**无分区 vs 按月分区**（首期建议无分区，数据量过千万再加）
4. **数据源主选**：`akshare` 主 + `tushare` 备 —— ok？
5. **首期 AI 范围**：**只做 sklearn 基线**（RF + XGB），PyTorch 推到 Phase 6 后段 —— ok？
6. **鉴权范围**：首期要不要做用户系统？还是先做"无登录单用户"模式（你自用），后期再加？
7. **UI 库**：`Element Plus`（推荐，跟你 aiops-guard 一致）vs `Naive UI`（更现代）—— 建议 `Element Plus`

---

## 11. 交付物 & 文档链接

- **本文档**：`docs/ARCHITECTURE.md`
- **`docs/DATA-SOURCES.md`**：akshare / tushare 接口速查（Phase 1 前补）
- **`docs/API.md`**：自动从 FastAPI OpenAPI 生成
- **`docs/RUNBOOK.md`**：运维手册（部署 / 备份 / 故障恢复）
- **根 `README.md`**：项目门面
- **`backend/README.md` + `frontend/README.md`**：各端独立说明

---

_文档维护者：项目 owner · 最后更新：见 git log_
