# alphahunter · frontend

> Vue 3.5 + TypeScript 5 + Vite 6 + Pinia + Vue Router 4 + Element Plus + ECharts 5 + vue-echarts。
> 当前阶段：G0 → G12 frontend 全部 landed；Dashboard / StockDetail / Industry / Forecast / Financial / Portfolio / Backtest / Analyses / AnalysisDetail / TechAnalysis / AgentChat 共 11 个业务视图 + About / NotFound。

---

## 1. 环境要求

- **Node.js ≥ 20**（推荐 LTS 22）
- npm / pnpm / yarn 任选（项目用 npm）

---

## 2. 快速启动

```bash
cd frontend
npm install
npm run dev
# → http://localhost:5173
```

**联调后端**：默认通过 Vite proxy 把 `/api/*` 转发到 `http://localhost:8888`，把 `/ws/*` 转发到 `ws://localhost:8888`。所以本地要先起 backend（`cd server && make run`）。

> ⚠️ **Vite proxy 端口必须是 `8888`（Go era 默认）**。历史上 Python era 是 `:8000`，G12.8（commit `9224cf0`）统一改回 `:8888`。如果联调时前端 fetch 一直 ECONNREFUSED，先检查 `vite.config.ts` 的 proxy target。

---

## 3. npm scripts

| 命令 | 作用 |
| --- | --- |
| `npm run dev` | 启 Vite dev server（:5173，HMR） |
| `npm run build` | `vue-tsc --noEmit` + `vite build`（生产构建） |
| `npm run preview` | 预览生产构建 |
| `npm run type-check` | 仅 `vue-tsc --noEmit` |
| `npm run lint` | `eslint . --ext .vue,.ts,.tsx --fix` |
| `npm run format` | `prettier --write "src/**/*.{vue,ts,tsx,css,scss,md}"` |
| `npm test` | `vitest run`（一次性） |
| `npm run test:watch` | `vitest`（监听模式） |

---

## 4. 目录结构（实际布局）

```
frontend/
├── public/                          # 静态资源（vite 直拷贝）
├── src/
│   ├── main.ts                      # 入口
│   ├── App.vue                      # 根组件（含顶部菜单 + RouterView）
│   ├── style.css
│   ├── auto-imports.d.ts            # 由 unplugin-auto-import 生成（git 跟踪）
│   ├── components.d.ts              # 由 unplugin-vue-components 生成（git 跟踪）
│   ├── env.d.ts
│   ├── api/                         # Axios 客户端（8 个）
│   │   ├── http.ts                  # Axios 实例 + 拦截器 + 401 → /login
│   │   ├── market.ts                # /stocks /indices /industries
│   │   ├── fundamental.ts           # /analysis/{code}/financial
│   │   ├── forecast.ts              # /analysis/{code}/forecast
│   │   ├── tech.ts                  # /analysis/:ts_code + /analysis/batch
│   │   ├── analyses.ts              # /analyses LLM dashboard
│   │   ├── agent.ts                 # /agent/chat + /agent/strategies
│   │   └── backtest.ts              # /backtest/* + JSON helper（parseMetrics / parseEquityCurve）
│   ├── router/
│   │   └── index.ts                 # Vue Router 4 配置（13 条路由）
│   ├── components/                  # 公共组件（当前空，预留）
│   ├── stores/                      # Pinia（auth + watchlist + portfolio）
│   ├── composables/                 # 组合式函数（useWebSocket 等）
│   ├── views/                       # 13 个视图
│   │   ├── DashboardView.vue        #   行情看板（实时报价 + 指数 + 板块）
│   │   ├── StockDetailView.vue      #   个股详情
│   │   ├── IndustryView.vue         #   行业分析
│   │   ├── ForecastView.vue         #   AI 预测（早期 sklearn 模型）
│   │   ├── FinancialView.vue        #   基本面（财务三表 + 指标）
│   │   ├── PortfolioView.vue        #   投资组合（master-detail + dialogs）
│   │   ├── BacktestView.vue         #   策略回测（指标卡片 + 净值曲线 + 交易明细）
│   │   ├── AnalysesView.vue         #   LLM 决策仪表盘列表
│   │   ├── AnalysisDetailView.vue   #   单份决策详情
│   │   ├── TechAnalysisView.vue     #   G11 技术分析（K 线 + 指标 + 信号 + 形态）
│   │   ├── AgentChatView.vue        #   Agent 策略问股 chat UI
│   │   ├── AboutView.vue            #   关于
│   │   └── NotFoundView.vue         #   404
│   ├── types/                       # TS 类型
│   └── utils/                       # 工具
├── tests/                           # vitest
│   ├── setup.ts
│   ├── App.test.ts
│   ├── agent.test.ts
│   ├── analyses.test.ts
│   ├── backtest.test.ts
│   ├── tech.test.ts
│   └── stores/                      # store 单测
├── index.html
├── package.json
├── tsconfig.json
├── tsconfig.node.json
├── vite.config.ts                   # 含 /api + /ws 代理 → :8888
├── vitest.config.ts                 # 独立配置，不 merge AutoImport/Components
└── env.d.ts
```

