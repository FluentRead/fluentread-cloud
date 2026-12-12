import { ref } from 'vue';

export class ApiError extends Error {
  status: number;
  code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

export function isAbortError(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError';
}

export function isUnauthorizedError(err: unknown): boolean {
  return err instanceof ApiError && err.status === 401;
}

type UnauthorizedHandler = () => void;
let unauthorizedHandler: UnauthorizedHandler | null = null;

export function setUnauthorizedHandler(fn: UnauthorizedHandler | null) {
  unauthorizedHandler = fn;
}

// Reactive site name hydrated from public info / admin endpoints.
export const siteName = ref('FluentRead Cloud');
let siteNameHydrated = false;

export function updateSiteName(name?: string | null) {
  const trimmed = name?.trim();
  if (trimmed) {
    siteName.value = trimmed;
    siteNameHydrated = true;
  }
}

export function isSiteNameHydrated(): boolean {
  return siteNameHydrated;
}

function shouldTriggerUnauthorizedRedirect(path: string): boolean {
  return (
    path.startsWith('/api/admin/') &&
    path !== '/api/admin/login' &&
    path !== '/api/admin/session' &&
    path !== '/api/admin/logout'
  );
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.method && init.method !== 'GET' && init.method !== 'HEAD') {
    headers.set('X-Requested-With', 'FluentRead-Admin');
    if (init.body && !headers.has('Content-Type')) {
      headers.set('Content-Type', 'application/json');
    }
  }
  const resp = await fetch(path, {
    credentials: 'same-origin',
    ...init,
    headers,
  });
  if (resp.status === 204) {
    return undefined as T;
  }
  const data = await resp.json().catch(() => null);
  if (!resp.ok) {
    const code = data?.error?.code ?? 'HTTP_ERROR';
    const message = data?.error?.message ?? `Request failed (${resp.status})`;
    if (resp.status === 401 && shouldTriggerUnauthorizedRedirect(path)) {
      unauthorizedHandler?.();
    }
    throw new ApiError(resp.status, code, message);
  }
  return data as T;
}

export type UserStatus = 'active' | 'suspended';
export type UserFilter = '' | 'active' | 'suspended' | 'near_quota' | 'uninit';

export interface PublicInfo {
  status: string;
  site_name: string;
  version: string;
  env: string;
  public_url: string;
  admin_enabled: boolean;
  show_admin_link?: boolean;
  registration_mode?: string;
  zero_knowledge: boolean;
  limits: {
    max_user_storage_bytes: number;
    max_payload_bytes: number;
    max_snapshots_per_slot: number;
    max_slots_per_user: number;
    max_sessions_per_user: number;
  };
}

export interface AdminSession {
  admin_enabled: boolean;
  authenticated: boolean;
  expires_at?: string;
}

export interface AdminTopConsumer {
  user_id: string;
  email: string;
  total_bytes: number;
  quota_bytes: number;
  slot_count: number;
  snapshot_count: number;
  vault_version: number;
}

export interface AdminOverview {
  stats: {
    total_users: number;
    suspended_users?: number;
    initialized_vaults: number;
    active_sessions: number;
    total_active_bytes: number;
    total_snapshot_bytes: number;
    total_storage_bytes: number;
    total_slots: number;
    total_snapshots: number;
    syncs_last_24h: number;
    db_file_bytes: number;
    db_main_bytes?: number;
    db_wal_bytes?: number;
    db_shm_bytes?: number;
    db_freelist_bytes?: number;
    max_users?: number;
    max_total_storage_bytes?: number;
    top_consumers: AdminTopConsumer[];
  };
  runtime: {
    version: string;
    env: string;
    site_name: string;
    go_version: string;
    uptime_sec: number;
    mailer_mode: string;
    registration_mode?: string;
    default_quota: number;
    zero_knowledge: boolean;
  };
  security: {
    zero_knowledge_e2ee: boolean;
    secure_delete: boolean;
    hsts_enabled: boolean;
    https_request?: boolean;
    trusted_proxies: number;
    cors_origins: number;
    janitor_enabled: boolean;
    janitor_interval_m: number;
    mailer_production: boolean;
  };
}

export interface AdminUserSummary {
  id: string;
  email: string;
  status: UserStatus;
  disabled_at: string | null;
  created_at: string;
  updated_at: string;
  vault_initialized: boolean;
  vault_version: number;
  active_bytes: number;
  snapshot_bytes: number;
  total_bytes: number;
  effective_quota_bytes: number;
  custom_quota_bytes: number | null;
  slot_count: number;
  snapshot_count: number;
  active_sessions: number;
  last_sync_at: string | null;
}

