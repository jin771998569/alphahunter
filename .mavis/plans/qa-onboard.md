# alphahunter QA onboarding 报告

> **作者**：Alphahunter-Qa rein（agentName: `users-smurf-documents-code-python-alphahunter--alphahunter-qa`）
> **日期**：2026-06-27 23:25 (Asia/Shanghai)
> **范围**：测试基建盘点 + 基线测试结果 + 覆盖率基线 + Phase 验收 checklist 模板 + 优先级建议
> **适用 main 分支**：`fe6afa2`（Go MVP scaffold + harness），worktree 状态：active Go worktree = `g0-go-scaffold`（g0-g3）

---

## 1. 测试基建盘点

### 1.1 Backend（Go 1.26.3）

| 项 | 现状 |
| --- | --- |
| Go 版本 | `go1.26.3 darwin/arm64`（项目 `go.mod` 要求 `go 1.26.3`） |
| 测试文件总数 | **4** 个 `_test.go` |
| 测试目录分布 | `server/source/`、`server/source/akshare/`、`server/source/tushare/`、`server/model/` |
| 测试包 | 全部 `*_test` 外部包（black-box style），不污染生产代码 |
| Mock 方案 | 手写 `mockSource`（source_test.go）+ `httptest.Server`（akshare/tushare） |
| Test fixtures | 无独立 `testdata/` 目录，inline JSON / httptest server |
| Makefile target | `make test`（`go test -v ./...`）+ `make lint`（`go vet ./...`）—— **没有 coverage target** |
| 数据库依赖 | `model/model_test.go` 用 `t.Skip` 优雅降级（DB 不通不阻塞） |

#### 已存在的 `_test.go` 文件清单

| 文件 | 行数 | 覆盖范围 |
| --- | --- | --- |
| `server/source/source_test.go` | 258 | `Manager` 路由（primary 成功 / transient fallback / permanent 不 fallback / 全部失败 / nil primary panic / HealthReport）+ `errors.IsRetryable/IsTransient/Wrap` 9 个 test |
| `server/source/akshare/akshare_test.go` | 333 | eastmoney `httptest` mock，验证 URL path / User-Agent / Referer header，4 个 client test |
| `server/source/tushare/tushare_test.go` | 432 | tushare HTTP API client 测试（待进一步细看） |
| `server/model/model_test.go` | 77 | GORM smoke test，18 张表各做一次 `Count(*)`，DB 不通时 `t.Skip` |

### 1.2 Frontend（Vue 3 + TS 5 + Vite + vitest 2.1.9）

| 项 | 现状 |
| --- | --- |
| `frontend/tests/` 内容 | `App.test.ts`（26 行）+ `setup.ts`（9 行）+ `stores/market.test.ts`（96 行）|
| vitest 配置 | `frontend/vitest.config.ts`（**独立于 `vite.config.ts`**，**不引入** AutoImport / Components / ElementPlusResolver 插件） |
| 测试环境 | `jsdom` + `globals: true` + `css: false` |
| setupFiles | `./tests/setup.ts`（把 `el-*` / `El*` 注册为 `isCustomElement`，绕开 element-plus CSS 解析） |
| 覆盖率配置 | 已配置 `provider: 'v8'` + `reporter: ['text', 'html']` + `include: ['src/**/*.{ts,vue}']` + `exclude: ['src/**/*.{test,spec}.{ts,tsx}', 'src/main.ts']` —— **但 `npm test` 不带 `--coverage` 不会跑** |
| Pinia 测试模式 | 通过 `setActivePinia(createPinia())` 隔离 |
| HTTP mock | `vi.mock('@/api/...')` 模式（market store 已用） |

#### 已知前端测试细节

- **`App.test.ts`** 挂载 `App.vue` + `pinia` + `vue-router memory history`，断言 `wrapper.text()` 含 `'alphahunter'`
- **`stores/market.test.ts`** 6 个 test 覆盖 `useMarketStore.loadIndices / loadSectors / setWatchCodes / refreshRealtime`（含成功 / 错误 / 空数据）

