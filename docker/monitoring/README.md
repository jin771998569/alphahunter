# alphahunter 监控栈

Prometheus + Alertmanager + Grafana，配合 G13.6.1–7.0 在 server/core/metrics/ 暴露的所有指标。

G13.8 之后监控栈**合并进根 `docker-compose.yml`**——不再有独立的 `docker/monitoring/docker-compose.yml`。所有服务在同一个 `alpha-net` 网络里，prometheus 通过 docker DNS 直接连 `backend:8888/metrics`，不再需要 `host.docker.internal` 绕路。

## 启动

```bash
# 启动全部（dev 模式 + monitoring）
docker compose up -d

# 只跑 monitoring（backend 跑在 host：cd server && go run .）
docker compose up -d mysql redis prometheus alertmanager grafana

# prod profile（multi-stage build + nginx 反代）
docker compose --profile prod up -d
```

## 端口速查

| 服务 | URL | 默认凭据 |
| --- | --- | --- |
| Prometheus | http://localhost:9090 | 无（匿名可读） |
| Alertmanager | http://localhost:9093 | 无 |
| Grafana | http://localhost:3000 | admin / admin（首次登录强制改） |
| Backend `/health` | http://localhost:8888/health | — |
| Backend `/metrics` | http://localhost:8888/metrics | — |

## 关闭

```bash
docker compose down
# 销毁数据卷（重置）：
docker compose down -v
```

## 验证 Prometheus 在抓

http://localhost:9090/targets —— 应该看到 `alphahunter-go (backend:8888)` 状态 `UP`。

如果显示 `DOWN`：
1. 确认 backend container 起来了：`docker compose ps backend`
2. 看 backend 日志：`docker compose logs backend | tail -50`
3. 容器网络测试：`docker compose exec prometheus wget -q -O- http://backend:8888/metrics | head -5`

## 验证 Grafana dashboard

http://localhost:3000/dashboards —— 左侧 "Alphahunter" 文件夹下应该有 "Alphahunter Overview"。

如果看不到：
1. 检查 provisioning 文件：`ls docker/monitoring/grafana/provisioning/`
2. 检查 dashboard JSON：`ls docker/monitoring/grafana/dashboards/`
3. 看 Grafana 容器日志：`docker compose logs grafana | grep -i provision`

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

docker compose up -d alertmanager
```

### 告警路由

| severity | receiver | 频率 |
| --- | --- | --- |
| `critical` | webhook + email 双发 | 10s 聚合，2m 间隔，1h 重复 |
| `warning` | webhook 单发 | 30s 聚合，5m 间隔，4h 重复 |

**聚合维度**：`alertname + service`。

**抑制规则**：服务整体宕机（`ServiceDown`）时，子组件告警自动被抑制——避免宕机时收 20 条关联告警。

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
# 临时往 backend 发 50 次错误请求
for i in {1..50}; do curl -s http://localhost:8888/this-route-does-not-exist; done
# 等 2m，HTTP5xxRateHigh 应该 fire → Alertmanager 收到 → webhook 收到
```

http://localhost:9093 —— Alertmanager UI 看 active alerts / silenced / inhibit 状态。

### 改告警规则

直接编辑 `rules/*.yml`，重载 Prometheus：

```bash
docker compose kill -s SIGHUP prometheus
```

**调阈值是高频操作**——新服务 / 新 job 经常需要按基线调，按 service label 区分就行。

## 端口冲突

```bash
PROMETHEUS_PORT=9191 ALERTMANAGER_PORT=9193 GRAFANA_PORT=3300 \
  docker compose up -d prometheus alertmanager grafana
```

## dashboard 面板

13 个 panel，分 5 行：

| 行 | panel | 来源 G 块 |
| --- | --- | --- |
| 0（stat） | In-flight HTTP / 5xx / p95 / DB pool 利用率 | G13.6.1 + G13.6.2 |
| 1（timeseries） | HTTP rate by status / HTTP latency percentiles | G13.6.1 |
| 2（timeseries） | DB pool / Redis pool / WS connections | G13.6.2 + G13.6.4a |
| 3（timeseries） | Cron job success/fail rate / Consecutive failures | G13.6.3 |
| 4（timeseries） | LLM latency by provider / Forecast throughput | G13.6.4b + G13.6.4c |

dashboard JSON 在 `grafana/dashboards/alphahunter-overview.json`，Grafana provisioning 30s 重读一次。改完直接保存文件即可，**不要在 Grafana UI 里改后导出**（会带 `id` 噪声，不方便 diff）。
