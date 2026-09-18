# alphahunter 前端智能情报台视觉升级实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在不改变现有接口、状态管理和业务逻辑的前提下，将 alphahunter 全站前端统一为“智能情报台”视觉，并完成首页、市场、研究、组合和系统页面的平衡密度改造。

**Architecture:** 先更新全局设计令牌和应用外壳，再建立少量可复用的 UI 原语，最后按市场、研究、组合/系统分组迁移页面。共享组件只负责布局、语义样式和状态展示，页面继续持有数据请求与业务计算；每个阶段都用现有前端测试、类型检查、构建和手工路由检查验证。

**Tech Stack:** Vue 3 `<script setup>`、TypeScript、Pinia、Element Plus、Vite、Vitest、CSS custom properties。

---

## 文件地图与边界

### 全局基础

- Modify: `frontend/src/assets/styles/tokens.css` — 深青黑、青绿品牌、A 股涨跌色、间距、圆角、阴影、断点令牌。
- Modify: `frontend/src/assets/styles/dark.css` — Element Plus 深色变量和全局控件覆盖。
- Modify: `frontend/src/assets/styles/light.css` — 与深色主题同层级的浅色变量和控件覆盖。
- Modify: `frontend/src/style.css` — 页面骨架、通用工具类、响应式基础、无障碍焦点态。
- Modify: `frontend/src/App.vue` — 应用外壳、导航分组、品牌区、主题/登录状态区、窄屏行为。

### 共享 UI 原语

- Create: `frontend/src/components/ui/PageHeader.vue` — 页面上下文标签、标题、摘要和操作插槽。
- Create: `frontend/src/components/ui/SectionPanel.vue` — 统一面板边界、标题、辅助信息和操作插槽。
- Create: `frontend/src/components/ui/MetricCard.vue` — 指标标签、主值、辅助值、方向和可选微型内容。
- Create: `frontend/src/components/ui/SignalTag.vue` — 涨跌、风险、AI、连接和任务状态的语义标签。
- Create: `frontend/src/components/ui/StateBlock.vue` — loading、empty、error 三种页面状态。
- Create: `frontend/tests/ui-components.test.ts` — 共享原语的最小行为契约测试。

### 市场页面

- Modify: `frontend/src/views/DashboardView.vue` — 首页情报摘要、市场指标、自选股、指数和热点布局。
- Modify: `frontend/src/views/StockDetailView.vue` — 个股 hero、K 线、筹码、盘口、新闻和信号分组。
- Modify: `frontend/src/views/IndustryView.vue` — 行业摘要、筛选区和行业数据面板。
- Modify: `frontend/src/views/NewsView.vue` — 资讯筛选、资讯卡片和来源/时间层级。
- Modify: `frontend/src/views/TopListView.vue` — 龙虎榜头部摘要和数据表格。
- Modify: `frontend/src/views/ZtPoolView.vue` — 涨停池摘要和数据表格。

### 研究页面

- Modify: `frontend/src/views/FinancialView.vue` — 基本面摘要、三大报表和历史表格。
- Modify: `frontend/src/views/TechAnalysisView.vue` — 技术结论 hero、图表区和信号列表。
- Modify: `frontend/src/views/ForecastView.vue` — 预测结论、概率、模型元信息和风险提示。
- Modify: `frontend/src/views/AIPickView.vue` — AI 选股筛选、信号卡和生成元信息。
- Modify: `frontend/src/views/AnalysesView.vue` — 报告列表、评分和状态层级。
- Modify: `frontend/src/views/AnalysisDetailView.vue` — 分析结论、风险、催化剂和检查清单。
- Modify: `frontend/src/views/AgentChatView.vue` — 策略问股配置、对话区和输入区。

### 组合、系统和异常页面

- Modify: `frontend/src/views/PortfolioView.vue` — 组合摘要、持仓展开区和交易表格。
- Modify: `frontend/src/views/PaperTradeView.vue` — 模拟盘摘要、交易区和运行状态。
- Modify: `frontend/src/views/BacktestView.vue` — 回测表单、运行状态、指标、图表和交易记录。
- Modify: `frontend/src/views/SchedulerView.vue` — 调度摘要、任务状态和执行记录。
- Modify: `frontend/src/views/AboutView.vue` — 技术栈、路线和系统信息。
- Modify: `frontend/src/views/LoginView.vue` — 登录页品牌和表单状态。
- Modify: `frontend/src/views/NotFoundView.vue` — 404 状态块。
- Modify: `frontend/tests/App.test.ts` — 应用外壳、导航分组和主题切换契约。

