# HTTP API 参考

所有 `/v1/*` 与 `/api/admin/*` 接口默认返回统一安全响应头：`Cache-Control: no-store`、`Pragma: no-cache`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer`、`X-Frame-Options: DENY`、`Permissions-Policy`、`X-Permitted-Cross-Domain-Policies` 与 `X-Request-Id`（`prod` 模式下额外附加 `Strict-Transport-Security`）。

错误响应遵循统一结构：

```json
{
  "error": {
    "code": "ERROR_CODE",
    "message": "Human-readable description",
    "details": {}
  }
}
```

---

## 1. 健康探针与公开状态接口

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `GET` | `/healthz` | 无 | 存活探针，返回 `200 {"status":"ok","env":"..."}` |
| `GET` | `/readyz` | 无 | SQLite 就绪探针（带 IP 限流） |
| `GET` | `/api/public/info` | 无 | 公开实例状态信息（不含敏感配置或 `mailer_mode`）：版本、运行状态、运行时长 `uptime_sec`、配额上限、`admin_enabled`、`show_admin_link`（受 `PUBLIC_SHOW_ADMIN_LINK` 控制，生产默认 `false`）、`registration_mode`，以及可选的 `docs_url` 与 `homepage_url` |
| `GET` | `/api/status` | 无 | `/api/public/info` 的兼容别名 |

---

## 2. 客户端认证与账号生命周期（`/v1/auth/*` & `/v1/account`）

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `POST` | `/v1/auth/otp/request` | 无 | 请求 6 位登录验证码（返回 `202 {"expires_in_sec": 600}`） |
| `POST` | `/v1/auth/otp/verify` | 无 | 原子校验 OTP 并签发 Access JWT（15m）+ 可轮转 Refresh Token（30d） |
| `POST` | `/v1/auth/refresh` | Refresh Token | 轮转 Refresh Token（内置 15s 宽限期支持最多 3 个并发标签页；检测到重放将吊销整个会话家族） |
| `POST` | `/v1/auth/step-up/request` | Bearer JWT | 请求限定用途的高危二次验证 OTP（`"vault_reset"` 或 `"account_delete"`） |
| `GET` | `/v1/auth/sessions` | Bearer JWT | 列出当前用户所有活跃设备会话 |
| `DELETE` | `/v1/auth/sessions/{id}` | Bearer JWT | 吊销当前用户拥有的单个设备会话（`204`，非本人返回 `404`） |
| `POST` | `/v1/auth/logout` | Bearer JWT | 退出并吊销当前会话（`204`） |
| `POST` | `/v1/auth/logout-all` | Bearer JWT | 吊销当前用户的全部活跃会话（`204`） |
| `DELETE` | `/v1/account` | Bearer + Step-Up OTP | 永久擦除账号、保险库密文、会话与 OTP 历史（`204`） |

---

## 3. 零知识加密保险库（`/v1/vault/*`）

允许的 `{slot}` 白名单：`settings`、`vocabulary`、`corrections`、`materials`。

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `GET` | `/v1/vault/meta` | Bearer JWT | 获取保险库元数据（`kdf`、`wrapped_vmk`、`vault_version`、各槽位摘要）及 `ETag` |
| `PUT` | `/v1/vault/meta` | Bearer JWT | 初始化保险库（`If-None-Match: *`）或更换加密口令重封装 VMK（`If-Match`） |
| `POST` | `/v1/vault/reset` | Bearer + Step-Up OTP | 清空所有槽位与快照，递增 `next_vault_version`，吊销其他设备会话并发送邮件提醒 |
| `GET` | `/v1/vault/slots/{slot}` | Bearer JWT | 下载不透明密文信封（支持 `If-None-Match` 命中返回 `304`） |
| `PUT` | `/v1/vault/slots/{slot}` | Bearer JWT | 上传规范密文信封（需携带 `X-Vault-Version` 与 `If-Match` / `If-None-Match: *` 并发控制） |
| `DELETE` | `/v1/vault/slots/{slot}` | Bearer JWT | 删除活跃槽位及其历史快照（需携带 `If-Match`，返回 `204`） |
| `GET` | `/v1/vault/quota` | Bearer JWT | 查询当前用户的活跃密文与快照占用字节数及生效配额 |

---

## 4. 管理后台 API（`/api/admin/*`）

::: warning 安全与鉴权要求
未配置 `ADMIN_TOKEN` 时，所有 `/api/admin/*` 接口均返回 `503 ADMIN_DISABLED`。
已启用时，所有写操作（`POST` / `PATCH` / `DELETE`）除携带签名 `HttpOnly; SameSite=Strict` 会话 Cookie 外，均必须携带 `X-Requested-With: FluentRead-Admin` 并通过同源校验。
:::

### 4.1 管理员会话与登录锁定

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `GET` | `/api/admin/session` | 可选 Cookie | 返回 `{ admin_enabled, authenticated, expires_at }` |
| `POST` | `/api/admin/login` | Token + CSRF | 常量时间校验 `ADMIN_TOKEN` 并下发会话 Cookie。按 IP 严格暴力破解锁定：15 分钟内连续 5 次失败返回 `429`（含 `Retry-After`）并记录 `admin_login_locked` |
| `POST` | `/api/admin/logout` | Cookie + CSRF | 吊销当前管理员会话并清除 Cookie（`204`） |
| `GET` | `/api/admin/sessions` | Admin Cookie | 列出所有活跃管理员会话：`{ sessions: [{ id, is_current, ip, user_agent, created_at, last_seen_at, expires_at }], total }` |
| `DELETE` | `/api/admin/sessions/{id}` | Cookie + CSRF | 吊销指定管理员会话（`204`；若为当前会话同步清除 Cookie），记入 `admin_session_revoke` |
| `DELETE` | `/api/admin/sessions` | Cookie + CSRF | 吊销所有其他活跃管理员会话（附带 `?include_current=true` 吊销全部），返回 `{ revoked_count, include_current }`，记入 `admin_sessions_revoke_others` / `admin_sessions_revoke_all` |

### 4.2 运行总览与统计分析

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `GET` | `/api/admin/overview` | Admin Cookie | 查询实例运营总览、运行态、安全姿态与趋势分析。支持 `?days=7\|14\|30`（默认 `14`） |
| `GET` | `/api/admin/analytics` | Admin Cookie | 独立获取指定时间窗（`?days=7\|14\|30`）的统计分析对象，适合图表快速切换时间范围 |

`overview` 与 `analytics` 核心返回结构摘要：
- `stats`：总用户数、`suspended_users`、活跃用户（`active_users_24h` / `active_users_7d` / `active_users_30d`）、`audit_events_24h`、`audit_errors_24h`、SQLite 空间指标（主库/WAL/空闲页、`db_page_size`、`db_page_count`、`db_freelist_count`）、`table_row_counts`、`last_gc_at` / `last_checkpoint_at` / `last_backup_at`，以及附带 `utilization_pct` 和 `status` 的 `top_consumers[]`。
- `analytics`：
  - `days`、`generated_at`、`active_users: { d1, d7, d30 }`
  - `trends[]`：`{ date, new_users, logins, sync_uploads, audit_ok, audit_warn, audit_error }`
  - `quota_buckets[]`：`0-25%` / `25-50%` / `50-80%` / `80-100%` / `100%+` 配额区间用户数与总字节数
  - `audit_summary_window`：`{ total, ok, warn, error, error_rate_pct, top_actions }`

### 4.3 用户与配额管理

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `GET` | `/api/admin/users` | Admin Cookie | 搜索、筛选、排序并分页查询用户密文元数据。查询参数：`q`、`filter`（或 `status` 别名：`all\|active\|suspended\|near_quota\|uninit`）、`sort`（`storage_desc\|storage_asc\|last_active_desc\|created_desc\|snapshots_desc`）、`page`、`limit`。返回 `users`（含 `quota_utilization_pct` 与 `last_active_at`）、`total`、`page`、`limit`、`has_more`、`sort`、`default_quota` |
| `GET` | `/api/admin/users/{id}` | Admin Cookie | 查询单用户安全元数据及最近 20 条审计日志 `recent_audit`。**严格零密文/零密钥暴露**（绝不返回 `ciphertext`、`wrapped_vmk`、`kdf_salt`、`iv_b64`）；`slots[]` 与 `snapshots[]` 附带安全信封证明：`vault_version`、`schema_version`、`sha256_prefix`（12 hex）、`cipher_fingerprint`（8+4 截断 hex）、`is_opaque_ciphertext: true` |
| `PATCH` | `/api/admin/users/{id}/quota` | Cookie + CSRF | 设置单用户独立配额 `quota_bytes`（`64 KiB` ~ `1 GiB`），或传 `null` 恢复全局默认 |
| `PATCH` | `/api/admin/users/{id}/status` | Cookie + CSRF | 停用或恢复用户（`{"status": "active" \| "suspended", "reason"?: "..."}`；停用时立即吊销全部会话；支持便捷别名 `POST /api/admin/users/{id}/suspend` 与 `/unsuspend`） |
| `POST` | `/api/admin/users/{id}/revoke-sessions` | Cookie + CSRF | 立即吊销该用户所有活跃设备会话（可选请求体 `{"reason"?: "..."}`，最多 240 字符） |
| `DELETE` | `/api/admin/users/{id}/sessions/{sessionId}` | Cookie + CSRF | 吊销该用户的单个设备会话（`204`） |
| `POST` | `/api/admin/users/{id}/reset-vault` | Cookie + CSRF | 清空该用户加密保险库并吊销会话（请求体 `{"confirm_email": "<email>", "reason"?: "..."}`；兼容别名 `POST /api/admin/users/{id}/vault/reset`），保留账号与自定义配额 |
| `DELETE` | `/api/admin/users/{id}` | Cookie + CSRF | 永久删除用户并彻底清除所有密文与元数据（`204`，可选 JSON 请求体 `{"reason"?: "..."}`） |

### 4.4 存储分析与数据库维护

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `GET` | `/api/admin/storage` | Admin Cookie | 获取各槽位密文分布、SQLite 详细参数（`journal_mode`、`page_size`、`page_count`、`freelist_count`、`secure_delete`、`file_backed`）、`table_row_counts`、可回收行估算（含 `expired_grace_tokens`、`expired_admin_revoked`、`total_rows`、`estimated_reclaim_bytes`）以及 `maintenance`（最近维护时间与 `estimated_backup_bytes`） |
| `GET` | `/api/admin/maintenance/gc/preview` | Admin Cookie | 垃圾回收干跑预览，返回 `{ dry_run: true, reclaimed, total_rows, estimated_reclaim_bytes, checked_at }` |
| `POST` | `/api/admin/maintenance/gc` | Cookie + CSRF | 立即执行垃圾回收（也支持别名 `POST /api/admin/gc`）；附加 `?dry_run=true` 时仅预览不删除，正式执行返回清理前后的 `db_sizes_before` / `db_sizes_after` 与回收行数 |
| `POST` | `/api/admin/maintenance/checkpoint` | Cookie + CSRF | 执行 `PRAGMA wal_checkpoint(TRUNCATE)` 与 `PRAGMA optimize`，返回操作前后体积（`before` / `after`）与 `reclaimed_wal_bytes` |
| `GET` | `/api/admin/maintenance/backup` | Admin Cookie | 流式下载基于 `VACUUM INTO` 生成的事务一致 SQLite `.db` 备份文件（强制记入 `admin_backup_download` 审计日志，含体积与操作者 IP） |

### 4.5 审计日志、配置与发信测试

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `GET` | `/api/admin/audit` | Admin Cookie | 多条件查询隐私脱敏审计日志。支持参数：`q`（模糊匹配动作/主体/目标/详情）、`actor_type`（或 `actor`：`admin\|user\|system`）、`action`、`status`（`ok\|warn\|failed\|error`，其中 `error` 同时匹配 `error` 与 `failed`）、`from`、`to`（`YYYY-MM-DD` 或 RFC3339）、`page`、`limit`。返回 `entries`、`total`、`page`、`limit`、`has_more` 与 `summary`（按状态统计、`top_actions`、`available_actions`） |
| `GET` | `/api/admin/audit/export` | Admin Cookie | 导出筛选后的审计日志附件。支持 `format=csv\|json`、`limit`（默认/上限 `5000`）及与 `/api/admin/audit` 相同的筛选参数；CSV 内置防公式注入转义，并强制记入 `admin_audit_export` 审计日志 |
| `GET` | `/api/admin/config` | Admin Cookie | 获取脱敏后的只读运行配置（密钥严格仅返回布尔配置状态），含 `runtime.docs_url` / `runtime.homepage_url` 以及 10 项生产安全基线自检清单 `checklist[]` |
| `POST` | `/api/admin/mailer/test` | Cookie + CSRF | 通过当前 SMTP/Resend 配置真实发送测试邮件（带限流），返回 `{ sent, mailer_mode, to, latency_ms, tested_at, diagnostics }`（失败返回 `502` 时也在 `error.details` 中返回非敏感诊断） |
