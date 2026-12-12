package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/store"
)

func (s *SQLiteStore) dbSizeStats(ctx context.Context) domain.DBSizeStats {
	var stats domain.DBSizeStats
	if s.filePath != "" {
		if info, err := os.Stat(s.filePath); err == nil {
			stats.MainBytes = info.Size()
		}
		if info, err := os.Stat(s.filePath + "-wal"); err == nil {
			stats.WalBytes = info.Size()
		}
		if info, err := os.Stat(s.filePath + "-shm"); err == nil {
			stats.ShmBytes = info.Size()
		}
		stats.FileBytes = stats.MainBytes + stats.WalBytes + stats.ShmBytes
	}
	var pageSize, freelistCount int64
	if err := s.db.QueryRowContext(ctx, `PRAGMA page_size;`).Scan(&pageSize); err == nil && pageSize > 0 {
		if err := s.db.QueryRowContext(ctx, `PRAGMA freelist_count;`).Scan(&freelistCount); err == nil && freelistCount > 0 {
			stats.FreelistBytes = pageSize * freelistCount
		}
	}
	return stats
}

func escapeLike(raw string) string {
	r := strings.ReplaceAll(raw, `\`, `\\`)
	r = strings.ReplaceAll(r, `%`, `\%`)
	r = strings.ReplaceAll(r, `_`, `\_`)
	return r
}

func (s *SQLiteStore) RecordAuditLog(ctx context.Context, entry domain.AuditLogEntry) error {
	createdAt := entry.CreatedAt
	if createdAt == "" {
		createdAt = formatTime(time.Now().UTC())
	}
	status := entry.Status
	if status == "" {
		status = "ok"
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO audit_logs (created_at, actor, action, target, status, detail)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		createdAt, entry.Actor, entry.Action, entry.Target, status, entry.Detail,
	)
	return err
}

func (s *SQLiteStore) ListAuditLogs(ctx context.Context, action, status string, limit, offset int) ([]domain.AuditLogEntry, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	action = strings.TrimSpace(action)
	status = strings.TrimSpace(status)

	var (
		clauses []string
		args    []any
	)
	if action != "" {
		clauses = append(clauses, "action = ?")
		args = append(args, action)
	}
	if status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, status)
	}
	whereSQL := ""
	if len(clauses) > 0 {
		whereSQL = " WHERE " + strings.Join(clauses, " AND ")
	}

	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs`+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, created_at, actor, action, target, status, detail
		 FROM audit_logs`+whereSQL+`
		 ORDER BY id DESC
		 LIMIT ? OFFSET ?`,
		queryArgs...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	entries := make([]domain.AuditLogEntry, 0)
	for rows.Next() {
		var e domain.AuditLogEntry
		if err := rows.Scan(&e.ID, &e.CreatedAt, &e.Actor, &e.Action, &e.Target, &e.Status, &e.Detail); err != nil {
			return nil, 0, err
		}
		entries = append(entries, e)
	}
	return entries, total, rows.Err()
}

func (s *SQLiteStore) GetAdminOverview(ctx context.Context, now time.Time, defaultQuota int64) (domain.AdminOverviewStats, error) {
	nowStr := formatTime(now)
	since24h := formatTime(now.Add(-24 * time.Hour))
	dbSizes := s.dbSizeStats(ctx)

	stats := domain.AdminOverviewStats{
		DBFileBytes:     dbSizes.FileBytes,
		DBMainBytes:     dbSizes.MainBytes,
		DBWalBytes:      dbSizes.WalBytes,
		DBShmBytes:      dbSizes.ShmBytes,
		DBFreelistBytes: dbSizes.FreelistBytes,
		TopConsumers:    make([]domain.AdminTopConsumer, 0),
	}

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&stats.TotalUsers); err != nil {
		return stats, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE disabled_at IS NOT NULL`).Scan(&stats.SuspendedUsers); err != nil {
		return stats, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM vault_meta WHERE initialized = 1`).Scan(&stats.InitializedVaults); err != nil {
		return stats, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE revoked_at IS NULL AND expires_at > ?`, nowStr).Scan(&stats.ActiveSessions); err != nil {
		return stats, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(byte_size), 0), COUNT(*) FROM vault_blobs`).Scan(&stats.TotalActiveBytes, &stats.TotalSlots); err != nil {
		return stats, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(byte_size), 0), COUNT(*) FROM vault_snapshots`).Scan(&stats.TotalSnapBytes, &stats.TotalSnapshots); err != nil {
		return stats, err
	}
	stats.TotalStorageBytes = stats.TotalActiveBytes + stats.TotalSnapBytes

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM vault_blobs WHERE updated_at >= ?`, since24h).Scan(&stats.SyncsLast24h); err != nil {
		return stats, err
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT u.id, u.email,
		        COALESCE(q.active_bytes, 0) + COALESCE(q.snapshot_bytes, 0) AS total_bytes,
		        COALESCE(u.quota_bytes_override, ?) AS effective_quota,
		        COALESCE(q.slot_count, 0),
		        COALESCE(q.snapshot_count, 0),
		        COALESCE(vm.vault_version, 0)
		 FROM users u
		 LEFT JOIN usage_quotas q ON q.user_id = u.id
		 LEFT JOIN vault_meta vm ON vm.user_id = u.id
		 ORDER BY total_bytes DESC, u.created_at ASC
		 LIMIT 6`,
		defaultQuota,
	)
	if err != nil {
		return stats, err
	}
	defer rows.Close()

	for rows.Next() {
		var c domain.AdminTopConsumer
		if err := rows.Scan(&c.UserID, &c.Email, &c.TotalBytes, &c.QuotaBytes, &c.SlotCount, &c.SnapshotCnt, &c.VaultVersion); err != nil {
			return stats, err
		}
		stats.TopConsumers = append(stats.TopConsumers, c)
	}
	return stats, rows.Err()
}