### 不在本计划中改动

- `frontend/src/api/**`、`frontend/src/stores/**`、`frontend/src/composables/**`：除非类型检查暴露纯展示层兼容问题，否则保持不动。
- `frontend/src/components/*Chart.vue` 及信号面板：优先通过外层 `SectionPanel` 和 CSS 令牌统一外观，不重写图表数据逻辑。
- `server/**`：不改后端。

## 实施任务

### Task 1: 建立前端基线与视觉契约测试

**Files:**
- Test: `frontend/tests/ui-components.test.ts`
- Modify: `frontend/tests/App.test.ts`

- [ ] **Step 1: 在 worktree 中确认前端基线**

Run:

```bash
cd frontend
npm test -- --run
npm run type-check
npm run build
```

Expected: 三个命令均完成；如果已有失败，记录具体测试名和错误，不把基线失败误归因到视觉改造。

- [ ] **Step 2: 为共享原语写最小失败测试**

在 `frontend/tests/ui-components.test.ts` 中覆盖以下可观察契约：

```ts
it('PageHeader renders context, title, summary and actions slot')
it('SectionPanel renders title, meta and body slot')
it('MetricCard exposes direction class without changing the value')
it('SignalTag maps semantic tone to a stable class')
it('StateBlock renders loading, empty and error copy')
```

测试只断言文本、稳定 class 和 slot，不断言 CSS 颜色值，避免把视觉微调绑定到实现细节。

- [ ] **Step 3: 扩展应用外壳测试**

在 `frontend/tests/App.test.ts` 增加：

```ts
it('renders grouped navigation labels')
it('keeps the theme toggle accessible')
it('renders the authenticated user action only when authenticated')
```

- [ ] **Step 4: 运行失败测试，确认测试确实覆盖尚未实现的原语**

Run:

```bash
cd frontend
npm test -- --run tests/ui-components.test.ts tests/App.test.ts
```

Expected: 新增原语测试因组件尚未存在而失败；若 App 现有测试失败，先记录基线差异。

- [ ] **Step 5: 提交测试基线**

```bash
git add frontend/tests/ui-components.test.ts frontend/tests/App.test.ts
git commit -m "test(frontend): define visual system contracts"
```

### Task 2: 更新设计令牌、主题覆盖和全局骨架

**Files:**
- Modify: `frontend/src/assets/styles/tokens.css`
- Modify: `frontend/src/assets/styles/dark.css`
- Modify: `frontend/src/assets/styles/light.css`
- Modify: `frontend/src/style.css`

- [ ] **Step 1: 固化新令牌**

在 `tokens.css` 中保留现有变量名以兼容页面，并补充以下语义变量：

```css
:root {
  --surface-shell: #091316;
  --surface-panel: #10272a;
  --surface-subtle: #0d2023;
  --surface-elevated: #173638;
  --brand-teal: #35d0b1;
  --brand-teal-hover: #62e0c8;
  --brand-teal-soft: rgba(53, 208, 177, 0.14);
  --focus-ring: rgba(53, 208, 177, 0.44);
  --content-gutter: clamp(16px, 2.4vw, 36px);
  --content-gap: clamp(12px, 1.4vw, 24px);
  --breakpoint-tablet: 960px;
  --breakpoint-phone: 680px;
}
```

A 股 `--up`、`--down` 和现有兼容别名继续保留，不把品牌青绿色映射到涨跌色。

- [ ] **Step 2: 统一 Element Plus 变量**

在 `dark.css` 和 `light.css` 中分别映射页面、面板、浮层、文字、边框、按钮、输入框、表格、标签和分页变量；优先使用语义令牌，不在视图样式中直接写核心颜色。

- [ ] **Step 3: 建立全局骨架和无障碍状态**

在 `style.css` 中新增：

```css
.page-shell { width: min(100%, var(--content-max-width)); margin: 0 auto; padding: var(--space-6) var(--content-gutter); }
.surface-panel { background: var(--surface-panel); border: 1px solid var(--border-primary); border-radius: var(--radius-lg); }
:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: 2px; }
@media (prefers-reduced-motion: reduce) { *, *::before, *::after { scroll-behavior: auto !important; transition-duration: 0.01ms !important; animation-duration: 0.01ms !important; } }
```

同时保留 `.up`、`.down`、`.flat`、`.mono` 等既有工具类。

