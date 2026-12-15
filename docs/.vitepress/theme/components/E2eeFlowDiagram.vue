<script setup lang="ts">
import { computed, ref } from 'vue'

const props = withDefaults(defineProps<{ lang?: 'zh' | 'en' }>(), { lang: 'zh' })
const isEn = computed(() => props.lang === 'en')

const activeStep = ref(0)

const steps = computed(() =>
  isEn.value
    ? [
        {
          id: 'kdf',
          badge: 'Step 1 · Browser Only',
          title: 'Key Derivation (PBKDF2)',
          short: 'Passphrase + 32B Salt → KEK',
          zone: 'client',
          summary:
            'Your sync passphrase never leaves the browser. The extension derives a 256-bit Key Encryption Key (KEK) locally using PBKDF2-SHA256 with 600,000 iterations and a random 32-byte salt.',
          specs: ['PBKDF2-SHA256', '600,000 iterations', '32-byte random salt', 'Web Crypto API'],
          serverSees: 'Salt + iteration count only (never the passphrase or KEK)',
        },
        {
          id: 'vmk',
          badge: 'Step 2 · Browser Only',
          title: 'Vault Master Key Wrapping',
          short: 'Random 256-bit VMK → AES-GCM Wrap',
          zone: 'client',
          summary:
            'A random 256-bit Vault Master Key (VMK) is generated locally and wrapped with the KEK via AES-256-GCM. Changing your passphrase only re-wraps the VMK without re-encrypting every slot.',
          specs: ['256-bit random VMK', 'AES-256-GCM wrap', 'Passphrase rotation ready', 'Zero plaintext key'],
          serverSees: 'Opaque wrapped_vmk ciphertext blob',
        },
        {
          id: 'hkdf',
          badge: 'Step 3 · Per-Upload',
          title: 'Per-Upload HKDF Subkey & Envelope',
          short: 'HKDF-SHA256 → AES-256-GCM + AAD',
          zone: 'client',
          summary:
            'Every slot upload derives an independent 256-bit content key via HKDF-SHA256, then encrypts your settings, API keys, and vocabulary with AES-256-GCM (12-byte IV + Authenticated Associated Data binding slot & vault version).',
          specs: ['HKDF-SHA256 per upload', 'AES-256-GCM (12B IV)', 'AAD binds slot + version', 'Canonical JSON schema'],
          serverSees: 'Canonical ciphertext envelope, byte size, and revision ETag',
        },
        {
          id: 'server',
          badge: 'Step 4 · FluentRead Cloud',
          title: 'Zero-Knowledge Storage & Sync',
          short: 'Go 1.23 API → SQLite WAL (0600)',
          zone: 'server',
          summary:
            'FluentRead Cloud strictly validates schema, ETag concurrency (CAS), and per-user quotas before persisting opaque ciphertext in hardened SQLite (WAL + secure_delete=ON + 0600 permissions). Even full server/admin access yields zero plaintext.',
          specs: ['Optimistic CAS (ETag)', 'SQLite WAL + secure_delete', 'RAM-only rate-limit IPs', 'Auto snapshot pruning'],
          serverSees: 'Zero plaintext · Metadata & ciphertext only',
        },
      ]
    : [
        {
          id: 'kdf',
          badge: '第 1 步 · 仅浏览器本地',
          title: '本地密钥派生（PBKDF2）',
          short: '同步口令 + 32B 随机盐 → KEK',
          zone: 'client',
          summary:
            '你的同步口令永不离开浏览器内存。FluentRead 扩展使用 Web Crypto API，结合 32 字节随机盐与 600,000 次 PBKDF2-SHA256 迭代，在本地派生出 256 位密钥加密密钥（KEK）。',
          specs: ['PBKDF2-SHA256', '600,000 次迭代', '32 字节随机盐', '原生 Web Crypto'],
          serverSees: '仅可见盐值与迭代参数（绝不可见口令或 KEK）',
        },
        {
          id: 'vmk',
          badge: '第 2 步 · 仅浏览器本地',
          title: '保险库主密钥封装（VMK）',
          short: '256 位随机 VMK → AES-GCM 封装',
          zone: 'client',
          summary:
            '扩展在本地生成 256 位随机保险库主密钥（VMK），并使用 KEK 通过 AES-256-GCM 封装。后续修改同步口令时只需重新封装 VMK，无需重加密全部业务数据。',
          specs: ['256 位随机 VMK', 'AES-256-GCM 封装', '支持无损更换口令', '零明文密钥传输'],
          serverSees: '仅存储不可解密的 wrapped_vmk 密文块',
        },
        {
          id: 'hkdf',
          badge: '第 3 步 · 每次上传独立密钥',
          title: 'HKDF 子密钥与密文信封',
          short: 'HKDF-SHA256 → AES-256-GCM + AAD',
          zone: 'client',
          summary:
            '每次上传同步数据时，基于 VMK 通过 HKDF-SHA256 派生独立 256 位内容密钥，再使用 AES-256-GCM（12 字节随机 IV + AAD 绑定槽位与保险库版本）加密配置、API Key 与生词本。',
          specs: ['每次上传独立 HKDF 子密钥', 'AES-256-GCM (12B IV)', 'AAD 绑定槽位防篡改', '严格规范 JSON 信封'],
          serverSees: '仅可见规范密文信封、字节数与并发控制 ETag',
        },
        {
          id: 'server',
          badge: '第 4 步 · FluentRead Cloud',
          title: '零知识存储与多端同步',
          short: 'Go 1.23 API → 加固 SQLite (0600)',
          zone: 'server',
          summary:
            '服务端仅校验信封结构、ETag 乐观锁并发与用户配额，将不透明密文落盘到加固 SQLite（WAL 模式 + secure_delete=ON + 0600 权限）。即便管理员登录后台也无法还原任何明文。',
          specs: ['ETag 乐观锁防覆盖', 'SQLite WAL + 安全覆写', '客户端 IP 仅驻留内存', '超额前自动裁剪旧快照'],
          serverSees: '零明文 · 仅元数据与密文',
        },
      ],
)

