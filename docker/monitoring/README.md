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
| Alertmanager | http://localhost:9093 | 无 |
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

如果 9090 / 9093 / 3000 已被占用，export 环境变量再启动：

```bash
PROMETHEUS_PORT=9191 ALERTMANAGER_PORT=9193 GRAFANA_PORT=3300 \
  docker compose -f docker/monitoring/docker-compose.yml up -d
```

prometheus.yml 里的 `host.docker.internal:8888` 是写死的——如果 Go server 不在 8888，要么改 server 端口，要么改 prometheus.yml 后重启 prometheus。

## 告警（G13.7）

监控栈自带 Alertmanager + 16 条告警规则，文件：

```
docker/monitoring/
├── alertmanager.yml          # 路由 + 抑制 + receiver
├── rules/
│   ├── http.yml              # HTTP / Gin 流量（4 条）
│   ├── database.yml          # DB pool / Redis pool（3 条）
│   ├── jobs.yml              # Cron job 状态（4 条）
│   └── feature.yml           # WS / LLM / Forecast（5 条）
```

### 启用 webhook 通知

`alertmanager.yml` 里的 receiver 全部 env-driven。**不设环境变量** → receiver 仍存在但不会 send；想真正发出去：

```bash
# 通用 webhook（兼容 Slack incoming / 自建 server）
export ALERT_WEBHOOK_URL='https://hooks.example.com/alphahunter'

# 企微机器人（直接用 webhook URL 即可，alertmanager 发 JSON）
export ALERT_WEBHOOK_URL='https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=YOUR_KEY'

# 飞书机器人（同样直接用 webhook URL）
export ALERT_WEBHOOK_URL='https://open.feishu.cn/open-apis/bot/v2/hook/YOUR_TOKEN'

# critical 还想 email
export ALERT_EMAIL_TO='you@example.com'
# email 需要配 SMTP（修改 alertmanager.yml 的 smtp_smarthost + smtp_from）

docker compose -f docker/monitoring/docker-compose.yml up -d
```

### 告警路由

| severity | receiver | 频率 |
| --- | --- | --- |
| `critical` | webhook + email 双发 | 10s 聚合，2m 间隔，1h 重复 |
| `warning` | webhook 单发 | 30s 聚合，5m 间隔，4h 重复 |

**聚合维度**：`alertname + service`（同一种告警的多个实例合并成一条通知，不刷屏）。

**抑制规则**：服务整体宕机（`ServiceDown`）时，子组件告警（5xx / job stale / LLM failure 等）自动被抑制——避免宕机时收 20 条关联告警。

### 告警规则一览

| 告警 | severity | 来源 G 块 | 触发条件 |
| --- | --- | --- | --- |
| `HTTP5xxRateHigh` | critical | G13.6.1 | 5xx ratio > 5% 持续 2m |
| `HTTPTrafficDropped` | warning | G13.6.1 | 流量 < 昨天同时段 20% 持续 10m |
| `HTTPP95High` | warning | G13.6.1 | p95 > 1.5s 持续 5m |
| `HTTPInFlightBacklog` | critical | G13.6.1 | in-flight > 200 持续 3m |
| `DBPoolSaturation` | critical | G13.6.2 | in_use / max > 90% 持续 5m |
| `DBPoolWaitSlow` | critical | G13.6.2 | 业务等连接平均 > 100ms 持续 3m |
| `RedisPoolTimeoutsElevated` | warning | G13.6.2 | timeouts rate > 0.1/s 持续 5m |
| `JobConsecutiveFailures` | critical | G13.6.3 | 连续失败 ≥ 3 次 |
| `JobTransientFailure` | warning | G13.6.3 | 上一轮失败（连续 = 1） |
| `JobStale` | critical | G13.6.3 | 距上次跑 > 2h 持续 5m |
| `SchedulerStalled` | critical | G13.6.3 | 所有 job 10m 内无新 execution |
| `WSDropsElevated` | warning | G13.6.4a | drop / open > 30% 持续 3m |
| `LLMFailureRateHigh` | critical | G13.6.4b | failed / total > 20% 持续 5m |
| `LLMLatencyHigh` | critical | G13.6.4b | p95 > 30s 持续 5m |
| `ForecastBatchStalled` | warning | G13.6.4c | batches 在跑但 processed = 0 持续 10m |
| `ForecastErrorRateHigh` | warning | G13.6.4c | error / total > 10% 持续 10m |

### 验证告警在跑

http://localhost:9090/alerts —— 16 条规则应该全部 `INACTIVE`（没触发）但出现在列表里。

想故意触发看通知：
```bash
# 临时往 Go server 发 50 次错误请求
for i in {1..50}; do curl -s http://localhost:8888/this-route-does-not-exist; done
# 等 2m，HTTP5xxRateHigh 应该 fire → Alertmanager 收到 → webhook 收到
```

http://localhost:9093 —— Alertmanager UI 看 active alerts / silenced / inhibit 状态。

### 改告警规则

直接编辑 `rules/*.yml`，Prometheus 通过 `docker compose kill -s SIGHUP prometheus` 重载（compose 启动时已带 `--web.enable-lifecycle`）。

**调阈值是高频操作**——新服务 / 新 job 经常需要按基线调，按 service label 区分就行。