- [ ] **Step 4: 运行样式无语法和类型验证**

Run:

```bash
cd frontend
npm run type-check
npm run build
```

Expected: 类型检查和构建通过。

- [ ] **Step 5: 提交全局视觉基础**

```bash
git add frontend/src/assets/styles/tokens.css frontend/src/assets/styles/dark.css frontend/src/assets/styles/light.css frontend/src/style.css
git commit -m "feat(frontend): establish intelligence desk visual tokens"
```

### Task 3: 重做应用外壳和共享 UI 原语

**Files:**
- Modify: `frontend/src/App.vue`
- Create: `frontend/src/components/ui/PageHeader.vue`
- Create: `frontend/src/components/ui/SectionPanel.vue`
- Create: `frontend/src/components/ui/MetricCard.vue`
- Create: `frontend/src/components/ui/SignalTag.vue`
- Create: `frontend/src/components/ui/StateBlock.vue`
- Test: `frontend/tests/ui-components.test.ts`
- Test: `frontend/tests/App.test.ts`

- [ ] **Step 1: 实现共享原语的明确接口**

使用以下接口，避免组件直接访问 store 或路由：

```ts
// PageHeader.vue
interface Props { eyebrow?: string; title: string; summary?: string }
// SectionPanel.vue
interface Props { title?: string; meta?: string; compact?: boolean }
// MetricCard.vue
interface Props { label: string; value: string; detail?: string; direction?: 'up' | 'down' | 'flat' }
// SignalTag.vue
interface Props { label: string; tone?: 'brand' | 'up' | 'down' | 'warning' | 'neutral' | 'info' }
// StateBlock.vue
interface Props { state: 'loading' | 'empty' | 'error'; title: string; detail?: string }
```

每个组件提供默认 slot 或 named slot 给页面注入额外操作，不在组件内发起请求。

- [ ] **Step 2: 替换 App.vue 外壳**

将导航项改为带 `group` 的配置，渲染“市场 / 研究 / 组合 / 系统”分组；保持原有 path、路由高亮、折叠、主题切换和 logout 行为。新增语义化 `<header>`、`<nav>`、`<main>` 和 `aria-label`，窄屏下以 CSS 变为可滚动顶部导航。

- [ ] **Step 3: 让组件契约测试通过**

Run:

```bash
cd frontend
npm test -- --run tests/ui-components.test.ts tests/App.test.ts
```

Expected: 测试通过，既有导航和登录相关测试不回归。

- [ ] **Step 4: 提交应用外壳和原语**

```bash
git add frontend/src/App.vue frontend/src/components/ui frontend/tests/ui-components.test.ts frontend/tests/App.test.ts
git commit -m "feat(frontend): add shared intelligence desk shell"
```

### Task 4: 迁移市场核心页面

**Files:**
- Modify: `frontend/src/views/DashboardView.vue`
- Modify: `frontend/src/views/StockDetailView.vue`
- Modify: `frontend/src/views/IndustryView.vue`
- Modify: `frontend/src/views/NewsView.vue`
- Modify: `frontend/src/views/TopListView.vue`
- Modify: `frontend/src/views/ZtPoolView.vue`

- [ ] **Step 1: 迁移首页行情看板**

保留 `useMarketStore`、`useWatchlistStore`、实时刷新、添加/删除自选和 sparkline 加载逻辑；模板改为 `PageHeader` + 市场摘要 `MetricCard` + 自选股 `SectionPanel` + 指数/热点双列面板。首页的价格仍用 `.up/.down/.flat`，品牌色只用于实时连接、AI 摘要和交互。

- [ ] **Step 2: 迁移个股详情的首屏和分组面板**

保留现有并行加载、WebSocket、period selector、数据为空时的降级逻辑；只调整 hero、面板标题、面板间距和内容分组。K 线、筹码、盘口、资金、新闻、信号子组件继续接收原 props，不在本任务改图表算法。

- [ ] **Step 3: 迁移市场列表页**

为行业、资讯、龙虎榜和涨停池统一 `PageHeader`、筛选区、摘要指标和 `SectionPanel`。Element Plus 表格统一表头背景、数字对齐、行悬停、空数据和横向滚动；保留现有筛选、排序、跳转和 API 请求。

- [ ] **Step 4: 运行市场页面相关测试**

Run:

