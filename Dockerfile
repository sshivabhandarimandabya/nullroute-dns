# syntax=docker/dockerfile:1

# ── Stage 1: build the React dashboard ──────────────────────────────────────
FROM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# ── Stage 2: build the Go server (static, no cgo) ───────────────────────────
FROM golang:1.27-alpine AS server
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/nullroutedns-server ./cmd/nullroutedns-server

# ── Stage 3: minimal runtime image ──────────────────────────────────────────
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S nullroute \
    && adduser -S -G nullroute -h /app nullroute

WORKDIR /app
COPY --from=server /out/nullroutedns-server /usr/local/bin/nullroutedns-server
COPY --from=web /src/web/dist /app/web/dist
COPY lists/dist /app/lists/dist

RUN mkdir -p /data && chown nullroute:nullroute /data

ENV LISTEN_ADDR=0.0.0.0:8080 \
    DATABASE_PATH=/data/nullroutedns.db \
    LISTS_DIR=/app/lists/dist \
    WEB_DIR=/app/web/dist \
    PUBLIC_URL=http://localhost:8080

VOLUME ["/data"]
EXPOSE 8080 853
USER nullroute

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["nullroutedns-server"]
