# promptmanager 2.x —— Go 单二进制 + 内嵌前端
# 多阶段构建：Node 只负责构建 Vite 前端；最终镜像里只有 Go 二进制（distroless static，无 shell / 无 Node）。

FROM node:24 AS web-builder
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund --cache .npm-cache
COPY tsconfig.json vite.config.ts ./
COPY web ./web
COPY scripts ./scripts
RUN ./node_modules/.bin/vite build

FROM golang:1.26 AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
# 把前端产物放进 embedding 目录（不依赖构建机上的 dist/web）
RUN rm -rf internal/webdist/files && mkdir -p internal/webdist/files
COPY --from=web-builder /src/dist/web ./internal/webdist/files
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/promptmanager ./cmd/promptmanager \
    && mkdir -p /out/data && chown 65532:65532 /out/data

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=go-builder --chown=nonroot:nonroot /out/promptmanager /app/promptmanager
COPY --from=go-builder --chown=nonroot:nonroot /out/data /data

ENV HOST=0.0.0.0 PORT=8767 DATA_DIR=/data
VOLUME ["/data"]
EXPOSE 8767
USER nonroot:nonroot

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/app/promptmanager", "healthcheck"]

ENTRYPOINT ["/app/promptmanager"]
CMD ["serve"]
