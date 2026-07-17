# Docker secrets 接入指南（G13.9.4）

alphahunter 的 mysql / redis / grafana / backend 密码不再进 .env，改走
docker compose 的 `secrets:` 机制：每个 secret 是容器内 `/run/secrets/<name>`
文件，services 用 `*_FILE` env 模式读取。

## 目录结构

```
docker/
├── secrets/                   # gitignored（.gitignore: docker/secrets/*）
│   └── .gitkeep
├── secrets.example/           # committed，dev 默认值模板
│   ├── .gitkeep
│   ├── mysql_root_password.txt     # dev: 'rootpass'
│   ├── mysql_password.txt          # dev: 'alphahunter'
│   ├── redis_password.txt          # dev: empty → no auth
│   └── grafana_admin_password.txt  # dev: 'admin'
└── secrets.md                 # 本文件
```

## Dev 模式（默认）

1. 第一次 clone 后跑：
   ```bash
   ./scripts/setup-secrets.sh
   ```
   把 `docker/secrets.example/*` 拷到 `docker/secrets/`，权限 600。

2. 正常 `docker compose up` 即可，services 自动从 `/run/secrets/*` 读密码。

## 生产模式

1. 在生产环境用强密码替换 `docker/secrets/*` 内容：
   ```bash
   echo -n 'STRONG_PASSWORD' > docker/secrets/mysql_root_password.txt
   chmod 600 docker/secrets/mysql_root_password.txt
   ```

2. **不要** 把 `docker/secrets/*` 提交到 git。`.gitignore` 已经排除了。

3. CI/CD 流程：
   - 用 vault / sealed-secrets / sops 加密 secret 文件
   - 部署时解密到 `docker/secrets/`
   - 详细 sops 集成见下方"加密 secret 存储"

## 加密 secret 存储（sops / vault）

