# 管理后台使用指南

FluentRead Cloud 内置了一套遵循 FluentRead `DESIGN.md` 设计规范的零知识管理控制台（`/admin`），所有前端资源直接编译进 Go 二进制中，零外部 CDN 请求。

::: warning 默认安全关闭
只有当你通过环境变量设置了强随机 `ADMIN_TOKEN`（生产环境要求 ≥ 24 字符）时，`/admin` 与 `/api/admin/*` 接口才会启用；未设置时所有管理接口统一返回 `503 ADMIN_DISABLED`。
:::

---

## 1. 登录安全、暴力锁定与隐私遮罩

1. 访问 `https://cloud.yourdomain.com/admin` 并输入 `ADMIN_TOKEN` 登录。
2. **暴力破解锁定**：同一客户端 IP 在 15 分钟内连续失败 **5 次**后，服务端自动返回 `429 Too Many Requests`（附带 `Retry-After` 头）并记入 `admin_login_locked` 审计告警；成功登录后立即清零计数。
3. **会话隔离与 CSRF 防护**：常量时间 SHA-256 比对令牌，签发 `HttpOnly; SameSite=Strict` 会话 Cookie（默认 8 小时）；所有写操作强制校验 `X-Requested-With: FluentRead-Admin` 与同源 `Origin`。
4. **隐私遮罩（Privacy Mask，默认开启）**：顶部栏内置一键「隐私遮罩」开关（默认启用并保存在当前 `sessionStorage`），自动对总览排行、用户列表与审计日志中的邮箱和敏感标识进行脱敏（如 `al***@fluentread.dev`），避免运维演示或截屏时意外泄露用户隐私。在单用户抽屉内也可按需临时显隐当前邮箱。

::: tip 生产环境公开状态页默认隐藏后台入口
生产模式默认 `PUBLIC_SHOW_ADMIN_LINK=false`（兼容旧变量 `PORTAL_SHOW_ADMIN_LINK`），公开状态页 `/` 不会向普通扩展用户展示管理后台链接；运维人员始终可直接访问 `/admin`，或在需要时将 `PUBLIC_SHOW_ADMIN_LINK` 设为 `true`。
:::

---

## 2. 运行总览与统计分析（Overview）

聚焦高信号核心指标，去除低频噪音：

- **4 项核心 KPI 卡片**：注册账户（含 7 日活跃与停用提示）、加密存储占用与全局配额条、24 小时密文同步与活跃设备数、服务与审计健康状态（24h 异常率）。
- **交互式趋势图（`7d` / `14d` / `30d`）**：每日密文同步、登录与新注册趋势，以及配额利用率区间分布（`0-25%` 至 `100%+`）与可点击的 Top 存储用户排行（遵循隐私遮罩）。

---

## 3. 用户、配额与零知识密文信封检查器（Users & Quotas）

- **检索、筛选与排序**：按邮箱搜索（快捷键 `/`）、按状态筛选（全部 / 活跃 / 已停用 / 接近配额 / 未初始化）、按存储占用、最近活跃、注册时间或快照数排序。
- **清晰单位配额控制**：内置 `500 KB`、`1 MB`、`2 MB`、`5 MB`、`10 MB`、`25 MB` 快捷预设及支持 `KB / MB` 单位切换的整数输入框，告别小数显示误差。
- **零知识密文信封检查器（ZK Envelope Inspector）**：在用户抽屉中点击任意同步槽位（`settings`、`vocabulary`、`corrections`、`materials`），可核验其安全元数据：
  - `schema_version`、`revision`、`etag`、`byte_size`、`updated_at`
  - `sha256_prefix`（SHA-256 前 12 位十六进制）与 `cipher_fingerprint`（严格截断为前 8 位 + `...` + 后 4 位）
  - **绝不返回**原始密文、`kdf_salt` 或 `wrapped_vmk`，杜绝管理会话泄露导致离线 GPU 爆破。
- **高危操作原因留痕（Operator Reason）**：执行「停用/恢复账号」、「重置用户保险库」、「吊销全部会话」或「永久删除用户」时，可在确认弹窗中填写可选的运维原因（最多 240 字符），该原因将自动写入审计日志详情以便事后溯源。
- **单设备吊销与近期审计**：查看并吊销单个设备会话，同时在抽屉底部查阅该用户最近 20 条审计事件。

---

## 4. 存储维护与在线备份安全规范（Storage & Cleanup）

- **高频维护外露**：首屏聚焦三项核心运维动作——各槽位密文占比、数据最小化垃圾回收（先 **干跑预览 Dry-Run** 查看可清理行数与估算体积，确认后再执行清理）、WAL 检查点（`PRAGMA wal_checkpoint(TRUNCATE)` 并展示回收前后差值）与 `VACUUM INTO` 在线备份。
- **在线备份安全提醒与审计留痕**：
  - 点击下载 `VACUUM INTO` 备份前，界面会弹出安全风险提示，提醒运维人员：**SQLite 备份文件包含用户邮箱、封装主密钥（`wrapped_vmk`）、KDF 盐值与完整密文**，下载后务必妥善加密离线保管（如使用 `age` 或 GPG 加密）并避免落盘到不安全共享目录。
  - 每次备份下载都会强制记录 `admin_backup_download` 审计事件（包含文件大小与操作者 IP）。
- **低频底层诊断收拢**：SQLite 页大小、空闲页（Freelist）分布与各数据库表行数默认折叠在单行 **「数据库底层诊断」** 区域中，按需展开查看。

---

## 5. 安全治理、管理员会话与审计日志（Security & Audit）

- **隐私脱敏审计日志与留痕导出**：
  - 支持全文检索（`q`）、主体类型（`admin` / `user` / `system`）、动作、状态与时间范围筛选，展示运维原因（`reason`）并遵循隐私遮罩。
  - 导出 CSV 或 JSON 时（CSV 内置防公式注入转义），服务端会自动记录一条 `admin_audit_export` 审计事件（含格式、筛选条件与导出行数）。
- **活跃管理员会话管理（Active Admin Sessions）**：
  - 在「安全与配置」页签中列出当前所有活跃管理员会话（是否当前会话、客户端 IP、User-Agent、登录时间、最近活跃与过期时间）。
  - 支持吊销指定单个会话（`admin_session_revoke`），或一键踢出所有其他管理员会话（`admin_sessions_revoke_others`）。
- **10 项安全基线自检清单与运行态信息**：集中展示生产模式、密钥强度、HTTPS `PUBLIC_URL`、CORS 锁定、SMTP/Resend 发信、可信反代、SQLite 加固、后台 Janitor 与注册策略等 10 项核查结果，以及版本号、Go 版本与运行时长。
- **在线发信测试（Test Mailer）**：发送真实测试邮件，展示端到端耗时（`latency_ms`）与非敏感 TLS/SMTP 诊断信息。
