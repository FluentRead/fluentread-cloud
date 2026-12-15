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
            'Your sync passphrase never leaves the browser. The extension derives a 256-bit Key Encryption Key (KEK) locally via PBKDF2-SHA256 (600,000 iterations) and a random 32-byte salt.',
          specs: ['PBKDF2-SHA256', '600,000 iterations', '32-byte random salt', 'Web Crypto API'],
          serverSees: 'Stored for client unlock only; strictly withheld from all Admin APIs',
        },
        {
          id: 'vmk',
          badge: 'Step 2 · Browser Only',
          title: 'Vault Master Key Wrapping',
          short: 'Random 256-bit VMK → AES-GCM Wrap',
          zone: 'client',
          summary:
            'A random 256-bit Vault Master Key (VMK) is generated locally and wrapped with the KEK via AES-256-GCM. Rotating your passphrase only re-wraps the VMK without re-encrypting every slot.',
          specs: ['256-bit random VMK', 'AES-256-GCM wrap', 'Passphrase rotation ready', 'Zero plaintext key'],
          serverSees: 'Opaque wrapped_vmk for client unlock; never exposed in Admin Console',
        },
        {
          id: 'hkdf',
          badge: 'Step 3 · Per-Upload',
          title: 'Per-Upload HKDF Subkey & Envelope',
          short: 'HKDF-SHA256 → AES-256-GCM + AAD',
          zone: 'client',
          summary:
            'Every slot upload derives an independent 256-bit content key via HKDF-SHA256, then encrypts settings, API keys, and vocabulary with AES-256-GCM (12-byte IV + AAD binding slot & vault version).',
          specs: ['HKDF-SHA256 per upload', 'AES-256-GCM (12B IV)', 'AAD binds slot + version', 'Canonical JSON schema'],
          serverSees: 'Opaque ciphertext stored; Admin API sees only byte size & truncated fingerprint',
        },
        {
          id: 'server',
          badge: 'Step 4 · FluentRead Cloud',
          title: 'Zero-Knowledge Storage & Governance',
          short: 'Go 1.23 API → SQLite WAL (0600)',
          zone: 'server',
          summary:
            'FluentRead Cloud enforces ETag concurrency (CAS) and quotas in hardened SQLite (WAL + secure_delete=ON + 0600). Admin APIs withhold raw ciphertext, kdf_salt, and wrapped_vmk to block offline GPU brute-force even if an admin session is compromised.',
          specs: ['Optimistic CAS (ETag)', 'SQLite WAL + secure_delete', 'No raw ciphertext in /admin', 'Privacy Mask + Audit'],
          serverSees: 'Zero plaintext · Safe metadata & truncated fingerprint only',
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
            '同步口令永不离开浏览器内存。FluentRead 扩展使用原生 Web Crypto API，结合 32 字节随机盐与 600,000 次 PBKDF2-SHA256 迭代，在本地派生 256 位密钥加密密钥（KEK）。',
          specs: ['PBKDF2-SHA256', '600,000 次迭代', '32 字节随机盐', '原生 Web Crypto'],
          serverSees: '仅用于客户端解锁同步；所有管理后台 API 严格隐藏 kdf_salt',
        },
        {
          id: 'vmk',
          badge: '第 2 步 · 仅浏览器本地',
          title: '保险库主密钥封装（VMK）',
          short: '256 位随机 VMK → AES-GCM 封装',
          zone: 'client',
          summary:
            '扩展在本地生成 256 位随机保险库主密钥（VMK），并通过 KEK 以 AES-256-GCM 封装。后续更换同步口令只需重新封装 VMK，无需重传全部槽位数据。',
          specs: ['256 位随机 VMK', 'AES-256-GCM 封装', '无损更换同步口令', '零明文密钥传输'],
          serverSees: '仅以密文形式供本人设备拉取；管理后台绝不返回 wrapped_vmk',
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
          serverSees: '仅存储不透明密文；管理后台仅可见字节体积与截断密文指纹',
        },
        {
          id: 'server',
          badge: '第 4 步 · FluentRead Cloud',
          title: '零知识托管与最小暴露治理',
          short: 'Go 1.23 API → 加固 SQLite (0600)',
          zone: 'server',
          summary:
            '服务端校验信封结构、ETag 并发与配额并落盘到加固 SQLite（WAL + secure_delete=ON + 0600）。所有管理 API 严格扣留原始密文、kdf_salt 与 wrapped_vmk，即便管理会话泄露也无法发起离线 GPU 爆破。',
          specs: ['ETag 乐观锁防覆盖', 'SQLite WAL + 安全覆写', '管理后台零原始密文暴露', '隐私遮罩 + 审计留痕'],
          serverSees: '零明文 · 仅安全元数据与截断指纹',
        },
      ],
)

const current = computed(() => steps.value[activeStep.value])
</script>

<template>
  <div class="e2ee-wrap">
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
        <span class="e2ee-boundary-pill">HTTPS</span>
        <div class="e2ee-boundary-line"></div>
      </div>

      <div class="e2ee-zone e2ee-zone-server">
        <div class="e2ee-zone-header">
          <span class="e2ee-zone-dot server"></span>
          <span>{{ isEn ? 'FluentRead Cloud (Zero-Knowledge)' : 'FluentRead Cloud（零知识服务端）' }}</span>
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
        <div class="e2ee-vis-label">{{ isEn ? 'Server & Admin API Exposure' : '服务端与管理接口暴露边界' }}</div>
        <div class="e2ee-vis-value">{{ current.serverSees }}</div>
        <div class="e2ee-vis-hint">
          {{
            isEn
              ? 'Select any stage above to inspect exact cryptographic guarantees.'
              : '点击上方任意环节，查看对应密码学与零知识边界。'
          }}
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.e2ee-wrap {
  background: var(--fr-surface);
  border: 1px solid var(--fr-line);
  border-radius: var(--fr-radius-lg);
  padding: 20px;
  box-shadow: var(--fr-shadow-xs);
}

