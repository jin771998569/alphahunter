#!/usr/bin/env bash
#
# scripts/scale.sh
# alphahunter backend 多副本 helper（G13.9.2）
#
# 用法：
#   ./scripts/scale.sh backend 2                # backend 启 2 副本
#   ./scripts/scale.sh backend 1                # backend 收回到 1 副本
#   ./scripts/scale.sh backend 3 --recreate     # 先 down 再 up，避免 stale container
#
# 限制：
# - 多副本时 host port 自动去掉（避免冲突），外部必须走 nginx:443
# - backend 多 pod 时 WS hub counter 是 per-pod 累加（pod 间不一致）
#   生产环境需要把 WS hub 抽到 Redis pub/sub（G14+ 计划）
# - prometheus scrape backend:8888 走 docker DNS round-robin，metrics 自动聚合
# - 跑这个脚本需要 backend service 注释掉 container_name（已在 G13.9.2 改）

set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$PROJECT_ROOT"

SERVICE="${1:-backend}"
REPLICAS="${2:-1}"
RECREATE=0

shift 2 2>/dev/null || true
while [[ $# -gt 0 ]]; do
    case "$1" in
        --recreate) RECREATE=1; shift;;
        -h|--help)
            sed -n '2,21p' "$0"; exit 0;;
        *) echo "unknown arg: $1"; exit 1;;
    esac
done

# 合法性检查
if ! [[ "$REPLICAS" =~ ^[0-9]+$ ]] || (( REPLICAS < 1 )); then
    echo "❌ replicas 必须是正整数，收到: $REPLICAS"
    exit 1
fi

# 确认 service 存在且没有 container_name
if docker compose config --services 2>/dev/null | grep -qx "$SERVICE"; then
    if docker compose config 2>/dev/null | grep -A 1 "^  $SERVICE:" | grep -q "container_name:"; then
        echo "❌ $SERVICE 还有 container_name，多副本会冲突"
        echo "   编辑 docker-compose.yml 注释掉 container_name 那一行"
        exit 1
    fi
else
    echo "❌ service $SERVICE 不存在"
    echo "   可选: $(docker compose config --services 2>/dev/null | tr '\n' ' ')"
    exit 1
fi

echo "→ scale $SERVICE → $REPLICAS 副本"

# 多副本时 host port 冲突处理
if (( REPLICAS > 1 )); then
    echo "  ⚠️  多副本模式：自动去掉 host port（避免冲突）"
    echo "     外部访问请走 nginx:443（G13.9 prod profile）"
    echo "     或 docker compose exec backend 进出容器内访问"
    # 临时 unset host port
    export BACKEND_PORT=""
fi

# 干掉现有容器
if [[ $RECREATE -eq 1 ]] || (( REPLICAS > 1 )); then
    echo "  down old containers ..."
    docker compose down "$SERVICE" 2>/dev/null || true
fi

# 起 N 副本
echo "  up --scale $SERVICE=$REPLICAS ..."
docker compose up -d --scale "$SERVICE=$REPLICAS" "$SERVICE"

echo ""
echo "✅ scale 完成。当前 $SERVICE 容器："
docker compose ps "$SERVICE"

echo ""
echo "验证 LB："
echo "  # 看 nginx 轮询到不同 pod（多副本时返回不同 instance）："
echo "  for i in {1..4}; do curl -s https://localhost/api/v1/health 2>/dev/null \\"
echo "    | python3 -c 'import sys,json; d=json.load(sys.stdin); print(d.get(\"version\", d.get(\"status\")))'; done"
