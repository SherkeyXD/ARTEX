# syntax=docker/dockerfile:1
#
# 本地一键多阶段构建：直接在容器内构建前端静态资源与 Go 内嵌单二进制，
# 无需在宿主机提前准备 Node/Go/dist 产物：
#   docker build -t artex:local .
#   docker compose up -d --build

# ── 1. 前端静态导出 ────────────────────────────────────────
FROM node:26-trixie-slim AS frontend
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build:static

# ── 2. Go 后端编译（内嵌前端）────────────────────────────────
FROM golang:1.26-trixie AS backend
ARG TARGETOS=linux
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /src/web/out ./server/webui/dist
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-$(go env GOARCH)} \
    go build -tags embedui -trimpath -ldflags "-s -w -buildid=" -o /out/artex ./cmd/artex

# ── 3. 运行镜像 ────────────────────────────────────────────
FROM python:3.14-slim-trixie
# 常用工具：ripgrep / curl / vim，加一批 recon 常备件（按需增删）。
# Node 从 NodeSource 装 26.x（Active LTS）：与构建阶段对齐且满足 Playwright MCP 要求。
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates ripgrep curl wget vim git jq unzip \
      dnsutils iputils-ping netcat-openbsd inetutils-telnet whois nmap \
    && curl -fsSL https://deb.nodesource.com/setup_26.x | bash - \
    && apt-get install -y --no-install-recommends nodejs \
    && npm install -g @playwright/mcp@latest @playwright/cli@latest playwright@latest \
    && playwright-cli --help \
    && playwright install --with-deps chromium \
    && npm cache clean --force \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=backend /out/artex /app/artex
# 守护启动脚本：进程退出后按退出码决定是否重新拉起；同时负责把 SIGTERM
# 转发给 artex（docker stop 只把信号发给 PID 1）。
COPY start.sh /app/start.sh
RUN chmod +x /app/artex /app/start.sh && mkdir -p /app/data /app/keys
COPY skills/ /app/skills/

ENV ARTEX_KEY_DIR=/app/keys
# data/（工作区/归档/转录产物）与 keys/（jwt.key，与可浏览工作区隔离）持久化点
VOLUME ["/app/data", "/app/keys"]
EXPOSE 8787
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD curl -fsS http://127.0.0.1:8787/api/health >/dev/null || exit 1
ENTRYPOINT ["/app/start.sh"]
CMD ["-addr", ":8787"]
