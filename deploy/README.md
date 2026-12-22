# promptmanager 部署说明（Go 单二进制）

交付物：

| 文件 | 说明 |
| --- | --- |
| `promptmanager.service` | systemd unit（非 root、环境变量文件、自动重启） |
| `promptmanager.env.example` | 环境变量模板（口令/密钥类留空） |
| `reverse-proxy.example.conf` | nginx HTTPS 反代样例（含 `/mcp` 与 AI SSE 配置） |
| `mcp-register.example.json` | MCP 客户端登记示例 |
| `container.md` | 容器镜像说明 |

## 安装

```bash
# 1) 在构建机构建（需要 Node ≥20.19 与 Go ≥1.26）：前端产物会内嵌进二进制
npm ci && npm run build
install -D -m 755 dist/promptmanager /opt/promptmanager/promptmanager

# 2) 环境变量与 systemd
install -d -m 755 /etc/promptmanager
install -m 600 deploy/promptmanager.env.example /etc/promptmanager/promptmanager.env
install -m 644 deploy/promptmanager.service /etc/systemd/system/promptmanager.service

# 3) 首次设置管理员口令（从 stdin 读取，写库，不落环境变量）
install -d -m 750 -o promptmanager -g promptmanager /var/lib/promptmanager
printf '%s\n' '你的强口令' | sudo -u promptmanager DATA_DIR=/var/lib/promptmanager /opt/promptmanager/promptmanager user set-password --username admin

systemctl daemon-reload
systemctl enable --now promptmanager
curl -s http://127.0.0.1:8767/healthz
```

## 升级 / 回滚

- 升级：替换 `/opt/promptmanager/promptmanager` 为新二进制 → `systemctl restart promptmanager`；启动时自动执行内嵌 SQLite 迁移。
- 回滚：换回旧二进制与旧数据备份（停服务后恢复 `DATA_DIR/pm.db` 及 `-wal` / `-shm`）。
- 备份：`promptmanager export --out backup.json`，或停服务后复制 `DATA_DIR/pm.db*`。
- 安全：`DATA_DIR/pm.db` 及 `-wal` / `-shm` 自动收紧为 0600；`/api/*` 响应 `Cache-Control: no-store`；已应用迁移会校验 checksum（篡改/改名/删除会在启动时报明确错误）。

## 容器

```bash
docker build -t promptmanager:2.5.2-beta.1 .
sudo mkdir -p /var/log/promptmanager/app && sudo chown -R 65532:65532 /var/log/promptmanager/app
docker run -d --name promptmanager -p 8767:8767 \
  -v /data/promptmanager:/data -v /var/log/promptmanager/app:/var/log/promptmanager \
  -e LOG_FILE=/var/log/promptmanager/promptmanager.log promptmanager:2.5.2-beta.1
printf '%s\n' '你的强口令' | docker exec -i promptmanager /app/promptmanager user set-password --username admin
```

最终镜像为 `distroless/static` 非 root 镜像，**只有 Go 二进制进程**，不含 Node、npm 或 shell。设置 `LOG_FILE` 后结构化日志同时写入容器 stderr 与宿主机映射目录（0600，10MB 轮转保留 5 个文件）；不设置时只写 stderr（systemd 部署仍走 journald）。