export interface AdminUserDetail {
  user: AdminUserSummary;
  vault_id: string;
  key_wrap_version: number;
  kdf_alg: string;
  kdf_iterations: number;
  slots: Array<{
    slot: string;
    revision: number;
    etag: string;
    byte_size: number;
    updated_at: string;
  }>;
  snapshots: Array<{
    id: number;
    slot: string;
    vault_version: number;
    revision: number;
    etag: string;
    byte_size: number;
    sha256_prefix: string;
    created_at: string;
  }>;
  sessions: Array<{
    id: string;
    device_name: string;
    platform: string;
    created_at: string;
    last_used_at: string;
    expires_at: string;
  }>;
}

export interface AdminStorageStats {
  db_file_bytes: number;
  db_main_bytes?: number;
  db_wal_bytes?: number;
  db_shm_bytes?: number;
  db_freelist_bytes?: number;
  max_total_storage_bytes?: number;
  total_active_bytes: number;
  total_snapshot_bytes: number;
  total_storage_bytes: number;
  total_slots: number;
  total_snapshots: number;
  by_slot: Array<{
    slot: string;
    active_count: number;
    active_bytes: number;
    snapshot_count: number;
    snapshot_bytes: number;
  }>;
  reclaimable: {
    expired_otps: number;
    expired_sessions: number;
    expired_refresh_tokens: number;
    expired_idempotency_keys: number;
    old_audit_logs: number;
  };
}

export interface CheckpointResult {
  db_main_bytes: number;
  db_wal_bytes: number;
  db_shm_bytes?: number;
  db_file_bytes: number;
  db_freelist_bytes?: number;
  ran_at: string;
}

export interface AuditLogEntry {
  id: number;
  created_at: string;
  actor: string;
  action: string;
  target: string;
  status: string;
  detail: string;
}

export interface AdminConfigSnapshot {
  runtime: {
    env: string;
    version: string;
    site_name: string;
    public_url: string;
    http_addr: string;
    db_dsn_kind: string;
    janitor_interval_m: number;
    registration_mode?: string;
    show_admin_link?: boolean;
    allowed_emails_count?: number;
    allowed_email_domains?: string[];
  };
  quotas: {
    max_user_storage_bytes: number;
    max_payload_bytes: number;
    max_snapshots_per_slot: number;
    max_slots_per_user: number;
    max_sessions_per_user: number;
    max_users?: number;
    max_total_storage_bytes?: number;
  };
  rate_limits: {
    auth_ip_rpm: number;
    sync_user_rpm: number;
    otp_verify_email_rpm: number;
    otp_email_cooldown_s: number;
    otp_email_max_hour: number;
    global_otp_max_hour?: number;
  };
  network: {
    cors_origins: string[];
    trusted_proxies: string[];
  };
  mailer: {
    mode: string;
    from: string;
    smtp_host: string;
    smtp_port: number;
    smtp_user_configured: boolean;
    smtp_pass_configured: boolean;
    resend_key_configured: boolean;
  };
  secrets: {
    jwt_secret_configured: boolean;
    jwt_secret_is_dev: boolean;
    otp_pepper_configured: boolean;
    otp_pepper_is_dev: boolean;
    admin_token_configured: boolean;
  };
}

export const BACKUP_DOWNLOAD_URL = '/api/admin/maintenance/backup';

