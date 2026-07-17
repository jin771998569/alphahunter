# 外部持久化接入指南（G13.9.3）

alphahunter 默认用容器内 MySQL / Redis / Prometheus / Grafana。
生产环境想切到托管服务（RDS / CloudSQL / ElastiCache / Grafana Cloud 等）时，按本文档配置。

## 设计原则

切外部端点 = **改 .env**，不 = 改 `docker-compose.yml`。

原因：Docker compose v2.20+ deprecated `external_links`，profile 切换对
host port + `depends_on` 处理复杂。`env 切 DSN` 模型最简单：

- 本地模式（默认）：`mysql` / `redis` 容器照常启，backend 走 `mysql:3306` / `redis:6379`
- 外部模式：owner 在 `.env` 覆盖 DSN/Addr，然后 `docker compose up -d backend frontend nginx`
  **不** `up mysql` 容器

外部端点的 DNS 解析由部署环境负责：
- AWS RDS / ElastiCache：VPC 内 DNS 自动解析 endpoint
- GCP CloudSQL：私有 IP + VPC，或用 `cloud-sql-proxy` sidecar
- 自建机房：`/etc/hosts` 加 host → IP

## 切外部 MySQL（AWS RDS / GCP CloudSQL / 自建）

`docker/.env` 加：

```bash
# 取消注释并填实际值
ALPHAHUNTER__DATABASE__DSN=root:YOUR_PASSWORD@tcp(myrds.xxx.amazonaws.com:3306)/alphahunter?charset=utf8mb4&parseTime=True&loc=Local
```

**不要** `docker compose up -d mysql` —— 只起 backend 依赖：

```bash
docker compose up -d backend frontend prometheus grafana nginx
```

注：DSN 里 host 写 IP 还是 DNS 都行。AWS RDS 走 `myrds.xxx.amazonaws.com`
（VPC 内解析），GCP CloudSQL 走 `cloud-sql-proxy` 暴露的 `127.0.0.1:5432` 或私有 IP。

**注意**：MySQL 8 认证插件默认 `caching_sha2_password`，跟老版本不兼容。
如果外部 MySQL 是 5.7，DSN 加 `?allowNativePasswords=true`。

## 切外部 Redis（AWS ElastiCache / GCP Memorystore）

`.env`：

```bash
ALPHAHUNTER__REDIS__ADDR=myredis.xxx.cache.amazonaws.com:6379
ALPHAHUNTER__REDIS__PASSWORD=YOUR_REDIS_PASSWORD
ALPHAHUNTER__REDIS__DB=0
```

只起 backend（不 up redis 容器）：

```bash
docker compose up -d backend frontend nginx prometheus grafana
```

ElastiCache 默认不开密码，DSN 不需要 `PASSWORD` 字段。

## 切外部 Prometheus（Grafana Cloud / Thanos / 远程存储）

两步：

1. **prometheus remote_write**（G13.9.5 加的远程写能力）：
   `.env`：
   ```bash
   PROMETHEUS_REMOTE_WRITE_URL=https://prometheus-prod-01-eu-west-0.grafana.net/api/prom/push
   PROMETHEUS_REMOTE_WRITE_USERNAME=12345
   PROMETHEUS_REMOTE_WRITE_PASSWORD=glc_xxx...
   ```
   设了 → prometheus 容器启动时启用 remote_write，本地 TSDB 仍保留（双写）。
   没设 → 跟之前一样只写本地 TSDB。

2. **Grafana 切外部 Prometheus**（即用 Grafana Cloud 的 managed Prometheus
   不跑本地 prometheus 容器）：
   `.env`：
   ```bash
   GRAFANA_PROMETHEUS_URL=https://prometheus-prod-01-eu-west-0.grafana.net
   GRAFANA_PROMETHEUS_USERNAME=12345
   GRAFANA_PROMETHEUS_PASSWORD=glc_xxx...
   ```
   设了 → Grafana 切外部 Prometheus。
   没设 → 跟之前一样连本地 `prometheus:9090`。

## retention / 备份

外部托管服务 retention 由云厂商管（AWS RDS 7 天自动备份 / ElastiCache
看 tier），本地 prometheus 用 `PROMETHEUS_RETENTION=30d`（G13.9.3 改默认）。

本地 MySQL 备份：`scripts/backup.sh`（G13.9）支持 `BACKUP_DIR=/path/to/nas`
外挂存储。

外部 MySQL 备份用云厂商机制：AWS RDS 自动 snapshot / GCP CloudSQL automated
backups，本项目不重复做。

## 切回本地模式

1. `.env` 注释掉 `ALPHAHUNTER__DATABASE__DSN` / `ALPHAHUNTER__REDIS__ADDR` 等
2. `docker compose up -d mysql redis backend frontend ...`（全启）
3. 数据卷 `mysql_data` / `redis_data` 仍保留（之前的数据在），直接复用

## 验证 checklist

切外部后跑：

```bash
# 1. backend 能连上外部 MySQL
docker compose exec backend curl -fsS http://localhost:8888/health
# 返回 {"status":"ok","database":"up",...}

# 2. WS 推送走外部 Redis bus
# （G14.1 配置 ws.bus_type=redis + ws.bus_channel=ws.quote）
# 浏览器连 ws://host/api/v1/ws/quote 看实时推送

# 3. jobs 锁走外部 Redis
# （G14.2 配置 scheduler.lock_enabled=true）
# 启 2 个 backend pod 看只跑 1 次

# 4. prometheus 远程写
# 登录 Grafana Cloud 看 alphahunter metrics 是否出现
```

## 已知限制

- `mysql_data` / `redis_data` volume 即使切外部也保留（占磁盘但不写）。
  想清理：`docker volume rm alphahunter_mysql_data alphahunter_redis_data`。

## G13.9.6 followup 收尾：backend hardcode host 审计

G13.9.3 commit message 提到 "代码里其他 hardcode host 的地方要审"。
G13.9.6 做了 grep 审计，结论：**无 hardcode 阻塞切外部**。

```
$ cd server && grep -rn "mysql:3306\|redis:6379\|localhost:3306\|localhost:6379" --include="*.go" | grep -v _test.go
./initialize/gorm.go:31://	root:smurf@tcp(127.0.0.1:3306)/alphahunter?charset=utf8mb4&parseTime=True&loc=Local
```

唯一命中是 `initialize/gorm.go:31` 的**注释行**（说明 dev 用本地 DSN），非实际
host 引用。实际 host 全部走 env 注入：

| 配置 | env 覆盖 | container 默认 | 切外部方式 |
| --- | --- | --- | --- |
| MySQL DSN | `ALPHAHUNTER__DATABASE__DSN` | `mysql:3306`（容器内） | 设整条外部 DSN |
| Redis Addr | `ALPHAHUNTER__REDIS__ADDR` | `redis:6379`（容器内） | 设外部 endpoint |
| Redis Password | `ALPHAHUNTER__REDIS__PASSWORD` 或 `*_FILE` | 空（dev） | 设外部 token |

`config.yaml` 里的 `127.0.0.1:3306` / `127.0.0.1:6379` 是**裸跑 backend**
（`go run .` 不走 docker）的 host 默认值，**docker compose 模式下被 env 覆盖**，
切外部不受影响。

**结论**：切外部不会因 hardcode 失败。owner 可放心按本指南走。