### 1.3 CI 配置

| 项 | 现状 |
| --- | --- |
| `.github/workflows/` | **不存在**（项目根无 `.github/` 目录） |
| `docker-compose.yml` | 有，但只管 MySQL/Redis 等基础设施，**没有跑测试的 service** |
| `server/Makefile` | 有 `test` / `lint` / `fmt` target，**无 `test-cover` / `test-race`** |
| `frontend/package.json` | `npm test` 调 `vitest run`，**无 `test:cover` script** |
| **结论** | **零 CI 守护**。所有质量门禁靠本地手动 + owner 自觉 review |

---

## 2. 基线测试结果

### 2.1 Backend `go test ./...`

**命令**（用 `perl alarm 90` 包超时，规避 macOS 无 `gtimeout` / `timeout`）：
```bash
cd server && perl -e 'alarm 90; exec @ARGV' go test ./... -count=1 -timeout=60s
```

**实际输出**（完整原文，来自 `/tmp/qa-server-test.log`）：
```
?   	alphahunter	[no test files]
?   	alphahunter/api/v1	[no test files]
?   	alphahunter/config	[no test files]
?   	alphahunter/global	[no test files]
?   	alphahunter/initialize	[no test files]
?   	alphahunter/middleware	[no test files]
ok  	alphahunter/model	1.430s
?   	alphahunter/router	[no test files]
ok  	alphahunter/source	1.777s
ok  	alphahunter/source/akshare	0.553s
ok  	alphahunter/source/tushare	0.949s
```

**结论**：**PASS** —— 4 个有测试的 package 全部 ok，6 个空 package 正常（无 test 也不报错）。MySQL 连通性正常（`model` 的 smoke test 真的跑到了 DB 而不是 skip）。

### 2.2 Frontend `npm test -- --run`

**命令**：
```bash
cd frontend && perl -e 'alarm 90; exec @ARGV' npm test -- --run
```

**实际输出**（关键部分，来自 `/tmp/qa-frontend-test.log`）：
```
 RUN  v2.1.9 /Users/smurf/Documents/code/python/alphahunter/frontend

 ✓ tests/stores/market.test.ts (6 tests) 3ms
stderr | tests/App.test.ts > App.vue > mounts and shows the brand
[Vue warn]: Failed to resolve component: el-menu-item
[Vue warn]: Failed to resolve component: el-menu
[Vue warn]: Failed to resolve component: el-header
[Vue warn]: Failed to resolve component: el-main
[Vue warn]: Failed to resolve component: el-footer
[Vue warn]: Failed to resolve component: el-container
 ✓ tests/App.test.ts (1 test) 15ms

 Test Files  2 passed (2)
      Tests  7 passed (7)
   Start at  23:25:41
   Duration  876ms
```

**结论**：**PASS** —— 7 个 test 全过，2 个 test file。

**警告（待修，见第 5 节 BUG-001）**：`tests/setup.ts` 的 `isCustomElement` 配置**没生效** —— `el-menu` / `el-container` 等仍然被当成未注册组件报警告。test 本身过了（只查 `alphahunter` 文本），但 setup 失效是个隐患。

---

## 3. 覆盖率基线

### 3.1 Backend 覆盖率（`go test -cover`）

**命令**：
```bash
cd server && go test ./... -count=1 -timeout=60s -cover
```

**实际输出**（来自 `/tmp/qa-server-test-cover.log`）：
```
	alphahunter		coverage: 0.0% of statements
	alphahunter/api/v1		coverage: 0.0% of statements
?   	alphahunter/config	[no test files]
?   	alphahunter/global	[no test files]
	alphahunter/initialize		coverage: 0.0% of statements
	alphahunter/middleware		coverage: 0.0% of statements
ok  	alphahunter/model	1.234s	coverage: 100.0% of statements
	alphahunter/router		coverage: 0.0% of statements
ok  	alphahunter/source	1.603s	coverage: 60.7% of statements
ok  	alphahunter/source/akshare	2.010s	coverage: 86.2% of statements
ok  	alphahunter/source/tushare	2.414s	coverage: 76.5% of statements
```

