[English](README.md) | [简体中文](README_ZH.md)

# FluentRead Cloud

[![Go Version](https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Zero-Knowledge E2EE](https://img.shields.io/badge/Security-Zero--Knowledge%20E2EE-10B981)](#零知识端到端加密架构)
[![Self-Hostable](https://img.shields.io/badge/Deployment-Self--Hostable%20Docker-2496ED?logo=docker&logoColor=white)](#快速开始)

**[FluentRead（流畅阅读）](https://github.com/FluentRead/FluentRead) 浏览器扩展的开源、零知识端到端加密（E2EE）云备份与多设备同步后端。**

基于 Go 1.23 标准库 HTTP 与嵌入式 SQLite（启用 `WAL`、`_txlock=immediate`、`_foreign_keys=1`、`_secure_delete=1` 与 `0600` 文件权限）构建——单二进制或单容器即可运行，零外部数据库依赖，开箱即支持自托管。

服务端**永远不会**接触用户的同步口令、主密钥（VMK）、翻译 API Key、扩展配置或生词本明文。所有加解密均在 FluentRead 浏览器扩展本地完成；服务端仅存储经过严格校验的 `AES-256-GCM` 密文信封，并提供无密码邮箱 OTP 登录、高危操作二次验证、乐观锁并发控制（`ETag` / `If-Match`）、原子配额管理及自动数据最小化清理。

---

## 零知识端到端加密架构

```mermaid
flowchart LR
    subgraph Client["FluentRead 浏览器扩展（客户端可信区）"]
        direction TB
        Pass["用户同步口令 + 32 字节随机盐"] -->|"PBKDF2-SHA256 (600,000 次迭代)"| KEK["256 位 KEK 密钥加密密钥"]
        VMK["随机 256 位主密钥 (VMK)"] -->|"AES-256-GCM 封装 (KEK + 12B IV)"| WVMK["wrapped_vmk 密文"]
        KEK -->|"封装 / 解封"| WVMK
        VMK -->|"每次上传独立 HKDF-SHA256 (随机盐 + 槽位 Info)"| SubKey["单次上传 256 位内容密钥"]
        Plain["明文数据（配置 / API Key / 生词本）"] -->|"可选 gzip + AES-256-GCM (12B IV + AAD)"| Env["规范化密文信封"]
        SubKey --> Env
    end

    subgraph Server["FluentRead Cloud 服务端（不可信零知识存储）"]
        direction TB
        API["Go 1.23 HTTP API（OTP 鉴权 / 限流 / 乐观锁 / 配额）"]
        DB["SQLite（WAL + secure_delete=1 + 0600 权限）"]
        API --> DB
    end

    WVMK -->|"PUT /v1/vault/meta (HTTPS)"| API
    Env -->|"PUT /v1/vault/slots/{slot} (HTTPS)"| API
```

- **双层密钥体系**：用户的同步口令绝不离开本地设备。客户端通过 `PBKDF2-SHA256`（600,000 次迭代 + 32 字节随机盐）派生 256 位 KEK，再用 `AES-256-GCM` 封装随机生成的 256 位保险库主密钥（VMK）。
- **单次上传子密钥与 AAD 绑定**：每次槽位上传均使用全新随机盐与域隔离 `kdf_info`，通过 `HKDF-SHA256` 派生独立 256 位内容密钥，再使用 `AES-256-GCM`（12 字节随机 IV）加密明文（`json` 或 `gzip+json`），并通过 AAD 绑定保险库 ID、版本号、槽位名与修订号，防止密文被跨槽位或跨版本替换。
- **规范化密文信封校验**：服务端使用 `DisallowUnknownFields()` 与零分配规范 RFC 4648 Base64 长度校验解析上传数据，并重新序列化为规范 JSON 存储，杜绝携带任意未加密字段。

---

## 服务端能看到与不能看到什么

我们坚持透明、可审计的隐私边界：

| 数据类别 | 服务端可见性 | 存储与留存说明 |
|---|---|---|
| **同步口令、KEK、VMK、HKDF 子密钥** | **完全不可见** | 永不发送给服务端，仅存在于浏览器本地内存 |
| **翻译配置、API Key、自定义规则、生词本、纠错词典、学习材料** | **完全不可见** | 上传前已在客户端加密为不透明的 `AES-256-GCM` 密文信封 |
| **邮箱地址** | **仅作最小身份标识存储** | 规范化存储于 `users.email`，仅用于无密码登录 OTP、高危操作二次验证及安全告警邮件 |
| **设备/浏览器名称与平台** | **存储（用于会话管理）** | 客户端提交的 `device_name`、`platform` 及登录/活跃时间，方便用户查看与吊销已登录设备 |
| **槽位名、密文字节数、版本号、同步时间** | **存储（同步元数据）** | 仅允许固定槽位白名单（`settings`、`vocabulary`、`corrections`、`materials`），记录 `ETag`、密文 SHA-256 与字节用量以支持冲突检测与配额控制 |
| **客户端 IP 地址** | **仅驻留内存（永不落盘）** | 仅在内存中用于限流（IPv6 按 `/64` 前缀归桶并空闲驱逐），**永不**写入 SQLite 或访问日志 |
| **Access JWT 内容** | **不含邮箱等 PII** | 仅包含不透明的 `sub`（用户 ID）与 `sid`（会话 ID） |

---

## 快速开始

### 1. 一键 Docker Compose 自托管

复制环境变量模板并生成高强度随机密钥：

```bash
cp .env.example .env
chmod 600 .env
```

编辑 `.env`：使用 `openssl rand -hex 32` 生成 `JWT_SECRET` 和 `OTP_PEPPER`，在 `CORS_ORIGINS` 中固定你的浏览器扩展 ID 或 HTTPS 来源，并配置 SMTP 或 Resend 邮件服务，然后启动：

```bash
docker compose up -d --build
```

容器默认以非 root 用户 `10001` 运行，启用只读根文件系统并移除全部 Linux Capabilities，监听在 `127.0.0.1:8080`，SQLite 数据持久化在 `fluentread_cloud_data` 卷中（`/data/fluentread-cloud.db`，权限 `0600`）。

### 2. 本地开发（`dev` 模式）

需要 Go 1.23+ 以及 C 编译器（`gcc`/`clang`，用于编译 `mattn/go-sqlite3`）：

```bash
make dev
```

- 监听 `127.0.0.1:8787`，SQLite 数据库位于 `./data/dev.db`。
- 默认 `MAILER_MODE=console`，**直接在终端打印 6 位登录与二次验证 OTP 验证码**，无需配置邮件服务器即可本地联调。
- 自动放行本地 `chrome-extension://*`、`moz-extension://*`、`safari-web-extension://*` 及 `localhost` 来源。

### 3. 隔离测试（`test` 模式）

```bash
# 运行全部单元测试与黑盒集成测试（内存 SQLite + stub 邮件器）
make test

# 运行带数据竞争检测的完整测试集
make test-race

# 启动独立本地测试服务（127.0.0.1:8788，./data/test.db，放宽限流，终端打印 OTP）
make test-server

# 编译独立二进制文件到 ./bin/fluentread-cloud
make build
```

### 4. 生产部署（HTTPS 反向代理 + 邮件发送）

生产环境请将 `fluentread-cloud` 绑定在回环地址（`127.0.0.1:8080`），前置支持 HTTPS 的反向代理，并将 `TRUSTED_PROXIES` 设置为代理 CIDR（例如同机反代时设为 `127.0.0.1/32,::1/128`），确保服务端只信任来自可信反代的 `X-Forwarded-For` 头，防止伪造 IP 绕过限流。

#### Caddy 示例（自动签发 HTTPS 证书）

```caddyfile
cloud.yourdomain.com {
    reverse_proxy 127.0.0.1:8080
}
```

#### Nginx 示例

```nginx
server {
    listen 443 ssl http2;
    server_name cloud.yourdomain.com;

    ssl_certificate     /etc/letsencrypt/live/cloud.yourdomain.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/cloud.yourdomain.com/privkey.pem;

    client_max_body_size 2m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

#### 邮件发信配置（`prod` 模式）

- **标准 SMTP（`MAILER_MODE=smtp`）**：推荐自托管用户使用，支持 `587`（STARTTLS）与 `465`（隐式 TLS）。配置 `SMTP_HOST`、`SMTP_PORT`、`SMTP_USER`、`SMTP_PASS` 与 `MAILER_FROM`。
- **Resend API（`MAILER_MODE=resend`）**：配置 `MAILER_API_KEY` 与 `MAILER_FROM`。

部署完成后，在 FluentRead 扩展的云同步设置中将自定义云端地址指向 `https://cloud.yourdomain.com` 即可使用。

---

## 环境变量与命令行参数

配置优先级：**命令行参数 > 环境变量 > `APP_ENV` 环境默认值**。

> [!IMPORTANT]
> **密钥仅允许通过环境变量传入**：`JWT_SECRET`、`OTP_PEPPER`、`MAILER_API_KEY` 与 `SMTP_PASS` **禁止**通过命令行参数传递，防止经由 `ps` 或 `/proc/<pid>/cmdline` 泄露。

自托管部署可按需调整存储配额（默认每用户 **1 MiB** 总容量与 **1 MiB** 单次上传上限）、历史快照保留数、最大设备会话数及限流阈值。可直接复制 [`.env.example`](.env.example) 进行配置。

| 环境变量 | 命令行参数 | `dev` 默认值 | `test` 默认值 | `prod` 默认值 | 说明 |
|---|---|---|---|---|---|
| `APP_ENV` | `--env` | `dev` | `test` | `prod` | `prod` 模式启用严格启动自检（失败即退出） |
| `HTTP_ADDR` | `--addr` | `127.0.0.1:8787` | `127.0.0.1:0` | `:8080` | TCP 监听地址 |
| `DB_DSN` | `--db-dsn` | `./data/dev.db` | `:memory:` | *（必填）* | `prod` 拒绝所有 `:memory:` / `mode=memory` 形式 |
| `JWT_SECRET` | *（仅环境变量）* | *（开发默认值）* | *（开发默认值）* | *（必填，>=32B）* | `prod` 拒绝开发默认值 |
| `OTP_PEPPER` | *（仅环境变量）* | *（开发默认值）* | *（开发默认值）* | *（必填，>=32B）* | `prod` 拒绝开发默认值 |
| `MAILER_MODE` | `--mailer` | `console` | `stub` | `resend` | `prod` 仅允许 `smtp` 或 `resend`，拒绝 `console`/`stub` |
| `MAILER_FROM` | `--mailer-from` | `FluentRead Cloud <noreply@fluentread.app>` | 同左 | 同左 | 发件人地址 |
| `MAILER_API_KEY` | *（仅环境变量）* | `""` | `""` | *（resend 必填）* | Resend API 密钥 |
| `SMTP_HOST` | `--smtp-host` | `""` | `""` | *（smtp 必填）* | SMTP 服务器域名 |
| `SMTP_PORT` | `--smtp-port` | `0` | `0` | *（smtp 必填）* | `587`（STARTTLS）或 `465`（隐式 TLS） |
| `SMTP_USER` | `--smtp-user` | `""` | `""` | `""` | 可选 SMTP 用户名（基于 TLS 的 `PLAIN` 认证） |
| `SMTP_PASS` | *（仅环境变量）* | `""` | `""` | `""` | 可选 SMTP 密码 |
| `CORS_ORIGINS` | `--cors-origins` | 扩展协议 + localhost | 扩展协议 + localhost | *（必填）* | `prod` 仅允许精确来源（禁用 `*` 与 `http://`） |
| `TRUSTED_PROXIES` | `--trusted-proxies` | `""` | `""` | `""` | 逗号分隔的可信代理 CIDR；为空则忽略 `X-Forwarded-For` |
| `MAX_USER_STORAGE_BYTES` | `--max-user-bytes` | `1048576` (1 MiB) | `1048576` | `1048576` | 单用户活跃数据 + 快照总配额（自托管可自定义） |
| `MAX_PAYLOAD_BYTES` | `--max-payload-bytes` | `1048576` (1 MiB) | `1048576` | `1048576` | 单槽位请求体上限（超限返回 `413`） |
| `MAX_SNAPSHOTS_PER_SLOT` | `--max-snapshots` | `5` | `5` | `5` | 每槽位 1 份活跃数据 + 4 份历史快照 |
| `MAX_SLOTS_PER_USER` | `--max-slots` | `4` | `4` | `4` | 固定白名单：`settings`、`vocabulary`、`corrections`、`materials` |
| `MAX_SESSIONS_PER_USER` | `--max-sessions` | `10` | `10` | `10` | 超限时自动驱逐最旧会话；会话绝对寿命上限 90 天 |
| `RATE_LIMIT_AUTH_IP_RPM` | `--rl-auth-ip` | `10` | `1000` | `10` | 鉴权接口每 IP 每分钟限流（IPv6 按 `/64` 归桶） |
| `RATE_LIMIT_SYNC_USER_RPM` | `--rl-sync-user` | `30` | `1000` | `12` | 保险库与账户接口每用户每分钟限流 |
| `RATE_LIMIT_OTP_VERIFY_EMAIL_RPM` | `--rl-otp-verify-email` | `10` | `1000` | `10` | 每邮箱 OTP 校验每分钟限流 |
| `OTP_EMAIL_COOLDOWN_SEC` | `--otp-email-cooldown-sec` | `60` | `0` | `60` | 同一邮箱两次发送 OTP 的最小间隔（秒） |
| `OTP_EMAIL_MAX_PER_HOUR` | `--otp-email-max-per-hour` | `5` | `1000` | `5` | 同一邮箱滑动 1 小时内最大发信次数 |

---

## REST API 概览

所有 `/v1/*` 响应自动附带 `Cache-Control: no-store`、`Pragma: no-cache`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer` 与 `X-Request-Id`（`prod` 额外附带 `Strict-Transport-Security`）。

### 健康检查与就绪探针

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `GET` | `/healthz` | 无 | 存活探针（`200 {"status":"ok","env":"..."}`） |
| `GET` | `/readyz` | 无 | SQLite 连通性就绪探针（带 IP 限流） |

### 身份认证、会话与账户生命周期

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `POST` | `/v1/auth/otp/request` | 无 | 请求 6 位登录验证码（`202 {"expires_in_sec": 600}`） |
| `POST` | `/v1/auth/otp/verify` | 无 | 原子校验 OTP 并签发 Access JWT（15 分钟）+ 轮转 Refresh Token（30 天） |
| `POST` | `/v1/auth/refresh` | Refresh Token | 轮转刷新令牌（15 秒单次宽限重试、重放即吊销整条会话家族、90 天绝对上限） |
| `POST` | `/v1/auth/step-up/request` | Bearer | 请求绑定用途的高危二次验证 OTP（`"vault_reset"` 或 `"account_delete"`） |
| `GET` | `/v1/auth/sessions` | Bearer | 列出当前用户的活跃设备会话 |
| `POST` | `/v1/auth/logout` | Bearer | 吊销当前设备会话（`204`） |
| `POST` | `/v1/auth/logout-all` | Bearer | 吊销当前用户的全部活跃会话（`204`） |
| `DELETE` | `/v1/account` | Bearer + 二次 OTP | 永久注销账户并清空所有云端数据与 OTP 记录（`204`） |

### 零知识加密保险库

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `GET` | `/v1/vault/meta` | Bearer | 获取保险库元数据（`kdf`、`wrapped_vmk`、`vault_version`、各槽位摘要）及 `ETag` |
| `PUT` | `/v1/vault/meta` | Bearer | 初始化保险库（`If-None-Match: *`）或更换口令重封 VMK（`If-Match`） |
| `POST` | `/v1/vault/reset` | Bearer + 二次 OTP | 清空所有密文/快照/幂等键、递增 `next_vault_version`、吊销其他设备并发送安全告警邮件 |
| `GET` | `/v1/vault/slots/{slot}` | Bearer | 获取指定槽位的不透明加密信封（支持 `If-None-Match` -> `304 Not Modified`） |
| `PUT` | `/v1/vault/slots/{slot}` | Bearer | 上传规范化加密槽位信封（需 `X-Vault-Version`、`If-Match` / `If-None-Match: *`，可选 `Idempotency-Key`） |
| `DELETE` | `/v1/vault/slots/{slot}` | Bearer | 删除活跃槽位及其历史快照与幂等键（需 `If-Match`，返回 `204`） |
| `GET` | `/v1/vault/quota` | Bearer | 查询活跃/快照字节占用、槽位与快照数量及配额上限 |

---

## 安全与防滥用设计亮点

- **原子 OTP 校验与防枚举**：6 位验证码使用 `OTP_PEPPER` 进行 HMAC-SHA256 哈希存储，有效期 10 分钟、最多 5 次尝试，在 SQLite `IMMEDIATE` 事务内原子核销，并统一错误响应以防止账号枚举。
- **高危操作二次验证（Step-Up OTP）**：`POST /v1/vault/reset` 与 `DELETE /v1/account` 必须提供新鲜的、绑定专属用途（`vault_reset` / `account_delete`）的 6 位邮箱验证码与显式确认字符串；重置保险库后还会立即吊销其他所有设备会话并发送安全告警邮件。
- **Refresh Token 轮转与重放检测**：每次刷新都会轮转令牌；为应对弱网重试提供 15 秒单次宽限窗口，若检测到旧令牌被重放，则立即吊销整条会话家族。单个会话强制限制 90 天绝对最大生命周期。
- **超额前自动裁剪历史快照**：当上传会超过 `MAX_USER_STORAGE_BYTES` 时，服务端在同一事务内自动按时间由旧到新裁剪归档快照，尽量保障活跃数据写入成功；仅当活跃数据本身仍超配额时才返回 `507 Insufficient Storage`。
- **数据最小化与零填充擦除**：SQLite 启用 `PRAGMA secure_delete = ON`（`_secure_delete=1`），释放的数据库页会自动覆零。后台 GC 清理协程每 10 分钟运行一次，自动清除过期/已消费的 OTP（>24 小时）、过期/已吊销会话与刷新令牌（>7 天）、过期幂等键（>24 小时），并立即擦除过期的刷新宽限密文。
- **零知识日志与传输加固**：基于 `slog` 输出结构化日志，仅记录请求 ID、HTTP 方法、路径、状态码、响应字节数、耗时与不透明 `user_id`——绝不记录客户端 IP、邮箱、Token、`Authorization` 头或请求/响应体。HTTP 服务强制限制请求头大小（16 KiB）与读写超时。

完整的威胁模型与安全漏洞私密披露流程，请查阅 [`SECURITY.md`](SECURITY.md)。

---

## 配套项目与开源协议

- **浏览器扩展**：[FluentRead/FluentRead](https://github.com/FluentRead/FluentRead) —— 支持 Chrome、Edge、Firefox 与 Safari 的开源双语网页翻译扩展。
- **参与贡献**：请参阅 [`CONTRIBUTING.md`](CONTRIBUTING.md) 了解本地 Go 开发环境搭建与提交流程。
- **开源协议**：基于 [MIT License](LICENSE) 开源。
