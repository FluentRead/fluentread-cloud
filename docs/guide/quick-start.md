# 60 秒快速部署

本指南帮助你用最短时间把 FluentRead Cloud 跑起来。生产自托管推荐使用 **Docker Compose**；本地试用或二次开发推荐使用 **单文件本地启动**。

---

## 方式一：Docker Compose 一键部署（生产推荐）

### 第 1 步：克隆仓库并准备 `.env`

```bash
git clone https://github.com/FluentRead/fluentread-cloud.git
cd fluentread-cloud
cp .env.example .env
chmod 600 .env
```

### 第 2 步：生成密钥并填写最小必要配置

使用 `openssl` 生成强随机密钥：

```bash
openssl rand -hex 32   # 复制到 JWT_SECRET
openssl rand -hex 32   # 复制到 OTP_PEPPER
openssl rand -hex 24   # 复制到 ADMIN_TOKEN（可选，用于开启 /admin 管理后台）
```

编辑 `.env`，只需关注以下 7 项最小生产配置：

```dotenv
# 1. 必填密钥（>= 32 字节）
JWT_SECRET=<上面生成的 64 位十六进制字符串>
OTP_PEPPER=<上面生成的 64 位十六进制字符串>

# 2. 可选管理后台令牌（>= 24 字符；留空则完全关闭 /admin）
ADMIN_TOKEN=<上面生成的 48 位十六进制字符串>

# 3. 你的对外 HTTPS 域名（显示在公开状态页，支持一键复制）
PUBLIC_URL=https://cloud.yourdomain.com

# 4. 允许接入的浏览器扩展来源（生产必填精确来源，禁止使用 *）
CORS_ORIGINS=chrome-extension://YOUR_32_CHAR_EXTENSION_ID

# 5. 邮件发信配置（自托管推荐 SMTP，也支持 Resend）
MAILER_MODE=smtp
MAILER_FROM="FluentRead Cloud <noreply@yourdomain.com>"
SMTP_HOST=smtp.yourdomain.com
SMTP_PORT=587
SMTP_USER=noreply@yourdomain.com
SMTP_PASS=<你的 SMTP 密码>

# 6. 可信反代网段（Docker 宿主机反代通常需包含 Docker 网桥网段）
TRUSTED_PROXIES=127.0.0.1/32,::1/128,172.16.0.0/12
```

::: tip 如何获取扩展 ID？
在 Chrome / Edge 打开 `chrome://extensions` 并开启「开发者模式」，复制 FluentRead 卡片下的 32 位 ID，填入 `chrome-extension://<ID>`。更多浏览器见 [连接 FluentRead 扩展](/guide/connect-extension)。
:::

### 第 3 步：启动容器并验证健康状态

```bash
docker compose up -d --build
```

容器默认仅监听在本机回环地址 `127.0.0.1:8080`。验证服务已就绪：

```bash
curl -s http://127.0.0.1:8080/healthz
# 预期返回: {"status":"ok","env":"prod"}

curl -s http://127.0.0.1:8080/readyz
# 预期返回: {"status":"ready"}
```

### 第 4 步：前置 HTTPS 反向代理

在宿主机使用 Caddy（自动申请并续期 Let's Encrypt 证书）即可 3 行上线 HTTPS：

```txt
cloud.yourdomain.com {
    reverse_proxy 127.0.0.1:8080
}
```

如需 Nginx、Traefik 或 systemd 裸机部署配置，请查看 [生产部署与运维](/reference/deployment)。

---

## 方式二：本地快速体验（无需邮箱配置）

如果你只想在本地电脑上 30 秒体验全部功能（包含公开状态页与管理后台），只需安装 **Go 1.23+** 与 **Node.js 22+**：

```bash
git clone https://github.com/FluentRead/fluentread-cloud.git
cd fluentread-cloud

# 1. 构建内置 Web 控制台前端资源
make web-install && make web-build

# 2. 启动开发服务（数据存在 ./data/dev.db，验证码直接打印到终端）
ADMIN_TOKEN=dev-admin-token-change-me make dev
```

启动完成后打开浏览器：
- **公开状态页**：`http://127.0.0.1:8787`
- **管理控制台**：`http://127.0.0.1:8787/admin`（使用上面的 `ADMIN_TOKEN` 登录）

::: warning 注意
`APP_ENV=dev` 模式仅限本机开发调试使用，验证码会直接输出到终端日志，切勿直接暴露到公网。生产环境请务必保持 `APP_ENV=prod`。
:::

---

## 下一步

- 部署完后，立即配置浏览器扩展：[连接 FluentRead 浏览器扩展](/guide/connect-extension)
- 需要管理用户、查看统计或测试发信？查看 [管理后台使用指南](/guide/admin-console)