.e2ee-pipeline {
  display: grid;
  grid-template-columns: minmax(0, 2.35fr) auto minmax(0, 1fr);
  gap: 14px;
  align-items: stretch;
}

.e2ee-zone {
  border-radius: var(--fr-radius-md);
  padding: 14px;
  border: 1px solid var(--fr-line);
  background: var(--fr-surface-soft);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.e2ee-zone-client {
  border-color: var(--fr-brand-border);
}

.e2ee-zone-header {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--fr-ink);
}

.e2ee-zone-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
}

.e2ee-zone-dot.client {
  background: var(--fr-brand);
}

.e2ee-zone-dot.server {
  background: var(--fr-success);
}

.e2ee-zone-tag {
  margin-left: auto;
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: var(--fr-radius-full);
  background: var(--fr-brand-soft);
  color: var(--fr-brand-strong);
  border: 1px solid var(--fr-brand-border);
}

.e2ee-zone-tag.muted {
  color: var(--fr-success);
  border-color: var(--fr-success-border);
  background: var(--fr-success-soft);
}

.e2ee-nodes {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
  flex: 1;
}

.e2ee-nodes.single {
  grid-template-columns: 1fr;
}

.e2ee-node {
  text-align: left;
  padding: 12px;
  border-radius: var(--fr-radius-sm);
  border: 1px solid var(--fr-line);
  background: var(--fr-surface);
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 5px;
  transition: border-color var(--fr-duration-fast) var(--fr-ease-out),
    background-color var(--fr-duration-fast) var(--fr-ease-out);
}

.e2ee-node:hover {
  border-color: var(--fr-line-strong);
  background: var(--fr-surface-hover);
}

.e2ee-node.active {
  border-color: var(--fr-brand);
  background: var(--fr-surface);
  box-shadow: 0 0 0 1px var(--fr-brand);
}

.e2ee-node.server-node.active {
  border-color: var(--fr-success);
  box-shadow: 0 0 0 1px var(--fr-success);
}

.e2ee-node-num {
  font-family: var(--vp-font-family-mono);
  font-size: 11px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  color: var(--fr-brand-strong);
}

.server-node .e2ee-node-num {
  color: var(--fr-success);
}

.e2ee-node-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--fr-ink);
  line-height: 1.35;
}

.e2ee-node-short {
  font-size: 11px;
  color: var(--fr-muted);
  font-family: var(--vp-font-family-mono);
  line-height: 1.45;
}

.e2ee-boundary {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
}

.e2ee-boundary-line {
  width: 1px;
  flex: 1;
  min-height: 16px;
  background: var(--fr-line-strong);
}

.e2ee-boundary-pill {
  padding: 4px 8px;
  border-radius: var(--fr-radius-full);
  font-size: 11px;
  font-weight: 600;
  font-family: var(--vp-font-family-mono);
  background: var(--fr-surface-soft);
  color: var(--fr-ink);
  border: 1px solid var(--fr-line-strong);
  white-space: nowrap;
}

.e2ee-detail {
  margin-top: 16px;
  padding-top: 16px;
  border-top: 1px solid var(--fr-line);
  display: grid;
  grid-template-columns: minmax(0, 1.55fr) minmax(0, 1fr);
  gap: 18px;
  align-items: stretch;
}

.e2ee-detail-badge {
  display: inline-block;
  font-size: 11px;
  font-weight: 600;
  padding: 2px 9px;
  border-radius: var(--fr-radius-full);
  margin-bottom: 8px;
}

.e2ee-detail-badge.client {
  background: var(--fr-brand-soft);
  color: var(--fr-brand-strong);
  border: 1px solid var(--fr-brand-border);
}

.e2ee-detail-badge.server {
  background: var(--fr-success-soft);
  color: var(--fr-success);
  border: 1px solid var(--fr-success-border);
}

.e2ee-detail-main h4 {
  font-size: 1.02rem;
  font-weight: 700;
  margin: 0 0 6px;
  color: var(--fr-ink);
}

.e2ee-detail-main p {
  font-size: 0.9rem;
  line-height: 1.65;
  color: var(--fr-muted);
  margin: 0 0 12px;
}

.e2ee-specs {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.e2ee-spec-chip {
  font-size: 11.5px;
  font-weight: 500;
  font-family: var(--vp-font-family-mono);
  padding: 3px 9px;
  border-radius: var(--fr-radius-xs);
  background: var(--fr-surface-soft);
  border: 1px solid var(--fr-line);
  color: var(--fr-ink);
}

.e2ee-detail-visibility {
  background: var(--fr-surface-soft);
  border: 1px solid var(--fr-line);
  border-radius: var(--fr-radius-md);
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 6px;
}

.e2ee-vis-label {
  font-size: 11px;
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.05em;
  color: var(--fr-muted);
}

.e2ee-vis-value {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--fr-success);
  line-height: 1.5;
}

.e2ee-vis-hint {
  font-size: 12px;
  color: var(--fr-muted);
  margin-top: 2px;
}

@media (max-width: 960px) {
  .e2ee-pipeline {
    grid-template-columns: 1fr;
  }

  .e2ee-boundary {
    flex-direction: row;
  }

  .e2ee-boundary-line {
    height: 1px;
    width: auto;
    min-height: 0;
  }

  .e2ee-nodes {
    grid-template-columns: 1fr;
  }

  .e2ee-detail {
    grid-template-columns: 1fr;
  }
}
</style>
