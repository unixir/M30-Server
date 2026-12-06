# syntax=docker/dockerfile:1
# Multi-arch: `docker buildx build --platform linux/arm64` for the phone, plain `docker build` on the PC.

FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build   # writes ../server/internal/webui/dist

FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS server
ARG TARGETOS TARGETARCH
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /src/server/internal/webui/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /m30cloud ./cmd/m30cloud

FROM debian:bookworm-slim
# libvips-tools: thumbnails incl. iPhone HEIC; ffmpeg: video thumbnails/posters.
RUN apt-get update && apt-get install -y --no-install-recommends libvips-tools ffmpeg ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/*
COPY --from=server /m30cloud /usr/local/bin/m30cloud
ENV M30_DATA=/data TZ=Asia/Kolkata
VOLUME /data
EXPOSE 8080 2121 30000-30009 42069
HEALTHCHECK --interval=30s --timeout=5s CMD ["sh", "-c", "exec 3<>/dev/tcp/127.0.0.1/8080"]
ENTRYPOINT ["/usr/local/bin/m30cloud"]
