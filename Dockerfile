# syntax=docker/dockerfile:1.7
# Multi-stage build: React frontend -> embedded Go binary -> minimal runtime image.
ARG VERSION=dev

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.22-alpine AS build
ARG VERSION
WORKDIR /src
RUN apk add --no-cache ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags="-s -w -X main.version=${VERSION} -X main.commit=docker" \
      -o /out/mihomo-panel ./cmd/mihomo-panel

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata wget \
    && addgroup -g 1000 mihomo \
    && adduser -D -u 1000 -G mihomo mihomo \
    && mkdir -p /etc/mihomo /var/lib/mihomo \
    && chown -R 1000:1000 /etc/mihomo /var/lib/mihomo
COPY --from=build /out/mihomo-panel /usr/local/bin/mihomo-panel
COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod +x /usr/local/bin/docker-entrypoint.sh
ENV MWP_CONFIG=/etc/mihomo/panel.yaml
VOLUME ["/etc/mihomo"]
EXPOSE 9091
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:9091/healthz >/dev/null 2>&1 || exit 1
ENTRYPOINT ["docker-entrypoint.sh"]
CMD ["serve", "--config", "/etc/mihomo/panel.yaml", "--with-guard"]
