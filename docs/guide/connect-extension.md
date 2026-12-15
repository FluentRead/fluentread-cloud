# 连接 FluentRead 浏览器扩展

服务端部署并开启 HTTPS 后，只需 4 步即可将 FluentRead 浏览器扩展连接到你的私有云实例。

---

## 准备工作：确认扩展来源已加入 `CORS_ORIGINS`

在生产模式（`APP_ENV=prod`）下，服务端仅允许 `CORS_ORIGINS` 中明确列出的扩展或 HTTPS 来源访问同步接口：

- **Chrome / Edge / Brave**：打开 `chrome://extensions`（或 `edge://extensions`），开启右上角 **开发者模式**，找到 FluentRead 扩展并复制 32 位 ID，配置为：
  ```dotenv
  CORS_ORIGINS=chrome-extension://abcdefghijklmnopabcdefghijklmnop
  ```
- **Firefox**：打开 `about:debugging#/runtime/this-firefox`，找到 FluentRead 的 **内部 UUID（Internal UUID）**，配置为：
  ```dotenv
  CORS_ORIGINS=moz-extension://12345678-1234-1234-1234-123456789abc
  ```
- **同时使用多个浏览器**：使用英文逗号分隔多个来源即可，例如：
  ```dotenv
  CORS_ORIGINS=chrome-extension://<chrome-id>,moz-extension://<firefox-uuid>
  ```

::: tip 无需为 Web 控制台单独添加 CORS
内置的公开状态页（`/`）和管理后台（`/admin`）与服务端同源，不需要额外写入 `CORS_ORIGINS`。
:::

---

## 第 1 步：填写自定义服务端地址

1. 在浏览器中打开 **FluentRead 扩展设置页 → 云备份 → FluentRead 云**。
2. 点击同步面板左下角的 **⚙（设置）** 图标。
3. 将服务端点切换为 **自定义（Custom）**。
4. 粘贴你的服务端 HTTPS 地址（例如 `https://cloud.yourdomain.com`，可直接在你的状态页 `/` 一键复制）。

## 第 2 步：无密码邮箱验证码登录

1. 输入你的邮箱地址并点击 **发送验证码**。
2. 前往邮箱查收 6 位数字验证码（有效期 10 分钟，同邮箱默认冷却 60 秒）。
3. 输入验证码完成登录。

登录成功后，扩展会自动获取：
- **Access Token**：有效期 15 分钟，自动无感刷新。
- **Rotating Refresh Token**：有效期 30 天（会话最长生命周期 90 天），每次刷新自动轮转。

::: info 注册准入策略提示
如果管理员将 `REGISTRATION_MODE` 设为 `allowlist`（白名单）或 `closed`（关闭注册），未在允许列表中的新邮箱将无法注册，但已存在的活跃账号始终可以正常登录。
:::

## 第 3 步：设置本地同步加密口令

首次登录时，扩展会要求你设置一个 **同步加密口令（Sync Passphrase）**：

1. 建议使用 **至少 12 位以上的高强度口令**，并妥善保存在密码管理器中。
2. 扩展会在浏览器本地使用 `PBKDF2-SHA256`（60 万次迭代）派生密钥，生成并封装保险库主密钥（VMK），然后仅将加密后的 `wrapped_vmk` 上传到服务器。
3. **请牢记该口令**：因为服务端采用零知识架构，**服务端与管理员均无法为你找回或重置明文口令**。

## 第 4 步：多设备同步与日常管理

### 在新设备上接入
1. 在另一台设备的 FluentRead 扩展中填写同一个自定义服务端地址。
2. 使用**相同的邮箱**完成验证码登录。
3. 输入你之前设置的**同步加密口令**，扩展即可在本地解密并拉取所有云端槽位数据（设置、API Key、生词本、纠错与素材）。

### 更改同步口令
在扩展的云备份设置中可以随时修改同步口令。该操作通过 `PUT /v1/vault/meta` 仅重新封装主密钥（VMK），不会丢失或重传所有历史数据。

### 管理已登录设备
在扩展设置中可以查看当前账号的所有活跃设备会话，并随时吊销不再使用的旧设备（或一键退出全部设备）。

### 忘记口令怎么办？
如果彻底遗忘了同步口令，你仍可以保留账号并重新开始：
1. 在扩展中发起 **重置云端保险库（Reset Vault）**。
2. 服务端会发送一封独立用途（`vault_reset`）的二次验证邮箱验证码。
3. 验证通过后，服务端清空旧密文槽位、递增保险库版本号并吊销其他设备会话，随后你可以设置全新的同步口令并重新上传当前本地配置。
