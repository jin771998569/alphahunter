import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { useAuthStore } from '@/stores/auth'

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { title: '登录', public: true },
  },
  {
    path: '/',
    name: 'dashboard',
    component: () => import('@/views/DashboardView.vue'),
    meta: { title: '行情看板' },
  },
  {
    path: '/stocks/:code?',
    name: 'stock',
    component: () => import('@/views/StockDetailView.vue'),
    meta: { title: '个股详情' },
  },
  {
    path: '/industry/:code?',
    name: 'industry',
    component: () => import('@/views/IndustryView.vue'),
    meta: { title: '行业分析' },
  },
  {
    path: '/forecast/:code?',
    name: 'forecast',
    component: () => import('@/views/ForecastView.vue'),
    meta: { title: 'AI 预测' },
  },
  {
    path: '/financial/:code?',
    name: 'financial',
    component: () => import('@/views/FinancialView.vue'),
    meta: { title: '基本面' },
  },
  {
    path: '/portfolio',
    name: 'portfolio',
    component: () => import('@/views/PortfolioView.vue'),
    meta: { title: '投资组合' },
  },
  {
    path: '/backtest',
    name: 'backtest',
    component: () => import('@/views/BacktestView.vue'),
    meta: { title: '策略回测' },
  },
  {
    path: '/analyses',
    name: 'analyses',
    component: () => import('@/views/AnalysesView.vue'),
    meta: { title: 'AI 决策' },
  },
  {
    path: '/analyses/:id',
    name: 'analysis-detail',
    component: () => import('@/views/AnalysisDetailView.vue'),
    meta: { title: '决策详情' },
  },
  {
    // Phase G11.5: tech-analysis K-line + indicators page. Distinct
    // from /analyses (LLM dashboard) and /analyses/:id (LLM report
    // detail) — this one shows the pure indicator pipeline output.
    path: '/analysis/:ts_code',
    name: 'tech-analysis',
    component: () => import('@/views/TechAnalysisView.vue'),
    meta: { title: '技术分析' },
  },
  {
    // G24.4: 侧边栏"技术分析"一直指向 /tech，但路由表里只有
    // /analysis/:ts_code，点了就是 NotFound。无参时组件落到输入框
    // 空态（TechAnalysisView 本身支持 ts_code 缺省），带 code 直达
    // 分析结果；/analysis/:ts_code 保留兼容旧链接。
    path: '/tech/:ts_code?',
    name: 'tech-analysis-entry',
    component: () => import('@/views/TechAnalysisView.vue'),
    meta: { title: '技术分析' },
  },
  {
    path: '/agent',
    name: 'agent',
    component: () => import('@/views/AgentChatView.vue'),
    meta: { title: 'Agent 问股' },
  },
  {
    path: '/about',
    name: 'about',
    component: () => import('@/views/AboutView.vue'),
    meta: { title: '关于' },
  },
  {
    // Phase G17.5: daily 龙虎榜 (top-list) page. date query param
    // sets the snapshot; default = today. Backed by /api/v1/top-list.
    path: '/top-list',
    name: 'top-list',
    component: () => import('@/views/TopListView.vue'),
    meta: { title: '龙虎榜' },
  },
  {
    // Phase G17.5: daily 涨停板 (limit-up pool) page. date query
    // param sets the snapshot; default = today. Backed by
    // /api/v1/zt-pool.
    path: '/zt-pool',
    name: 'zt-pool',
    component: () => import('@/views/ZtPoolView.vue'),
    meta: { title: '涨停板' },
  },
  {
    path: '/screener',
    name: 'screener',
    component: () => import('@/views/ScreenerView.vue'),
    meta: { title: 'AI 筛选' },
  },
  {
    // Phase G19.2: AI 选股 dashboard. date query param sets
    // the snapshot; default = today. Per-card "再生成"
    // button POSTs /v1/ai-pick/generate for the ts_code.
    // Backed by /api/v1/ai-pick.
    path: '/ai-pick',
    name: 'ai-pick',
    component: () => import('@/views/AIPickView.vue'),
    meta: { title: 'AI 选股' },
  },
  {
    // Phase G21.3: 资讯 / 公告流 dashboard. date query param
    // sets the snapshot; default = today. Per-article card
    // opens the source URL in a new tab. Backed by /api/v1/news.
    path: '/news',
    name: 'news',
    component: () => import('@/views/NewsView.vue'),
    meta: { title: '资讯' },
  },
  {
    // Phase G20.3b: AI 模拟盘 dashboard. days window switcher
    // (30/90/180) drives the equity-curve range; stat cards
    // (总市值 / 浮动盈亏 / 胜率 / 平均 P&L) summarize the
    // paper portfolio. Win-rate breakdown by action (buy /
    // sell) below the chart. Backed by /api/v1/paper-trade/*.
    path: '/paper-trade',
    name: 'paper-trade',
    component: () => import('@/views/PaperTradeView.vue'),
    meta: { title: 'AI 模拟盘' },
  },
  {
    // Phase G14.1: scheduler admin UI — CRUD on the
    // scheduler_jobs table. Auto-refresh + manual Run / Edit /
    // Delete. Backing API: /api/v1/system/scheduler/jobs[/:name].
    path: '/scheduler',
    name: 'scheduler',
    component: () => import('@/views/SchedulerView.vue'),
    meta: { title: '调度管理' },
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'not-found',
    component: () => import('@/views/NotFoundView.vue'),
  },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
})

// G7.1：路由守卫 — meta.public=true 的页面放行，否则要求登录。
// 已登录用户访问 /login 自动跳首页。
router.beforeEach((to) => {
  const auth = useAuthStore()
  const isPublic = to.meta.public === true
  if (auth.isAuthenticated && to.name === 'login') {
    return { path: '/' }
  }
  if (!auth.isAuthenticated && !isPublic) {
    return { path: '/login', query: { redirect: to.fullPath } }
  }
  return true
})

router.afterEach((to) => {
  const title = (to.meta.title as string) || 'alphahunter'
  document.title = `${title} · alphahunter`
})

export default router