const current = computed(() => steps.value[activeStep.value])
</script>

<template>
  <div class="e2ee-wrap">
    <!-- Interactive Visual Pipeline -->
    <div class="e2ee-pipeline">
      <div class="e2ee-zone e2ee-zone-client">
        <div class="e2ee-zone-header">
          <span class="e2ee-zone-dot client"></span>
          <span>{{ isEn ? 'FluentRead Browser Extension (Trusted Zone)' : 'FluentRead 浏览器扩展（本地可信区）' }}</span>
          <span class="e2ee-zone-tag">{{ isEn ? 'Plaintext & Keys Stay Here' : '明文与密钥绝不离开' }}</span>
        </div>
        <div class="e2ee-nodes">
          <button
            v-for="(step, idx) in steps.slice(0, 3)"
            :key="step.id"
            type="button"
            class="e2ee-node"
            :class="{ active: activeStep === idx }"
            @click="activeStep = idx"
          >
            <span class="e2ee-node-num">0{{ idx + 1 }}</span>
            <span class="e2ee-node-title">{{ step.title }}</span>
            <span class="e2ee-node-short">{{ step.short }}</span>
          </button>
        </div>
      </div>

      <div class="e2ee-boundary" aria-hidden="true">
        <div class="e2ee-boundary-line"></div>
        <span class="e2ee-boundary-pill">HTTPS · TLS</span>
        <div class="e2ee-boundary-line"></div>
      </div>

      <div class="e2ee-zone e2ee-zone-server">
        <div class="e2ee-zone-header">
          <span class="e2ee-zone-dot server"></span>
          <span>{{ isEn ? 'FluentRead Cloud (Zero-Knowledge Server)' : 'FluentRead Cloud（零知识服务端）' }}</span>
          <span class="e2ee-zone-tag muted">{{ isEn ? 'Ciphertext Only' : '仅存密文与元数据' }}</span>
        </div>
        <div class="e2ee-nodes single">
          <button
            type="button"
            class="e2ee-node server-node"
            :class="{ active: activeStep === 3 }"
            @click="activeStep = 3"
          >
            <span class="e2ee-node-num">04</span>
            <span class="e2ee-node-title">{{ steps[3].title }}</span>
            <span class="e2ee-node-short">{{ steps[3].short }}</span>
          </button>
        </div>
      </div>
    </div>

    <!-- Active Step Inspector -->
    <div class="e2ee-detail">
      <div class="e2ee-detail-main">
        <span class="e2ee-detail-badge" :class="current.zone">{{ current.badge }}</span>
        <h4>{{ current.title }}</h4>
        <p>{{ current.summary }}</p>
        <div class="e2ee-specs">
          <span v-for="spec in current.specs" :key="spec" class="e2ee-spec-chip">{{ spec }}</span>
        </div>
      </div>
      <div class="e2ee-detail-visibility">
        <div class="e2ee-vis-label">{{ isEn ? 'Server & Admin Visibility' : '服务端与管理后台可见范围' }}</div>
        <div class="e2ee-vis-value">{{ current.serverSees }}</div>
        <div class="e2ee-vis-hint">
          {{
            isEn
              ? 'Click any stage above to inspect the exact cryptographic guarantee.'
              : '点击上方任意环节，查看完整的密码学边界与零知识保证。'
          }}
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.e2ee-wrap {
  background: var(--frc-surface);
  border: 1px solid var(--frc-line);
  border-radius: 20px;
  padding: 24px;
  box-shadow: var(--frc-shadow-md);
}

