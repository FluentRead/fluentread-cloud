# 完整配置参考

FluentRead Cloud 支持通过 **环境变量** 与 **命令行参数（CLI Flags）** 进行配置，优先级规则如下：

> **CLI 参数 > 环境变量 > `APP_ENV` 默认值**

::: danger 密钥严格限制为环境变量传入
`JWT_SECRET`、`OTP_PEPPER`、`ADMIN_TOKEN`、`MAILER_API_KEY` 与 `SMTP_PASS` **仅支持环境变量**，禁止通过 CLI Flag 传入，防止敏感密钥通过 `ps` 或 `/proc/<pid>/cmdline` 泄露。
:::

---

## 1. 核心运行态与站点展示

| 环境变量 | CLI 参数 | 默认值（`dev` / `prod`） | 说明 |
|---|---|---|---|
| `APP_ENV` | `--env` | `dev` / `prod` | 运行模式：`dev`、`test` 或 `prod`（`prod` 启用严格启动自检） |
| `HTTP_ADDR` | `--addr` | `127.0.0.1:8787` / `:8080` | HTTP 监听地址 |
| `DB_DSN` | `--db-dsn` | `./data/dev.db` / *（必填）* | SQLite 文件路径；`prod` 模式拒绝任何 `:memory:` 形式 |
| `SITE_NAME` | `--site-name` | `FluentRead Cloud` | 公开状态页与后台显示的站点名称（≤ 64 字符） |
| `PUBLIC_URL` | `--public-url` | *（自动探测）* | 对外公开 HTTPS 地址，用于状态页一键复制（`prod` 下若设置则须为 `https://`） |
| `PUBLIC_SHOW_ADMIN_LINK` | `--public-show-admin-link` | `true` / `false` | 是否在公开状态页 `/` 显示管理后台入口链接（生产默认 `false` 以最小化后台暴露面，不影响直接访问 `/admin`；兼容旧变量 `PORTAL_SHOW_ADMIN_LINK`） |
| `DOCS_URL` | `--docs-url` | `""` | 可选，公开状态页展示的文档站链接 |
| `HOMEPAGE_URL` | `--homepage-url` | `""` | 可选，公开状态页展示的官网主页链接 |

---

## 2. 安全密钥与网络边界

| 环境变量 | CLI 参数 | 默认值（`dev` / `prod`） | 说明 |
|---|---|---|---|
| `JWT_SECRET` | *（仅环境变量）* | *（dev 默认）* / *（必填 ≥ 32B）* | 签发 15 分钟 Access JWT 与后台会话 Cookie 的 HMAC-SHA256 密钥 |
| `OTP_PEPPER` | *（仅环境变量）* | *（dev 默认）* / *（必填 ≥ 32B）* | 对 6 位登录与二次验证 OTP 进行 HMAC-SHA256 哈希的密钥 |
| `ADMIN_TOKEN` | *（仅环境变量）* | `""`（默认关闭） | 设置后启用 `/admin` 与 `/api/admin/*`（`prod` 要求 ≥ 24 字符） |
| `CORS_ORIGINS` | `--cors-origins` | 扩展+本地 / *（必填）* | 生产精确允许来源（英文逗号分隔；禁止 `*` 与 `http://`） |
| `TRUSTED_PROXIES` | `--trusted-proxies` | `""` | 可信反代 CIDR 列表（拒绝 `0.0.0.0/0` 与 `::/0`；留空则忽略 `X-Forwarded-For`） |

---

## 3. 注册准入与访问控制

| 环境变量 | CLI 参数 | 默认值 | 说明 |
|---|---|---|---|
| `REGISTRATION_MODE` | `--registration-mode` | `open` | 新用户注册策略：`open`（开放）、`allowlist`（白名单）或 `closed`（关闭新注册，已有活跃用户仍可登录） |
| `ALLOWED_EMAILS` | `--allowed-emails` | `""` | `REGISTRATION_MODE=allowlist` 时允许注册的精确邮箱列表（逗号分隔，自动归一化小写） |
| `ALLOWED_EMAIL_DOMAINS` | `--allowed-email-domains` | `""` | `REGISTRATION_MODE=allowlist` 时允许注册的邮箱域名列表（如 `company.com,lab.edu`） |

---

## 4. 邮件发信（SMTP / Resend）