---

## 5. 路由（13 条）

来源：[`src/router/index.ts`](src/router/index.ts)

| 路径 | 视图 | 说明 |
| --- | --- | --- |
| `/` | DashboardView | 行情看板 |
| `/stocks/:code?` | StockDetailView | 个股详情 |
| `/industry/:code?` | IndustryView | 行业分析 |
| `/forecast/:code?` | ForecastView | AI 预测 |
| `/financial/:code?` | FinancialView | 基本面 |
| `/portfolio` | PortfolioView | 投资组合 |
| `/backtest` | BacktestView | 策略回测 |
| `/analyses` | AnalysesView | LLM 决策列表 |
| `/analyses/:id` | AnalysisDetailView | 决策详情 |
| `/analysis/:ts_code` | TechAnalysisView | G11 技术分析（**注意与 /analyses 区分**） |
| `/agent` | AgentChatView | Agent 策略问股 |
| `/about` | AboutView | 关于 |
| `/:pathMatch(.*)*` | NotFoundView | 404 |

---

## 6. API 客户端（8 个）

> 所有 HTTP 调用走 [`src/api/http.ts`](src/api/http.ts) 的 Axios 实例；**不要**在视图里直接 `import axios`。
> 拦截器统一处理 401（清 token + 跳登录）和错误 toast。

| 文件 | 后端端点 | 用途 |
| --- | --- | --- |
| `http.ts` | — | Axios 实例 + 拦截器 |
| `market.ts` | `/api/v1/stocks*` `/indices` `/industries` | 行情 |
| `fundamental.ts` | `/api/v1/analysis/{code}/financial` | 基本面 |
| `forecast.ts` | `/api/v1/analysis/{code}/forecast` | 预测 |
| `tech.ts` | `/api/v1/analysis/:ts_code` + `/analysis/batch` | G11 技术分析 |
| `analyses.ts` | `/api/v1/analyses` | LLM 决策 |
| `agent.ts` | `/api/v1/agent/*` | Agent chat |
| `backtest.ts` | `/api/v1/backtest/*` + JSON helper | 回测 |

---

## 7. Vite 代理配置（`vite.config.ts`）

```ts
server: {
  port: 5173,
  host: '0.0.0.0',
  proxy: {
    '/api': { target: 'http://localhost:8888', changeOrigin: true },
    '/ws':  { target: 'ws://localhost:8888', ws: true, changeOrigin: true },
  },
}
```

- `/api/*` → Go backend `http://localhost:8888`
- `/ws/*` → Go backend `ws://localhost:8888`（WebSocket 走 `ws: true`）
- 后端端口变更时**只改这里一个地方**

---

