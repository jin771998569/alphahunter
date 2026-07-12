# alphahunter 监控栈

Prometheus + Grafana，配合 G13.6.1–6.4 在 server/core/metrics/ 暴露的所有指标。

## 启动

```bash
# 1) 启动 Go server（host 上跑，监听 8888）
cd server
go run .

# 2) 启动监控栈（独立 compose 文件，不动项目根的 docker-compose.yml）
docker compose -f docker/monitoring/docker-compose.yml up -d
```

## 端口速查

| 服务 | URL | 默认凭据 |
| --- | --- | --- |
| Prometheus | http://localhost:9090 | 无（匿名可读） |
| Grafana | http://localhost:3000 | admin / admin（首次登录强制改） |
| Go server `/metrics` | http://localhost:8888/metrics | — |

## 关闭

```bash
docker compose -f docker/monitoring/docker-compose.yml down
# 销毁数据卷（重置）：
docker compose -f docker/monitoring/docker-compose.yml down -v
```

## 验证 Prometheus 在抓

http://localhost:9090/targets —— 应该看到 `alphahunter-go (host.docker.internal:8888)` 状态 `UP`。

如果显示 `DOWN`：
1. 确认 Go server 启动了：`curl -s localhost:8888/metrics | head -5` 应该有 `go_goroutines` 之类输出
2. 确认 Go server 监听了 0.0.0.0:8888（不是 127.0.0.1:8888，否则 host.docker.internal 访问不到）
3. macOS / Windows Docker Desktop 默认 `host.docker.internal` 解析正常；Linux 需额外 `extra_hosts` 已加上

## 验证 Grafana dashboard

http://localhost:3000/dashboards —— 左侧 "Alphahunter" 文件夹下应该有 "Alphahunter Overview"。

如果看不到：
1. 检查 provisioning：`ls docker/monitoring/grafana/provisioning/dashboards/` 应该有 `dashboards.yml`
2. 检查 dashboard JSON：`ls docker/monitoring/grafana/dashboards/` 应该有 `alphahunter-overview.json`
3. 看 Grafana 容器日志：`docker logs alphahunter-grafana | grep -i provision`

## dashboard 面板

13 个 panel，分 4 行：

| 行 | panel | 来源 G 块 |
| --- | --- | --- |
| 0（stat 行） | In-flight HTTP / 5xx 错误率 / HTTP p95 / DB pool 利用率 | G13.6.1 + G13.6.2 |
| 1（timeseries） | HTTP request rate by status / HTTP latency percentiles | G13.6.1 |
| 2（timeseries） | DB pool (alphahunter) / Redis pool / WebSocket connections (delta) | G13.6.2 + G13.6.4a |
| 3（timeseries） | Cron job success/fail rate / Consecutive failures | G13.6.3 |
| 4（timeseries） | LLM call latency by provider / Forecast batch throughput | G13.6.4b + G13.6.4c |

## 自定义

dashboard JSON 在 `grafana/dashboards/alphahunter-overview.json`，Grafana provisioning 30s 重读一次（见 `provisioning/dashboards/dashboards.yml` 的 `updateIntervalSeconds`），改完直接保存文件即可。

PromQL 想要新加 panel 时直接编辑 JSON，不要在 Grafana UI 里改后导出（会带 `id` 噪声，不方便 diff）。

## 与项目根 docker-compose.yml 的关系

项目根的 `docker-compose.yml` 目前是 **Python 时代** 的（路径 `backend/src`、`alembic`、端口 8000），G13 系列的 Go server 没有 docker 化。Go 时代 docker 编排重写是另一个 G phase 的事，不在 G13.6 范围。

为了避免越界动根 `docker-compose.yml`，监控栈走**独立 compose 文件** `docker/monitoring/docker-compose.yml`：
- 启动方式不同（`-f docker/monitoring/docker-compose.yml`）
- 网络隔离（自己的 bridge），不污染项目根 compose
- 未来根 compose 改 Go 时代时，监控这块可以无缝合并（同样的 prometheus.yml / dashboards/）

## 端口冲突

如果 9090 / 3000 已被占用，export 环境变量再启动：

```bash
PROMETHEUS_PORT=9191 GRAFANA_PORT=3300 docker compose -f docker/monitoring/docker-compose.yml up -d
```

prometheus.yml 里的 `host.docker.internal:8888` 是写死的——如果 Go server 不在 8888，要么改 server 端口，要么改 prometheus.yml 后重启 prometheus。