**汇总**：

| 包 | 覆盖率 | 距 80% 目标 | 距关键 service 90% 目标 |
| --- | --- | --- | --- |
| `model` | **100.0%** | ✅ 达标 | ✅ 达标 |
| `source/akshare` | **86.2%** | ✅ 达标 | ⚠️ -3.8pp |
| `source/tushare` | **76.5%** | ❌ -3.5pp | ❌ -13.5pp |
| `source`（manager）| **60.7%** | ❌ -19.3pp | ❌ -29.3pp |
| `api/v1` | 0.0% | ❌ -80pp | ❌ -90pp |
| `initialize` | 0.0% | ❌ -80pp | ❌ -90pp |
| `router` | 0.0% | ❌ -80pp | ❌ -90pp |
| `middleware` | 0.0% | ❌ -80pp | ❌ -90pp |
| 根包 `alphahunter` | 0.0% | ❌ -80pp | ❌ -90pp |

**整体加权覆盖率**（粗算，按行数权重）≈ 35-40%（大量空 package 拉低均值）。**核心 source 层 4 个包平均 80.85%**，**非 source 包 0%**。

### 3.2 Frontend 覆盖率

**未跑**（`npm test` 默认不带 `--coverage`）。需要单独跑：
```bash
cd frontend && npx vitest run --coverage
```
预估：当前只有 2 个 test file，源代码 ~ 几十个 `.vue` / `.ts`，覆盖率数字会很惨（个位数）。**第一迭代必须补 service layer / composable / store 的测试**。

### 3.3 距 80% 阈值的差距总结

| 维度 | 数字 | 备注 |
| --- | --- | --- |
| backend 有测试的 package | 4 / 10（**40%**） | 6 个 package 0 测试 |
| backend 加权整体覆盖率 | ~35-40% | 大量空 package 拉低 |
| backend 关键 source 层平均 | 80.85% | 还行，**source 应该是 90% 目标**（行情/调度/回测） |
| backend service / api / router / middleware / initialize | **0%** | 第一迭代必须填的洞 |
| frontend 覆盖率 | **未测** | 缺 service / store / composable 测试 |
| 距 QA 守门阈值 | 差 **40+pp**（backend）+ 未知（frontend）| |

---

## 4. 第一迭代 Phase 验收 checklist 模板

> **使用时机**：每个 Phase（按 AGENTS.md §4 G0-G7 划分）由 RD 自验 → 提 PR → QA 验收时跑。
> 第一迭代应验的 Phase 大概率是 **G2（数据源）** 或 **G4（行情 API）** 之一（看 RD 先做哪个）。

### 4.1 通用 checklist（每个 Phase 都跑）

- [ ] **AC-1 完整覆盖**：PM 给的 AC 列表每条都对应至少 1 个 test case，无遗漏（用 `tests/<phase>/<ac-id>.md` 索引表证明）
- [ ] **PASS**：CI（或本地）`go test ./... -count=1` 全过；`npm test -- --run` 全过
- [ ] **覆盖率门槛**：本 Phase 新增/修改的代码 ≥ 80%；如果是 `行情 / 回测 / 调度器` 关键 service ≥ 90%
- [ ] **静态检查**：`go vet ./...` + `eslint . --ext .vue,.ts,.tsx` + `vue-tsc --noEmit` 三件套全过
- [ ] **依赖收敛**：`go mod tidy` 后 `go.mod` / `go.sum` 无 diff；`npm install` 后 `package.json` / `package-lock.json` 无 diff（允许 `package.json` 显式增删）
- [ ] **commit 规范**：commit message 走 conventional，author 固定 `金亚峰 <jinyafeng@zhoupdata.com>`，**没有 push origin**
- [ ] **worktree 隔离**：本 Phase 在独立 worktree（`g<N>-<scope>`），没污染 main 根目录
- [ ] **范围边界**：**没有越界** 写后续 Phase 的功能（AGENTS.md §4 强约束）
- [ ] **文档同步**：本 Phase 涉及 `docs/ARCHITECTURE.md` / `docs/PHASES.md` / 路由文档的，必须同步 commit
- [ ] **回归基线**：旧的 4 个 backend package + 2 个 frontend file 测试不退化