func (s *SQLiteStore) ListAdminUsers(ctx context.Context, query, filter string, limit, offset int, now time.Time, defaultQuota int64) ([]domain.AdminUserSummary, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	nowStr := formatTime(now)
	q := strings.TrimSpace(query)
	f := strings.ToLower(strings.TrimSpace(filter))

	var (
		clauses []string
		args    []any
	)
	if q != "" {
		like := "%" + escapeLike(strings.ToLower(q)) + "%"
		clauses = append(clauses, `(LOWER(u.email) LIKE ? ESCAPE '\' OR LOWER(u.id) LIKE ? ESCAPE '\')`)
		args = append(args, like, like)
	}
	switch f {
	case "active":
		clauses = append(clauses, `u.disabled_at IS NULL`)
	case "suspended":
		clauses = append(clauses, `u.disabled_at IS NOT NULL`)
	case "near_quota":
		clauses = append(clauses, `(COALESCE(q.active_bytes, 0) + COALESCE(q.snapshot_bytes, 0)) * 5 >= COALESCE(u.quota_bytes_override, ?) * 4`)
		args = append(args, defaultQuota)
	case "uninit":
		clauses = append(clauses, `COALESCE(vm.initialized, 0) = 0`)
	}

	whereSQL := ""
	if len(clauses) > 0 {
		whereSQL = " WHERE " + strings.Join(clauses, " AND ")
	}

	var total int64
	countSQL := `
		SELECT COUNT(*)
		FROM users u
		LEFT JOIN vault_meta vm ON vm.user_id = u.id
		LEFT JOIN usage_quotas q ON q.user_id = u.id` + whereSQL
	if err := s.db.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// Paginate user rows first in a CTE, then aggregate active sessions and last sync ONLY for the page.
	listSQL := `
		WITH page_users AS (
			SELECT u.id, u.email, u.disabled_at, u.created_at, u.updated_at, u.quota_bytes_override,
			       COALESCE(vm.initialized, 0) AS vault_initialized,
			       COALESCE(vm.vault_version, 0) AS vault_version,
			       COALESCE(q.active_bytes, 0) AS active_bytes,
			       COALESCE(q.snapshot_bytes, 0) AS snapshot_bytes,
			       COALESCE(q.slot_count, 0) AS slot_count,
			       COALESCE(q.snapshot_count, 0) AS snapshot_count
			FROM users u
			LEFT JOIN vault_meta vm ON vm.user_id = u.id
			LEFT JOIN usage_quotas q ON q.user_id = u.id` + whereSQL + `
			ORDER BY (COALESCE(q.active_bytes, 0) + COALESCE(q.snapshot_bytes, 0)) DESC, u.created_at DESC
			LIMIT ? OFFSET ?
		)
		SELECT pu.id, pu.email, pu.disabled_at, pu.created_at, pu.updated_at, pu.quota_bytes_override,
		       pu.vault_initialized, pu.vault_version,
		       pu.active_bytes, pu.snapshot_bytes,
		       pu.slot_count, pu.snapshot_count,
		       COALESCE(sc.cnt, 0),
		       ls.last_sync_at
		FROM page_users pu
		LEFT JOIN (
			SELECT user_id, COUNT(*) AS cnt
			FROM sessions
			WHERE user_id IN (SELECT id FROM page_users)
			  AND revoked_at IS NULL
			  AND expires_at > ?
			GROUP BY user_id
		) sc ON sc.user_id = pu.id
		LEFT JOIN (
			SELECT user_id, MAX(updated_at) AS last_sync_at
			FROM vault_blobs
			WHERE user_id IN (SELECT id FROM page_users)
			GROUP BY user_id
		) ls ON ls.user_id = pu.id
		ORDER BY (pu.active_bytes + pu.snapshot_bytes) DESC, pu.created_at DESC`

	listArgs := append(append([]any{}, args...), limit, offset, nowStr)
	rows, err := s.db.QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	users := make([]domain.AdminUserSummary, 0)
	for rows.Next() {
		var (
			u           domain.AdminUserSummary
			disabledStr sql.NullString
			quotaOvr    sql.NullInt64
			vaultInit   int
			lastSyncStr sql.NullString
		)
		if err := rows.Scan(
			&u.ID, &u.Email, &disabledStr, &u.CreatedAt, &u.UpdatedAt, &quotaOvr,
			&vaultInit, &u.VaultVersion,
			&u.ActiveBytes, &u.SnapshotBytes,
			&u.SlotCount, &u.SnapshotCount,
			&u.ActiveSessions, &lastSyncStr,
		); err != nil {
			return nil, 0, err
		}
		if disabledStr.Valid && disabledStr.String != "" {
			u.Status = "suspended"
			v := disabledStr.String
			u.DisabledAt = &v
		} else {
			u.Status = "active"
		}
		u.VaultInitialized = vaultInit == 1
		u.TotalBytes = u.ActiveBytes + u.SnapshotBytes
		u.EffectiveQuota = defaultQuota
		if quotaOvr.Valid && quotaOvr.Int64 > 0 {
			v := quotaOvr.Int64
			u.CustomQuotaBytes = &v
			u.EffectiveQuota = v
		}
		if lastSyncStr.Valid && lastSyncStr.String != "" {
			s := lastSyncStr.String
			u.LastSyncAt = &s
		}
		users = append(users, u)
	}
	return users, total, rows.Err()
}

