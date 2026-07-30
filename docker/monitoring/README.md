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

## 告警（G13.7 + G13.9.5 + G22.5.b 补全）

监控栈自带 Alertmanager + **24 条告警规则**（G22.5.b 加 4 条 source 健康告警）：

```
docker/monitoring/
├── alertmanager.yml          # 路由 + 抑制 + receiver
├── rules/
│   ├── http.yml              # HTTP / Gin 流量（4 条）
│   ├── database.yml          # DB pool / Redis pool（3 条）
│   ├── jobs.yml              # Cron job 状态（4 条）
│   ├── feature.yml           # WS / LLM / Forecast（5 条）
│   ├── service.yml           # G13.9.5 新增：service up + scrape + remote_write（4 条）
│   └── source.yml            # G22.5.b 新增：source 公开端点 + per-fill liveness（4 条）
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
| `ServiceDown` | critical | G13.9.5 | backend /health 1m 不可达 |
| `PrometheusScrapeFailing` | warning | G13.9.5 | prometheus 抓 backend /metrics 失败 2m |
| `PrometheusDown` | critical | G13.9.5 | prometheus 自监控 job 缺失 2m |
| `RemoteWriteBacklog` | warning | G13.9.5 | remote_write high_water_mark > 1M 持续 10m（仅启用 remote_write 时） |
| `SourceFetchErrorRateHigh` | warning | G22.5.b | 单一 source 错误率 > 50% 持续 5m |
| `SourceFallbackExhausted` | critical | G22.5.b | primary + 所有 fallback 都失败（error_exhausted 持续 1m） |
| `PerFillStalled` | warning | G22.5.b | per-fill 5min 无新 bar（market hours 数据 liveness） |
| `PerFillAllCallsFailing` | warning | G22.5.b | per-fill 1min 内 0 成功 call（poller 还在跑但全失败） |
| `HTTP429RateHigh` | warning | G22.6 | per-IP rate limit 启用后 429 比率 > 10% 持续 5m（客户端打超 rate 或误配置） |

### 验证告警在跑

http://localhost:9090/alerts —— 25 条规则应该全部 `INACTIVE`（没触发）但出现在列表里。

想故意触发看通知：
```bash
# 临时往 backend 发 50 次错误请求
for i in {1..50}; do curl -s http://localhost:8888/this-route-does-not-exist; done
# 等 2m，HTTP5xxRateHigh 应该 fire → Alertmanager 收到 → webhook 收到
```

http://localhost:9093 —— Alertmanager UI 看 active alerts / silenced / inhibit 状态。

## 远程写（remote_write，G13.9.5）

G13.9.5 加了 `remote_write` 段（**默认注释关闭**）支持把数据发到
Grafana Cloud / Mimir / Thanos / Cortex 等长期存储。

**启用方法**（两种，按需选）：

### 方法 A：直接编辑 `prometheus.yml`

1. 打开 `docker/monitoring/prometheus.yml`，找到 `remote_write:` 段
2. 取消注释 + 填 url / basic_auth
3. `docker compose restart prometheus`

### 方法 B：用 envsubst 模板化（CI/CD 多环境部署）

1. `cp docker/monitoring/prometheus.yml docker/monitoring/prometheus.template.yml`
2. 用 `envsubst` 在容器启动时替换 `${PROMETHEUS_REMOTE_WRITE_URL}` 等
3. 在 docker-compose.yml 把 prometheus entrypoint 改成：
   ```yaml
   command:
     - /bin/sh
     - -c
     - |
       envsubst < /etc/prometheus/prometheus.template.yml > /etc/prometheus/prometheus.yml
       exec /bin/prometheus --config.file=/etc/prometheus/prometheus.yml ...
   ```
4. `.env` 维护 `PROMETHEUS_REMOTE_WRITE_URL` 等变量

**注意**：本地 TSDB **仍保留**（Grafana / Alertmanager / 短期查询都用本地）。
remote_write 是双写 + 长期归档。

`PROMETHEUS_RETENTION` 控制本地 TSDB 保留时长（默认 30d，超过自动删除）。
remote_write 端用云厂商的 retention（通常 13+ 月）。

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

16 个 panel，分 6 行：

| 行 | panel | 来源 G 块 |
| --- | --- | --- |
| 0（stat） | In-flight HTTP / 5xx / p95 / DB pool 利用率 | G13.6.1 + G13.6.2 |
| 1（timeseries） | HTTP rate by status / HTTP latency percentiles | G13.6.1 |
| 2（timeseries） | DB pool / Redis pool / WS connections | G13.6.2 + G13.6.4a |
| 3（timeseries） | Cron job success/fail rate / Consecutive failures | G13.6.3 |
| 4（timeseries） | LLM latency by provider / Forecast throughput | G13.6.4b + G13.6.4c |
| 5（timeseries） | Source fetch rate / Source errors by kind / Per-fill liveness | G22.5.b |

dashboard JSON 在 `grafana/dashboards/alphahunter-overview.json`，Grafana provisioning 30s 重读一次。改完直接保存文件即可，**不要在 Grafana UI 里改后导出**（会带 `id` 噪声，不方便 diff）。

### G22.5.b 源监控 panel 说明

新增 3 个 panel 跟 source / per-fill 相关，加在 dashboard 底部（y=36 行）：

- **Source fetch rate (ok vs error)** — `sum by (source) (rate(source_fetch_total{status=...}[1m]))`
  双线对比（绿色 ok / 红色 error）。一眼看出哪个 source 在异常。
  panel 公式注释：error 状态 = `error_transient / error_permanent / error_not_implemented / error_exhausted` 任何一种
- **Source errors by kind + fallback usage** — `sum by (kind) (rate(source_errors_total[5m]))`
  把 errors 按 kind 拆分（transient / permanent / not_implemented / exhausted）；
  fallback used 单独一条线：primary 挂了 fallback 顶上的频率
- **Per-fill liveness (last bar time + emit rate)** — `perfill_last_bar_timestamp_seconds` 折线 + `perfill_bars_total{outcome="emitted"}` 每分钟 bar 数
  折线平了 = poller 卡死 / eastmoney 端点被封；emit rate = 0 = 数据断档

典型查询（Prometheus UI 拷走可用）：

```promql
# 单一 source 总成功率（5m 窗口）
sum by (source) (rate(source_fetch_total{status="ok"}[5m]))
/
sum by (source) (rate(source_fetch_total[5m]))

