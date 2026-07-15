#!/usr/bin/env bash
#
# scripts/setup-secrets.sh
# G13.9.4：dev 模式 secret 文件初始化
#
# 用法：
#   ./scripts/setup-secrets.sh         # 拷贝 docker/secrets.example/* 到 docker/secrets/
#
# 背景：docker compose 启 services 时会 mount docker/secrets/*.txt 到 /run/secrets/*
# 容器内（mysql/redis/grafana/backend）。dev 模式没有这些文件，mysql 起不来。
# 这个脚本把 docker/secrets.example/ 的 dev 默认值拷过来（dev 密码，方便本地起）。
#
# 生产部署：owner 在 docker/secrets/ 放真实密码，**不要**用这个脚本。

set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SRC="$PROJECT_ROOT/docker/secrets.example"
DST="$PROJECT_ROOT/docker/secrets"

if [[ ! -d "$SRC" ]]; then
    echo "ERROR: $SRC not found (git checkout broken?)" >&2
    exit 1
fi

if [[ -d "$DST" ]] && [[ -n "$(ls -A "$DST" 2>/dev/null | grep -v '^\.gitkeep$')" ]]; then
    echo "docker/secrets/ already has files; skipping (refusing to overwrite)."
    echo "If you want to reset to dev defaults:"
    echo "  rm -rf $DST && $0"
    exit 0
fi

mkdir -p "$DST"
for f in "$SRC"/*; do
    name="$(basename "$f")"
    if [[ "$name" == ".gitkeep" ]]; then continue; fi
    cp -n "$f" "$DST/$name"
    chmod 600 "$DST/$name"
    echo "  copied: docker/secrets/$name"
done

echo ""
echo "Done. dev secrets ready in $DST"
echo "  - mysql_root_password.txt (dev: 'rootpass')"
echo "  - mysql_password.txt      (dev: 'alphahunter')"
echo "  - redis_password.txt      (dev: empty → no auth)"
echo "  - grafana_admin_password.txt (dev: 'admin')"
echo ""
echo "For production: replace contents in $DST with real secrets."
echo "NEVER commit docker/secrets/*.txt (gitignored)."