func (s *SQLiteStore) GetAdminUserDetail(ctx context.Context, userID string, now time.Time, defaultQuota int64) (domain.AdminUserDetail, error) {
	nowStr := formatTime(now)
	var (
		detail      domain.AdminUserDetail
		disabledStr sql.NullString
		quotaOvr    sql.NullInt64
		vaultInit   int
		lastSyncStr sql.NullString
	)

	err := s.db.QueryRowContext(ctx,
		`SELECT u.id, u.email, u.disabled_at, u.created_at, u.updated_at, u.quota_bytes_override,
		        COALESCE(vm.initialized, 0), COALESCE(vm.vault_version, 0),
		        COALESCE(vm.vault_id, ''), COALESCE(vm.key_wrap_version, 0),
		        COALESCE(vm.kdf_alg, ''), COALESCE(vm.kdf_iterations, 0),
		        COALESCE(q.active_bytes, 0), COALESCE(q.snapshot_bytes, 0),
		        COALESCE(q.slot_count, 0), COALESCE(q.snapshot_count, 0),
		        (SELECT COUNT(*) FROM sessions s WHERE s.user_id = u.id AND s.revoked_at IS NULL AND s.expires_at > ?),
		        (SELECT MAX(b.updated_at) FROM vault_blobs b WHERE b.user_id = u.id)
		 FROM users u
		 LEFT JOIN vault_meta vm ON vm.user_id = u.id
		 LEFT JOIN usage_quotas q ON q.user_id = u.id
		 WHERE u.id = ?`,
		nowStr, userID,
	).Scan(
		&detail.User.ID, &detail.User.Email, &disabledStr, &detail.User.CreatedAt, &detail.User.UpdatedAt, &quotaOvr,
		&vaultInit, &detail.User.VaultVersion,
		&detail.VaultID, &detail.KeyWrapVersion,
		&detail.KDFAlg, &detail.KDFIterations,
		&detail.User.ActiveBytes, &detail.User.SnapshotBytes,
		&detail.User.SlotCount, &detail.User.SnapshotCount,
		&detail.User.ActiveSessions, &lastSyncStr,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.AdminUserDetail{}, store.ErrNotFound
		}
		return domain.AdminUserDetail{}, err
	}

	if disabledStr.Valid && disabledStr.String != "" {
		detail.User.Status = "suspended"
		v := disabledStr.String
		detail.User.DisabledAt = &v
	} else {
		detail.User.Status = "active"
	}

	detail.User.VaultInitialized = vaultInit == 1
	detail.User.TotalBytes = detail.User.ActiveBytes + detail.User.SnapshotBytes
	detail.User.EffectiveQuota = defaultQuota
	if quotaOvr.Valid && quotaOvr.Int64 > 0 {
		v := quotaOvr.Int64
		detail.User.CustomQuotaBytes = &v
		detail.User.EffectiveQuota = v
	}
	if lastSyncStr.Valid && lastSyncStr.String != "" {
		v := lastSyncStr.String
		detail.User.LastSyncAt = &v
	}

	slots, err := loadSlotSummaries(ctx, s.db, userID)
	if err != nil {
		return domain.AdminUserDetail{}, err
	}
	detail.Slots = slots

	// Snapshot metadata ONLY (never return payload ciphertext in admin API).
	snapRows, err := s.db.QueryContext(ctx,
		`SELECT id, slot, vault_version, revision, etag, byte_size, sha256_hex, created_at
		 FROM vault_snapshots
		 WHERE user_id = ?
		 ORDER BY id DESC
		 LIMIT 30`,
		userID,
	)
	if err != nil {
		return domain.AdminUserDetail{}, err
	}
	defer snapRows.Close()

	detail.Snapshots = make([]domain.AdminSnapshotMeta, 0)
	for snapRows.Next() {
		var (
			sm     domain.AdminSnapshotMeta
			shaHex string
		)
		if err := snapRows.Scan(&sm.ID, &sm.Slot, &sm.VaultVersion, &sm.Revision, &sm.ETag, &sm.ByteSize, &shaHex, &sm.CreatedAt); err != nil {
			return domain.AdminUserDetail{}, err
		}
		if len(shaHex) > 12 {
			sm.SHA256Prefix = shaHex[:12]
		} else {
			sm.SHA256Prefix = shaHex
		}
		detail.Snapshots = append(detail.Snapshots, sm)
	}
	if err := snapRows.Err(); err != nil {
		return domain.AdminUserDetail{}, err
	}

	sessions, err := s.ListActiveSessions(ctx, userID, now)
	if err != nil {
		return domain.AdminUserDetail{}, err
	}
	detail.Sessions = make([]domain.SessionInfo, 0, len(sessions))
	for _, sess := range sessions {
		detail.Sessions = append(detail.Sessions, domain.SessionInfo{
			ID:         sess.ID,
			DeviceName: sess.DeviceName,
			Platform:   sess.Platform,
			CreatedAt:  sess.CreatedAt.UTC().Format(time.RFC3339),
			LastUsedAt: sess.LastUsedAt.UTC().Format(time.RFC3339),
			ExpiresAt:  sess.ExpiresAt.UTC().Format(time.RFC3339),
		})
	}

	return detail, nil
}

