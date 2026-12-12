<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import {
  Activity,
  Database,
  ExternalLink,
  LogOut,
  Menu,
  ShieldCheck,
  Users,
  X,
} from 'lucide-vue-next';
import BrandMark from '@/components/BrandMark.vue';
import TopUtilities from '@/components/TopUtilities.vue';
import { api, isSiteNameHydrated, siteName } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { clearSessionCache } from '@/router';

const { t } = useI18n();
const route = useRoute();
const router = useRouter();
const mobileNavOpen = ref(false);

const navItems = computed(() => [
  { to: '/admin', name: 'admin-overview', label: t('navOverview'), icon: Activity },
  { to: '/admin/users', name: 'admin-users', label: t('navUsers'), icon: Users },
  { to: '/admin/storage', name: 'admin-storage', label: t('navStorage'), icon: Database },
  { to: '/admin/security', name: 'admin-security', label: t('navSecurity'), icon: ShieldCheck },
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
    // ignore logout error and force navigation to login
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

    <!-- Sidebar -->
    <aside
      class="fixed inset-y-0 left-0 z-40 flex w-60 flex-col border-r transition-transform duration-200 lg:static lg:translate-x-0"
      :class="mobileNavOpen ? 'translate-x-0' : '-translate-x-full'"
      style="background: var(--fr-surface); border-color: var(--fr-line)"
    >
      <!-- Sidebar Brand -->
      <div class="flex h-16 items-center justify-between border-b px-4" style="border-color: var(--fr-line)">
        <router-link to="/admin" class="flex min-w-0 items-center gap-2.5 no-underline" @click="mobileNavOpen = false">
          <BrandMark size="sm" />
          <div class="min-w-0">
            <div class="truncate text-sm font-semibold" style="color: var(--fr-ink)">{{ siteName }}</div>
            <div class="truncate text-[11px]" style="color: var(--fr-muted)">{{ t('adminConsole') }}</div>
          </div>
        </router-link>
        <button
          type="button"
          class="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg lg:hidden"
          style="color: var(--fr-muted)"
          aria-label="Close navigation"
          @click="mobileNavOpen = false"
        >
          <X class="h-4 w-4" />
        </button>
      </div>

      <!-- Nav Links -->
      <nav class="flex-1 space-y-1 p-3" aria-label="Admin Navigation">
        <router-link
          v-for="item in navItems"
          :key="item.name"
          :to="item.to"
          class="flex items-center gap-2.5 rounded-xl px-3 py-2.5 text-sm font-medium no-underline transition-colors"
          :style="
            route.name === item.name
              ? 'background: var(--fr-brand-soft); color: var(--fr-brand-on-soft)'
              : 'color: var(--fr-muted)'
          "
          @click="mobileNavOpen = false"
        >
          <component
            :is="item.icon"
            class="h-4 w-4 shrink-0"
            :style="route.name === item.name ? 'color: var(--fr-brand)' : 'color: var(--fr-muted)'"
          />
          <span>{{ item.label }}</span>
        </router-link>
      </nav>

      <!-- Zero-Knowledge Boundary Card + Footer Actions -->
      <div class="space-y-2.5 border-t p-3" style="border-color: var(--fr-line)">
        <div class="fr-card-soft p-3">
          <div class="flex items-center gap-1.5 text-xs font-semibold" style="color: var(--fr-ink)">
            <ShieldCheck class="h-3.5 w-3.5 shrink-0" style="color: var(--fr-success)" />
            <span>{{ t('sidebarZkTitle') }}</span>
          </div>
          <p class="mt-1 text-[11px] leading-relaxed" style="color: var(--fr-muted)">
            {{ t('sidebarZkDesc') }}
          </p>
        </div>

        <div class="flex items-center gap-1.5">
          <router-link
            to="/"
            class="fr-btn-secondary inline-flex h-9 flex-1 items-center justify-center gap-1.5 rounded-lg px-2 text-xs font-medium no-underline"
          >
            <ExternalLink class="h-3.5 w-3.5" style="color: var(--fr-muted)" />
            <span>{{ t('backToPortal') }}</span>
          </router-link>
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-lg"
            :title="t('signOut')"
            :aria-label="t('signOut')"
            @click="handleSignOut"
          >
            <LogOut class="h-3.5 w-3.5" style="color: var(--fr-muted)" />
          </button>
        </div>
      </div>
    </aside>

    <!-- Main Column -->
    <div class="flex min-w-0 flex-1 flex-col">
      <header
        class="sticky top-0 z-20 flex h-16 items-center justify-between border-b px-4 sm:px-6"
        style="background: var(--fr-surface); border-color: var(--fr-line)"
      >
        <div class="flex items-center gap-3">
          <button
            type="button"
            class="fr-btn-secondary inline-flex h-9 w-9 items-center justify-center rounded-lg lg:hidden"
            aria-label="Open navigation"
            @click="mobileNavOpen = true"
          >
            <Menu class="h-4 w-4" />
          </button>
          <h1 class="text-base font-semibold tracking-tight" style="color: var(--fr-ink)">
            {{ currentTitle }}
          </h1>
        </div>
        <TopUtilities />
      </header>

      <main class="mx-auto w-full max-w-6xl flex-1 p-4 sm:p-6">
        <router-view />
      </main>
    </div>
  </div>
</template>