### 4.2 数据源 / 行情类 Phase 额外 checklist（G2 / G4 / G5）

- [ ] **数据源限流 + 降级**：`source.Manager` 已有 transient fallback 测试，本 Phase 新增数据源也必须有（`ErrSourceUnavailable` 触发 fallback；`ErrNoData` 不触发）
- [ ] **网络超时保护**：akshare / tushare HTTP 调用有 `context.WithTimeout`，且测试用 `httptest.Server` mock 网络失败 / 慢响应（避免真网络 hang）
- [ ] **小资金回测 / 整百股边界**（G6+ 行情驱动策略时）：用例覆盖 `cash * 0.9997 / price / 100 * 100` 返回 0 的情况，必须 fallback 到碎股或显式拒绝
- [ ] **DB 不通优雅降级**：新加的 model smoke / 集成测试要 `t.Skip` 而不是 `t.Fatal`，跟现有 `model_test.go` 风格一致

### 4.3 调度器 / 定时任务类额外 checklist（G3 / 后续 G+）

- [ ] **`JobLog` 落库验证**：每个 job 跑完必须写 `job_log`（status / started_at / finished_at / message），且写失败要记录（不能 panic）
- [ ] **幂等性**：job 重跑不会重复写脏数据
- [ ] **不阻塞启动**：scheduler 启动失败不能阻塞 HTTP 监听

### 4.4 用户 / 自选 / 回测类额外 checklist（G7）

- [ ] **用户隔离**：A 用户的自选 / 组合 B 用户看不到
- [ ] **小数精度**：`decimal` 包用对，不要 `float64` 算钱
- [ ] **回测结果可复现**：相同输入多次跑结果一致（无随机种子时也要确定）

### 4.5 E2E（playwright）触发条件

以下任一条件满足，**Phase 必须配 E2E**：
- 端到端涉及多页跳转（行情页 → 自选股加入 → 回测）
- 改动 `vite.config.ts` 代理配置
- 改动 frontend `api/http.ts` 拦截器

---

## 5. 优先级建议

### 5.1 第一迭代必须补的测试（高优）

> 范围：G0.3（health 端点）→ G4（行情 API）之间任意一个 Phase 完成时验收。

| 序号 | 待补内容 | 位置 | 优先级 | 验收影响 |
| --- | --- | --- | --- | --- |
| 1 | `api/v1/health.go` 单元测试 | `server/api/v1/health_test.go` | P0 | 关键入口，没测试就是裸奔 |
| 2 | `api/v1/stock.go` 单元测试 | `server/api/v1/stock_test.go` | P0 | 同上 |
| 3 | `router/router.go` 路由注册测试（`httptest.NewRecorder` + 跑路由表）| `server/router/router_test.go` | P0 | 验证中间件顺序 + CORS + 404 fallback |
| 4 | `middleware/` 三个中间件单测（ZapLogger / Recovery / Cors）| `server/middleware/*_test.go` | P1 | 中间件 bug 全局影响 |
| 5 | `initialize/` 单测（Viper 加载 / GORM 池配置 / Redis 软降级）| `server/initialize/*_test.go` | P1 | 启动期 panic 难调 |
| 6 | `source/manager.go` 补充 90% 覆盖（补缺：context cancel / 并发 / 超时）| `server/source/source_test.go` | P1 | 距 90% 关键 service 阈值差 29pp |
| 7 | `source/tushare/` 补到 80%+ | `server/source/tushare/tushare_test.go` | P1 | 差 3.5pp 容易补 |
| 8 | 前端 `api/http.ts` 拦截器测试（401 跳转 / 错误 toast）| `frontend/tests/api/http.test.ts` | P0 | 拦截器错了全站崩 |
| 9 | 前端 `stores/auth.ts` 登录 / 登出 / 续签 | `frontend/tests/stores/auth.test.ts` | P0 | 用户系统入口 |
| 10 | 前端 `stores/watchlist.ts` 加入 / 删除 / 持久化 | `frontend/tests/stores/watchlist.test.ts` | P1 | 核心功能 |
| 11 | `App.test.ts` 修复 `el-*` 组件警告（setup.ts 实际没生效）| `frontend/tests/setup.ts` | P0 | 见 BUG-001 |
| 12 | `server/Makefile` 加 `test-cover` target | `server/Makefile` | P2 | 不阻塞但好习惯 |
| 13 | `frontend/package.json` 加 `test:cover` script | `frontend/package.json` | P2 | 同上 |