```bash
cd frontend
npm test -- --run tests/market-api.test.ts tests/stock-detail.test.ts tests/news.test.ts tests/top-list.test.ts tests/zt-pool.test.ts tests/snapshot.test.ts
npm run type-check
```

Expected: 相关测试通过，类型检查通过。

- [ ] **Step 5: 提交市场页面迁移**

```bash
git add frontend/src/views/DashboardView.vue frontend/src/views/StockDetailView.vue frontend/src/views/IndustryView.vue frontend/src/views/NewsView.vue frontend/src/views/TopListView.vue frontend/src/views/ZtPoolView.vue
git commit -m "feat(frontend): refresh market intelligence views"
```

### Task 5: 迁移研究与 AI 页面

**Files:**
- Modify: `frontend/src/views/FinancialView.vue`
- Modify: `frontend/src/views/TechAnalysisView.vue`
- Modify: `frontend/src/views/ForecastView.vue`
- Modify: `frontend/src/views/AIPickView.vue`
- Modify: `frontend/src/views/AnalysesView.vue`
- Modify: `frontend/src/views/AnalysisDetailView.vue`
- Modify: `frontend/src/views/AgentChatView.vue`

- [ ] **Step 1: 统一研究页头部和结论优先顺序**

每页保留现有 API 和计算逻辑，模板统一为：页面头部 → 结论/指标 → 证据图表或表格 → 详细说明。使用 `MetricCard` 展示评分、置信度、概率、收益等数字，使用 `SignalTag` 展示方向、风险、模型状态和 AI 状态。

- [ ] **Step 2: 迁移基本面、技术分析和预测**

将财务三大报表、技术图表、预测概率和模型元信息放进统一面板；金额、百分比、代码和时间保持等宽数字；风险和说明文本使用现有局部结构或 `SectionPanel` 插槽，不新增数据字段。

- [ ] **Step 3: 迁移 AI 选股、分析报告和策略问股**

AI 相关页面使用青绿色作为 AI/实时/重点状态色，但 buy/sell/hold 和收益方向仍走 A 股语义；对话页保留消息顺序、发送逻辑、策略选择和错误提示，重新设计空态、气泡、输入区和配置区的层级。

- [ ] **Step 4: 运行研究页面测试**

Run:

```bash
cd frontend
npm test -- --run tests/financial-view.test.ts tests/tech.test.ts tests/forecast.test.ts tests/ai_pick.test.ts tests/analyses.test.ts tests/agent.test.ts
npm run type-check
```

Expected: 相关测试通过，类型检查通过。

- [ ] **Step 5: 提交研究页面迁移**

```bash
git add frontend/src/views/FinancialView.vue frontend/src/views/TechAnalysisView.vue frontend/src/views/ForecastView.vue frontend/src/views/AIPickView.vue frontend/src/views/AnalysesView.vue frontend/src/views/AnalysisDetailView.vue frontend/src/views/AgentChatView.vue
git commit -m "feat(frontend): refresh research and ai views"
```

### Task 6: 迁移组合、回测、调度和辅助页面

**Files:**
- Modify: `frontend/src/views/PortfolioView.vue`
- Modify: `frontend/src/views/PaperTradeView.vue`
- Modify: `frontend/src/views/BacktestView.vue`
- Modify: `frontend/src/views/SchedulerView.vue`
- Modify: `frontend/src/views/AboutView.vue`
- Modify: `frontend/src/views/LoginView.vue`
- Modify: `frontend/src/views/NotFoundView.vue`

- [ ] **Step 1: 迁移组合和模拟盘**

保留展开行、持仓/交易 API 和表格事件；顶部先显示资产、收益率、持仓数和同步状态，展开区域使用次级面板，交易表格和持仓表格统一数字列对齐。

- [ ] **Step 2: 迁移回测页**

保留表单字段、运行 websocket、进度、结果指标、收益曲线和交易记录；将运行中、失败、完成三种状态改为统一 `StateBlock`/状态标签与进度容器。

- [ ] **Step 3: 迁移调度、关于、登录和 404**

调度页突出任务状态和运行时间；关于页使用统一页面头部和信息面板；登录页与应用品牌保持一致但不改变认证流程；404 使用统一空状态和返回入口。

- [ ] **Step 4: 运行组合与系统测试**

Run:

```bash
cd frontend
npm test -- --run tests/portfolio.test.ts tests/paper_trade.test.ts tests/backtest.test.ts tests/useJobProgress.test.ts tests/auth.test.ts tests/App.test.ts
npm run type-check
```

