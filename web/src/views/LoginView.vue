<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { AlertCircle, ArrowLeft, Check, Copy, Eye, EyeOff, Lock, ShieldCheck, ShieldOff } from 'lucide-vue-next';
import BrandMark from '@/components/BrandMark.vue';
import SkeletonBlock from '@/components/SkeletonBlock.vue';
import TopUtilities from '@/components/TopUtilities.vue';
import { ApiError, api, siteName } from '@/lib/api';
import { copyTextToClipboard } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import { useToast } from '@/lib/toast';
import { clearSessionCache, sanitizeRedirectPath, setSessionCache } from '@/router';

const { t } = useI18n();
const toast = useToast();
const route = useRoute();
const router = useRouter();

const loading = ref(true);
const adminEnabled = ref(true);
const token = ref('');
const showToken = ref(false);
const submitting = ref(false);
const errorMsg = ref('');
const copiedCmd = ref(false);

const setupCommand = 'ADMIN_TOKEN=$(openssl rand -hex 24)';

function targetAfterLogin(): string {
  return sanitizeRedirectPath(route.query.redirect);
}

async function copySetupCmd() {
  const ok = await copyTextToClipboard(setupCommand);
  if (ok) {
    copiedCmd.value = true;
    toast.success(t('copiedValue'));
    window.setTimeout(() => {
      copiedCmd.value = false;
    }, 1800);
  }
}

onMounted(async () => {
  try {
    const sess = await api.getSession();
    adminEnabled.value = sess.admin_enabled;
    if (sess.admin_enabled && sess.authenticated) {
      setSessionCache(sess);
      await router.replace(targetAfterLogin());
      return;
    }
    clearSessionCache();
  } catch {
    // keep form visible
  } finally {
    loading.value = false;
  }
});

