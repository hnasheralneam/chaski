# Stage 1: Build the React/Vite web UI
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build the single static Go binary with embedded web/dist
FROM golang:1.27-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/embed.go ./web/embed.go
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /chaski ./cmd/chaski

# Stage 3: Runtime image with the pi coding agent and a browser
FROM alpine:3.21
RUN apk add --no-cache ca-certificates git bash ripgrep tzdata nodejs npm chromium tini su-exec \
    && npm install -g @earendil-works/pi-coding-agent@1 agent-browser \
    && npm cache clean --force \
    && addgroup -g 1000 -S chaski \
    && adduser -u 1000 -S -G chaski -h /home/chaski -s /bin/sh chaski \
    && mkdir -p /data /projects /home/chaski \
    && chown -R chaski:chaski /data /projects /home/chaski
COPY --from=builder /chaski /usr/local/bin/chaski
COPY --chmod=755 scripts/chaski-entrypoint.sh /usr/local/bin/chaski-entrypoint.sh
# Hardened runtimes drop every capability, including CAP_CHOWN and CAP_SETUID, so start as the unprivileged user
# instead of relying on the entrypoint's root path.
USER chaski
VOLUME ["/data"]
EXPOSE 8085
ENV CHASKI_HOME=/data
ENV HOME=/home/chaski
# The container is the sandbox: Chromium has no user namespaces, GPU, or much shared memory here.
ENV AGENT_BROWSER_EXECUTABLE_PATH=/usr/bin/chromium-browser AGENT_BROWSER_ARGS=--no-sandbox,--disable-gpu,--disable-dev-shm-usage
ENV CHASKI_LISTEN_ADDR=0.0.0.0:8085
ENTRYPOINT ["tini", "-g", "--", "/usr/local/bin/chaski-entrypoint.sh", "chaski"]
CMD ["--home", "/data"]