Expected: 相关测试通过，类型检查通过。

- [ ] **Step 5: 提交组合与系统页面迁移**

```bash
git add frontend/src/views/PortfolioView.vue frontend/src/views/PaperTradeView.vue frontend/src/views/BacktestView.vue frontend/src/views/SchedulerView.vue frontend/src/views/AboutView.vue frontend/src/views/LoginView.vue frontend/src/views/NotFoundView.vue
git commit -m "feat(frontend): refresh portfolio and system views"
```

### Task 7: 响应式、主题、无障碍和重复样式收口

**Files:**
- Modify: `frontend/src/style.css`
- Modify: `frontend/src/assets/styles/dark.css`
- Modify: `frontend/src/assets/styles/light.css`
- Modify: `frontend/src/views/DashboardView.vue`
- Modify: `frontend/src/views/StockDetailView.vue`
- Modify: `frontend/src/views/IndustryView.vue`
- Modify: `frontend/src/views/NewsView.vue`
- Modify: `frontend/src/views/TopListView.vue`
- Modify: `frontend/src/views/ZtPoolView.vue`
- Modify: `frontend/src/views/FinancialView.vue`
- Modify: `frontend/src/views/TechAnalysisView.vue`
- Modify: `frontend/src/views/ForecastView.vue`
- Modify: `frontend/src/views/AIPickView.vue`
- Modify: `frontend/src/views/AnalysesView.vue`
- Modify: `frontend/src/views/AnalysisDetailView.vue`
- Modify: `frontend/src/views/AgentChatView.vue`
- Modify: `frontend/src/views/PortfolioView.vue`
- Modify: `frontend/src/views/PaperTradeView.vue`
- Modify: `frontend/src/views/BacktestView.vue`
- Modify: `frontend/src/views/SchedulerView.vue`
- Modify: `frontend/src/views/AboutView.vue`
- Modify: `frontend/src/views/LoginView.vue`
- Modify: `frontend/src/views/NotFoundView.vue`
- Test: `frontend/tests/ui-components.test.ts`

- [ ] **Step 1: 逐页检查三个宽度档位**

使用浏览器或本地开发服务器检查 1440px、960px、680px 三个宽度；确认双列面板、头部操作区、表格横向滚动、导航和图表容器没有溢出。

- [ ] **Step 2: 检查深浅主题**

切换 `themeStore` 的 dark/light/system 状态，确认页面背景、面板、表格、输入、浮层、品牌色和涨跌色均保持语义一致；修正仍写死旧颜色的局部选择器。

- [ ] **Step 3: 检查键盘与减少动效**

验证导航、主题按钮、表单和主要操作具有可见 `:focus-visible`；在系统启用 reduced motion 时，闪烁和过渡不会造成明显动画。

- [ ] **Step 4: 删除只重复全局语义的局部样式**

只删除已经被共享原语和全局令牌替代的重复规则；保留图表尺寸、业务特殊布局和页面独有状态样式，避免为了“看起来统一”破坏现有组件。

- [ ] **Step 5: 运行全量前端验证**

Run:

```bash
cd frontend
npm test -- --run
npm run type-check
npm run lint
npm run build
git diff --check
```

Expected: 测试、类型检查、lint、构建和 diff 检查全部通过。

- [ ] **Step 6: 提交视觉收口**

```bash
git add frontend/src frontend/tests
git commit -m "refactor(frontend): finish intelligence desk visual polish"
```

### Task 8: 最终验收与交付报告

**Files:**
- No new product files.
- Review: all commits from Tasks 1-7.

- [ ] **Step 1: 检查变更范围**

Run:

```bash
git diff main...HEAD --stat
git diff main...HEAD -- frontend/src/api frontend/src/stores frontend/src/composables server
```

Expected: 视觉改造变更集中在 `frontend/src`、`frontend/tests` 和本计划范围内；不出现后端、API、store 或 composable 的非必要业务改动。

- [ ] **Step 2: 检查路由清单**

逐项打开首页、个股、行业、资讯、龙虎榜、涨停池、基本面、技术分析、预测、AI 选股、分析报告、策略问股、组合、模拟盘、回测、调度、关于、登录和 404，记录桌面/窄屏/深色/浅色四类结果。

- [ ] **Step 3: 输出结构化交付报告**

报告包含：各阶段 commit、修改文件范围、验证命令结果、已知视觉取舍和后续可选优化；明确说明没有修改后端业务逻辑。
