# 常见问题与排错（FAQ）

本页汇总了自托管部署、扩展接入与日常运维中最常见的问题和排查思路。

---

## 1. 部署与启动类问题

### 容器启动失败并提示 `JWT_SECRET` / `OTP_PEPPER` 或 `CORS_ORIGINS` 无效？
在 `APP_ENV=prod` 模式下，FluentRead Cloud 启用严格的 **Fail-Fast 启动自检**，以下任一条件不满足都会主动拒绝启动：
- `JWT_SECRET` 或 `OTP_PEPPER` 长度小于 32 字节（建议使用 `openssl rand -hex 32`）。
- `CORS_ORIGINS` 为空、包含通配符 `*` 或包含非 HTTPS 的 `http://` 来源。
- `DB_DSN` 为空或指向 `:memory:`。
- `MAILER_MODE` 未设为 `smtp` 或 `resend`（生产环境禁止 `console` / `stub`）。
- 设置了 `ADMIN_TOKEN` 但长度小于 24 字符。
- `TRUSTED_PROXIES` 包含 `0.0.0.0/0` 或 `::/0`。

使用 `docker compose logs fluentread-cloud` 即可看到具体的哪一项配置未通过校验。

### `ADMIN_TOKEN` 放在命令行参数里为什么无效？
为了防止密钥通过 `ps` 或 `/proc/<pid>/cmdline` 泄露，**所有密钥均强制仅支持环境变量传入**（`JWT_SECRET`、`OTP_PEPPER`、`ADMIN_TOKEN`、`SMTP_PASS`、`MAILER_API_KEY`），不接受任何 CLI Flag。

---

## 2. 扩展连接与 CORS 问题

### 浏览器扩展提示网络错误或 CORS 被拦截？
1. 确认扩展中填写的 URL 与你的实际 HTTPS 域名一致，且不含多余后缀路径（例如 `https://cloud.yourdomain.com`，不要加 `/v1`）。
2. 检查 `.env` 中的 `CORS_ORIGINS` 是否与当前浏览器的扩展 ID **完全一致**（包括 `chrome-extension://` 或 `moz-extension://` 前缀）。
3. 注意：Chrome 商店版、Edge 商店版与本地解压加载版的扩展 ID 各不相同，多个来源请用英文逗号分隔。
4. 修改 `.env` 后请执行 `docker compose up -d` 让环境变量生效。

---

## 3. 邮箱验证码（OTP）发信问题

### 点击发送验证码后收不到邮件？
1. 如果你启用了管理后台，打开 `/admin` → **安全与配置** → **发信测试（Test Mailer）**，直接向自己的邮箱发送测试邮件，界面会返回耗时与详细诊断（TLS 模式、主机端口、错误原因）。
2. 检查 SMTP 端口：FluentRead Cloud **拒绝明文 SMTP**，仅允许 `587`（STARTTLS）或 `465`（隐式 TLS）。
3. 检查垃圾邮件箱，并确保 `MAILER_FROM` 与你的 SMTP 发信账号/Resend 已验证域名一致。
4. 检查是否触发了频率限制：同一邮箱默认冷却 `60` 秒、每小时最多 `5` 封、全实例每小时默认上限 `60` 封（可通过环境变量调整）。

---

## 4. 反向代理与限流问题

### 所有用户的请求好像被当成同一个 IP 限流了？
这通常是因为反向代理没有正确配置 `TRUSTED_PROXIES`：
- 当 FluentRead Cloud 运行在 Docker 容器中、而 Caddy / Nginx 运行在宿主机时，容器看到的 TCP 对端地址通常是 Docker 网桥网关（如 `172.17.0.1` 或 `172.18.0.1`）。
- 如果该网段不在 `TRUSTED_PROXIES` 中，服务端出于防伪造原则会忽略 `X-Forwarded-For`，导致所有请求落入同一个限流桶。
- 解决方法：在 `.env` 中加入你的宿主机/网桥网段（例如 `TRUSTED_PROXIES=127.0.0.1/32,::1/128,172.16.0.0/12`），并确保反代正确传递 `X-Forwarded-For` 头。

---

## 5. 加密口令、配额与数据恢复

### 忘记了同步加密口令，管理员能帮我找回吗？
**不能。** FluentRead Cloud 采用真正的零知识端到端加密，口令与密钥从未上传到服务端，任何人（包括实例管理员）都无法恢复明文口令。
- 如果你在某台已登录设备的浏览器扩展中仍保留本地数据，可以通过 **重置云端保险库（Reset Vault）** 清空云端旧密文，再用新口令重新同步上传。

### 同步时提示超出存储配额怎么办？
- 默认单用户配额为 `500 KiB`（`512000` 字节），每次写入前服务端会自动按时间顺序裁剪最早的历史快照，尽可能为新数据腾出空间。
- 如果你的词书或学习素材体积较大，实例管理员可以在 `/admin` → **用户管理** 中打开你的用户抽屉，单独将你的配额调高（最高支持 `1 GiB`），也可以通过环境变量调大全局 `MAX_USER_STORAGE_BYTES` 与 `MAX_PAYLOAD_BYTES`。

### 怎么安全备份和迁移整个服务的数据？
因为 SQLite 运行在 `WAL` 模式，**切勿在服务运行期间直接用 `cp` 拷贝 `.db` 文件**。推荐使用以下任一安全方式：
1. 在 `/admin` → **存储与维护** 中点击 **下载在线备份（`VACUUM INTO`）**。
2. 在命令行使用 SQLite 在线备份或先停止容器后打包整个 `/data` 卷，详见 [生产部署与运维](/reference/deployment#备份与恢复)。
