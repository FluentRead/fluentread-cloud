# Connect FluentRead Extension

Once your FluentRead Cloud server is live over HTTPS, pairing the FluentRead browser extension takes four simple steps.

---

## Prerequisite: Pin Your Extension Origin in `CORS_ORIGINS`

In `prod` mode, FluentRead Cloud enforces exact CORS origin matching (no `*` wildcards):

- **Chrome / Edge / Brave**: Open `chrome://extensions` (or `edge://extensions`), enable **Developer mode**, copy the 32-character FluentRead ID, and configure:
  ```dotenv
  CORS_ORIGINS=chrome-extension://abcdefghijklmnopabcdefghijklmnop
  ```
- **Firefox**: Open `about:debugging#/runtime/this-firefox`, copy FluentRead's **Internal UUID**, and configure:
  ```dotenv
  CORS_ORIGINS=moz-extension://12345678-1234-1234-1234-123456789abc
  ```
- **Multiple Browsers**: Separate origins with commas:
  ```dotenv
  CORS_ORIGINS=chrome-extension://<chrome-id>,moz-extension://<firefox-uuid>
  ```

::: tip Built-in Web Console Needs No Extra CORS Entry
The embedded Status Portal (`/`) and Admin Console (`/admin`) are served same-origin and work automatically without adding your domain to `CORS_ORIGINS`.
:::

---

## Step 1: Enter Your Custom Server URL

1. Open **FluentRead Options → Cloud Backup → FluentRead Cloud**.
2. Click the **⚙ (gear)** icon in the bottom-left corner of the sync card.
3. Switch the endpoint preset to **Custom**.
4. Paste your server HTTPS URL (e.g., `https://cloud.yourdomain.com`, copyable in one click from your `/` Status Portal).

## Step 2: Sign In with Passwordless Email OTP

1. Enter your email address and request a verification code.
2. Check your inbox for the 6-digit OTP (valid for 10 minutes, 60-second resend cooldown by default).
3. Submit the code to sign in.

The extension receives:
- **Access JWT** (15-minute TTL, transparently refreshed).
- **Rotating Refresh Token** (30-day TTL, 90-day hard session lifetime).

::: info Registration Policies
If the server operator configured `REGISTRATION_MODE=allowlist` or `closed`, non-allowlisted new emails cannot register, while existing active users can always sign in normally.
:::

## Step 3: Set Your Local Sync Passphrase

On first sign-in, the extension prompts you to create a **Sync Passphrase**:

1. Choose a strong passphrase (12+ characters recommended) and save it in your password manager.
2. Locally inside the browser, FluentRead runs `PBKDF2-SHA256` (600,000 iterations) to derive a KEK, generates a random 256-bit Vault Master Key (VMK), wraps it with `AES-256-GCM`, and uploads only the opaque `wrapped_vmk`.
3. **Safeguard this passphrase**: Because FluentRead Cloud is strictly zero-knowledge, **neither the server nor any administrator can recover a forgotten passphrase**.

## Step 4: Multi-Device Sync & Recovery

### Pair a Second Device
1. Set the same Custom Server URL in FluentRead on your second machine.
2. Sign in with the **same email address** via OTP.
3. Enter your **Sync Passphrase** to unwrap the VMK locally and download all encrypted slots (`settings`, `vocabulary`, `corrections`, `materials`).

### Rotating Your Passphrase
You can change your passphrase anytime from FluentRead's Cloud Backup settings. This calls `PUT /v1/vault/meta` to re-wrap the VMK without re-uploading or losing your encrypted slots.

### Managing Devices
Inspect active device sessions and revoke lost or old devices anytime from the extension settings.

### What If I Forget My Passphrase?
If you lose your passphrase permanently, you can still reset your cloud vault while keeping your account:
1. Trigger **Reset Cloud Vault** from the extension.
2. Complete the purpose-bound (`vault_reset`) Step-Up Email OTP verification.
3. The server wipes old ciphertext slots, increments the vault version, and revokes other sessions — allowing you to initialize a fresh passphrase and upload your current local data.
