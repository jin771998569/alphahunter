#!/usr/bin/env bash
#
# scripts/backup.sh
# alphahunter 全量备份：MySQL dump + .env + 持久化 volume 元数据
#
# 用法：
#   ./scripts/backup.sh                    # 备份到默认路径（./backups/）
#   BACKUP_DIR=/path/to/nas ./scripts/backup.sh
#   ./scripts/backup.sh --keep 14          # 只保留最近 14 份
#
# 产物（按时间戳目录）：
#   backups/2026-07-13_150000/
#   ├── mysql_alphahunter.sql.gz           # 全库 SQL dump（gzip）
#   ├── .env                               # 当下生效的环境配置（脱敏后建议另存）
#   ├── docker-compose.snapshot.yml        # compose 配置快照
#   ├── prometheus_data.tar.gz             # 监控 TSDB（可选，量大）
#   └── MANIFEST.txt                       # 备份清单 + 各文件 size
#
# 前置条件：
#   - docker compose 已起 mysql（容器名 alphahunter-mysql）
#   - .env 在项目根
#
# Cron 建议（每天 03:00 跑）：
#   0 3 * * * cd /home/smurf/code/alphahunter && ./scripts/backup.sh --keep 30

set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BACKUP_DIR="${BACKUP_DIR:-$PROJECT_ROOT/backups}"
KEEP=7          # 默认保留最近 7 份
MYSQL_CONTAINER="alphahunter-mysql"
MYSQL_USER="${MYSQL_USER:-root}"
MYSQL_PASSWORD="${MYSQL_ROOT_PASSWORD:-rootpass}"
MYSQL_DATABASE="${MYSQL_DATABASE:-alphahunter}"
INCLUDE_PROMETHEUS=0   # 默认不打包 prometheus TSDB（量大 + 可重建）

while [[ $# -gt 0 ]]; do
    case "$1" in
        --keep) KEEP="$2"; shift 2;;
        --with-prom) INCLUDE_PROMETHEUS=1; shift;;
        -h|--help)
            sed -n '2,30p' "$0"; exit 0;;
        *) echo "unknown arg: $1"; exit 1;;
    esac
done

mkdir -p "$BACKUP_DIR"
TS="$(date +%Y-%m-%d_%H%M%S)"
SNAP="$BACKUP_DIR/$TS"
mkdir -p "$SNAP"

echo "→ backup snapshot: $SNAP"

# --- 1) MySQL dump ---
echo "  [1/4] MySQL dump ..."
if ! docker ps --format '{{.Names}}' | grep -q "^$MYSQL_CONTAINER\$"; then
    echo "  ⚠️  $MYSQL_CONTAINER 没在跑，跳过 MySQL dump"
else
    docker exec "$MYSQL_CONTAINER" \
        mysqldump -u"$MYSQL_USER" -p"$MYSQL_PASSWORD" \
        --single-transaction --routines --triggers \
        --default-character-set=utf8mb4 \
        "$MYSQL_DATABASE" \
        | gzip -9 > "$SNAP/mysql_$MYSQL_DATABASE.sql.gz"
    echo "    ✓ $(du -h "$SNAP/mysql_$MYSQL_DATABASE.sql.gz" | cut -f1)"
fi

# --- 2) .env ---
echo "  [2/4] .env ..."
if [[ -f "$PROJECT_ROOT/.env" ]]; then
    cp "$PROJECT_ROOT/.env" "$SNAP/.env"
    # 提示：.env 包含密码，备份后请单独存到加密位置
    echo "    ⚠️  .env 含密码，建议单独加密存储"
else
    echo "    (no .env，跳过)"
fi

# --- 3) compose 快照 ---
echo "  [3/4] docker-compose snapshot ..."
cd "$PROJECT_ROOT"
docker compose config > "$SNAP/docker-compose.snapshot.yml" 2>/dev/null || \
    cp docker-compose.yml "$SNAP/docker-compose.snapshot.yml"
echo "    ✓ $(wc -l < "$SNAP/docker-compose.snapshot.yml") 行"

# --- 4) 可选：Prometheus TSDB ---
echo "  [4/4] prometheus TSDB ..."
if [[ $INCLUDE_PROMETHEUS -eq 1 ]] && docker volume ls --format '{{.Name}}' | grep -q "alphahunter_prometheus_data"; then
    docker run --rm \
        -v alphahunter_prometheus_data:/src:ro \
        -v "$SNAP":/dst \
        alpine:3.19 \
        tar czf /dst/prometheus_data.tar.gz -C /src .
    echo "    ✓ $(du -h "$SNAP/prometheus_data.tar.gz" | cut -f1)"
else
    echo "    (跳过，加 --with-prom 启用)"
fi

# --- MANIFEST ---
{
    echo "alphahunter backup @ $TS"
    echo "host:        $(hostname)"
    echo "project:     $PROJECT_ROOT"
    echo "mysql:       $MYSQL_CONTAINER (db=$MYSQL_DATABASE user=$MYSQL_USER)"
    echo
    echo "files:"
    ls -lh "$SNAP" | tail -n +2
} > "$SNAP/MANIFEST.txt"
cat "$SNAP/MANIFEST.txt"

# --- 清理旧备份 ---
echo ""
echo "→ cleanup: 保留最近 $KEEP 份"
# 列出 BACKUP_DIR 下所有时间戳目录，按时间倒序
mapfile -t SNAPSHOTS < <(find "$BACKUP_DIR" -mindepth 1 -maxdepth 1 -type d | sort -r)
if (( ${#SNAPSHOTS[@]} > KEEP )); then
    for old in "${SNAPSHOTS[@]:KEEP}"; do
        echo "  rm $old"
        rm -rf "$old"
    done
fi

echo ""
echo "✅ 备份完成：$SNAP"
echo "   大小总计：$(du -sh "$SNAP" | cut -f1)"