.e2ee-pipeline {
  display: grid;
  grid-template-columns: minmax(0, 2.35fr) auto minmax(0, 1fr);
  gap: 16px;
  align-items: stretch;
}

.e2ee-zone {
  border-radius: 16px;
  padding: 16px;
  border: 1px solid var(--frc-line);
  background: var(--frc-surface-soft);
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.e2ee-zone-client {
  border-color: var(--frc-brand-border);
  background: linear-gradient(180deg, var(--frc-brand-soft) 0%, var(--frc-surface-soft) 100%);
}

.e2ee-zone-header {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 13px;
  font-weight: 700;
  color: var(--frc-ink);
}

.e2ee-zone-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}

.e2ee-zone-dot.client {
  background: var(--frc-brand);
}

.e2ee-zone-dot.server {
  background: var(--frc-success);
}

.e2ee-zone-tag {
  margin-left: auto;
  font-size: 11.5px;
  font-weight: 600;
  padding: 3px 9px;
  border-radius: 999px;
  background: var(--frc-surface);
  color: var(--frc-brand-strong);
  border: 1px solid var(--frc-brand-border);
}

.e2ee-zone-tag.muted {
  color: var(--frc-success);
  border-color: var(--frc-success-border);
  background: var(--frc-success-soft);
}

.e2ee-nodes {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
  flex: 1;
}

.e2ee-nodes.single {
  grid-template-columns: 1fr;
}

.e2ee-node {
  text-align: left;
  padding: 14px;
  border-radius: 12px;
  border: 1px solid var(--frc-line);
  background: var(--frc-surface);
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 6px;
  transition: transform 0.16s ease, border-color 0.16s ease, box-shadow 0.16s ease;
}

.e2ee-node:hover {
  transform: translateY(-1px);
  border-color: var(--frc-brand);
}

.e2ee-node.active {
  border-color: var(--frc-brand);
  box-shadow: 0 0 0 2px var(--frc-brand-soft), var(--frc-shadow-sm);
}

.e2ee-node.server-node.active {
  border-color: var(--frc-success);
  box-shadow: 0 0 0 2px var(--frc-success-soft), var(--frc-shadow-sm);
}

