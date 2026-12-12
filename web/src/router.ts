import { createRouter, createWebHistory } from 'vue-router';
import PortalView from '@/views/PortalView.vue';
import LoginView from '@/views/LoginView.vue';
import AdminLayout from '@/layouts/AdminLayout.vue';
import OverviewView from '@/views/OverviewView.vue';
import UsersView from '@/views/UsersView.vue';
import StorageView from '@/views/StorageView.vue';
import SecurityView from '@/views/SecurityView.vue';
import { api, setUnauthorizedHandler, type AdminSession } from '@/lib/api';

const SESSION_CACHE_TTL_MS = 15_000;

let cachedSession: { session: AdminSession; fetchedAt: number } | null = null;

export function setSessionCache(session: AdminSession) {
  cachedSession = { session, fetchedAt: Date.now() };
}

export function clearSessionCache() {
  cachedSession = null;
}

function getFreshCachedSession(): AdminSession | null {
  if (!cachedSession) return null;
  if (Date.now() - cachedSession.fetchedAt > SESSION_CACHE_TTL_MS) {
    cachedSession = null;
    return null;
  }
  return cachedSession.session;
}

export function sanitizeRedirectPath(raw: unknown): string {
  if (typeof raw !== 'string') return '/admin';
  const trimmed = raw.trim();
  if (!trimmed.startsWith('/admin') || trimmed.startsWith('//') || trimmed.startsWith('/admin/login')) {
    return '/admin';
  }
  return trimmed;
}

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'portal', component: PortalView },
    { path: '/admin/login', name: 'admin-login', component: LoginView },
    {
      path: '/admin',
      component: AdminLayout,
      meta: { requiresAdmin: true },
      children: [
        { path: '', name: 'admin-overview', component: OverviewView },
        { path: 'users', name: 'admin-users', component: UsersView },
        { path: 'storage', name: 'admin-storage', component: StorageView },
        { path: 'security', name: 'admin-security', component: SecurityView },
      ],
    },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
});

setUnauthorizedHandler(() => {
  clearSessionCache();
  const current = router.currentRoute.value;
  if (current.name === 'admin-login') return;
  const redirect = current.fullPath && current.fullPath !== '/admin' ? current.fullPath : undefined;
  void router.replace({
    name: 'admin-login',
    query: redirect ? { redirect } : undefined,
  });
});

router.beforeEach(async (to) => {
  if (!to.matched.some((record) => record.meta.requiresAdmin)) {
    return true;
  }

  const fresh = getFreshCachedSession();
  if (fresh && fresh.admin_enabled && fresh.authenticated) {
    return true;
  }

  try {
    const sess = await api.getSession();
    if (!sess.admin_enabled || !sess.authenticated) {
      clearSessionCache();
      return {
        name: 'admin-login',
        query: to.fullPath && to.fullPath !== '/admin' ? { redirect: to.fullPath } : undefined,
      };
    }
    setSessionCache(sess);
    return true;
  } catch {
    clearSessionCache();
    return {
      name: 'admin-login',
      query: to.fullPath && to.fullPath !== '/admin' ? { redirect: to.fullPath } : undefined,
    };
  }
});

export default router;
