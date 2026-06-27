---
name: alphahunter-team
version: 0.1.0
author: 金亚峰 <jinyafeng@zhoupdata.com>
description: Alphahunter 项目的 3 人专项团队 —— 产品经理 / 研发专家 / 测试专家，紧贴项目 AGENTS.md 工作
---

# Alphahunter 项目团队 Harness

项目仓库：alphahunter（个人量化研究 + 投研辅助，A 股为主，Go 1.22+ 后端 + Vue 3 前端）。
Owner：金亚峰 `<jinyafeng@zhoupdata.com>`，中文沟通，决策果断，分块迭代工作流。

## 角色分工

| Rein | 角色 | Own | 转交 |
| --- | --- | --- | --- |
| `alphahunter-pm` | 产品经理 | Phase 路线图、用户故事、AC、需求澄清 | 代码 → `alphahunter-rd`；测试 → `alphahunter-qa` |
| `alphahunter-rd` | 研发专家 | 全栈代码实现、worktree、commit | 产品 → `alphahunter-pm`；测试 → `alphahunter-qa` |
| `alphahunter-qa` | 测试专家 | 测试设计、覆盖率、E2E、Phase 验收 | 代码 → `alphahunter-rd`；AC → `alphahunter-pm` |

## 工作流

```
owner 提需求
   ↓
pm 出 user story + AC + 边界条件
   ↓
rd 拆 worktree（g<N>-<scope>）→ 分块 commit（conventional）→ 自验
   ↓
qa 按 AC 设计测试 → 跑通 → 出 PASS/FAIL 报告
   ↓
pm 验收 → 合并 / 修 bug 循环
```

## 强约束（每个 rein 必读）

1. **必读项目根 `AGENTS.md`** —— 工作流 / commit 规范 / 阶段边界都在里面
2. **commit author 固定** `金亚峰 <jinyafeng@zhoupdata.com>`（每次用 `git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com'`，不改 git config）
3. **不要 `git push origin`** —— owner 自己推
4. **分块迭代**：每块独立 commit，每块停下报告 → 等 owner 点头再走下一块
5. **阶段边界**：看到空目录（带 `.gitkeep` 的 `core/` `service/` `router/` 等）不要填，那是后续阶段的事

## 协作交付模板

每个 rein 交付时附：

```
## <Phase X.Y> 收工

| 项 | 结果 |
| --- | --- |
| 角色 | pm / rd / qa |
| 范围 | N 个文件，+/-M 行 |
| 验证 | <test/lint/build/dev server 状态> |

**关键决策**：...
**已知包袱 / TODO**：...
**下一块预告**：...
```