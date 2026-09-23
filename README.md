# alphahunter · 个人量化研究 + 投研辅助系统

> 目标用户：项目 owner 本人（个人研究）+ 后续可对外开放
> 核心能力：数据采集 · 行情分析 · 回测 · **AI 决策仪表盘 · Agent 策略问股 · 多通道推送**
> 数据范围：A 股为主，港股 / 美股 / ETF / 指数作扩展

---

## 当前状态

**Phase G0-G9 已落地**（行情 / 回测 / 用户 / 自选 / 组合等核心底座）。
**Phase G10 (LLM Intelligence Suite) 完整上线** —— 把 alphahunter 从纯行情系统升级为 LLM 驱动的 AI 投研平台。

详细路线图见 [`docs/ARCHITECTURE.md`](./docs/ARCHITECTURE.md)。

---

## Phase G10 · LLM Intelligence Suite（新增）

参考 [`ZhuLinsen/daily_stock_analysis`](https://github.com/ZhuLinsen/daily_stock_analysis) 的能力模型，alphahunter 现在提供一整套 LLM 驱动的投研能力。

### 能力矩阵

| 能力 | 端点 | 入口 |
|---|---|---|
| **AI 决策仪表盘**（评分 / 建议 / 趋势 / 风险 / 催化 / 操作清单） | `POST /api/v1/analyses` + `GET /api/v1/analyses` + `GET /api/v1/analyses/:id` | `/analyses` |
| **Agent 策略问股**（6 策略模板，多轮持久化） | `POST /api/v1/agent/chat` + `GET /api/v1/agent` + `GET /api/v1/agent/strategies` | `/agent` |
| **多通道推送**（企微 / 飞书 / Telegram / Discord / Slack / Email） | notify 抽象（cron 触发） | config `notify.channels` |
| **零成本定时**（GitHub Actions 公开仓库免费） | `.github/workflows/daily-analysis.yml` | repo Actions tab |
| **基础 CI**（build + vet + test，矩阵并行） | `.github/workflows/ci.yml` | push/PR to main |
| **实时新闻** + 简单中文情绪打分 | `source/news/` (eastmoney) → `service.NewsAggregator` | 喂给 decision prompt |

### 6 个 Agent 策略

| 策略 ID | 关注点 |
|---|---|
| `ma_cross` | 5/10/20/60 日均线、金叉死叉、多空排列 |
| `chan` | 缠论笔 / 线段 / 中枢、买卖点 |
| `elliott_wave` | 波浪理论、5+3 浪结构 |
| `trend_following` | 趋势跟随、通道、突破 |
| `event_driven` | 事件驱动（公告 / 重组 / 业绩） |
| `growth_quality` | 成长质量（ROE / 增速 / 毛利率） |

参考项目 15 个策略精到 6 个，每个独立 system prompt 模板化。

### LLM Provider 支持

`Mock`（默认，零成本 dev）+ `OpenAI-compatible`（POST `/chat/completions`，Bearer auth，JSON mode）。

**实际可用**：OpenAI · Anspire · DeepSeek · 通义千问 · Ollama（带 OpenAI shim）等任何兼容 OpenAI Chat Completions 协议的 backend。

### 启用步骤（10 分钟可跑通）

#### 1. 起基础设施（MySQL / Redis）

```bash
# owner 自管 mysql8_dev 容器（已在跑）可跳过
docker compose up -d mysql redis
```

#### 2. 配 config.local.yaml（gitignored）

```yaml
# server/config.local.yaml
llm:
  default_provider: openai_default
  providers:
    - name: openai_default
      type: openai_compatible
      enabled: true
      base_url: "https://api.openai.com/v1"
      api_key: "sk-..."
      model: "gpt-4o-mini"

notify:
  channels:
    - name: wechat_default
      type: wechat
      enabled: true
      webhook_url: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=..."

daily_analysis:
  stocks: "600519.SH,000001.SZ"
```

#### 3. 启动

```bash
cd server
go run .                                # 启动后端（默认 :8888）
# 日志应包含：
#   "llm manager initialized" / "news aggregator wired"
#   / "analysis service wired" / "agent service wired"
#   / "notify manager wired" / "automigrate complete"

cd frontend && npm run dev              # 启动前端（:5173）
```

#### 4. 浏览器试

- `http://localhost:5173/analyses` — AI 决策看板，点「新建分析」跑一只股票
- `http://localhost:5173/agent` — Agent 策略问股，选策略 + 提问题
- 启 cron（`config.yaml` 把 `daily_analysis.enabled` 翻 true）→ 工作日 18:00 自动跑 + 推送到企微

#### 5. 零成本定时（可选）

Fork repo → 配 `ALPHAHUNTER_BASE_URL` + `ALPHAHUNTER_TOKEN` secret → `.github/workflows/daily-analysis.yml` 工作日 18:00 Asia/Shanghai 自动跑。

---

## 快速开始（Go 重启后的标准流程）

### 环境

- Go **1.22+**
- Node.js **>= 20**
- Docker + Docker Compose（可选，跑 MySQL / Redis）
- MySQL 8（生产 / docker）/ SQLite（本地 dev，仅测试用）

### 本地原生（不走 Docker）

```bash
# 1) Backend
cd server
go mod tidy
make build && ./bin/alphahunter       # 或 go run .
# → http://localhost:8888

# 2) Frontend（另一个终端）
cd frontend
npm install
npm run dev
# → http://localhost:5173
```

### Docker Compose

```bash
docker compose up -d mysql redis        # 只起基础设施
# backend / frontend 用本地命令跑，享受热重载
```

---

## 目录结构

```
alphahunter/
├── server/                 # Go 1.22+ · Gin + GORM + Viper + Zap
│   ├── api/v1/             # HTTP handlers
│   ├── service/            # 业务逻辑（含 prompt/ + agent/）
│   ├── jobs/               # 定时任务（robfig/cron）
│   ├── source/             # 数据源（tencent / baostock / akshare / llm / news / notify）
│   ├── model/              # GORM 模型
│   ├── initialize/         # 启动初始化
│   ├── global/             # 全局单例
│   ├── config/             # Viper 配置 schema
│   ├── router/             # Gin 路由
│   └── main.go
├── frontend/               # Vue 3 + TS 5 + Vite + Element Plus + ECharts
│   ├── src/
│   │   ├── views/          # 视图（含 AnalysesView / AnalysisDetailView / AgentChatView）
│   │   ├── api/            # Axios 客户端（analyses.ts / agent.ts）
│   │   ├── components/
│   │   └── router/
│   ├── tests/              # vitest
│   └── package.json
├── .github/workflows/      # daily-analysis.yml + ci.yml
├── docs/                   # ARCHITECTURE.md / GOTCHAS.md
├── docker/
├── AGENTS.md               # AI agent 协作规约
└── README.md               # 本文件
```

---

## 文档

| 文档 | 内容 |
|---|---|
| [`docs/ARCHITECTURE.md`](./docs/ARCHITECTURE.md) | 架构（Go 重启后待重写，旧版 Python 时代作 history） |
| [`docs/GOTCHAS.md`](./docs/GOTCHAS.md) | 项目级 gotcha（GORM zero-value / source.Manager 注入） |
| [`server/README.md`](./server/README.md) | 后端启动、测试、迁移、代码质量 |
| [`frontend/README.md`](./frontend/README.md) | 前端启动、类型检查、构建、代理 |
| [`AGENTS.md`](./AGENTS.md) | AI agent 协作规约（worktree / commit / 分块迭代） |

---

## 技术栈速查

| 层 | 选型 |
|---|---|
| Backend | Go 1.22+ · Gin · GORM · Viper · Zap · robfig/cron |
| Frontend | Vue 3.5 · TypeScript 5 · Vite 6 · Pinia · Vue Router 4 · Element Plus · ECharts 5 · vue-echarts |
| Database | MySQL 8（生产 / docker）/ SQLite（本地 dev / 测试） |
| Cache | Redis 7（生产 / docker） |
| 数据源 | tencent + baostock + akshare（免费能力路由）· eastmoney news search |
| LLM | OpenAI-compatible（OpenAI / Anspire / DeepSeek / 通义千问 / Ollama-openai-shim / 等） |
| 推送 | 企微 / 飞书 / Telegram / Discord / Slack / Email webhook |
| 部署 | Docker + docker-compose · GitHub Actions（零成本定时） |

---

## 测试

```bash
# Backend（不需 MySQL 的包）
cd server
go test $(go list ./... | grep -vE 'alphahunter/(model|jobs)$') -count=1

# Frontend
cd frontend
npm test
```

当前：**145 backend 测试 + 14 frontend 测试**，全绿。

---

## License

MIT — 详见 [LICENSE](./LICENSE)。