G13.9.4 只做了 docker secrets（未加密文件 mount）。生产推荐
[sops](https://github.com/getsops/sops) + age 加密 secret 文件：

```bash
# 1. 装 sops + age（age key 在 ~/.config/sops/age/keys.txt）
brew install sops age

# 2. 加密 secret（输出 .enc 文件，commit 进 git）
sops --encrypt --age $(cat ~/.config/sops/age/keys.txt | grep public | awk '{print $3}') \
  --in docker/secrets/mysql_root_password.txt \
  --out docker/secrets/mysql_root_password.txt.enc

# 3. 部署脚本解密
sops --decrypt docker/secrets/mysql_root_password.txt.enc > docker/secrets/mysql_root_password.txt
chmod 600 docker/secrets/mysql_root_password.txt
```

CI/CD：把 `~/.config/sops/age/keys.txt` 注入 deploy runner 即可。

## 加新 secret

例如要给 LLM API key 加 secret：

1. `docker/secrets.example/llm_api_key.txt` 占位文件（dev 值随便）
2. `docker-compose.yml`:
   ```yaml
   secrets:
     llm_api_key:
       file: ./docker/secrets/llm_api_key.txt

   services:
     backend:
       secrets:
         - llm_api_key
       environment:
         ALPHAHUNTER__LLM__OPENAI__API_KEY_FILE: /run/secrets/llm_api_key
   ```
3. backend Go 侧（已经 G13.9.4 改好）：`secrets.ResolveAll(nil)` 在 InitConfig
   开头把 `*_FILE` env 注入到对应 env var。不用改 Go 代码。

## 跟 G13.9.3 外部持久化的配合

- **外部托管服务**（AWS RDS / ElastiCache / Grafana Cloud）：secret 文件
  存 RDS master password / ElastiCache auth token / Grafana Cloud API key
- **本地容器**：如上，docker compose mount secret 文件

两个模式互不冲突，owner 部署时按需选。

## 验证

```bash
# 1. dev 模式：setup + up
./scripts/setup-secrets.sh
docker compose up -d mysql redis grafana backend
docker compose exec backend curl -fsS http://localhost:8888/health
# 返回 {"status":"ok",...,"database":"up"} → mysql password 正确

# 2. 检查 secret 是否真的 mount 进容器
docker compose exec mysql ls -la /run/secrets/
# 应该有 mysql_root_password / mysql_password 两个文件

# 3. 切换到外部 MySQL + secret
# 改 docker/secrets/mysql_root_password.txt 为 RDS master password
# 改 .env: ALPHAHUNTER__DATABASE__DSN=root:xxx@tcp(myrds...:3306)/...
# docker compose up -d backend frontend nginx（不 up mysql）
```

## 已知限制

- secret 变更不会触发 service reload（Grafana / MySQL 不会重读）。改 secret
  后需要 `docker compose restart <service>`
- 容器化 secret 不在 swarm mode 下用 `external: true`（单机 compose 场景够用；
  切 k8s 时改 k8s Secret 资源，docker secrets 不适用）

## G13.9.6 followup 收尾：database_dsn secret 启用方式

G13.9.4 留了 `ALPHAHUNTER__DATABASE__DSN_FILE` 注释行（dev 默认走 env 拼 DSN）。
**未默认启用**是有意为之 — DSN secret 模式的安全收益主要在"切外部"场景，dev
保持 env 模式启动更简单。owner 切外部 RDS 时可按下面 2 步启用 DSN secret：

### Step 1：写 `docker/secrets/database_dsn.txt`（dev 不需要，prod 才加）

```bash
# dev 不需要这步（用 env 拼本地 DSN 即可）
# 切外部时写完整 DSN 字符串（注意末尾不换行）：
printf 'root:YOUR_RDS_PASSWORD@tcp(myrds.xxx.amazonaws.com:3306)/alphahunter?charset=utf8mb4&parseTime=True&loc=Local' \
  > docker/secrets/database_dsn.txt
chmod 600 docker/secrets/database_dsn.txt
```

### Step 2：compose 切换 DSN 来源

`docker-compose.yml` 里 backend service 的 environment 段，把 DSN env 行注释，
启用 DSN_FILE：

```yaml
      # G13.9.4：DSN 走 docker secret（切外部时启用）
      ALPHAHUNTER__DATABASE__DSN_FILE: /run/secrets/database_dsn
      # 注释掉 env 拼 DSN 那行
      # ALPHAHUNTER__DATABASE__DSN: ${ALPHAHUNTER__DATABASE__DSN:-root:${MYSQL_ROOT_PASSWORD:-rootpass}@tcp(mysql:3306)/...}

      # 别忘了在 services.backend.secrets 段加：
      #   secrets:
      #     - database_dsn
```

backend 启动时 `secrets.ResolveAll()`（G13.9.4 加的）会把 `DATABASE_DSN_FILE`
的内容读进 `ALPHAHUNTER__DATABASE__DSN`，下游代码无感知。

### 跟 env 模式的对比

| 维度 | env 拼 DSN（dev 默认） | DSN secret（prod 推荐） |
| --- | --- | --- |
| 配置位置 | `.env` 变量 | `docker/secrets/database_dsn.txt` 文件 |
| 切外部 | 改 `.env` 一行 | 改 secret 文件 + compose 切 FILE 模式 |
| 进 git 风险 | `.env` gitignored | `docker/secrets/*` gitignored |
| CI/CD | vault 解密 → `.env` | sops 加密 secret → deploy runner 解密 |
| 适用 | dev / 单机 | 生产 / 多环境 |

**何时启用 DSN_FILE**：
- ✅ 切外部 RDS / CloudSQL（DSN 含敏感密码）
- ❌ dev / 本地 DSN 拼 mysql:3306（env 模式更直接）

**为何不默认启用**：
DSN secret 模式相对 env 模式没有 dev 收益（dev 用本地 DSN，敏感度低），
但增加一层配置（要写 secret 文件 + 改 compose 切换）。所以 dev 默认 env，
切外部时 owner 主动切到 secret 模式。