# per-fill 折线图（最直观）
perfill_last_bar_timestamp_seconds

# 公开端点慢请求（p95）
histogram_quantile(0.95, sum by (le, method) (rate(source_fetch_duration_seconds_bucket[5m])))
```

## G13.9.2 多副本 backend

`scripts/scale.sh` 提供 backend 多副本启动：

```bash
./scripts/scale.sh backend 2    # 起 2 副本
./scripts/scale.sh backend 1    # 收回 1 副本
```

### 多副本下的行为

| 组件 | 多副本表现 | 风险 |
| --- | --- | --- |
| nginx upstream `backend:8888` | docker DNS round-robin 自动 LB | 公平但**不保证均匀**（DNS caching 可能让某 pod 流量偏多） |
| prometheus scrape | 每次 scrape 随机到 1 个 pod | metric 自动聚合；DSN 一致所以 `db_name` label 一致 |
| DB pool (go_sql_*) | per-pod 累加正确（所有 pod 共享 DSN） | 无 |
| WS hub 内存 conn list | **per-pod 独立** | pod A 收 connect，pod B 收 close → counter 分散 |
| WS 实时消息 | **per-pod 独立 fanout** | 客户端 A 连 pod_1，pod_2 收到 tick 后 **不会** fanout 给 A |
| 告警规则 | `sum by (job, status) (rate(...))` 形式正确 | counter OK；gauge 类要小心 |

### 已知限制 / TODO

- **WS 实时 quote 推送不能跨 pod**：客户端只连一个 pod，**其他 pod 收到的 tick 推不到这个客户端**。G14+ 计划把 WS hub 抽到 Redis pub/sub，让所有 pod 共享 channel
- **多副本时 host port 冲突**：scale.sh 自动 unset `BACKEND_PORT`，外部必须走 nginx:443
- **prometheus 不感知 pod 数量**：所有 pod 的 `service="alphahunter"` label 一致，要看具体 pod 数得查 `docker compose ps` 或加额外 label（默认不开，按需）
- **scheduled jobs 在多 pod 会跑多次**：默认 backend 多个 pod 都会启 scheduler → 同 job 并发跑。G14+ 给 jobs 加分布式锁（Redis SETNX），或者用 `deploy.replicas=1` 的 sidecar 模式
- **不引入 k8s / swarm mode**：`deploy.replicas` 在普通 `docker compose up` 模式被忽略；多副本必须用 `--scale` 命令

### 验证多副本

```bash
# 起 2 副本
./scripts/scale.sh backend 2

# 看实际 pod 数
docker compose ps backend

# curl 多次看是否落到不同 pod（多副本时响应时间分布更散）
for i in {1..10}; do
  curl -s -o /dev/null -w "%{time_total}\n" https://localhost/api/v1/health
done

# 看 prometheus scrape target（应该 backend:8888 解析到不同 IP）
docker compose exec prometheus wget -q -O- http://localhost:9090/api/v1/targets | \
  python3 -c "import sys,json; d=json.load(sys.stdin); print([t['lastScrape'] for t in d['data']['activeTargets'] if t['labels']['job']=='alphahunter-go'])"
```

降回单副本：

```bash
./scripts/scale.sh backend 1
```
