# alphahunter · frontend

Vue 3.5 + TypeScript 5 + Vite 6 + Pinia + Vue Router 4 + Element Plus + ECharts 5。

## 环境要求

- Node.js **>= 20**（推荐 LTS 22）
- npm / pnpm / yarn 任选

## 初始化

```bash
cd frontend
npm install
cp .env.example .env
```

## 启动开发服务器

```bash
npm run dev
```

打开 [http://localhost:5173](http://localhost:5173)

**联调后端**：默认通过 Vite proxy 把 `/api/*` 转发到 `http://localhost:8000`（即后端 FastAPI），把 `/ws/*` 转发到 `ws://localhost:8000`。所以本地要先起 backend。

## 类型检查 + 构建

```bash
npm run type-check     # vue-tsc --noEmit
npm run build          # type-check + vite build
npm run preview        # 预览生产构建
```

## 代码质量

```bash
npm run lint           # eslint --fix
npm run format         # prettier --write
```

## 测试

```bash
npm test               # vitest run
npm run test:watch     # 监听模式
```

## 目录结构

```
frontend/
├── public/                # 静态资源
├── src/
│   ├── main.ts            # 入口
│   ├── App.vue            # 根组件（含顶部菜单 + RouterView）
│   ├── style.css
│   ├── api/               # Axios 封装
│   ├── router/            # Vue Router 4
│   ├── stores/            # Pinia
│   ├── composables/       # 组合式函数（useWebSocket 等）
│   ├── views/             # 页面（占位）
│   ├── components/        # 通用组件
│   ├── types/             # TS 类型
│   ├── utils/             # 工具
│   └── assets/            # 静态资源
├── tests/                 # vitest
├── index.html
├── vite.config.ts         # 含 /api + /ws 代理
├── vitest.config.ts
├── tsconfig.json
├── tsconfig.node.json
├── env.d.ts
└── package.json
```

## 路由

| 路径 | 页面 | 说明 |
| --- | --- | --- |
| `/` | DashboardView | 行情看板（Phase 0 仅展示后端 /health）|
| `/stocks/:code?` | StockDetailView | 个股详情（Phase 3+）|
| `/industry/:code?` | IndustryView | 行业分析（Phase 5+）|
| `/forecast/:code?` | ForecastView | AI 预测（Phase 6+）|
| `/portfolio` | PortfolioView | 投资组合（Phase 7+）|
| `/backtest` | BacktestView | 策略回测（Phase 8+）|
| `/about` | AboutView | 关于 |
| `*` | NotFoundView | 404 |

## 设计文档

`../docs/ARCHITECTURE.md`
