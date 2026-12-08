# Production image: builds the SPA, embeds it in the Go binary, and ships the
# binary with FFmpeg. Configuration comes from the environment, never a baked .env.

FROM node:24-alpine AS frontend
WORKDIR /build/resources/frontend
RUN corepack enable
COPY resources/frontend/package.json resources/frontend/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY resources/frontend/ ./
RUN pnpm build

FROM golang:1.26-alpine AS backend
ENV CGO_ENABLED=0
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /build/resources/frontend/dist ./resources/frontend/dist
RUN go build -trimpath -ldflags "-s -w" -o /streamly .

FROM alpine:3.22
RUN apk add --no-cache ffmpeg ca-certificates tzdata \
    && adduser -D -H -u 10001 streamly
WORKDIR /app
COPY --from=backend /streamly /app/streamly
RUN mkdir -p /app/storage && chown streamly /app/storage
USER streamly
ENV APP_ENV=production APP_HOST=0.0.0.0 APP_PORT=3000
EXPOSE 3000
ENTRYPOINT ["/app/streamly"]