.e2ee-node-num {
  font-family: var(--vp-font-family-mono);
  font-size: 11px;
  font-weight: 700;
  color: var(--frc-brand-strong);
}

.server-node .e2ee-node-num {
  color: var(--frc-success);
}

.e2ee-node-title {
  font-size: 13.5px;
  font-weight: 700;
  color: var(--frc-ink);
  line-height: 1.35;
}

.e2ee-node-short {
  font-size: 11.5px;
  color: var(--frc-muted);
  font-family: var(--vp-font-family-mono);
  line-height: 1.45;
}

.e2ee-boundary {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
}

.e2ee-boundary-line {
  width: 2px;
  flex: 1;
  min-height: 18px;
  background: repeating-linear-gradient(
    to bottom,
    var(--frc-line-strong) 0px,
    var(--frc-line-strong) 5px,
    transparent 5px,
    transparent 10px
  );
}

.e2ee-boundary-pill {
  padding: 5px 10px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 700;
  font-family: var(--vp-font-family-mono);
  background: var(--frc-info-soft);
  color: var(--frc-info);
  border: 1px solid var(--frc-info-border);
  white-space: nowrap;
}

.e2ee-detail {
  margin-top: 18px;
  padding-top: 18px;
  border-top: 1px solid var(--frc-line);
  display: grid;
  grid-template-columns: minmax(0, 1.55fr) minmax(0, 1fr);
  gap: 20px;
  align-items: stretch;
}

.e2ee-detail-badge {
  display: inline-block;
  font-size: 11.5px;
  font-weight: 700;
  padding: 3px 10px;
  border-radius: 999px;
  margin-bottom: 10px;
}

.e2ee-detail-badge.client {
  background: var(--frc-brand-soft);
  color: var(--frc-brand-strong);
  border: 1px solid var(--frc-brand-border);
}

.e2ee-detail-badge.server {
  background: var(--frc-success-soft);
  color: var(--frc-success);
  border: 1px solid var(--frc-success-border);
}

.e2ee-detail-main h4 {
  font-size: 1.1rem;
  font-weight: 700;
  margin: 0 0 8px;
  color: var(--frc-ink);
}

.e2ee-detail-main p {
  font-size: 0.93rem;
  line-height: 1.7;
  color: var(--frc-muted);
  margin: 0 0 14px;
}

.e2ee-specs {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.e2ee-spec-chip {
  font-size: 12px;
  font-weight: 600;
  font-family: var(--vp-font-family-mono);
  padding: 4px 10px;
  border-radius: 8px;
  background: var(--frc-surface-soft);
  border: 1px solid var(--frc-line);
  color: var(--frc-ink);
}

.e2ee-detail-visibility {
  background: var(--frc-surface-soft);
  border: 1px solid var(--frc-line);
  border-radius: 14px;
  padding: 16px 18px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 8px;
}

.e2ee-vis-label {
  font-size: 11.5px;
  font-weight: 700;
  text-transform: uppercase;
  letter-spacing: 0.05em;
  color: var(--frc-muted);
}

.e2ee-vis-value {
  font-size: 14px;
  font-weight: 700;
  color: var(--frc-success);
  line-height: 1.5;
}

.e2ee-vis-hint {
  font-size: 12px;
  color: var(--frc-muted);
  margin-top: 4px;
}

@media (max-width: 960px) {
  .e2ee-pipeline {
    grid-template-columns: 1fr;
  }

  .e2ee-boundary {
    flex-direction: row;
  }

  .e2ee-boundary-line {
    height: 2px;
    width: auto;
    min-height: 0;
    background: repeating-linear-gradient(
      to right,
      var(--frc-line-strong) 0px,
      var(--frc-line-strong) 5px,
      transparent 5px,
      transparent 10px
    );
  }

  .e2ee-nodes {
    grid-template-columns: 1fr;
  }

  .e2ee-detail {
    grid-template-columns: 1fr;
  }
}
</style>