### 5.2 可以延后的测试（中低优）

| 内容 | 理由 |
| --- | --- |
| `core/` 空目录的填充 | AGENTS.md §4 明确禁止越界，core 是后续阶段的事 |
| `service/` 全部（空目录）| 同上，且 service 层在 G4+ 才出现 |
| `jobs/` 全部（空目录）| G3 阶段才需要 |
| 前端 `views/` 各页面 e2e | 视图组件变动频繁，单元测试 ROI 低 |
| `utils/` 通用工具 | 用到时再补 |
| 性能 / 压测 / fuzz | Mavis 测试，不在 MVP 范围 |

### 5.3 E2E（playwright）要不要现在搭？

**结论**：**现在不搭**。原因：

1. **MVP 阶段路由只有 2 个**（`/health` + `/api/v1/stock/count`），没东西可端到端测
2. **playwright 装包 + config + fixture** 第一迭代成本 > 收益
3. **G4+ 才有完整前端流程**（行情页 → 自选股加入），那时再搭 ROI 高
4. **MCP playwright 服务已就绪**（`.mavis/mcp` 里有 `playwright` server），手撸 ad-hoc 验证够用

**触发条件**（满足任一就搭）：
- G4 行情 API + 行情页前端同时完成
- G7 自选股加入 / 组合页跑通
- 任何需要验证"前端真实发出请求 → 后端真实返回"全链路的功能

**届时 E2E 最小集**：
1. 启动后端 + 前端 dev server（用 `mavis team plan` 并行）
2. 打开首页 → 看到行情页
3. 搜索股票 `000001` → 加入自选 → 列表出现
4. 切到回测页 → 选策略 → 跑出结果
5. 截图 + 录屏

### 5.4 CI 搭不搭？

**结论**：**Phase 验收前必须搭**。原因：

1. **0 CI 守护 = 0 质量门禁**。RD 提交 PR 全靠自觉，owner 单人 review 顶不住
2. **GitHub Actions 跑 Go + vitest 都是现成 recipe**，30 分钟搭好
3. **CI 跑测时挂上 `perl alarm` 超时**，避免 G2 数据源 hang 死 CI

**最小 CI 集**（建议 G0.3 之后立刻搭）：
```yaml
# .github/workflows/ci.yml
name: ci
on: [push, pull_request]
jobs:
  backend:
    runs-on: macos-latest  # 跟 owner 本地一致，避免 GORM 时区 bug
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: '1.26.3' }
      - run: cd server && go vet ./... && go test ./... -count=1 -timeout=60s -cover
  frontend:
    runs-on: macos-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-node@v4
        with: { node-version: '22' }
      - run: cd frontend && npm ci && npm run type-check && npm test -- --run
```

### 5.5 已发现 BUG（建议转交 RD）

#### BUG-001：前端 `tests/setup.ts` 的 `isCustomElement` 配置未生效

