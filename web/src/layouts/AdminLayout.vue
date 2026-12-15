<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import BrandMark from '@/components/BrandMark.vue';
import FrIcon from '@/components/FrIcon.vue';
import TopUtilities from '@/components/TopUtilities.vue';
import { api, isSiteNameHydrated, siteName } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { usePrivacyMask } from '@/lib/privacy';
import { clearSessionCache } from '@/router';

const { t } = useI18n();
const { privacyMask, togglePrivacyMask } = usePrivacyMask();
const route = useRoute();
const router = useRouter();
const mobileNavOpen = ref(false);

const navItems = computed(() => [
  { to: '/admin', name: 'admin-overview', label: t('navOverview'), icon: 'activity' },
  { to: '/admin/users', name: 'admin-users', label: t('navUsers'), icon: 'users' },
  { to: '/admin/storage', name: 'admin-storage', label: t('navStorage'), icon: 'hard-drive' },
  { to: '/admin/security', name: 'admin-security', label: t('navSecurity'), icon: 'shield' },
]);

const currentTitle = computed(() => {
  const active = navItems.value.find((item) => item.name === route.name);
  return active?.label ?? t('adminConsole');
});

function handleKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && mobileNavOpen.value) {
    mobileNavOpen.value = false;
  }
}

async function handleSignOut() {
  clearSessionCache();
  try {
    await api.logout();
  } catch {
    // ignore logout error and navigate to login
  }
  await router.push('/admin/login');
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown);
  if (!isSiteNameHydrated()) {
    void api.getPublicInfo().catch(() => {
      // fallback keeps default siteName
    });
  }
});

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown);
});
</script>

<template>
  <div class="flex min-h-screen" style="background: var(--fr-canvas); color: var(--fr-ink)">
    <!-- Mobile Backdrop -->
    <div
      v-if="mobileNavOpen"
      class="fixed inset-0 z-30 bg-black/40 lg:hidden"
      @click="mobileNavOpen = false"
    />

    <!-- Airy, Calm Sidebar -->
    <aside
      class="fixed inset-y-0 left-0 z-40 flex w-60 flex-col border-r transition-transform duration-200 lg:sticky lg:top-0 lg:h-screen lg:translate-x-0"
      :class="mobileNavOpen ? 'translate-x-0' : '-translate-x-full'"
      style="background: var(--fr-surface); border-color: var(--fr-line)"
    >
      <!-- FluentRead Brand Lockup -->
      <div class="flex h-15 shrink-0 items-center justify-between border-b px-4" style="border-color: var(--fr-line)">
        <router-link to="/admin" class="flex min-w-0 items-center gap-2.5 no-underline" @click="mobileNavOpen = false">
          <BrandMark size="sm" />
          <div class="min-w-0">
            <div class="truncate text-sm font-semibold tracking-tight" style="color: var(--fr-ink)">{{ siteName }}</div>
            <div class="truncate text-[11px]" style="color: var(--fr-muted)">{{ t('adminConsole') }}</div>
          </div>
        </router-link>
        <button
          type="button"
          class="fr-btn-ghost inline-flex h-8 w-8 shrink-0 items-center justify-center lg:hidden"
          aria-label="Close navigation"
          @click="mobileNavOpen = false"
        >
          <FrIcon name="close" :size="16" />
        </button>
      </div>

      <!-- 4 Clean Navigation Items -->
      <nav class="flex-1 space-y-1 p-3" aria-label="Admin Navigation">
        <router-link
          v-for="item in navItems"
          :key="item.name"
          :to="item.to"
          class="relative flex items-center gap-2.5 rounded-lg px-3 py-2 text-[13px] font-medium no-underline"
          :style="
            route.name === item.name
              ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)'
              : 'color: var(--fr-muted)'
          "
          @click="mobileNavOpen = false"
        >
          <span
            v-if="route.name === item.name"
            class="absolute top-1.5 bottom-1.5 left-0 w-[3px] rounded-r-full"
            style="background: var(--fr-brand)"
          />
          <FrIcon
            :name="item.icon"
            :size="16"
            :style="{ color: route.name === item.name ? 'var(--fr-brand)' : 'var(--fr-muted)' }"
          />
          <span class="truncate">{{ item.label }}</span>
        </router-link>
      </nav>

      <!-- Quiet Minimal Footer -->
      <div class="shrink-0 border-t p-3" style="border-color: var(--fr-line)">
        <div class="flex items-center gap-1.5">
          <router-link
            to="/"
            class="fr-btn-secondary inline-flex h-8 flex-1 items-center justify-center gap-1.5 px-2 text-xs font-medium no-underline"
          >
            <FrIcon name="external" :size="13" style="color: var(--fr-muted)" />
            <span>{{ t('backToPortal') }}</span>
          </router-link>
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-8 items-center gap-1.5 px-2.5 text-xs font-medium"
            :title="t('signOut')"
            :aria-label="t('signOut')"
            @click="handleSignOut"
          >
            <FrIcon name="log-out" :size="13" style="color: var(--fr-muted)" />
            <span>{{ t('signOut') }}</span>
          </button>
        </div>
      </div>
    </aside>

    <!-- Main Column -->
    <div class="flex min-w-0 flex-1 flex-col">
      <header
        class="sticky top-0 z-20 flex h-15 items-center justify-between gap-3 border-b px-4 sm:px-6"
        style="background: var(--fr-surface); border-color: var(--fr-line)"
      >
        <div class="flex min-w-0 items-center gap-3">
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-8 w-8 shrink-0 items-center justify-center lg:hidden"
            aria-label="Open navigation"
            @click="mobileNavOpen = true"
          >
            <FrIcon name="menu" :size="16" />
          </button>
          <h1 class="truncate text-[15px] font-semibold tracking-tight" style="color: var(--fr-ink)">
            {{ currentTitle }}
          </h1>
        </div>

        <div class="flex shrink-0 items-center gap-1.5">
          <!-- Global Privacy Mask Toggle (Default ON) -->
          <button
            type="button"
            data-testid="privacy-mask-toggle"
            class="inline-flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium"
            :style="
              privacyMask
                ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft); border: 1px solid var(--fr-brand-border)'
                : 'background: var(--fr-surface); color: var(--fr-muted); border: 1px solid var(--fr-line)'
            "
            :title="t('privacyMaskToggleTitle')"
            :aria-pressed="privacyMask"
            @click="togglePrivacyMask"
          >
            <FrIcon :name="privacyMask ? 'eye-off' : 'eye'" :size="14" />
            <span class="hidden sm:inline">{{ privacyMask ? t('privacyMaskOn') : t('privacyMaskOff') }}</span>
          </button>

          <TopUtilities />
        </div>
      </header>

      <main class="mx-auto w-full max-w-6xl flex-1 p-4 sm:p-6">
        <router-view />
      </main>
    </div>
  </div>
</template>
