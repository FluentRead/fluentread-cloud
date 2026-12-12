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

func (s *SQLiteStore) dbFileSizeBytes() int64 {
	if s.filePath == "" {
		return 0
	}
	var total int64
	for _, p := range []string{s.filePath, s.filePath + "-wal"} {
		if info, err := os.Stat(p); err == nil {
			total += info.Size()
		}
	}
	return total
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

func (s *SQLiteStore) ListAuditLogs(ctx context.Context, action string, limit, offset int) ([]domain.AuditLogEntry, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	action = strings.TrimSpace(action)

	var total int64
	if action != "" {
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs WHERE action = ?`, action).Scan(&total); err != nil {
			return nil, 0, err
		}
	} else {
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs`).Scan(&total); err != nil {
			return nil, 0, err
		}
	}

	var (
		rows *sql.Rows
		err  error
	)
	if action != "" {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, created_at, actor, action, target, status, detail
			 FROM audit_logs
			 WHERE action = ?
			 ORDER BY id DESC
			 LIMIT ? OFFSET ?`,
			action, limit, offset,
		)
	} else {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, created_at, actor, action, target, status, detail
			 FROM audit_logs
			 ORDER BY id DESC
			 LIMIT ? OFFSET ?`,
			limit, offset,
		)
	}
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

	stats := domain.AdminOverviewStats{
		DBFileBytes:  s.dbFileSizeBytes(),
		TopConsumers: make([]domain.AdminTopConsumer, 0),
	}

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&stats.TotalUsers); err != nil {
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

func (s *SQLiteStore) ListAdminUsers(ctx context.Context, query string, limit, offset int, now time.Time, defaultQuota int64) ([]domain.AdminUserSummary, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	nowStr := formatTime(now)
	q := strings.TrimSpace(query)

	var total int64
	if q != "" {
		like := "%" + escapeLike(strings.ToLower(q)) + "%"
		if err := s.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM users WHERE LOWER(email) LIKE ? ESCAPE '\' OR LOWER(id) LIKE ? ESCAPE '\'`,
			like, like,
		).Scan(&total); err != nil {
			return nil, 0, err
		}
	} else {
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&total); err != nil {
			return nil, 0, err
		}
	}

	baseSQL := `
		SELECT u.id, u.email, u.created_at, u.updated_at, u.quota_bytes_override,
		       COALESCE(vm.initialized, 0), COALESCE(vm.vault_version, 0),
		       COALESCE(q.active_bytes, 0), COALESCE(q.snapshot_bytes, 0),
		       COALESCE(q.slot_count, 0), COALESCE(q.snapshot_count, 0),
		       (SELECT COUNT(*) FROM sessions s WHERE s.user_id = u.id AND s.revoked_at IS NULL AND s.expires_at > ?),
		       (SELECT MAX(b.updated_at) FROM vault_blobs b WHERE b.user_id = u.id)
		FROM users u
		LEFT JOIN vault_meta vm ON vm.user_id = u.id
		LEFT JOIN usage_quotas q ON q.user_id = u.id`

	var (
		rows *sql.Rows
		err  error
	)
	if q != "" {
		like := "%" + escapeLike(strings.ToLower(q)) + "%"
		rows, err = s.db.QueryContext(ctx,
			baseSQL+` WHERE LOWER(u.email) LIKE ? ESCAPE '\' OR LOWER(u.id) LIKE ? ESCAPE '\'
			ORDER BY (COALESCE(q.active_bytes, 0) + COALESCE(q.snapshot_bytes, 0)) DESC, u.created_at DESC
			LIMIT ? OFFSET ?`,
			nowStr, like, like, limit, offset,
		)
	} else {
		rows, err = s.db.QueryContext(ctx,
			baseSQL+`
			ORDER BY (COALESCE(q.active_bytes, 0) + COALESCE(q.snapshot_bytes, 0)) DESC, u.created_at DESC
			LIMIT ? OFFSET ?`,
			nowStr, limit, offset,
		)
	}
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	users := make([]domain.AdminUserSummary, 0)
	for rows.Next() {
		var (
			u           domain.AdminUserSummary
			quotaOvr    sql.NullInt64
			vaultInit   int
			lastSyncStr sql.NullString
		)
		if err := rows.Scan(
			&u.ID, &u.Email, &u.CreatedAt, &u.UpdatedAt, &quotaOvr,
			&vaultInit, &u.VaultVersion,
			&u.ActiveBytes, &u.SnapshotBytes,
			&u.SlotCount, &u.SnapshotCount,
			&u.ActiveSessions, &lastSyncStr,
		); err != nil {
			return nil, 0, err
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
		quotaOvr    sql.NullInt64
		vaultInit   int
		lastSyncStr sql.NullString
	)

	err := s.db.QueryRowContext(ctx,
		`SELECT u.id, u.email, u.created_at, u.updated_at, u.quota_bytes_override,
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
		&detail.User.ID, &detail.User.Email, &detail.User.CreatedAt, &detail.User.UpdatedAt, &quotaOvr,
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

	out := domain.AdminStorageStats{
		DBFileBytes: s.dbFileSizeBytes(),
		BySlot:      make([]domain.AdminSlotStorageBreakdown, 0, len(domain.AllowedSlots())),
	}

	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(byte_size), 0), COUNT(*) FROM vault_blobs`).Scan(&out.TotalActiveBytes, &out.TotalSlots); err != nil {
		return out, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(byte_size), 0), COUNT(*) FROM vault_snapshots`).Scan(&out.TotalSnapBytes, &out.TotalSnapshots); err != nil {
		return out, err
	}
	out.TotalStorageBytes = out.TotalActiveBytes + out.TotalSnapBytes

	for _, slot := range domain.AllowedSlots() {
		item := domain.AdminSlotStorageBreakdown{Slot: slot}
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(byte_size), 0) FROM vault_blobs WHERE slot = ?`, slot).Scan(&item.ActiveCount, &item.ActiveBytes); err != nil {
			return out, err
		}
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(byte_size), 0) FROM vault_snapshots WHERE slot = ?`, slot).Scan(&item.SnapshotCount, &item.SnapshotBytes); err != nil {
			return out, err
		}
		out.BySlot = append(out.BySlot, item)
	}

	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM otp_challenges WHERE expires_at <= ? OR (consumed_at IS NOT NULL AND consumed_at <= ?)`,
		cutoff24h, cutoff24h,
	).Scan(&out.Reclaimable.ExpiredOTPs)
	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sessions WHERE expires_at <= ? OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
		cutoff7d, cutoff7d,
	).Scan(&out.Reclaimable.ExpiredSessions)
	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM refresh_tokens WHERE expires_at <= ? OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
		cutoff7d, cutoff7d,
	).Scan(&out.Reclaimable.ExpiredRefreshTokens)
	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM idempotency_keys WHERE (expires_at != '' AND expires_at <= ?) OR (expires_at = '' AND created_at <= ?)`,
		nowStr, cutoff24h,
	).Scan(&out.Reclaimable.ExpiredIdempotencyKeys)
	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM audit_logs WHERE created_at <= ?`,
		cutoff30d,
	).Scan(&out.Reclaimable.OldAuditLogs)

	return out, nil
}
