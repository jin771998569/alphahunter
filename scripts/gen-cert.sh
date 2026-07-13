#!/usr/bin/env bash
#
# scripts/gen-cert.sh
# 生成 nginx 自签证书（dev / 个人机器用）
#
# 用法：
#   ./scripts/gen-cert.sh                       # 默认 365 天、CN=localhost
#   ./scripts/gen-cert.sh --days 730            # 2 年
#   ./scripts/gen-cert.sh --cn alphahunter.local --days 3650
#   ./scripts/gen-cert.sh --san "DNS:localhost,DNS:alphahunter,IP:127.0.0.1"
#
# 产物：
#   docker/nginx/certs/cert.pem      # 公钥
#   docker/nginx/certs/key.pem       # 私钥
#
# 注意：
# - 这是自签证书，浏览器会弹"不安全"——dev 够用；生产请走 let's encrypt / 内部 CA
# - 私钥不进 git（cert.pem / key.pem 都在 .gitignore 里）
# - nginx 配置默认读这两个文件

set -euo pipefail

DAYS=365
CN="localhost"
ORG="Alphahunter Local"
# SAN 注意：OpenSSL 3.x 不接受 IP CIDR（10.0.0.0/8），必须单个 IP
SAN="DNS:localhost,DNS:alphahunter,IP:127.0.0.1"

while [[ $# -gt 0 ]]; do
    case "$1" in
        --days) DAYS="$2"; shift 2;;
        --cn)   CN="$2"; shift 2;;
        --org)  ORG="$2"; shift 2;;
        --san)  SAN="$2"; shift 2;;
        -h|--help)
            sed -n '2,18p' "$0"; exit 0;;
        *) echo "unknown arg: $1"; exit 1;;
    esac
done

CERT_DIR="$(cd "$(dirname "$0")/.." && pwd)/docker/nginx/certs"
mkdir -p "$CERT_DIR"
CERT="$CERT_DIR/cert.pem"
KEY="$CERT_DIR/key.pem"

if [[ -f "$CERT" && -f "$KEY" ]]; then
    echo "证书已存在：$CERT"
    echo "如要重签：rm $CERT $KEY 后重跑"
    exit 0
fi

echo "→ 生成自签证书"
echo "  CN=$CN  ORG=$ORG  days=$DAYS"
echo "  SAN=$SAN"

# OpenSSL 现代写法（兼容 1.1+ / 3.x）
# 不吞 stderr —— OpenSSL 错误要让用户看到
openssl req -x509 -newkey rsa:2048 -nodes \
    -keyout "$KEY" \
    -out "$CERT" \
    -days "$DAYS" \
    -subj "/CN=$CN/O=$ORG" \
    -addext "subjectAltName=$SAN"

chmod 600 "$KEY"
chmod 644 "$CERT"

echo ""
echo "✅ 生成完成："
echo "  cert: $CERT"
echo "  key:  $KEY"
echo ""
echo "下一步："
echo "  docker compose --profile prod up -d nginx   # nginx 自动 mount cert"
echo "  浏览器访问 https://localhost 接受自签警告"
