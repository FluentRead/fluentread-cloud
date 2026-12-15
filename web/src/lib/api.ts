import { ref } from 'vue';

export class ApiError extends Error {
  status: number;
  code: string;
  details?: Record<string, unknown>;

  constructor(status: number, code: string, message: string, details?: Record<string, unknown>) {
    super(message);
    this.status = status;
    this.code = code;
    this.details = details;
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
    const details =
      data?.error?.details && typeof data.error.details === 'object'
        ? (data.error.details as Record<string, unknown>)
        : undefined;
    if (resp.status === 401 && shouldTriggerUnauthorizedRedirect(path)) {
      unauthorizedHandler?.();
    }
    throw new ApiError(resp.status, code, message, details);
  }
  return data as T;
}

export type UserStatus = 'active' | 'suspended';
export type UserFilter = '' | 'active' | 'suspended' | 'near_quota' | 'uninit';
export type UserSort =
  | 'storage_desc'
  | 'storage_asc'
  | 'last_active_desc'
  | 'created_desc'
  | 'snapshots_desc';
export type AnalyticsWindowDays = 7 | 14 | 30;
export type AuditActorType = '' | 'admin' | 'user' | 'system';

export interface PublicInfo {
  status: string;
  site_name: string;
  version: string;
  env: string;
  public_url: string;
  uptime_sec?: number;
  docs_url?: string;
  homepage_url?: string;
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

export interface AdminActiveSession {
  id: string;
  is_current: boolean;
  ip: string;
  user_agent: string;
  created_at: string;
  last_seen_at: string;
  expires_at: string;
}

export interface AdminTopConsumer {
  user_id: string;
  email: string;
  total_bytes: number;
  quota_bytes: number;
  slot_count: number;
  snapshot_count: number;
  vault_version: number;
  utilization_pct?: number;
  status?: UserStatus;
}

export interface DailyTrendPoint {
  date: string;
  new_users: number;
  logins: number;
  sync_uploads: number;
  audit_ok: number;
  audit_warn: number;
  audit_error: number;
}

export interface QuotaBucket {
  bucket: string;
  min_pct: number;
  max_pct: number;
  user_count: number;
  total_bytes: number;
}

export interface AdminAnalytics {
  days: number;
  generated_at: string;
  active_users: {
    d1: number;
    d7: number;
    d30: number;
  };
  trends: DailyTrendPoint[];
  quota_buckets: QuotaBucket[];
  audit_summary_window: {
    total: number;
    ok: number;
    warn: number;
    error: number;
    error_rate_pct: number;
    top_actions: Array<{ action: string; count: number }>;
  };
}

export interface AdminOverview {
  stats: {
    total_users: number;
    suspended_users?: number;
    initialized_vaults: number;
    active_sessions: number;
    active_users_24h?: number;
    active_users_7d?: number;
    active_users_30d?: number;
    audit_events_24h?: number;
    audit_errors_24h?: number;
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
    db_page_size?: number;
    db_page_count?: number;
    db_freelist_count?: number;
    table_row_counts?: Record<string, number>;
    last_gc_at?: string | null;
    last_checkpoint_at?: string | null;
    last_backup_at?: string | null;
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
  analytics?: AdminAnalytics;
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
  quota_utilization_pct?: number;
  slot_count: number;
  snapshot_count: number;
  active_sessions: number;
  last_sync_at: string | null;
  last_active_at?: string | null;
}

export interface AuditLogEntry {
  id: number;
  created_at: string;
  actor: string;
  actor_type?: string;
  action: string;
  target: string;
  status: string;
  detail: string;
}

export interface AdminSlotEnvelope {
  slot: string;
  vault_version?: number;
  schema_version?: number;
  revision: number;
  etag: string;
  byte_size: number;
  sha256_prefix?: string;
  cipher_fingerprint?: string;
  is_opaque_ciphertext?: boolean;
  updated_at: string;
}

export interface AdminSnapshotEnvelope {
  id: number;
  slot: string;
  vault_version: number;
  schema_version?: number;
  revision: number;
  etag: string;
  byte_size: number;
  sha256_prefix: string;
  cipher_fingerprint?: string;
  is_opaque_ciphertext?: boolean;
  created_at: string;
}

export interface AdminUserDetail {
  user: AdminUserSummary;
  vault_id: string;
  key_wrap_version: number;
  kdf_alg: string;
  kdf_iterations: number;
  slots: AdminSlotEnvelope[];
  snapshots: AdminSnapshotEnvelope[];
  sessions: Array<{
    id: string;
    device_name: string;
    platform: string;
    created_at: string;
    last_used_at: string;
    expires_at: string;
  }>;
  recent_audit?: AuditLogEntry[];
}

export interface DBSizeStats {
  db_main_bytes: number;
  db_wal_bytes: number;
  db_shm_bytes?: number;
  db_file_bytes: number;
  db_freelist_bytes?: number;
}

export interface PurgeStats {
  otp_challenges_deleted: number;
  sessions_deleted: number;
  refresh_tokens_deleted: number;
  idempotency_keys_deleted: number;
  grace_tokens_scrubbed: number;
  audit_logs_deleted: number;
  admin_revoked_deleted?: number;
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
    expired_grace_tokens?: number;
    expired_admin_revoked?: number;
    total_rows?: number;
    estimated_reclaim_bytes?: number;
  };
  sqlite?: {
    journal_mode: string;
    page_size: number;
    page_count: number;
    freelist_count: number;
    secure_delete: boolean;
    file_backed: boolean;
  };
  table_row_counts?: Record<string, number>;
  maintenance?: {
    last_gc_at: string | null;
    last_checkpoint_at: string | null;
    last_backup_at: string | null;
    estimated_backup_bytes: number;
  };
}

export interface GCPreviewResult {
  dry_run: true;
  reclaimed: PurgeStats;
  total_rows: number;
  estimated_reclaim_bytes: number;
  checked_at: string;
}

export interface GCRunResult {
  dry_run?: boolean;
  reclaimed: PurgeStats;
  total_rows?: number;
  ran_at: string;
  db_sizes_before?: DBSizeStats;
  db_sizes_after?: DBSizeStats;
}

export interface CheckpointResult {
  db_main_bytes: number;
  db_wal_bytes: number;
  db_shm_bytes?: number;
  db_file_bytes: number;
  db_freelist_bytes?: number;
  ran_at: string;
  before?: DBSizeStats;
  after?: DBSizeStats;
  reclaimed_wal_bytes?: number;
}

export interface AuditListSummary {
  total_filtered: number;
  by_status: {
    ok: number;
    warn: number;
    failed: number;
    error: number;
  };
  top_actions: Array<{ action: string; count: number }>;
  available_actions: string[];
}

export interface AuditListResponse {
  entries: AuditLogEntry[];
  total: number;
  page: number;
  limit: number;
  has_more?: boolean;
  summary?: AuditListSummary;
}

export interface SecurityChecklistItem {
  id: string;
  category: string;
  status: 'pass' | 'warn' | 'fail';
  detail: string;
  value: string;
}

export interface AdminConfigSnapshot {
  runtime: {
    env: string;
    version: string;
    go_version?: string;
    uptime_sec?: number;
    site_name: string;
    public_url: string;
    docs_url?: string;
    homepage_url?: string;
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
  checklist?: SecurityChecklistItem[];
}

export interface MailerDiagnostics {
  mode: string;
  from: string;
  smtp_host?: string;
  smtp_port?: number;
  tls_mode?: string;
  auth_configured?: boolean;
}

export interface MailerTestResponse {
  sent: boolean;
  mailer_mode: string;
  to: string;
  latency_ms?: number;
  tested_at?: string;
  diagnostics?: MailerDiagnostics;
}

export const BACKUP_DOWNLOAD_URL = '/api/admin/maintenance/backup';

async function downloadAttachment(url: string, fallbackName: string, signal?: AbortSignal): Promise<{ blob: Blob; filename: string }> {
  const resp = await fetch(url, {
    credentials: 'same-origin',
    signal,
  });
  if (!resp.ok) {
    const data = await resp.json().catch(() => null);
    const code = data?.error?.code ?? 'HTTP_ERROR';
    const message = data?.error?.message ?? `Download failed (${resp.status})`;
    if (resp.status === 401) {
      unauthorizedHandler?.();
    }
    throw new ApiError(resp.status, code, message);
  }
  const disposition = resp.headers.get('Content-Disposition') ?? '';
  const match = disposition.match(/filename="?([^";\n]+)"?/i);
  const filename = match?.[1] || fallbackName;
  const blob = await resp.blob();
  return { blob, filename };
}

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
  listAdminSessions: (signal?: AbortSignal) =>
    request<{ sessions: AdminActiveSession[]; total: number }>('/api/admin/sessions', { signal }),
  revokeAdminSession: (id: string) =>
    request<void>(`/api/admin/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  revokeOtherAdminSessions: (includeCurrent = false) =>
    request<{ revoked_count: number; include_current: boolean }>(
      `/api/admin/sessions${includeCurrent ? '?include_current=true' : ''}`,
      { method: 'DELETE' },
    ),
  getOverview: async (days: AnalyticsWindowDays = 14, signal?: AbortSignal) => {
    const res = await request<AdminOverview>(`/api/admin/overview?days=${days}`, { signal });
    updateSiteName(res.runtime?.site_name);
    return res;
  },
  getAnalytics: (days: AnalyticsWindowDays = 14, signal?: AbortSignal) =>
    request<AdminAnalytics>(`/api/admin/analytics?days=${days}`, { signal }),
  listUsers: (
    params: {
      q?: string;
      filter?: UserFilter;
      sort?: UserSort;
      page?: number;
      limit?: number;
    },
    signal?: AbortSignal,
  ) => {
    const sp = new URLSearchParams();
    if (params.q) sp.set('q', params.q);
    if (params.filter) sp.set('filter', params.filter);
    if (params.sort) sp.set('sort', params.sort);
    if (params.page) sp.set('page', String(params.page));
    if (params.limit) sp.set('limit', String(params.limit));
    return request<{
      users: AdminUserSummary[];
      total: number;
      page: number;
      limit: number;
      has_more?: boolean;
      sort?: string;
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
  updateUserStatus: (id: string, status: UserStatus, reason?: string) =>
    request<{ user_id: string; status: UserStatus; disabled_at: string | null }>(
      `/api/admin/users/${encodeURIComponent(id)}/status`,
      {
        method: 'PATCH',
        body: JSON.stringify(reason?.trim() ? { status, reason: reason.trim() } : { status }),
      },
    ),
  revokeUserSession: (id: string, sessionId: string) =>
    request<void>(
      `/api/admin/users/${encodeURIComponent(id)}/sessions/${encodeURIComponent(sessionId)}`,
      { method: 'DELETE' },
    ),
  revokeUserSessions: (id: string, reason?: string) =>
    request<{ user_id: string; revoked: boolean }>(
      `/api/admin/users/${encodeURIComponent(id)}/revoke-sessions`,
      {
        method: 'POST',
        body: reason?.trim() ? JSON.stringify({ reason: reason.trim() }) : undefined,
      },
    ),
  resetUserVault: (id: string, confirmEmail: string, reason?: string) =>
    request<{ user_id: string; reset: boolean; next_vault_version: number }>(
      `/api/admin/users/${encodeURIComponent(id)}/reset-vault`,
      {
        method: 'POST',
        body: JSON.stringify(
          reason?.trim()
            ? { confirm_email: confirmEmail, reason: reason.trim() }
            : { confirm_email: confirmEmail },
        ),
      },
    ),
  deleteUser: (id: string, reason?: string) =>
    request<void>(`/api/admin/users/${encodeURIComponent(id)}`, {
      method: 'DELETE',
      body: reason?.trim() ? JSON.stringify({ reason: reason.trim() }) : undefined,
    }),
  getStorage: (signal?: AbortSignal) => request<AdminStorageStats>('/api/admin/storage', { signal }),
  previewGC: (signal?: AbortSignal) =>
    request<GCPreviewResult>('/api/admin/maintenance/gc/preview', { signal }),
  runGC: () =>
    request<GCRunResult>('/api/admin/maintenance/gc', { method: 'POST' }),
  checkpointWAL: () =>
    request<CheckpointResult>('/api/admin/maintenance/checkpoint', { method: 'POST' }),
  downloadBackup: (signal?: AbortSignal) =>
    downloadAttachment(BACKUP_DOWNLOAD_URL, 'fluentread-cloud-backup.db', signal),
  listAudit: (
    params: {
      q?: string;
      actor_type?: AuditActorType;
      action?: string;
      status?: string;
      from?: string;
      to?: string;
      page?: number;
      limit?: number;
    },
    signal?: AbortSignal,
  ) => {
    const sp = new URLSearchParams();
    if (params.q) sp.set('q', params.q);
    if (params.actor_type) sp.set('actor_type', params.actor_type);
    if (params.action) sp.set('action', params.action);
    if (params.status) sp.set('status', params.status);
    if (params.from) sp.set('from', params.from);
    if (params.to) sp.set('to', params.to);
    if (params.page) sp.set('page', String(params.page));
    if (params.limit) sp.set('limit', String(params.limit));
    return request<AuditListResponse>(`/api/admin/audit?${sp.toString()}`, { signal });
  },
  exportAudit: (
    params: {
      format: 'csv' | 'json';
      q?: string;
      actor_type?: AuditActorType;
      action?: string;
      status?: string;
      from?: string;
      to?: string;
      limit?: number;
    },
    signal?: AbortSignal,
  ) => {
    const sp = new URLSearchParams();
    sp.set('format', params.format);
    if (params.q) sp.set('q', params.q);
    if (params.actor_type) sp.set('actor_type', params.actor_type);
    if (params.action) sp.set('action', params.action);
    if (params.status) sp.set('status', params.status);
    if (params.from) sp.set('from', params.from);
    if (params.to) sp.set('to', params.to);
    if (params.limit) sp.set('limit', String(params.limit));
    return downloadAttachment(
      `/api/admin/audit/export?${sp.toString()}`,
      `fluentread-audit.${params.format}`,
      signal,
    );
  },
  getConfig: async (signal?: AbortSignal) => {
    const res = await request<AdminConfigSnapshot>('/api/admin/config', { signal });
    updateSiteName(res.runtime?.site_name);
    return res;
  },
  sendTestEmail: (email: string) =>
    request<MailerTestResponse>('/api/admin/mailer/test', {
      method: 'POST',
      body: JSON.stringify({ email }),
    }),
};