export const api = {
  getPublicInfo: async (signal?: AbortSignal) => {
    const res = await request<PublicInfo>('/api/public/info', { signal });
    updateSiteName(res.site_name);
    return res;
  },
  getSession: (signal?: AbortSignal) => request<AdminSession>('/api/admin/session', { signal }),
  login: (token: string) =>
    request<{ authenticated: boolean; expires_at: string }>('/api/admin/login', {
      method: 'POST',
      body: JSON.stringify({ token }),
    }),
  logout: () => request<void>('/api/admin/logout', { method: 'POST' }),
  getOverview: async (signal?: AbortSignal) => {
    const res = await request<AdminOverview>('/api/admin/overview', { signal });
    updateSiteName(res.runtime?.site_name);
    return res;
  },
  listUsers: (
    params: { q?: string; filter?: UserFilter; page?: number; limit?: number },
    signal?: AbortSignal,
  ) => {
    const sp = new URLSearchParams();
    if (params.q) sp.set('q', params.q);
    if (params.filter) sp.set('filter', params.filter);
    if (params.page) sp.set('page', String(params.page));
    if (params.limit) sp.set('limit', String(params.limit));
    return request<{
      users: AdminUserSummary[];
      total: number;
      page: number;
      limit: number;
      default_quota: number;
    }>(`/api/admin/users?${sp.toString()}`, { signal });
  },
  getUserDetail: (id: string, signal?: AbortSignal) =>
    request<AdminUserDetail>(`/api/admin/users/${encodeURIComponent(id)}`, { signal }),
  updateUserQuota: (id: string, quotaBytes: number | null) =>
    request<{ user_id: string; custom_quota_bytes: number | null; effective_quota_bytes: number }>(
      `/api/admin/users/${encodeURIComponent(id)}/quota`,
      {
        method: 'PATCH',
        body: JSON.stringify({ quota_bytes: quotaBytes }),
      },
    ),
  updateUserStatus: (id: string, status: UserStatus) =>
    request<{ user_id: string; status: UserStatus; disabled_at: string | null }>(
      `/api/admin/users/${encodeURIComponent(id)}/status`,
      {
        method: 'PATCH',
        body: JSON.stringify({ status }),
      },
    ),
  revokeUserSession: (id: string, sessionId: string) =>
    request<void>(
      `/api/admin/users/${encodeURIComponent(id)}/sessions/${encodeURIComponent(sessionId)}`,
      { method: 'DELETE' },
    ),
  revokeUserSessions: (id: string) =>
    request<{ user_id: string; revoked: boolean }>(
      `/api/admin/users/${encodeURIComponent(id)}/revoke-sessions`,
      { method: 'POST' },
    ),
  resetUserVault: (id: string, confirmEmail: string) =>
    request<{ user_id: string; reset: boolean; next_vault_version: number }>(
      `/api/admin/users/${encodeURIComponent(id)}/reset-vault`,
      {
        method: 'POST',
        body: JSON.stringify({ confirm_email: confirmEmail }),
      },
    ),
  deleteUser: (id: string) =>
    request<void>(`/api/admin/users/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  getStorage: (signal?: AbortSignal) => request<AdminStorageStats>('/api/admin/storage', { signal }),
  runGC: () =>
    request<{
      reclaimed: {
        otp_challenges_deleted: number;
        sessions_deleted: number;
        refresh_tokens_deleted: number;
        idempotency_keys_deleted: number;
        grace_tokens_scrubbed: number;
        audit_logs_deleted: number;
        admin_revoked_deleted?: number;
      };
      ran_at: string;
    }>('/api/admin/maintenance/gc', { method: 'POST' }),
  checkpointWAL: () =>
    request<CheckpointResult>('/api/admin/maintenance/checkpoint', { method: 'POST' }),
  downloadBackup: async (signal?: AbortSignal): Promise<{ blob: Blob; filename: string }> => {
    const resp = await fetch(BACKUP_DOWNLOAD_URL, {
      credentials: 'same-origin',
      signal,
    });
    if (!resp.ok) {
      const data = await resp.json().catch(() => null);
      const code = data?.error?.code ?? 'HTTP_ERROR';
      const message = data?.error?.message ?? `Backup failed (${resp.status})`;
      if (resp.status === 401) {
        unauthorizedHandler?.();
      }
      throw new ApiError(resp.status, code, message);
    }
    const disposition = resp.headers.get('Content-Disposition') ?? '';
    const match = disposition.match(/filename="?([^";\n]+)"?/i);
    const filename = match?.[1] || 'fluentread-cloud-backup.db';
    const blob = await resp.blob();
    return { blob, filename };
  },
  listAudit: (
    params: { action?: string; status?: string; page?: number; limit?: number },
    signal?: AbortSignal,
  ) => {
    const sp = new URLSearchParams();
    if (params.action) sp.set('action', params.action);
    if (params.status) sp.set('status', params.status);
    if (params.page) sp.set('page', String(params.page));
    if (params.limit) sp.set('limit', String(params.limit));
    return request<{ entries: AuditLogEntry[]; total: number; page: number; limit: number }>(
      `/api/admin/audit?${sp.toString()}`,
      { signal },
    );
  },
  getConfig: async (signal?: AbortSignal) => {
    const res = await request<AdminConfigSnapshot>('/api/admin/config', { signal });
    updateSiteName(res.runtime?.site_name);
    return res;
  },
  sendTestEmail: (email: string) =>
    request<{ sent: boolean; mailer_mode: string; to: string }>('/api/admin/mailer/test', {
      method: 'POST',
      body: JSON.stringify({ email }),
    }),
};
