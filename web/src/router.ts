import { createRouter, createWebHistory } from 'vue-router';
import PortalView from '@/views/PortalView.vue';
import LoginView from '@/views/LoginView.vue';
import AdminLayout from '@/layouts/AdminLayout.vue';
import OverviewView from '@/views/OverviewView.vue';
import UsersView from '@/views/UsersView.vue';
import StorageView from '@/views/StorageView.vue';
import SecurityView from '@/views/SecurityView.vue';
import { api } from '@/lib/api';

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

router.beforeEach(async (to) => {
  if (!to.matched.some((record) => record.meta.requiresAdmin)) {
    return true;
  }
  try {
    const sess = await api.getSession();
    if (!sess.admin_enabled || !sess.authenticated) {
      return { name: 'admin-login' };
    }
    return true;
  } catch {
    return { name: 'admin-login' };
  }
});

export default router;
