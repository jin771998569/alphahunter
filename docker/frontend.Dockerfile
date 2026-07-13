# alphahunter 前端镜像
#
# 两阶段 build：
#   - dev  (默认): 跑 vite dev server，源码从 volume 挂入（开发期）
#   - prod:        跑 `vite build` + nginx:alpine serve dist/（生产期，--profile prod）
#
# Node 版本：项目要求 Node 20+（package.json engines 不强写，但 vite 6 + element-plus 推荐 20+）
# Build context：项目根（跟 docker-compose.yml 一致）

# --- dev target ---
FROM node:20-alpine AS dev

WORKDIR /app

# 装依赖（层缓存友好）
COPY frontend/package.json frontend/package-lock.json* ./
RUN npm install

# 源码由 docker-compose volume 挂载（开发期不写进镜像）

EXPOSE 5173

ENV NODE_ENV=development

# vite dev server，--host 0.0.0.0 让容器外能访问
CMD ["npm", "run", "dev", "--", "--host", "0.0.0.0"]

# --- prod build: 编出静态 dist/ ---
FROM node:20-alpine AS builder

WORKDIR /app

COPY frontend/package.json frontend/package-lock.json* ./
RUN npm ci

# 整个 frontend/ 拷进去（tsconfig / vite.config / src / public / index.html）
COPY frontend/ ./

# vue-tsc --noEmit 做 type check + vite build 出 dist/
# type check 失败直接退出（不能跑过去 build 出 broken 静态站）
RUN npm run build

# --- prod runtime: nginx 托管 dist/ ---
FROM nginx:1.27-alpine AS prod

# 删默认配置，用我们的
RUN rm /etc/nginx/conf.d/default.conf

# 反代配置（后端在容器网络里叫 "backend"，端口 8888）
COPY docker/nginx.conf /etc/nginx/conf.d/default.conf

# 把 build 出来的 dist/ 拷到 nginx 默认站点
COPY --from=builder /app/dist /usr/share/nginx/html

EXPOSE 80

HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -q --spider http://localhost/ || exit 1