| 环境变量 | CLI 参数 | 默认值（`dev` / `prod`） | 说明 |
|---|---|---|---|
| `MAILER_MODE` | `--mailer` | `console` / `resend` | `prod` 支持 `smtp`（自托管推荐）或 `resend`；`dev` 默认 `console` 打印到终端 |
| `MAILER_FROM` | `--mailer-from` | `FluentRead Cloud <noreply@fluentread.app>` | RFC 5322 发件人地址 |
| `SMTP_HOST` | `--smtp-host` | `""` | SMTP 服务器主机名（`MAILER_MODE=smtp` 时必填） |
| `SMTP_PORT` | `--smtp-port` | `0` | 仅支持 `587`（STARTTLS）或 `465`（隐式 TLS），拒绝明文端口 |
| `SMTP_USER` | `--smtp-user` | `""` | 可选 SMTP 认证用户名（仅在 TLS 通道内使用 `PLAIN`） |
| `SMTP_PASS` | *（仅环境变量）* | `""` | 可选 SMTP 认证密码 |
| `MAILER_API_KEY` | *（仅环境变量）* | `""` | Resend API Key（`MAILER_MODE=resend` 时必填） |

---

## 5. 配额与保留策略

默认单用户总存储配额为 **`500 KiB`（`512000` 字节）**，同时支持在管理后台 `/admin` 对任意用户单独覆写（`64 KiB` ~ `1 GiB`）。

| 环境变量 | CLI 参数 | 默认值 | 说明 |
|---|---|---|---|
| `MAX_USERS` | `--max-users` | `0`（不限） | 实例全局最大注册用户数（超限返回 `503 REGISTRATION_LIMIT_REACHED`） |
| `MAX_TOTAL_STORAGE_BYTES` | `--max-total-storage-bytes` | `0`（不限） | 实例全局最大密文总字节数（超限返回 `507 INSTANCE_STORAGE_FULL`） |
| `MAX_USER_STORAGE_BYTES` | `--max-user-bytes` | `512000`（500 KiB） | 默认单用户总存储配额（活跃槽位 + 历史快照） |
| `MAX_PAYLOAD_BYTES` | `--max-payload-bytes` | `512000`（500 KiB） | 单次槽位上传最大密文信封字节数（超限返回 `413`） |
| `MAX_SNAPSHOTS_PER_SLOT` | `--max-snapshots` | `5` | 每个槽位保留的版本数（1 份活跃密文 + 4 份历史快照） |
| `MAX_SLOTS_PER_USER` | `--max-slots` | `4` | 槽位白名单上限（`settings`, `vocabulary`, `corrections`, `materials`） |
| `MAX_SESSIONS_PER_USER` | `--max-sessions` | `10` | 单用户最大并发设备会话数（超限时自动驱逐最旧会话；硬上限 90 天） |

---

## 6. 限流与防滥用

| 环境变量 | CLI 参数 | 默认值（`dev` / `prod`） | 说明 |
|---|---|---|---|
| `RATE_LIMIT_AUTH_IP_RPM` | `--rl-auth-ip` | `10` / `10` | 认证接口按客户端 IP 每分钟限流（IPv6 按 `/64` 归桶） |
| `RATE_LIMIT_SYNC_USER_RPM` | `--rl-sync-user` | `30` / `12` | 已认证保险库同步接口按用户每分钟限流 |
| `RATE_LIMIT_OTP_VERIFY_EMAIL_RPM` | `--rl-otp-verify-email` | `10` / `10` | 单个邮箱每分钟最多尝试校验 OTP 次数 |
| `OTP_EMAIL_COOLDOWN_SEC` | `--otp-email-cooldown-sec` | `60` / `60` | 同一邮箱连续发送 OTP 的最小冷却秒数 |
| `OTP_EMAIL_MAX_PER_HOUR` | `--otp-email-max-per-hour` | `5` / `5` | 同一邮箱同一用途 1 小时滑动窗口内最多发送 OTP 封数 |
| `GLOBAL_OTP_MAX_PER_HOUR` | `--global-otp-max-per-hour` | `60` / `60` | 全实例 1 小时滑动窗口内最多发送 OTP 封数 |

---

## 7. 生产安全基线自检清单

在上线前，建议核对以下清单（也可直接在 `/admin` → **安全与配置** 的 **Security Checklist** 面板实时查看）：

- [ ] `APP_ENV=prod`，且通过 HTTPS 反向代理对外提供服务
- [ ] `JWT_SECRET` 与 `OTP_PEPPER` 均使用 `openssl rand -hex 32` 独立生成且彼此不同
- [ ] `.env` 文件权限设置为 `0600`，且未被提交至 Git 仓库
- [ ] `CORS_ORIGINS` 精确锁定到你的浏览器扩展 ID，不含通配符或 `http://`
- [ ] `TRUSTED_PROXIES` 精确设置为你的反代或 Docker 网桥 CIDR
- [ ] `PUBLIC_URL` 设置为正确的 `https://` 域名
- [ ] 如果启用管理后台，`ADMIN_TOKEN` 不少于 24 位强随机字符，且已在后台通过发信测试
- [ ] 已规划定期 SQLite 在线备份（`VACUUM INTO` 或停机卷归档）