func (s *SQLiteStore) SetUserQuotaOverride(ctx context.Context, userID string, quotaBytes *int64, now time.Time) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		var val any
		if quotaBytes != nil {
			val = *quotaBytes
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE users SET quota_bytes_override = ?, updated_at = ? WHERE id = ?`,
			val, formatTime(now), userID,
		)
		if err != nil {
			return fmt.Errorf("update user quota override: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return store.ErrNotFound
		}
		return nil
	})
}

func (s *SQLiteStore) GetAdminStorageStats(ctx context.Context, now time.Time) (domain.AdminStorageStats, error) {
	nowStr := formatTime(now)
	cutoff24h := formatTime(now.Add(-24 * time.Hour))
	cutoff7d := formatTime(now.Add(-7 * 24 * time.Hour))
	cutoff30d := formatTime(now.Add(-30 * 24 * time.Hour))

	dbSizes := s.dbSizeStats(ctx)
	allowed := domain.AllowedSlots()
	slotMap := make(map[string]*domain.AdminSlotStorageBreakdown, len(allowed))
	out := domain.AdminStorageStats{
		DBFileBytes:     dbSizes.FileBytes,
		DBMainBytes:     dbSizes.MainBytes,
		DBWalBytes:      dbSizes.WalBytes,
		DBShmBytes:      dbSizes.ShmBytes,
		DBFreelistBytes: dbSizes.FreelistBytes,
		BySlot:          make([]domain.AdminSlotStorageBreakdown, len(allowed)),
	}
	for i, slot := range allowed {
		out.BySlot[i] = domain.AdminSlotStorageBreakdown{Slot: slot}
		slotMap[slot] = &out.BySlot[i]
	}

	// Single covering-index GROUP BY scan for vault_blobs.
	blobRows, err := s.db.QueryContext(ctx, `SELECT slot, COUNT(*), COALESCE(SUM(byte_size), 0) FROM vault_blobs GROUP BY slot`)
	if err != nil {
		return out, fmt.Errorf("aggregate vault_blobs by slot: %w", err)
	}
	for blobRows.Next() {
		var (
			slot  string
			cnt   int64
			bytes int64
		)
		if err := blobRows.Scan(&slot, &cnt, &bytes); err != nil {
			_ = blobRows.Close()
			return out, err
		}
		out.TotalSlots += cnt
		out.TotalActiveBytes += bytes
		if item, ok := slotMap[slot]; ok {
			item.ActiveCount = cnt
			item.ActiveBytes = bytes
		}
	}
	if err := blobRows.Err(); err != nil {
		_ = blobRows.Close()
		return out, err
	}
	_ = blobRows.Close()

	// Single covering-index GROUP BY scan for vault_snapshots.
	snapRows, err := s.db.QueryContext(ctx, `SELECT slot, COUNT(*), COALESCE(SUM(byte_size), 0) FROM vault_snapshots GROUP BY slot`)
	if err != nil {
		return out, fmt.Errorf("aggregate vault_snapshots by slot: %w", err)
	}
	for snapRows.Next() {
		var (
			slot  string
			cnt   int64
			bytes int64
		)
		if err := snapRows.Scan(&slot, &cnt, &bytes); err != nil {
			_ = snapRows.Close()
			return out, err
		}
		out.TotalSnapshots += cnt
		out.TotalSnapBytes += bytes
		if item, ok := slotMap[slot]; ok {
			item.SnapshotCount = cnt
			item.SnapshotBytes = bytes
		}
	}
	if err := snapRows.Err(); err != nil {
		_ = snapRows.Close()
		return out, err
	}
	_ = snapRows.Close()

	out.TotalStorageBytes = out.TotalActiveBytes + out.TotalSnapBytes

	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM otp_challenges WHERE expires_at <= ? OR (consumed_at IS NOT NULL AND consumed_at <= ?)`,
		cutoff24h, cutoff24h,
	).Scan(&out.Reclaimable.ExpiredOTPs); err != nil {
		return out, fmt.Errorf("count reclaimable otps: %w", err)
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sessions WHERE expires_at <= ? OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
		cutoff7d, cutoff7d,
	).Scan(&out.Reclaimable.ExpiredSessions); err != nil {
		return out, fmt.Errorf("count reclaimable sessions: %w", err)
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM refresh_tokens WHERE expires_at <= ? OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
		cutoff7d, cutoff7d,
	).Scan(&out.Reclaimable.ExpiredRefreshTokens); err != nil {
		return out, fmt.Errorf("count reclaimable refresh tokens: %w", err)
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM idempotency_keys WHERE (expires_at != '' AND expires_at <= ?) OR (expires_at = '' AND created_at <= ?)`,
		nowStr, cutoff24h,
	).Scan(&out.Reclaimable.ExpiredIdempotencyKeys); err != nil {
		return out, fmt.Errorf("count reclaimable idempotency keys: %w", err)
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM audit_logs WHERE created_at <= ?`,
		cutoff30d,
	).Scan(&out.Reclaimable.OldAuditLogs); err != nil {
		return out, fmt.Errorf("count reclaimable audit logs: %w", err)
	}

	return out, nil
}
