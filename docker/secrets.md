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

- 当前 `database_dsn` secret **未启用**（compose 留了注释）。dev 用 DSN env
  拼出，生产 owner 取消注释 ALPHAHUNTER__DATABASE__DSN_FILE 即可切到 secret
  模式（前提是 secret 文件含完整 DSN 字符串）
- secret 变更不会触发 service reload（Grafana / MySQL 不会重读）。改 secret
  后需要 `docker compose restart <service>`
- 容器化 secret 不在 swarm mode 下用 `external: true`（单机 compose 场景够用；
  切 k8s 时改 k8s Secret 资源，docker secrets 不适用）
