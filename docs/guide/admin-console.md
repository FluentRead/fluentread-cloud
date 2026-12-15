# 管理后台使用指南

FluentRead Cloud 内置了一套完全自包含的现代化管理控制台（`/admin`），所有前端资源直接编译进 Go 二进制中，无需额外启动前端服务，也无需连接外部 CDN。

::: warning 默认安全关闭
只有当你通过环境变量设置了强随机 `ADMIN_TOKEN`（生产环境要求 ≥ 24 字符）时，`/admin` 与 `/api/admin/*` 接口才会启用；未设置时所有管理接口统一返回 `503 ADMIN_DISABLED`。
:::

---

## 1. 登录与会话安全

1. 访问 `https://cloud.yourdomain.com/admin`。
2. 输入你在 `.env` 中配置的 `ADMIN_TOKEN` 完成登录。
3. 服务端使用常量时间 SHA-256 比对令牌，并签发带 `HttpOnly; SameSite=Strict` 属性的加密会话 Cookie（默认有效期 8 小时）。
4. 所有管理写操作均强制校验 `X-Requested-With: FluentRead-Admin` 与同源 `Origin`，防止 CSRF 攻击。

::: tip 在公开状态页显示入口
生产环境默认 `PORTAL_SHOW_ADMIN_LINK=false`，不会在公开状态页 `/` 暴露后台链接；你可以直接访问 `/admin`，或在 `.env` 中将其设为 `true`。
:::

---

## 2. 运行总览与统计分析（Overview & Analytics）

总览页帮助你一眼掌握实例运行健康度与增长趋势：

- **核心 KPI 卡片**：总用户数、活跃用户（24h / 7d / 30d）、已停用账号数、已用总存储空间、当前活跃设备会话数、24 小时审计事件与异常数。
- **交互式时间趋势图（支持切换 7 天 / 14 天 / 30 天）**：
  - 每日新增用户（`new_users`）
  - 每日登录次数（`logins`）
  - 每日密文同步上传次数（`sync_uploads`）
  - 每日审计状态分布（`ok` / `warn` / `error`）
- **配额利用率分布与 Top 用户排行**：按 `0-25%`、`25-50%`、`50-80%`、`80-100%`、`100%+` 区间展示存储水位，快速识别接近配额上限的账号。
- **SQLite 与运行态健康**：实时展示进程运行时长（Uptime）、Go 与应用版本、SQLite 主文件 / WAL / 空闲页（Freelist）体积以及最近一次 GC / Checkpoint / 备份时间。

---

## 3. 用户与配额管理（Users & Quotas）

在用户列表中，管理员可以高效检索和管理所有注册账号（始终遵循零知识原则，仅可见邮箱、状态、会话与密文字节数）：

- **搜索、筛选与排序**：
  - 按邮箱关键字搜索（`q`）。
  - 按状态筛选：全部、活跃（`active`）、已停用（`suspended`）、接近配额（`near_quota`）、未初始化保险库（`uninit`）。
  - 支持多维度排序：存储占用从高到低/从低到高、最近活跃时间、注册时间、快照数量。
- **单用户详情抽屉（User Drawer）**：点击任意用户即可展开完整密文元数据与操作面板：
  - **独立配额覆盖**：在 `64 KiB` ~ `1 GiB` 之间为该用户设置专属配额，或恢复为全局默认配额。
  - **停用 / 恢复账号**：停用账号时会**立即吊销其所有活跃设备会话**并阻止登录与同步。
  - **单设备会话吊销 / 全部吊销**：查看用户的每台登录设备（设备名称、平台、最后活跃时间），按需踢下线。
  - **重置用户保险库**：清空该用户的密文槽位并吊销会话，同时保留账号与自定义配额（需输入用户邮箱二次确认）。
  - **永久删除用户**：彻底清除账号、密文、快照、会话与 OTP 记录（需二次确认）。
  - **近期用户审计记录**：直接查看该用户最近 20 条审计日志，便于排障。

---

## 4. 存储与维护（Storage & Maintenance）

面向 SQLite 单文件数据库的专业在线运维工具：

- **各槽位密文占比**：直观查看 `settings`、`vocabulary`、`corrections`、`materials` 四个槽位的存储分布，以及数据库各核心表行数与 SQLite 页配置（`journal_mode`、`page_size`、`page_count`、`freelist_count`、`secure_delete`）。
- **垃圾回收（GC）干跑预览与执行**：
  - 先点击 **预览可清理项（Dry-Run）**，查看即将回收的过期 OTP、过期会话、宽限期令牌、过期幂等键与 30 天前审计日志的行数与估算空间。
  - 确认无误后点击 **立即执行 GC**，对比清理前后的数据库体积变化。
- **WAL 检查点（Checkpoint & Optimize）**：在线执行 `PRAGMA wal_checkpoint(TRUNCATE)` 与 `PRAGMA optimize`，回收膨胀的 `.db-wal` 文件并展示释放字节数。
- **一键在线备份（`VACUUM INTO`）**：点击即可流式下载一份事务一致的干净 SQLite `.db` 快照文件（所有下载行为自动记入审计日志）。

---

## 5. 安全、审计日志与发信测试（Security & Audit）

- **隐私脱敏审计日志**：
  - 支持按关键字（`q`）、主体类型（`admin` / `user` / `system`）、动作（`action`）、状态（`ok` / `warn` / `failed` / `error`）与日期范围（`from` ~ `to`）多条件检索。
  - 顶部展示筛选结果的事件汇总统计与高频动作排行。
  - 支持 **一键导出 CSV 或 JSON**（CSV 导出内置防公式注入转义）。
- **只读运行配置与安全就绪清单（Security Checklist）**：
  - 实时核查 10 项生产安全基线（`prod_mode`、`secrets_hardened`、`admin_token`、`https_public_url`、`cors_pinned`、`mailer_production`、`trusted_proxies`、`sqlite_hardened`、`janitor_active`、`registration_policy`），用 `pass / warn / fail` 明确标示风险项。
  - 所有敏感密钥严格脱敏，仅显示是否已配置。
- **在线发信测试（Test Mailer）**：输入任意收件邮箱即可真实触发一次 SMTP/Resend 发信，返回耗时（`latency_ms`）与非敏感连接诊断信息（发信模式、SMTP 主机/端口、TLS 模式、认证状态），第一时间排查邮件配置问题。
