FROM golang:1.27-bookworm AS go-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/ingest ./cmd/ingest \
 && CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/warehouse ./cmd/warehouse

FROM debian:bookworm-slim AS api
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --uid 10001 --home-dir /nonexistent --shell /usr/sbin/nologin app \
 && mkdir -p /data /tmp/duckdb && chown -R app:app /data /tmp/duckdb
COPY --from=go-build /out/api /usr/local/bin/api
COPY --from=go-build /out/ingest /usr/local/bin/ingest
COPY --from=go-build /out/warehouse /usr/local/bin/warehouse
ENV API_ADDR=:8080 DATA_DIR=/data DUCKDB_PATH=/data/warehouse/bookpulse.duckdb DUCKDB_TEMP_DIRECTORY=/tmp/duckdb
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=20s --timeout=3s --start-period=10s --retries=3 CMD curl --fail --silent http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["api"]

FROM node:22-bookworm-slim AS web-build
WORKDIR /web
RUN corepack enable && corepack prepare pnpm@12.27.0 --activate
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web ./
ARG VITE_API_URL=http://localhost:8080
ENV VITE_API_URL=${VITE_API_URL}
RUN pnpm build

FROM nginx:1.27-alpine AS web
COPY --from=web-build /web/dist /usr/share/nginx/html
COPY deploy/nginx.conf /etc/nginx/conf.d/default.conf
EXPOSE 80
HEALTHCHECK --interval=20s --timeout=3s --start-period=5s --retries=3 CMD wget --quiet --tries=1 --spider http://127.0.0.1/ || exit 1