## 8. 自动注册插件（unplugin-vue-components + unplugin-auto-import）

- **Element Plus** 组件**按需自动注册**，**不要**在 vue 文件里 `import { ElButton } from 'element-plus'`
- `vue` / `vue-router` / `pinia` 常用 API 自动 import
- 生成产物：
  - `src/auto-imports.d.ts`（自动 import 类型）
  - `src/components.d.ts`（自动注册组件类型）
  - 这两个文件**已 git 跟踪**，CI / IDE 能直接读到

> ⚠️ **vitest.config.ts 故意不引入 AutoImport / Components**：避免 dev-only 插件在 vitest collect 阶段触发 element-plus CSS 解析链。新增测试只在 `tests/**` 写（AGENTS.md §3 已说明）。

---

## 9. 测试

```bash
npm test              # vitest run（一次性）
npm run test:watch    # 监听模式
```

| 测试 | 覆盖 |
| --- | --- |
| `tests/App.test.ts` | App.vue 渲染 + RouterView |
| `tests/agent.test.ts` | Agent API 客户端 |
| `tests/analyses.test.ts` | Analyses API 客户端 |
| `tests/backtest.test.ts` | backtest API + JSON helpers（parseMetrics / parseEquityCurve / formatPct / formatMoney） |
| `tests/tech.test.ts` | tech API 客户端 |
| `tests/stores/` | Pinia store 单测 |

**el-* 组件测试**：vitest config 里 el-* 组件走全局 `config.global.config.compilerOptions.isCustomElement` 静默注册（参考 agent memory `vue3-vitest-setup`）。新增 el-* 用例不需要手动 import。

---

## 10. 跨模块纪律

- **Element Plus 组件**：走自动注册，**不要手动 import**
- **API 调用**：走 `src/api/http.ts` 的 Axios 实例，**不要直接 `import axios`**
- **新视图**：放 `src/views/`，路由注册到 `src/router/index.ts`
- **新 store**：放 `src/stores/`
- **新 API 客户端**：在 `src/api/<domain>.ts` 加，导出函数；视图只调用，不写 axios
- **worktree**：一个特性一个 worktree，AGENTS.md §1
- **commit author**：`金亚峰 <jinyafeng@zhoupdata.com>`，每次 `-c` 临时注入

---

## 11. 调试小抄

| 现象 | 排查 |
| --- | --- |
| 前端 fetch ECONNREFUSED | Vite proxy 端口不对 → 检查 `vite.config.ts`，必须 `:8888` |
| Dashboard 500 但 backend 无 404 | 路径对不上（如 `/v1/market/indices` 应该是 `/v1/indices`）→ 看 `src/api/market.ts` |
| `el-button` / `el-*` 组件 TS 类型报错 | 确认 `src/components.d.ts` 已 commit + IDE reload；el-* 走自动注册，不要手 import |
| vitest collect 时 element-plus CSS 解析错误 | 已经在 vitest.config 隔离掉了；如果你在 vite.config 链了 dev-only 插件导致冲突，把测试场景下放到 `tests/` 而非 `src/` |
| `vue-tsc` 报错 `Cannot find module '@/api/http'` | tsconfig 的 `paths` 没生效；检查 `tsconfig.json` + IDE reload |
| 登录态丢失 | Axios 401 拦截器会清 token + 跳 `/login`；检查 `src/stores/auth.ts` 持久化逻辑（localStorage） |

---

## 12. 相关文档

| 文档 | 路径 |
| --- | --- |
| 架构 v2.0（Go era） | [`../docs/ARCHITECTURE.md`](../docs/ARCHITECTURE.md) |
| 后端 README | [`../server/README.md`](../server/README.md) |
| AI agent 协作规约 | [`../AGENTS.md`](../AGENTS.md) |
| 项目门面 README | [`../README.md`](../README.md) |

---

_最后更新：2026-07-03 · 对应 main HEAD `9224cf0`_