async function handleSubmit() {
  if (!token.value.trim() || submitting.value) return;
  submitting.value = true;
  errorMsg.value = '';
  try {
    const res = await api.login(token.value.trim());
    setSessionCache({
      admin_enabled: true,
      authenticated: res.authenticated,
      expires_at: res.expires_at,
    });
    await router.replace(targetAfterLogin());
  } catch (err) {
    if (err instanceof ApiError) {
      if (err.status === 503 || err.code === 'ADMIN_DISABLED') {
        clearSessionCache();
        adminEnabled.value = false;
        errorMsg.value = '';
      } else if (err.status === 401) {
        errorMsg.value = t('loginErrInvalid');
      } else if (err.status === 429) {
        errorMsg.value = t('loginErrRateLimit');
      } else {
        errorMsg.value = err.message || t('loginErrGeneric');
      }
    } else {
      errorMsg.value = t('loginErrGeneric');
    }
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <div class="flex min-h-screen flex-col" style="background: var(--fr-canvas); color: var(--fr-ink)">
    <header class="mx-auto flex h-16 w-full max-w-5xl items-center justify-between px-4 sm:px-6">
      <router-link
        to="/"
        class="fr-btn-secondary inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-xs font-medium no-underline"
      >
        <ArrowLeft class="h-3.5 w-3.5" style="color: var(--fr-muted)" />
        <span>{{ t('backToPortal') }}</span>
      </router-link>
      <TopUtilities />
    </header>

    <main class="flex flex-1 items-center justify-center px-4 pb-16">
      <div class="fr-card relative w-full max-w-md overflow-hidden p-6 sm:p-8" style="box-shadow: var(--fr-shadow-md)">
        <div
          class="pointer-events-none absolute inset-x-0 top-0 h-1"
          style="background: var(--fr-brand-gradient)"
        />

        <div class="flex flex-col items-center text-center">
          <BrandMark size="lg" />
          <div class="mt-3 text-xs font-medium" style="color: var(--fr-brand-on-soft)">
            {{ siteName }}
          </div>
          <h1 class="mt-1 text-xl font-semibold tracking-tight" style="color: var(--fr-ink)">
            {{ adminEnabled ? t('loginTitle') : t('loginDisabledTitle') }}
          </h1>
          <p class="mt-1.5 text-xs leading-relaxed" style="color: var(--fr-muted)">
            {{ adminEnabled ? t('loginSub') : t('loginDisabledDesc') }}
          </p>
        </div>

        <div v-if="loading" class="mt-6 space-y-3 py-4">
          <SkeletonBlock height="2.5rem" />
          <SkeletonBlock height="2.75rem" />
        </div>

        <!-- Disabled State -->
        <div v-else-if="!adminEnabled" class="mt-6 space-y-4">
          <div
            class="flex items-start gap-2.5 rounded-xl p-3.5 text-xs"
            style="background: var(--fr-warning-soft); color: var(--fr-warning)"
          >
            <ShieldOff class="mt-0.5 h-4 w-4 shrink-0" />
            <span>{{ t('loginDisabledCmd') }}</span>
          </div>
          <div
            class="flex items-center justify-between gap-2 rounded-xl px-3.5 py-2.5 font-mono text-xs"
            style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-ink)"
          >
            <span class="overflow-x-auto select-all">{{ setupCommand }}</span>
            <button
              type="button"
              class="fr-btn-secondary inline-flex h-7 shrink-0 items-center gap-1 rounded-md px-2 text-[11px] font-medium"
              @click="copySetupCmd"
            >
              <Check v-if="copiedCmd" class="h-3 w-3" style="color: var(--fr-success)" />
              <Copy v-else class="h-3 w-3" />
              <span>{{ copiedCmd ? t('copied') : t('copy') }}</span>
            </button>
          </div>
          <router-link
            to="/"
            class="fr-btn-secondary inline-flex h-10 w-full items-center justify-center rounded-xl text-sm font-medium no-underline"
          >
            {{ t('backToPortal') }}
          </router-link>
        </div>

        <!-- Login Form -->
        <form v-else class="mt-6 space-y-4" @submit.prevent="handleSubmit">
          <div>
            <label for="admin-token-input" class="block text-xs font-medium" style="color: var(--fr-ink-secondary)">
              {{ t('tokenLabel') }}
            </label>
            <div class="relative mt-1.5">
              <input
                id="admin-token-input"
                v-model="token"
                :type="showToken ? 'text' : 'password'"
                autocomplete="current-password"
                autofocus
                required
                class="fr-input h-11 w-full pr-10 pl-3.5 font-mono text-sm"
                :placeholder="t('tokenPlaceholder')"
              />
              <button
                type="button"
                class="absolute top-1/2 right-2.5 -translate-y-1/2 rounded-md p-1 transition-opacity hover:opacity-80"
                style="color: var(--fr-muted)"
                :aria-label="showToken ? t('tokenHide') : t('tokenShow')"
                @click="showToken = !showToken"
              >
                <EyeOff v-if="showToken" class="h-4 w-4" />
                <Eye v-else class="h-4 w-4" />
              </button>
            </div>
          </div>

          <div
            v-if="errorMsg"
            class="flex items-center gap-2 rounded-xl px-3 py-2.5 text-xs"
            style="background: var(--fr-danger-soft); color: var(--fr-danger)"
            role="alert"
          >
            <AlertCircle class="h-4 w-4 shrink-0" />
            <span>{{ errorMsg }}</span>
          </div>

          <button
            type="submit"
            :disabled="submitting || !token.trim()"
            class="fr-btn-primary inline-flex h-11 w-full items-center justify-center gap-2 rounded-xl text-sm font-medium"
          >
            <Lock class="h-4 w-4" />
            <span>{{ submitting ? t('loggingIn') : t('loginAction') }}</span>
          </button>

          <div
            class="flex items-start gap-2 rounded-xl px-3 py-2.5 text-[11px] leading-relaxed"
            style="background: var(--fr-surface-soft); color: var(--fr-muted)"
          >
            <ShieldCheck class="mt-0.5 h-3.5 w-3.5 shrink-0" style="color: var(--fr-success)" />
            <span>{{ t('loginZkFooter') }}</span>
          </div>
        </form>
      </div>
    </main>
  </div>
</template>
