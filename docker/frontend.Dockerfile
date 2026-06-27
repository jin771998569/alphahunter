# 前端 Docker 镜像（开发用，单 stage，挂载源码 + node_modules volume）
# 生产环境在 Phase 10 改 multi-stage：node:22-alpine build + nginx:alpine serve
FROM node:22-alpine

WORKDIR /app

# 先拷贝 package 让 npm install（层缓存友好）
COPY package.json package-lock.json* ./

RUN npm install

# 源码由 docker-compose volume 挂载覆盖

EXPOSE 5173

CMD ["npm", "run", "dev", "--", "--host", "0.0.0.0"]
