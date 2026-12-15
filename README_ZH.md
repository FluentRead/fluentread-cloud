<div align="center">

# FluentRead Cloud

**[FluentRead（流畅阅读）](https://github.com/FluentRead/FluentRead) 的开源零知识端到端加密云备份与多设备同步服务端。**

单 Go 二进制 · 内嵌 SQLite · 内置现代化 Web 控制台与统计分析 · 60 秒自托管部署

[![官方文档站](https://img.shields.io/badge/Docs-官方网站与文档-ef4776?logo=vitepress&logoColor=white)](https://fluentread.github.io/fluentread-cloud/)
[![Go 1.23+](https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Vue 3 + Tailwind](https://img.shields.io/badge/Console-Vue%203%20%2B%20Tailwind-ef4776)](#内置-web-控制台)
[![Zero-Knowledge E2EE](https://img.shields.io/badge/Security-Zero--Knowledge%20E2EE-10B981)](docs/security.md)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

[English](README.md) | 简体中文 · [官方网站](https://fluentread.github.io/fluentread-cloud/) · [60 秒快速部署](https://fluentread.github.io/fluentread-cloud/guide/quick-start) · [API 参考](https://fluentread.github.io/fluentread-cloud/reference/api)

<br />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/admin-overview-dark.png" />
  <source media="(prefers-color-scheme: light)" srcset="docs/images/admin-overview-light.png" />
  <img alt="FluentRead Cloud 管理后台预览" src="docs/images/admin-overview-light.png" width="92%" />
</picture>

</div>

---

## 核心特性

- **真正的零知识端到端加密（E2EE）与防离线爆破治理** — 同步口令与密钥永不离开浏览器扩展（`PBKDF2-SHA256` 60 万次迭代 → `AES-256-GCM` 封装主密钥 → 每次上传独立 `HKDF-SHA256` 子密钥）。所有 `/api/admin/*` 接口严格扣留原始密文、`kdf_salt` 与 `wrapped_vmk`，仅展示截断密文指纹，即便管理员会话泄露也无法发起离线 GPU 爆破。
- **单文件静态部署，零外部依赖** — 基于纯 Go 1.23 标准库（`CGO_ENABLED=0`）、嵌入式 SQLite（`WAL` + `secure_delete=1` + `0600` 权限）与内置 Vue 3 + Tailwind CSS 控制台，直接编译为单个静态二进制或加固的非 root Docker 镜像。
- **开箱即用的状态页与零知识管理后台** — 公开状态页 `/` 面向扩展用户提供一键复制接入地址与透明隐私边界（生产默认通过 `PUBLIC_SHOW_ADMIN_LINK=false` 隐藏后台入口）；配置 `ADMIN_TOKEN` 后启用 `/admin`，内置默认开启的 **隐私遮罩**、7/14/30 天活跃趋势图、KB/MB 清晰单位配额覆写、零知识密文信封检查器、活跃管理员会话管理、按 IP 暴力登录锁定、高危操作原因留痕、GC 干跑预览、带安全提示与审计留痕的 `VACUUM INTO` 备份下载、可导出审计日志（CSV/JSON）与 10 项安全基线自检清单。
- **内置防滥用与访问控制** — 无密码邮箱 OTP 登录、高危操作二次验证、注册准入策略（`open` / `allowlist` / `closed`）、全局用户数与总存储上限、Refresh Token 轮转与重放吊销、默认 `500 KiB` 单用户配额（超额前自动裁剪历史快照）及后台定时垃圾回收。

---

## 快速开始

### 方式一：Docker Compose 一键自托管（推荐）

```bash
git clone https://github.com/FluentRead/fluentread-cloud.git
cd fluentread-cloud
cp .env.example .env && chmod 600 .env
```

编辑 `.env`：使用 `openssl rand -hex 32` 填入 `JWT_SECRET` 和 `OTP_PEPPER`，在 `CORS_ORIGINS` 中指定扩展 ID，配置 SMTP 或 Resend 邮件发信（如需开启管理后台，再生成 24 字节以上的 `ADMIN_TOKEN`），然后启动：

```bash
docker compose up -d --build
```

容器默认监听在 `127.0.0.1:8080`，前置 Caddy 或 Nginx 即可完成 HTTPS 部署，详见 [60 秒快速部署](https://fluentread.github.io/fluentread-cloud/guide/quick-start) 或 [生产部署指南](docs/deployment.md)。

### 方式二：本地开发运行

需要 Go 1.23+（纯 Go 构建，无需 C 编译器）与 Node.js 22+（构建内置前端）：

```bash
# 1. 构建内置 Web 控制台资源
make web-install && make web-build

# 2. 启动开发服务（监听 127.0.0.1:8787，数据库 ./data/dev.db，验证码直接打印到终端）
ADMIN_TOKEN=dev-admin-token-change-me make dev
```

启动后访问 `http://127.0.0.1:8787` 查看状态页，或访问 `http://127.0.0.1:8787/admin` 进入管理后台。

---

## 在 FluentRead 扩展中接入

1. 打开 **FluentRead 设置 → 云备份 → FluentRead 云**。
2. 点击左下角 **⚙**，切换为 **自定义**，粘贴你的服务端地址（例如 `https://cloud.yourdomain.com`）。
3. 通过邮箱验证码登录，设置本地加密口令，即可开启加密多端同步。

---

## 内置 Web 控制台

所有前端资源已内嵌在 Go 二进制中，零外部 CDN 请求，内置浅色/深色主题与中/英文切换：

| 路径 | 访问方式 | 功能说明 |
|---|---|---|
| `/` | 公开状态页 | 节点健康状态、运行时长、一键复制服务地址、零知识加密流程展示与配额说明 |
| `/admin` | 可选（需配置 `ADMIN_TOKEN`） | 运行总览 KPI 与 7/14/30 天统计趋势图、用户管理（搜索/筛选/排序、停用/恢复、独立配额、单设备吊销、重置保险库）、存储维护（SQLite 详情、GC 干跑预览与清理、WAL 检查点、`VACUUM INTO` 备份）、可搜索与导出的审计日志（CSV/JSON）、10 项安全基线自检、带耗时诊断的发信测试 |

> [!NOTE]
> **默认安全关闭**：未设置 `ADMIN_TOKEN` 时，所有 `/api/admin/*` 接口默认关闭（返回 `503`）。即使启用管理后台，也**仅展示密文元数据与配额信息**，绝不接触任何用户明文与密钥。

<details>
<summary>查看更多页面预览（公开状态页、用户配额抽屉、存储维护与审计日志）</summary>
<br />
<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/portal-dark.png" />
    <source media="(prefers-color-scheme: light)" srcset="docs/images/portal-light.png" />
    <img alt="FluentRead Cloud 公开状态页" src="docs/images/portal-light.png" width="88%" />
  </picture>
</p>
<p align="center">
  <img alt="用户元数据与独立配额调整" src="docs/images/admin-users-drawer.png" width="88%" />
</p>
<p align="center">
  <img alt="存储分析与 SQLite 维护" src="docs/images/admin-storage-light.png" width="88%" />
</p>
<p align="center">
  <img alt="安全审计日志与导出" src="docs/images/admin-audit-light.png" width="88%" />
</p>
</details>

---

## 核心环境变量

以下为部署必看的核心配置；所有密钥**仅支持环境变量传入**（禁止通过命令行参数传递）。

| 环境变量 | 生产默认值 | 用途说明 |
|---|---|---|
| `APP_ENV` | `prod` | 运行模式：`dev`、`test` 或 `prod`（启用严格启动自检） |
| `DB_DSN` | *（必填）* | SQLite 数据库路径，如 `/data/fluentread-cloud.db` |
| `JWT_SECRET` | *（必填，≥32B）* | 签发 15 分钟 Access JWT 与后台会话 Cookie |
| `OTP_PEPPER` | *（必填，≥32B）* | 6 位邮箱登录与高危二次验证 OTP 的 HMAC 密钥 |
| `ADMIN_TOKEN` | *（默认关闭）* | 可选 ≥24 字符令牌，设置后启用 `/admin` 管理后台 |
| `CORS_ORIGINS` | *（必填）* | 生产精确来源白名单（扩展 ID 或 HTTPS 域名） |
| `MAILER_MODE` | `resend` | 发信方式：`smtp`（自托管推荐）或 `resend` |
| `TRUSTED_PROXIES` | `""` | 可信反代 CIDR（如 `127.0.0.1/32,::1/128`） |
| `MAX_USER_STORAGE_BYTES` | `512000` (500 KiB) | 默认单用户总存储配额（可在 `/admin` 按用户单独调整） |
| `REGISTRATION_MODE` | `open` | 新用户注册策略：`open`、`allowlist` 或 `closed` |
| `SITE_NAME` / `PUBLIC_URL` | `FluentRead Cloud` | 可选状态页站点名称与对外展示地址 |

完整的环境变量与命令行参数说明请参阅 [官方文档站](https://fluentread.github.io/fluentread-cloud/reference/configuration) 或 [`docs/configuration.md`](docs/configuration.md)，也可直接复制 [`.env.example`](.env.example)。

---

## 详细文档

访问完整交互式官网与文档站：**[fluentread.github.io/fluentread-cloud](https://fluentread.github.io/fluentread-cloud/)**（[English Docs](https://fluentread.github.io/fluentread-cloud/en/)），或直接浏览仓库内文档：

| 文档 | 内容概览 |
|---|---|
| [官方网站与 60 秒快速上手](https://fluentread.github.io/fluentread-cloud/guide/quick-start) | 交互式零知识加密图解、3 步部署切换条与新手指南 |
| [生产部署指南](docs/deployment.md) | Docker Compose、Caddy/Nginx/Traefik HTTPS 反代、systemd、SMTP/Resend 与 SQLite 备份 |
| [完整配置参考](docs/configuration.md) | 全部环境变量、CLI 参数、配额与限流配置说明 |
| [HTTP API 参考](docs/api.md) | 客户端 `/v1/*` 与管理后台 `/api/admin/*` 统计、GC 与导出完整接口列表 |
| [零知识安全架构](docs/security.md) | 端到端加密链路、隐私边界表与纵深防御细节 |
| [安全策略](SECURITY.md) & [贡献指南](CONTRIBUTING.md) | 漏洞私密披露流程与本地开发提交流程 |

---

## 开源协议

基于 [MIT License](LICENSE) 开源。配套浏览器扩展：[FluentRead/FluentRead](https://github.com/FluentRead/FluentRead)。
