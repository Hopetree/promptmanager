# 容器镜像说明

`Dockerfile` 为三阶段构建：

1. `node:24`：`npm ci` 并执行 Vite 构建前端；
2. `golang:1.26`：下载 Go 依赖，把 `dist/web` 放入 `internal/webdist/files` 后静态编译（`CGO_ENABLED=0`）为单个 `promptmanager` 二进制；
3. `gcr.io/distroless/static-debian12:nonroot`：只复制二进制，非 root（uid 65532）运行，`/data` 为数据卷；健康检查由 `/app/promptmanager healthcheck` 完成。

容器内运行的进程只有 `promptmanager serve`（Go），没有 Node / npm / shell。

首次设置管理员口令：

```bash
printf '%s\n' '你的强口令' | docker exec -i promptmanager /app/promptmanager user set-password --username admin
```

使用宿主目录挂载 `/data` 时，请确保目录属主为 uid 65532（`chown -R 65532:65532 /data/promptmanager`）。

设置 `LOG_FILE`（例如 `/var/log/promptmanager/promptmanager.log`）后，`log/slog` 结构化日志会同时写入 stderr 与文件（0600，按 10MB 轮转保留 5 个历史文件）；将宿主机目录挂载到容器 `/var/log/promptmanager` 并保证属主为 uid 65532，即可让日志持久化在宿主机。
