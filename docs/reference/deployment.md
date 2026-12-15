# 生产部署与运维

本页涵盖 FluentRead Cloud 的生产级部署方案，包括加固 Docker Compose、Caddy / Nginx / Traefik HTTPS 反向代理、裸机 systemd 单二进制部署、SQLite 在线备份恢复与平滑升级。

---

## 1. Docker Compose 加固部署（推荐）

仓库根目录自带经过安全加固的 `docker-compose.yml` 与多阶段 `Dockerfile`：
- 运行在非 root 用户（UID `10001`）
- 启用只读根文件系统（`read_only: true`）与独立 `/tmp` tmpfs
- 启用 `no-new-privileges:true` 并 `cap_drop: [ALL]`
- 默认仅绑定 `127.0.0.1:8080`，由宿主机反向代理终结 TLS
- SQLite 数据持久化在具名卷 `fluentread_cloud_data`（`/data/fluentread-cloud.db`，权限 `0600`）

```bash
git clone https://github.com/FluentRead/fluentread-cloud.git
cd fluentread-cloud
cp .env.example .env && chmod 600 .env
```

编辑 `.env` 完成密钥、域名、`CORS_ORIGINS`、`TRUSTED_PROXIES` 与邮件配置后启动：

```bash
docker compose up -d --build
docker compose ps
docker compose logs --tail=50 fluentread-cloud
```

---

## 2. HTTPS 反向代理配置

生产环境务必为 FluentRead Cloud 配置 HTTPS，并正确设置 `TRUSTED_PROXIES`：
- 服务端仅当 TCP 连接对端 IP 命中 `TRUSTED_PROXIES` CIDR 时，才会信任 `X-Forwarded-For` 解析真实客户端 IP。
- 如果反代在宿主机、服务在 Docker 容器中，请将 Docker 网桥网段纳入信任列表（例如 `TRUSTED_PROXIES=127.0.0.1/32,::1/128,172.16.0.0/12`）。

### Caddy（自动申请 HTTPS 证书）

```txt
cloud.yourdomain.com {
    reverse_proxy 127.0.0.1:8080
}
```

### Nginx

```nginx
server {
    listen 443 ssl http2;
    server_name cloud.yourdomain.com;

    ssl_certificate     /etc/letsencrypt/live/cloud.yourdomain.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/cloud.yourdomain.com/privkey.pem;

    # 允许上传加密槽位（按需与 MAX_PAYLOAD_BYTES 对齐并预留 JSON 包装余量）
    client_max_body_size 2m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 60s;
    }
}
```

### Traefik（Docker Labels 示例）

```yaml
labels:
  - "traefik.enable=true"
  - "traefik.http.routers.fluentread-cloud.rule=Host(`cloud.yourdomain.com`)"
  - "traefik.http.routers.fluentread-cloud.entrypoints=websecure"
  - "traefik.http.routers.fluentread-cloud.tls.certresolver=letsencrypt"
  - "traefik.http.services.fluentread-cloud.loadbalancer.server.port=8080"
```

---

## 3. 单文件二进制 + systemd 裸机部署

如果你偏好不使用 Docker，可以将前端与后端编译为单个静态 Go 二进制（`CGO_ENABLED=0`，零外部依赖）：

```bash
# 1. 构建嵌入式 Web 控制台
make web-install && make web-build

# 2. 编译纯 Go 静态二进制
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o fluentread-cloud ./cmd/server

# 3. 安装到系统路径并准备隔离运行用户与数据目录
sudo useradd --system --no-create-home --shell /usr/sbin/nologin fluentread
sudo install -m 0755 fluentread-cloud /usr/local/bin/fluentread-cloud
sudo mkdir -p /var/lib/fluentread-cloud /etc/fluentread-cloud
sudo chown fluentread:fluentread /var/lib/fluentread-cloud
sudo chmod 0700 /var/lib/fluentread-cloud
```

将环境配置写入 `/etc/fluentread-cloud/env`（权限 `0600`，属主 `fluentread`），然后创建 `/etc/systemd/system/fluentread-cloud.service`：

```ini
[Unit]
Description=FluentRead Cloud Zero-Knowledge Sync Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=fluentread
Group=fluentread
EnvironmentFile=/etc/fluentread-cloud/env
ExecStart=/usr/local/bin/fluentread-cloud
Restart=on-failure
RestartSec=3s
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=/var/lib/fluentread-cloud

[Install]
WantedBy=multi-user.target
```

启用并启动服务：

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now fluentread-cloud
sudo systemctl status fluentread-cloud
```

---

## 4. 邮件发信配置

生产模式仅允许 `smtp` 或 `resend`：

- **SMTP（自托管推荐）**：设置 `MAILER_MODE=smtp`，仅允许加密通道端口 `587`（STARTTLS）或 `465`（隐式 TLS），拒绝明文 SMTP。
- **Resend API**：设置 `MAILER_MODE=resend` 与 `MAILER_API_KEY`。

配置完成后，推荐在 `/admin` → **安全与配置** → **在线发信测试** 发送一封测试邮件，实时确认发信耗时与 TLS 诊断状态。

---

## 5. 备份与恢复 {#备份与恢复}

FluentRead Cloud 使用 SQLite `WAL` 模式，**请勿在进程运行时直接拷贝原始 `.db` 文件**（可能丢失尚未合并的 `.db-wal` 事务）。

### 方式 A：通过管理后台一键在线备份（最简单）
登录 `/admin` → **存储与维护** → 点击 **下载在线备份**（底层调用 `GET /api/admin/maintenance/backup`，通过 SQLite `VACUUM INTO` 生成事务一致的紧凑 `.db` 文件，且记录审计日志）。

### 方式 B：命令行自动化备份

```bash
# 方式 1：使用停止窗口打包整个数据卷（最稳妥）
docker compose stop fluentread-cloud
docker run --rm \
  -v fluentread-cloud_fluentread_cloud_data:/data:ro \
  -v "$(pwd)/backups:/backups" \
  alpine tar czf "/backups/fluentread-cloud-$(date +%Y%m%d-%H%M%S).tar.gz" -C /data .
docker compose start fluentread-cloud
```

### 恢复步骤

```bash
docker compose stop fluentread-cloud
# 将备份的 .db 还原至数据卷（同时清理残留的 -wal / -shm 文件）
docker run --rm \
  -v fluentread-cloud_fluentread_cloud_data:/data \
  -v "$(pwd)/backups:/backups:ro" \
  alpine sh -c 'rm -f /data/fluentread-cloud.db* && cp /backups/fluentread-cloud-backup.db /data/fluentread-cloud.db && chmod 600 /data/fluentread-cloud.db && chown 10001:10001 /data/fluentread-cloud.db'
docker compose up -d
```

---

## 6. 版本升级

1. 先按上文备份 SQLite 数据库。
2. 拉取最新代码并重建镜像：
   ```bash
   git pull origin main
   docker compose up -d --build
   ```
3. 启动时服务端会自动幂等执行 SQLite Schema 迁移与索引升级，并对存量生产数据库保持向后兼容。
4. 检查健康探针与 `/admin` 安全自检清单，确认一切正常。
