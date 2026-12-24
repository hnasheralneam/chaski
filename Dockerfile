# Stage 1: Build the React/Vite web UI
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build the single static Go binary with embedded web/dist
FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/embed.go ./web/embed.go
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /chaski ./cmd/chaski

# Stage 3: Minimal runtime image
FROM alpine:3.21
RUN apk add --no-cache ca-certificates git bash ripgrep tzdata
COPY --from=builder /chaski /usr/local/bin/chaski
VOLUME ["/data"]
EXPOSE 8085
ENV CHASKI_HOME=/data
ENTRYPOINT ["chaski"]
CMD ["--home", "/data"]