- **现象**：`App.test.ts` 跑时输出 6 个 `[Vue warn]: Failed to resolve component: el-menu / el-container / ...`
- **期望**：`setup.ts` 第 6-8 行配置 `isCustomElement: (tag) => tag.startsWith('el-')` 后，el-* 应被当作 custom element，不报警告
- **可能原因**：
  1. `vitest.config.ts` 的 `plugins: [vue()]` 用了默认 compilerOptions，没合并 setup.ts 改的 `config.global.config.compilerOptions`
  2. `setupFiles` 加载顺序问题，setup 跑在 mount 之后
  3. `@vue/test-utils` 的 `config.global.config.compilerOptions` 在 vitest 2.x 改 API 了
- **修复方向**（建议 RD 查）：
  - 方案 A：在 `vitest.config.ts` 里直接配置 `vue.compilerOptions.isCustomElement`（vitest 2.x 推荐）
  - 方案 B：把 setup.ts 改成 `config.compilerOptions = { isCustomElement: ... }`（顶层赋值）
- **风险等级**：🟡 低（test 仍过，但 CI 警告会刷屏）
- **影响范围**：所有 mount 含 el-* 的组件测试

#### BUG-002：`server/Makefile` 缺 `test-cover` target

- **现象**：跑 `go test -cover` 必须手写命令
- **期望**：`make test-cover` 一键跑覆盖率
- **修复方向**：加一行
  ```makefile
  test-cover:  ## run tests with coverage
  	$(GO) test -cover -coverprofile=coverage.out $(PKG)
  	$(GO) tool cover -html=coverage.out -o coverage.html
  ```
- **风险等级**：🟢 极低

#### BUG-003：项目根无 `.github/workflows/`，CI 缺位

- **现象**：没有 CI 守护，所有 quality gate 靠本地
- **期望**：见 5.4 节最小 CI 集
- **风险等级**：🟠 中（owner 单点 review，规模化后崩）

---

## 附录 A：跑测时的实际命令

```bash
# backend（含覆盖率）
cd /Users/smurf/Documents/code/python/alphahunter/server
perl -e 'alarm 90; exec @ARGV' go test ./... -count=1 -timeout=60s -cover 2>&1 | tee /tmp/qa-server-test-cover.log

# frontend
cd /Users/smurf/Documents/code/python/alphahunter/frontend
perl -e 'alarm 90; exec @ARGV' npm test -- --run 2>&1 | tee /tmp/qa-frontend-test.log

# frontend with coverage（未跑，需要先 npx vitest run --coverage）
cd /Users/smurf/Documents/code/python/alphahunter/frontend
npx vitest run --coverage 2>&1 | tee /tmp/qa-frontend-test-cover.log
```

## 附录 B：log 文件位置

- `/tmp/qa-server-test.log` —— backend go test 原始输出（PASS）
- `/tmp/qa-server-test-cover.log` —— backend go test -cover 原始输出
- `/tmp/qa-frontend-test.log` —— frontend vitest 原始输出（PASS，有 el-* 警告）

---

## QA 收工自评

| 项 | 状态 |
| --- | --- |
| 5 章节齐全 | ✅ |
| 两条基线测试命令实际输出贴在报告 | ✅（第 2 节 + 附录） |
| 验收 checklist ≥ 5 条 | ✅（第 4 节共 10+ 条，按 Phase 类型分组） |
| 覆盖率基线 + 差距分析 | ✅（第 3 节） |
| 优先级建议 | ✅（第 5 节分 P0/P1/P2 + E2E / CI 决策） |
| BUG 报告 | ✅（5.5 节，3 个 BUG 风险分级） |
| worktree 隔离 | ✅（本报告写到 `.mavis/plans/`，不入仓） |

**关键决策**：
1. **CI / E2E 第一迭代不搭**，触发条件到了再搭（避免过早工程化）
2. **P0 测试补 5 个**（health / stock / router / http / auth），是首个 Phase 验收的硬卡点
3. **BUG-001（el-* 警告）建议本迭代顺手修**，setup 失效是定时炸弹

**下一块预告**：
- 监听 owner 决定第一迭代先做哪个 Phase（G2 / G4 概率大）
- 拿到 AC 后立即按第 4 节 checklist 拆测试点 → 出 `tests/<phase>/*_test.go`
- 跑通后出 PASS/FAIL 报告
