# alphahunter Go server

> Gin + GORM + Viper + Zap，参考 gin-vue-admin 目录结构搭建。
> 当前阶段：G0.1 scaffold，仅 main.go 占位。

## 启动

```bash
cd server
go mod tidy
make run
```

预期输出：

```
alphahunter server (Go) — bootstrap placeholder
```

## 目录结构（参考 gin-vue-admin）

```
server/
├── api/          # HTTP handler 层（按版本 v1 分组）
├── config/       # 与 config.yaml 字段对齐的结构体
├── core/         # 业务核心逻辑（service 编排 + DB/source 调用）
├── docs/         # swagger 生成产物（Phase G+）
├── global/       # 全局变量（DB / Redis / Config / Logger）
├── initialize/   # 启动顺序：config → log → db → redis → router
├── jobs/         # 定时任务（Phase G+）
├── middleware/   # Gin 中间件
├── model/        # 数据模型（gorm + request/response DTO）
├── plugin/       # 可插拔能力
├── resource/     # 静态资源
├── router/       # 路由注册
├── service/      # 业务服务层
├── source/       # 外部数据源（akshare / tushare）
└── utils/        # 工具函数
```

## 后续 chunks

- G0.2 — Viper + GORM + Redis + Zap 接入
- G0.3 — `/health` 端点 + 最小 router + CORS
- G1+ — 模型迁移 / 数据源 / 调度器 / 业务 API（参考 Phase 0-10 Python 实现的功能）