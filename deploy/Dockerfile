# syntax=docker/dockerfile:1
# Invoice Studio: one image with the Go server, the embedded web app, the
# pinned Typst renderer, the bundled fonts and the PostgreSQL client tools
# (pg_dump/pg_restore, for backups). No browser engine.

# ── Web app ────────────────────────────────────────────────────────────────
FROM node:26-alpine3.25 AS web
RUN npm install -g pnpm@12.31.0
WORKDIR /src
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/web/package.json apps/web/
COPY packages/api-client/package.json packages/api-client/
RUN pnpm install --frozen-lockfile --filter web...
COPY apps/web apps/web
COPY packages/api-client packages/api-client
RUN pnpm --filter web build

# ── Typst (pinned, checksum-verified) ──────────────────────────────────────
FROM alpine:3.25 AS typst
ARG TARGETARCH
RUN apk add --no-cache curl xz
COPY scripts/fetch-typst.sh /fetch-typst.sh
RUN case "$TARGETARCH" in \
      arm64) T=aarch64-unknown-linux-musl ;; \
      *) T=x86_64-unknown-linux-musl ;; \
    esac && TYPST_DEST=/out sh /fetch-typst.sh "$T"

# ── Fonts (pinned, checksum-verified) ───────────────────────────────────────
FROM alpine:3.25 AS fonts
RUN apk add --no-cache curl
WORKDIR /src
COPY scripts/fetch-fonts.sh scripts/
COPY fonts/fonts.lock fonts/
RUN sh scripts/fetch-fonts.sh

# ── Go server ──────────────────────────────────────────────────────────────
FROM golang:1.27.5-alpine3.25 AS server
ARG VERSION=dev
WORKDIR /src/apps/api
COPY apps/api/go.mod apps/api/go.sum ./
RUN go mod download
COPY apps/api ./
COPY --from=web /src/apps/web/dist ./internal/webui/dist/
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X invoice-studio/api/internal/httpapi.Version=${VERSION}" \
      -o /out/invoice-studio ./cmd/invoice-studio

# ── PostgreSQL client tools ────────────────────────────────────────────────
# The app only runs pg_dump and pg_restore, so only those two binaries reach the
# runtime image (psql, pgbench, readline and ncurses stay behind: ~5 MB).
# postgresql19-client must match the server's major version (pg_dump refuses to
# dump a newer server). Change it together with the postgres image tag.
FROM alpine:3.25 AS pgtools
RUN apk add --no-cache postgresql19-client \
    && mkdir /out \
    && cp /usr/libexec/postgresql19/pg_dump /usr/libexec/postgresql19/pg_restore /out/

# ── Runtime ────────────────────────────────────────────────────────────────
FROM alpine:3.25
# libpq, lz4-libs and zstd-libs are the shared libraries pg_dump and pg_restore
# link against (ldd is checked below, so a missing one fails the build).
RUN apk add --no-cache ca-certificates-bundle tzdata libpq lz4-libs zstd-libs \
    && addgroup -S app && adduser -S -G app -h /app app \
    && mkdir -p /data /backups && chown app:app /data /backups
COPY --from=pgtools /out/pg_dump /out/pg_restore /usr/local/bin/
RUN ! ldd /usr/local/bin/pg_dump /usr/local/bin/pg_restore | grep -i "not found" \
    && pg_dump --version && pg_restore --version
COPY --from=typst /out/typst /usr/local/bin/typst
COPY --from=server /out/invoice-studio /usr/local/bin/invoice-studio
COPY --from=fonts /src/fonts /app/fonts
ENV APP_ENV=production \
    HTTP_ADDR=0.0.0.0:8080 \
    LOG_FORMAT=json \
    DATA_DIR=/data \
    BACKUP_DIR=/backups \
    TYPST_BIN=/usr/local/bin/typst \
    FONT_DIR=/app/fonts
USER app
WORKDIR /app
VOLUME ["/data", "/backups"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
  CMD wget -qO- http://127.0.0.1:8080/api/v1/health >/dev/null || exit 1
ENTRYPOINT ["invoice-studio"]
CMD ["serve"]
