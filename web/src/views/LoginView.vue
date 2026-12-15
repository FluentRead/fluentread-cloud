<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import BrandMark from '@/components/BrandMark.vue';
import FrIcon from '@/components/FrIcon.vue';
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
    <header class="mx-auto flex h-15 w-full max-w-4xl items-center justify-between px-4 sm:px-6">
      <router-link
        to="/"
        class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 px-3 text-xs font-medium no-underline"
      >
        <FrIcon name="arrow-left" :size="14" style="color: var(--fr-muted)" />
        <span>{{ t('backToPortal') }}</span>
      </router-link>
      <TopUtilities />
    </header>

    <main class="flex flex-1 items-center justify-center px-4 pb-16">
      <div class="fr-card w-full max-w-sm p-6" style="box-shadow: var(--fr-shadow-md)">
        <div class="flex flex-col items-center text-center">
          <BrandMark size="lg" />
          <div class="mt-3 text-xs font-medium" style="color: var(--fr-muted)">
            {{ siteName }}
          </div>
          <h1 class="mt-0.5 text-lg font-semibold tracking-tight" style="color: var(--fr-ink)">
            {{ adminEnabled ? t('loginTitle') : t('loginDisabledTitle') }}
          </h1>
          <p class="mt-1.5 text-xs leading-relaxed" style="color: var(--fr-muted)">
            {{ adminEnabled ? t('loginSub') : t('loginDisabledDesc') }}
          </p>
        </div>

        <div v-if="loading" class="mt-6 space-y-3">
          <SkeletonBlock height="2.4rem" />
          <SkeletonBlock height="2.5rem" />
        </div>

        <!-- Disabled State -->
        <div v-else-if="!adminEnabled" class="mt-6 space-y-3.5">
          <div
            class="flex items-start gap-2 rounded-lg p-3 text-xs"
            style="background: var(--fr-warning-soft); color: var(--fr-warning)"
          >
            <FrIcon name="shield-off" :size="15" class="mt-0.5 shrink-0" />
            <span>{{ t('loginDisabledCmd') }}</span>
          </div>
          <div
            class="flex items-center justify-between gap-2 rounded-lg px-3 py-2 font-mono text-xs"
            style="background: var(--fr-surface-soft); border: 1px solid var(--fr-line); color: var(--fr-ink)"
          >
            <span class="overflow-x-auto select-all">{{ setupCommand }}</span>
            <button
              type="button"
              class="fr-btn-secondary inline-flex h-7 shrink-0 items-center gap-1 px-2 text-[11px] font-medium"
              @click="copySetupCmd"
            >
              <FrIcon :name="copiedCmd ? 'check' : 'copy'" :size="12" />
              <span>{{ copiedCmd ? t('copied') : t('copy') }}</span>
            </button>
          </div>
          <router-link
            to="/"
            class="fr-btn-secondary inline-flex h-9 w-full items-center justify-center text-xs font-medium no-underline"
          >
            {{ t('backToPortal') }}
          </router-link>
        </div>

        <!-- Login Form -->
        <form v-else class="mt-6 space-y-4" @submit.prevent="handleSubmit">
          <div>
            <label for="admin-token-input" class="block text-xs font-medium" style="color: var(--fr-muted)">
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
                class="fr-input h-10 w-full pr-9 pl-3 font-mono text-[13px]"
                :placeholder="t('tokenPlaceholder')"
              />
              <button
                type="button"
                class="fr-btn-ghost absolute top-1/2 right-1.5 inline-flex h-7 w-7 -translate-y-1/2 items-center justify-center"
                :aria-label="showToken ? t('tokenHide') : t('tokenShow')"
                @click="showToken = !showToken"
              >
                <FrIcon :name="showToken ? 'eye-off' : 'eye'" :size="15" />
              </button>
            </div>
          </div>

          <div
            v-if="errorMsg"
            class="flex items-center gap-2 rounded-lg px-3 py-2 text-xs"
            style="background: var(--fr-danger-soft); color: var(--fr-danger)"
            role="alert"
          >
            <FrIcon name="alert-circle" :size="14" class="shrink-0" />
            <span>{{ errorMsg }}</span>
          </div>

          <button
            type="submit"
            :disabled="submitting || !token.trim()"
            class="fr-btn-primary inline-flex h-10 w-full items-center justify-center gap-1.5 text-[13px] font-medium"
          >
            <FrIcon name="lock" :size="14" />
            <span>{{ submitting ? t('loggingIn') : t('loginAction') }}</span>
          </button>
        </form>
      </div>
    </main>
  </div>
</template>
