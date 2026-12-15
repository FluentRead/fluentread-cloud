import { computed, ref } from 'vue';

const STORAGE_KEY = 'fr-cloud-privacy-mask';

function readInitialPrivacyMask(): boolean {
  if (typeof window === 'undefined') return true;
  try {
    const saved = window.sessionStorage.getItem(STORAGE_KEY);
    if (saved === '0' || saved === 'false') return false;
    if (saved === '1' || saved === 'true') return true;
  } catch {
    // Ignore storage access restrictions
  }
  // Default ON to protect PII when sharing screens or screenshots
  return true;
}

export const privacyMask = ref<boolean>(readInitialPrivacyMask());

export function setPrivacyMask(enabled: boolean) {
  privacyMask.value = enabled;
  if (typeof window !== 'undefined') {
    try {
      window.sessionStorage.setItem(STORAGE_KEY, enabled ? '1' : '0');
    } catch {
      // Ignore storage access restrictions
    }
  }
}

export function togglePrivacyMask() {
  setPrivacyMask(!privacyMask.value);
}

export function maskEmailValue(email: string | null | undefined, masked = privacyMask.value): string {
  if (!email) return '';
  if (!masked) return email;
  const at = email.indexOf('@');
  if (at <= 0) {
    return email.length <= 2 ? '***' : `${email.slice(0, 2)}***`;
  }
  const local = email.slice(0, at);
  const domain = email.slice(at + 1);
  const prefix = local.length <= 2 ? local.slice(0, 1) : local.slice(0, 2);
  return `${prefix}***@${domain}`;
}

export function maskIdValue(id: string | null | undefined, masked = privacyMask.value): string {
  if (!id) return '';
  if (!masked) return id;
  if (id.length <= 8) return `${id.slice(0, 2)}••••`;
  return `${id.slice(0, 4)}••••${id.slice(-3)}`;
}

const EMAIL_RE = /\b([a-zA-Z0-9._%+-]{1,64})@([a-zA-Z0-9.-]+\.[a-zA-Z]{2,})\b/g;

export function maskSensitiveText(text: string | null | undefined, masked = privacyMask.value): string {
  if (!text || !masked) return text ?? '';
  return text.replace(EMAIL_RE, (full) => maskEmailValue(full, true));
}

export function usePrivacyMask() {
  return {
    privacyMask: computed(() => privacyMask.value),
    togglePrivacyMask,
    setPrivacyMask,
    maskEmail: (email: string | null | undefined, forceMasked?: boolean) =>
      maskEmailValue(email, forceMasked ?? privacyMask.value),
    maskId: (id: string | null | undefined, forceMasked?: boolean) =>
      maskIdValue(id, forceMasked ?? privacyMask.value),
    maskText: (text: string | null | undefined, forceMasked?: boolean) =>
      maskSensitiveText(text, forceMasked ?? privacyMask.value),
  };
}
