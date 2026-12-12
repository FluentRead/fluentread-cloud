export class ApiError extends Error {
  status: number;
  code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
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
    throw new ApiError(resp.status, code, message);
  }
  return data as T;
}

export interface PublicInfo {
  status: string;
  site_name: string;
  version: string;
  env: string;
  public_url: string;
  admin_enabled: boolean;
  zero_knowledge: boolean;
  mailer_mode: string;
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
    initialized_vaults: number;
    active_sessions: number;
    total_active_bytes: number;
    total_snapshot_bytes: number;
    total_storage_bytes: number;
    total_slots: number;
    total_snapshots: number;
    syncs_last_24h: number;
    db_file_bytes: number;
    top_consumers: AdminTopConsumer[];
  };
  runtime: {
    version: string;
    env: string;
    site_name: string;
    go_version: string;
    uptime_sec: number;
    mailer_mode: string;
    default_quota: number;
    zero_knowledge: boolean;
  };
  security: {
    zero_knowledge_e2ee: boolean;
    secure_delete: boolean;
    hsts_enabled: boolean;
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
  };
  quotas: {
    max_user_storage_bytes: number;
    max_payload_bytes: number;
    max_snapshots_per_slot: number;
    max_slots_per_user: number;
    max_sessions_per_user: number;
  };
  rate_limits: {
    auth_ip_rpm: number;
    sync_user_rpm: number;
    otp_verify_email_rpm: number;
    otp_email_cooldown_s: number;
    otp_email_max_hour: number;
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

export const api = {
  getPublicInfo: () => request<PublicInfo>('/api/public/info'),
  getSession: () => request<AdminSession>('/api/admin/session'),
  login: (token: string) =>
    request<{ authenticated: boolean; expires_at: string }>('/api/admin/login', {
      method: 'POST',
      body: JSON.stringify({ token }),
    }),
  logout: () => request<void>('/api/admin/logout', { method: 'POST' }),
  getOverview: () => request<AdminOverview>('/api/admin/overview'),
  listUsers: (params: { q?: string; page?: number; limit?: number }) => {
    const sp = new URLSearchParams();
    if (params.q) sp.set('q', params.q);
    if (params.page) sp.set('page', String(params.page));
    if (params.limit) sp.set('limit', String(params.limit));
    return request<{
      users: AdminUserSummary[];
      total: number;
      page: number;
      limit: number;
      default_quota: number;
    }>(`/api/admin/users?${sp.toString()}`);
  },
  getUserDetail: (id: string) => request<AdminUserDetail>(`/api/admin/users/${encodeURIComponent(id)}`),
  updateUserQuota: (id: string, quotaBytes: number | null) =>
    request<{ user_id: string; custom_quota_bytes: number | null; effective_quota_bytes: number }>(
      `/api/admin/users/${encodeURIComponent(id)}/quota`,
      {
        method: 'PATCH',
        body: JSON.stringify({ quota_bytes: quotaBytes }),
      },
    ),
  revokeUserSessions: (id: string) =>
    request<{ user_id: string; revoked: boolean }>(`/api/admin/users/${encodeURIComponent(id)}/revoke-sessions`, {
      method: 'POST',
    }),
  deleteUser: (id: string) =>
    request<void>(`/api/admin/users/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  getStorage: () => request<AdminStorageStats>('/api/admin/storage'),
  runGC: () =>
    request<{
      reclaimed: {
        otp_challenges_deleted: number;
        sessions_deleted: number;
        refresh_tokens_deleted: number;
        idempotency_keys_deleted: number;
        grace_tokens_scrubbed: number;
        audit_logs_deleted: number;
      };
      ran_at: string;
    }>('/api/admin/maintenance/gc', { method: 'POST' }),
  listAudit: (params: { action?: string; page?: number; limit?: number }) => {
    const sp = new URLSearchParams();
    if (params.action) sp.set('action', params.action);
    if (params.page) sp.set('page', String(params.page));
    if (params.limit) sp.set('limit', String(params.limit));
    return request<{ entries: AuditLogEntry[]; total: number; page: number; limit: number }>(
      `/api/admin/audit?${sp.toString()}`,
    );
  },
  getConfig: () => request<AdminConfigSnapshot>('/api/admin/config'),
  sendTestEmail: (email: string) =>
    request<{ sent: boolean; mailer_mode: string; to: string }>('/api/admin/mailer/test', {
      method: 'POST',
      body: JSON.stringify({ email }),
    }),
};
