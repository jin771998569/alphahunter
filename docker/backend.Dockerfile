# alphahunter Go server 镜像
#
# 两阶段 build：
#   - builder:  golang:1.22-alpine 编出静态二进制
#   - runtime:  alpine:3.19 + ca-certs + tzdata（distroless 也行，alpine 调试更友好）
#
# build target：
#   - dev   (默认): 跑 `go run` 风格，源码从 volume 挂入（开发期，docker compose 默认）
#   - prod:          跑编好的 binary（生产期，docker compose --profile prod build）
#
# 注意：
# - Go 1.22+ 是项目要求（server/go.mod），alpine tag 跟 1.22 对齐
# - 编译用 CGO_ENABLED=0 产纯静态二进制 → 镜像小（< 30MB）
# - HEALTHCHECK 用 /health 端点（G13.0.3 引入，server/api/v1/health.go）

# --- dev target: 跟 docker-compose volumes 配合，源码 / go.mod 从外面挂入 ---
FROM golang:1.22-alpine AS dev

WORKDIR /app

# 装 git（部分 Go module 需要）+ tzdata（让日志时间戳是 host 时区）
RUN apk add --no-cache git tzdata ca-certificates

# 先下依赖（层缓存友好：go.mod / go.sum 不变就不重跑）
COPY server/go.mod server/go.sum ./
RUN go mod download

# 源码由 docker-compose volume 挂载（开发期不写进镜像）

EXPOSE 8888

ENV GO_ENV=dev \
    GIN_MODE=debug \
    CGO_ENABLED=0

# 跑 go run 让 docker volume 改源码自动生效（开发期）
# host 改 → inotify → gin/air 重启（G0.5+ 加 air，详见 server/README.md）
CMD ["go", "run", "."]

# --- prod target: 编出静态二进制 ---
FROM golang:1.22-alpine AS builder

WORKDIR /app

RUN apk add --no-cache git tzdata ca-certificates

COPY server/go.mod server/go.sum ./
RUN go mod download

COPY server/ ./

# 编 binary，ldflags 减体积
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags='-s -w -extldflags "-static"' \
    -o /out/alphahunter \
    .

# --- prod runtime ---
FROM alpine:3.19 AS prod

RUN apk add --no-cache ca-certificates tzdata curl

WORKDIR /app

COPY --from=builder /out/alphahunter /app/alphahunter

# 非 root 跑
RUN adduser -D -u 10001 alphahunter && chown -R alphahunter:alphahunter /app
USER alphahunter

EXPOSE 8888

ENV GIN_MODE=release

HEALTHCHECK --interval=15s --timeout=3s --start-period=30s --retries=5 \
    CMD curl -fsS http://localhost:8888/health || exit 1

CMD ["/app/alphahunter"]
