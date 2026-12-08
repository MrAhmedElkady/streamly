# Production image: builds the SPA, embeds it in the Go binary, and ships the
# binary with FFmpeg. Nothing else runs in the container: the database is an
# encrypted SQLite file in the /app/storage volume.
#
#   docker run -d -p 3000:3000 -v streamly:/app/storage \
#     -e STREAMLY_ADMIN_EMAIL=you@example.com ghcr.io/mrahmedelkady/streamly

FROM node:24-alpine AS frontend
WORKDIR /build/resources/frontend
RUN corepack enable
COPY resources/frontend/package.json resources/frontend/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY resources/frontend/ ./
RUN pnpm build

FROM golang:1.26.11-alpine AS backend
ARG VERSION=dev
ENV CGO_ENABLED=0
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /build/resources/frontend/dist ./resources/frontend/dist
RUN go build -trimpath -ldflags "-s -w -X streamly/internal/buildinfo.Version=${VERSION}" -o /streamly . \
    && go build -trimpath -ldflags "-s -w -X streamly/internal/buildinfo.Version=${VERSION}" -o /streamly-agent ./cmd/streamly-agent

# Debian, not Alpine: Alpine's FFmpeg is built without librsvg, which renders
# SVG overlay elements. Debian 13's FFmpeg 7.1 has librsvg, libx264,
# libfreetype, libharfbuzz and libfribidi (Arabic shaping in drawtext).
FROM debian:13-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ffmpeg fontconfig fonts-dejavu-core ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && fc-cache -f \
    && useradd --system --uid 10001 --no-create-home --shell /usr/sbin/nologin streamly
WORKDIR /app
COPY --from=backend /streamly /app/streamly
COPY --from=backend /streamly-agent /app/streamly-agent
COPY docker/entrypoint.sh /app/entrypoint.sh
RUN mkdir -p /app/storage && chown streamly /app/storage
USER streamly
ENV APP_ENV=production APP_HOST=0.0.0.0 APP_PORT=3000 HOME=/app/storage XDG_CACHE_HOME=/tmp STREAMLY_RUNTIME=docker \
    DB_DATABASE=/app/storage/streamly.db
EXPOSE 3000
# Readiness without curl in the image: the binary itself is the client.
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=3 \
    CMD ["/app/streamly", "healthcheck"]
VOLUME ["/app/storage"]
ENTRYPOINT ["/app/entrypoint.sh"]
CMD ["serve"]
