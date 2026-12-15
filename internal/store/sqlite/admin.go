package sqlite

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/store"
)

func (s *SQLiteStore) GetDBSizeStats(ctx context.Context) domain.DBSizeStats {
	return s.dbSizeStats(ctx)
}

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
	var pageSize, pageCount, freelistCount int64
	if err := s.db.QueryRowContext(ctx, `PRAGMA page_size;`).Scan(&pageSize); err == nil && pageSize > 0 {
		stats.PageSize = pageSize
		if err := s.db.QueryRowContext(ctx, `PRAGMA page_count;`).Scan(&pageCount); err == nil && pageCount >= 0 {
			stats.PageCount = pageCount
			if stats.FileBytes == 0 && pageCount > 0 {
				stats.MainBytes = pageSize * pageCount
				stats.FileBytes = stats.MainBytes
			}
		}
		if err := s.db.QueryRowContext(ctx, `PRAGMA freelist_count;`).Scan(&freelistCount); err == nil && freelistCount >= 0 {
			stats.FreelistCount = freelistCount
			stats.FreelistBytes = pageSize * freelistCount
		}
	}
	var journalMode string
	if err := s.db.QueryRowContext(ctx, `PRAGMA journal_mode;`).Scan(&journalMode); err == nil {
		stats.JournalMode = strings.ToLower(strings.TrimSpace(journalMode))
	}
	return stats
}

func (s *SQLiteStore) tableRowCounts(ctx context.Context) map[string]int64 {
	tables := []string{
		"users",
		"sessions",
		"refresh_tokens",
		"vault_meta",
		"vault_blobs",
		"vault_snapshots",
		"otp_challenges",
		"idempotency_keys",
		"audit_logs",
	}
	counts := make(map[string]int64, len(tables))
	for _, tbl := range tables {
		var cnt int64
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+tbl).Scan(&cnt); err == nil {
			counts[tbl] = cnt
		}
	}
	return counts
}

func (s *SQLiteStore) SetSystemMeta(ctx context.Context, key, value string, now time.Time) error {
	if strings.TrimSpace(key) == "" {
		return errors.New("system_meta key must not be empty")
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO system_meta (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, formatTime(now),
	)
	return err
}

func (s *SQLiteStore) GetSystemMeta(ctx context.Context, keys ...string) (map[string]string, error) {
	out := make(map[string]string)
	if len(keys) == 0 {
		rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM system_meta`)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				return out, err
			}
			out[k] = v
		}
		return out, rows.Err()
	}
	placeholders := make([]string, len(keys))
	args := make([]any, len(keys))
	for i, k := range keys {
		placeholders[i] = "?"
		args[i] = k
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT key, value FROM system_meta WHERE key IN (`+strings.Join(placeholders, ",")+`)`,
		args...,
	)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return out, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

func escapeLike(raw string) string {
	r := strings.ReplaceAll(raw, `\`, `\\`)
	r = strings.ReplaceAll(r, `%`, `\%`)
	r = strings.ReplaceAll(r, `_`, `\_`)
	return r
}

func roundPct(used, quota int64) float64 {
	if quota <= 0 || used <= 0 {
		return 0
	}
	pct := (float64(used) / float64(quota)) * 100.0
	return math.Round(pct*10) / 10
}

func maskEmailForLookup(email string) string {
	parts := strings.Split(strings.TrimSpace(email), "@")
	if len(parts) != 2 || parts[0] == "" {
		return "***"
	}
	local := []rune(parts[0])
	if len(local) <= 2 {
		return string(local[:1]) + "***@" + parts[1]
	}
	return string(local[:2]) + "***@" + parts[1]
}

// extractEnvelopeProof safely extracts only non-sensitive schema_version and a heavily
// truncated hex fingerprint (first 8 hex chars + "..." + last 4 hex chars) of the opaque
// ciphertext bytes, immediately zeroing the decoded slice in memory.
func extractEnvelopeProof(payload []byte) (schemaVersion int, cipherFingerprint string) {
	schemaVersion = 1
	if len(payload) == 0 {
		return schemaVersion, ""
	}
	var env struct {
		SchemaVersion int    `json:"schema_version"`
		CiphertextB64 string `json:"ciphertext_b64"`
	}
	if err := json.Unmarshal(payload, &env); err != nil {
		return schemaVersion, ""
	}
	if env.SchemaVersion > 0 {
		schemaVersion = env.SchemaVersion
	}
	b64 := strings.TrimSpace(env.CiphertextB64)
	if b64 == "" {
		return schemaVersion, ""
	}
	ct, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		ct, err = base64.RawStdEncoding.DecodeString(b64)
		if err != nil || len(ct) == 0 {
			return schemaVersion, ""
		}
	}
	defer clear(ct)
	if len(ct) >= 6 {
		cipherFingerprint = hex.EncodeToString(ct[:4]) + "..." + hex.EncodeToString(ct[len(ct)-2:])
	} else {
		cipherFingerprint = hex.EncodeToString(ct)
	}
	return schemaVersion, cipherFingerprint
}

func sha256Prefix12(shaHex string) string {
	if len(shaHex) > 12 {
		return shaHex[:12]
	}
	return shaHex
}

func normalizeAuditBound(raw string, isEnd bool) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	// Date-only format YYYY-MM-DD
	if len(trimmed) == 10 {
		if t, err := time.Parse("2006-01-02", trimmed); err == nil {
			if isEnd {
				return t.UTC().Add(24*time.Hour - time.Nanosecond).Format(timeLayout)
			}
			return t.UTC().Format(timeLayout)
		}
	}
	if t, err := parseTime(trimmed); err == nil {
		return formatTime(t)
	}
	return ""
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
	actor := entry.Actor
	if actor == "" {
		actor = entry.ActorType
	}
	if actor == "" {
		actor = "system"
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO audit_logs (created_at, actor, action, target, status, detail, user_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		createdAt, actor, entry.Action, entry.Target, status, entry.Detail, entry.UserID,
	)
	return err
}

func buildAuditWhere(filter domain.AuditLogFilter) (string, []any) {
	var (
		clauses []string
		args    []any
	)
	if q := strings.TrimSpace(filter.Query); q != "" {
		like := "%" + escapeLike(strings.ToLower(q)) + "%"
		clauses = append(clauses, `(LOWER(action) LIKE ? ESCAPE '\' OR LOWER(actor) LIKE ? ESCAPE '\' OR LOWER(target) LIKE ? ESCAPE '\' OR LOWER(detail) LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like, like)
	}
	if actorType := strings.ToLower(strings.TrimSpace(filter.ActorType)); actorType != "" && actorType != "all" {
		clauses = append(clauses, `LOWER(actor) = ?`)
		args = append(args, actorType)
	}
	if action := strings.TrimSpace(filter.Action); action != "" && action != "all" {
		clauses = append(clauses, `action = ?`)
		args = append(args, action)
	}
	if st := strings.ToLower(strings.TrimSpace(filter.Status)); st != "" && st != "all" {
		if st == "error" {
			clauses = append(clauses, `LOWER(status) IN ('error', 'failed')`)
		} else {
			clauses = append(clauses, `LOWER(status) = ?`)
			args = append(args, st)
		}
	}
	if fromBound := normalizeAuditBound(filter.From, false); fromBound != "" {
		clauses = append(clauses, `created_at >= ?`)
		args = append(args, fromBound)
	}
	if toBound := normalizeAuditBound(filter.To, true); toBound != "" {
		clauses = append(clauses, `created_at <= ?`)
		args = append(args, toBound)
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func (s *SQLiteStore) ListAuditLogs(ctx context.Context, filter domain.AuditLogFilter) ([]domain.AuditLogEntry, int64, domain.AuditLogSummary, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 25
	}
	if limit > 10000 {
		limit = 10000
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	whereSQL, args := buildAuditWhere(filter)

	summary := domain.AuditLogSummary{
		ByStatus: map[string]int64{
			"ok":     0,
			"warn":   0,
			"failed": 0,
			"error":  0,
		},
		TopActions:       make([]domain.AuditActionCount, 0),
		AvailableActions: make([]string, 0),
	}

	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs`+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, summary, err
	}
	summary.TotalFiltered = total

	// Status breakdown over filtered rows.
	stRows, err := s.db.QueryContext(ctx, `SELECT LOWER(status), COUNT(*) FROM audit_logs`+whereSQL+` GROUP BY LOWER(status)`, args...)
	if err != nil {
		return nil, 0, summary, err
	}
	for stRows.Next() {
		var (
			st  string
			cnt int64
		)
		if err := stRows.Scan(&st, &cnt); err != nil {
			_ = stRows.Close()
			return nil, 0, summary, err
		}
		summary.ByStatus[st] = cnt
	}
	if err := stRows.Err(); err != nil {
		_ = stRows.Close()
		return nil, 0, summary, err
	}
	_ = stRows.Close()

	// Top actions over filtered rows.
	actRows, err := s.db.QueryContext(ctx,
		`SELECT action, COUNT(*) AS cnt FROM audit_logs`+whereSQL+` GROUP BY action ORDER BY cnt DESC, action ASC LIMIT 8`,
		args...,
	)
	if err != nil {
		return nil, 0, summary, err
	}
	for actRows.Next() {
		var ac domain.AuditActionCount
		if err := actRows.Scan(&ac.Action, &ac.Count); err != nil {
			_ = actRows.Close()
			return nil, 0, summary, err
		}
		summary.TopActions = append(summary.TopActions, ac)
	}
	if err := actRows.Err(); err != nil {
		_ = actRows.Close()
		return nil, 0, summary, err
	}
	_ = actRows.Close()

	// Distinct available actions across all audit_logs (for filter dropdowns).
	availRows, err := s.db.QueryContext(ctx, `SELECT DISTINCT action FROM audit_logs ORDER BY action ASC`)
	if err != nil {
		return nil, 0, summary, err
	}
	for availRows.Next() {
		var act string
		if err := availRows.Scan(&act); err != nil {
			_ = availRows.Close()
			return nil, 0, summary, err
		}
		if act != "" {
			summary.AvailableActions = append(summary.AvailableActions, act)
		}
	}
	if err := availRows.Err(); err != nil {
		_ = availRows.Close()
		return nil, 0, summary, err
	}
	_ = availRows.Close()

	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, created_at, actor, action, target, status, detail, user_id
		 FROM audit_logs`+whereSQL+`
		 ORDER BY id DESC
		 LIMIT ? OFFSET ?`,
		queryArgs...,
	)
	if err != nil {
		return nil, 0, summary, err
	}
	defer rows.Close()

	entries := make([]domain.AuditLogEntry, 0)
	for rows.Next() {
		var e domain.AuditLogEntry
		if err := rows.Scan(&e.ID, &e.CreatedAt, &e.Actor, &e.Action, &e.Target, &e.Status, &e.Detail, &e.UserID); err != nil {
			return nil, 0, summary, err
		}
		e.ActorType = e.Actor
		entries = append(entries, e)
	}
	return entries, total, summary, rows.Err()
}

func (s *SQLiteStore) countActiveUsersSince(ctx context.Context, sinceStr string) (int64, error) {
	var cnt int64
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM (
			SELECT user_id FROM sessions WHERE last_used_at >= ?
			UNION
			SELECT user_id FROM vault_blobs WHERE updated_at >= ?
		)`,
		sinceStr, sinceStr,
	).Scan(&cnt)
	return cnt, err
}

func (s *SQLiteStore) GetAdminOverview(ctx context.Context, now time.Time, defaultQuota int64) (domain.AdminOverviewStats, error) {
	nowStr := formatTime(now)
	since24h := formatTime(now.Add(-24 * time.Hour))
	since7d := formatTime(now.Add(-7 * 24 * time.Hour))
	since30d := formatTime(now.Add(-30 * 24 * time.Hour))
	dbSizes := s.dbSizeStats(ctx)

	stats := domain.AdminOverviewStats{
		DBFileBytes:     dbSizes.FileBytes,
		DBMainBytes:     dbSizes.MainBytes,
		DBWalBytes:      dbSizes.WalBytes,
		DBShmBytes:      dbSizes.ShmBytes,
		DBFreelistBytes: dbSizes.FreelistBytes,
		DBPageSize:      dbSizes.PageSize,
		DBPageCount:     dbSizes.PageCount,
		DBFreelistCount: dbSizes.FreelistCount,
		TableRowCounts:  s.tableRowCounts(ctx),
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

	// Active users across 24h / 7d / 30d.
	var err error
	if stats.ActiveUsers24h, err = s.countActiveUsersSince(ctx, since24h); err != nil {
		return stats, err
	}
	if stats.ActiveUsers7d, err = s.countActiveUsersSince(ctx, since7d); err != nil {
		return stats, err
	}
	if stats.ActiveUsers30d, err = s.countActiveUsersSince(ctx, since30d); err != nil {
		return stats, err
	}

	// Audit events & error count in last 24h.
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(CASE WHEN LOWER(status) IN ('error', 'failed') THEN 1 ELSE 0 END), 0)
		 FROM audit_logs WHERE created_at >= ?`,
		since24h,
	).Scan(&stats.AuditEvents24h, &stats.AuditErrors24h); err != nil {
		return stats, err
	}

	// Maintenance timestamps from system_meta.
	if meta, err := s.GetSystemMeta(ctx, "last_gc_at", "last_checkpoint_at", "last_backup_at"); err == nil {
		if v, ok := meta["last_gc_at"]; ok && v != "" {
			vv := v
			stats.LastGCAt = &vv
		}
		if v, ok := meta["last_checkpoint_at"]; ok && v != "" {
			vv := v
			stats.LastCheckpointAt = &vv
		}
		if v, ok := meta["last_backup_at"]; ok && v != "" {
			vv := v
			stats.LastBackupAt = &vv
		}
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT u.id, u.email, u.disabled_at,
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
		var (
			c           domain.AdminTopConsumer
			disabledStr sql.NullString
		)
		if err := rows.Scan(&c.UserID, &c.Email, &disabledStr, &c.TotalBytes, &c.QuotaBytes, &c.SlotCount, &c.SnapshotCnt, &c.VaultVersion); err != nil {
			return stats, err
		}
		if disabledStr.Valid && disabledStr.String != "" {
			c.Status = "suspended"
		} else {
			c.Status = "active"
		}
		c.UtilizationPct = roundPct(c.TotalBytes, c.QuotaBytes)
		stats.TopConsumers = append(stats.TopConsumers, c)
	}
	return stats, rows.Err()
}

func (s *SQLiteStore) GetAdminAnalytics(ctx context.Context, now time.Time, days int, defaultQuota int64) (domain.AdminAnalytics, error) {
	switch days {
	case 7, 14, 30:
	default:
		days = 14
	}
	nowUTC := now.UTC()
	todayStart := time.Date(nowUTC.Year(), nowUTC.Month(), nowUTC.Day(), 0, 0, 0, 0, time.UTC)
	windowStart := todayStart.AddDate(0, 0, -(days - 1))
	windowStartStr := formatTime(windowStart)
	windowStartDay := windowStart.Format("2006-01-02")

	out := domain.AdminAnalytics{
		Days:        days,
		GeneratedAt: nowUTC.Format(time.RFC3339),
		Trends:      make([]domain.AdminTrendPoint, days),
		QuotaBuckets: []domain.AdminQuotaBucket{
			{Bucket: "0-25%", MinPct: 0, MaxPct: 25},
			{Bucket: "25-50%", MinPct: 25, MaxPct: 50},
			{Bucket: "50-80%", MinPct: 50, MaxPct: 80},
			{Bucket: "80-100%", MinPct: 80, MaxPct: 100},
			{Bucket: "100%+", MinPct: 100, MaxPct: 999},
		},
		AuditSummaryWindow: domain.AdminAuditWindowSummary{
			TopActions: make([]domain.AuditActionCount, 0),
		},
	}

	dayIdx := make(map[string]int, days)
	for i := 0; i < days; i++ {
		d := windowStart.AddDate(0, 0, i).Format("2006-01-02")
		out.Trends[i] = domain.AdminTrendPoint{Date: d}
		dayIdx[d] = i
	}

	// Active users (24h, 7d, 30d).
	var err error
	if out.ActiveUsers.D1, err = s.countActiveUsersSince(ctx, formatTime(nowUTC.Add(-24*time.Hour))); err != nil {
		return out, err
	}
	if out.ActiveUsers.D7, err = s.countActiveUsersSince(ctx, formatTime(nowUTC.Add(-7*24*time.Hour))); err != nil {
		return out, err
	}
	if out.ActiveUsers.D30, err = s.countActiveUsersSince(ctx, formatTime(nowUTC.Add(-30*24*time.Hour))); err != nil {
		return out, err
	}

	// 1. Daily new users.
	if rows, err := s.db.QueryContext(ctx,
		`SELECT substr(created_at, 1, 10) AS day, COUNT(*) FROM users WHERE created_at >= ? GROUP BY day`,
		windowStartStr,
	); err != nil {
		return out, err
	} else {
		for rows.Next() {
			var (
				day string
				cnt int64
			)
			if err := rows.Scan(&day, &cnt); err != nil {
				_ = rows.Close()
				return out, err
			}
			if idx, ok := dayIdx[day]; ok {
				out.Trends[idx].NewUsers = cnt
			}
		}
		_ = rows.Close()
	}

	// 2. Daily logins (max of sessions created and auth_login audit entries so GC'd sessions or existing DBs stay accurate).
	if rows, err := s.db.QueryContext(ctx,
		`SELECT substr(created_at, 1, 10) AS day, COUNT(*) FROM sessions WHERE created_at >= ? GROUP BY day`,
		windowStartStr,
	); err != nil {
		return out, err
	} else {
		for rows.Next() {
			var (
				day string
				cnt int64
			)
			if err := rows.Scan(&day, &cnt); err != nil {
				_ = rows.Close()
				return out, err
			}
			if idx, ok := dayIdx[day]; ok {
				out.Trends[idx].Logins = cnt
			}
		}
		_ = rows.Close()
	}
	if rows, err := s.db.QueryContext(ctx,
		`SELECT substr(created_at, 1, 10) AS day, COUNT(*) FROM audit_logs WHERE action = 'auth_login' AND status = 'ok' AND created_at >= ? GROUP BY day`,
		windowStartStr,
	); err != nil {
		return out, err
	} else {
		for rows.Next() {
			var (
				day string
				cnt int64
			)
			if err := rows.Scan(&day, &cnt); err != nil {
				_ = rows.Close()
				return out, err
			}
			if idx, ok := dayIdx[day]; ok && cnt > out.Trends[idx].Logins {
				out.Trends[idx].Logins = cnt
			}
		}
		_ = rows.Close()
	}

	// 3. Daily sync uploads: prefer daily_metrics('sync_uploads'), fallback/max with vault_blobs + vault_snapshots timestamps for pre-existing DBs.
	fallbackSyncs := make(map[string]int64)
	if rows, err := s.db.QueryContext(ctx,
		`SELECT substr(updated_at, 1, 10) AS day, COUNT(*) FROM vault_blobs WHERE updated_at >= ? GROUP BY day`,
		windowStartStr,
	); err != nil {
		return out, err
	} else {
		for rows.Next() {
			var (
				day string
				cnt int64
			)
			if err := rows.Scan(&day, &cnt); err != nil {
				_ = rows.Close()
				return out, err
			}
			fallbackSyncs[day] += cnt
		}
		_ = rows.Close()
	}
	if rows, err := s.db.QueryContext(ctx,
		`SELECT substr(created_at, 1, 10) AS day, COUNT(*) FROM vault_snapshots WHERE created_at >= ? GROUP BY day`,
		windowStartStr,
	); err != nil {
		return out, err
	} else {
		for rows.Next() {
			var (
				day string
				cnt int64
			)
			if err := rows.Scan(&day, &cnt); err != nil {
				_ = rows.Close()
				return out, err
			}
			fallbackSyncs[day] += cnt
		}
		_ = rows.Close()
	}
	for day, cnt := range fallbackSyncs {
		if idx, ok := dayIdx[day]; ok {
			out.Trends[idx].SyncUploads = cnt
		}
	}
	if rows, err := s.db.QueryContext(ctx,
		`SELECT day, count FROM daily_metrics WHERE metric = 'sync_uploads' AND day >= ?`,
		windowStartDay,
	); err != nil {
		return out, err
	} else {
		for rows.Next() {
			var (
				day string
				cnt int64
			)
			if err := rows.Scan(&day, &cnt); err != nil {
				_ = rows.Close()
				return out, err
			}
			if idx, ok := dayIdx[day]; ok && cnt > out.Trends[idx].SyncUploads {
				out.Trends[idx].SyncUploads = cnt
			}
		}
		_ = rows.Close()
	}

	// 4. Daily audit events (ok / warn / error+failed) & window summary.
	if rows, err := s.db.QueryContext(ctx,
		`SELECT substr(created_at, 1, 10) AS day, LOWER(status), COUNT(*)
		 FROM audit_logs
		 WHERE created_at >= ?
		 GROUP BY day, LOWER(status)`,
		windowStartStr,
	); err != nil {
		return out, err
	} else {
		for rows.Next() {
			var (
				day string
				st  string
				cnt int64
			)
			if err := rows.Scan(&day, &st, &cnt); err != nil {
				_ = rows.Close()
				return out, err
			}
			idx, ok := dayIdx[day]
			out.AuditSummaryWindow.Total += cnt
			switch st {
			case "ok":
				out.AuditSummaryWindow.OK += cnt
				if ok {
					out.Trends[idx].AuditOK += cnt
				}
			case "warn":
				out.AuditSummaryWindow.Warn += cnt
				if ok {
					out.Trends[idx].AuditWarn += cnt
				}
			default:
				out.AuditSummaryWindow.Error += cnt
				if ok {
					out.Trends[idx].AuditError += cnt
				}
			}
		}
		_ = rows.Close()
	}
	if out.AuditSummaryWindow.Total > 0 {
		out.AuditSummaryWindow.ErrorRatePct = roundPct(out.AuditSummaryWindow.Error, out.AuditSummaryWindow.Total)
	}

	// Top audit actions within the window.
	if rows, err := s.db.QueryContext(ctx,
		`SELECT action, COUNT(*) AS cnt FROM audit_logs WHERE created_at >= ? GROUP BY action ORDER BY cnt DESC, action ASC LIMIT 6`,
		windowStartStr,
	); err != nil {
		return out, err
	} else {
		for rows.Next() {
			var ac domain.AuditActionCount
			if err := rows.Scan(&ac.Action, &ac.Count); err != nil {
				_ = rows.Close()
				return out, err
			}
			out.AuditSummaryWindow.TopActions = append(out.AuditSummaryWindow.TopActions, ac)
		}
		_ = rows.Close()
	}

	// 5. Storage quota distribution buckets across all users.
	if rows, err := s.db.QueryContext(ctx,
		`SELECT COALESCE(q.active_bytes, 0) + COALESCE(q.snapshot_bytes, 0) AS total_bytes,
		        COALESCE(u.quota_bytes_override, ?) AS effective_quota
		 FROM users u
		 LEFT JOIN usage_quotas q ON q.user_id = u.id`,
		defaultQuota,
	); err != nil {
		return out, err
	} else {
		for rows.Next() {
			var totalBytes, quotaBytes int64
			if err := rows.Scan(&totalBytes, &quotaBytes); err != nil {
				_ = rows.Close()
				return out, err
			}
			pct := 0.0
			if quotaBytes > 0 {
				pct = (float64(totalBytes) / float64(quotaBytes)) * 100.0
			}
			bucketIdx := 0
			switch {
			case pct >= 100.0:
				bucketIdx = 4
			case pct >= 80.0:
				bucketIdx = 3
			case pct >= 50.0:
				bucketIdx = 2
			case pct >= 25.0:
				bucketIdx = 1
			default:
				bucketIdx = 0
			}
			out.QuotaBuckets[bucketIdx].UserCount++
			out.QuotaBuckets[bucketIdx].TotalBytes += totalBytes
		}
		_ = rows.Close()
	}

	return out, nil
}

func resolveUserOrderBy(sortKey string) (innerOrder string, outerOrder string) {
	switch strings.ToLower(strings.TrimSpace(sortKey)) {
	case "storage_asc":
		return "(COALESCE(q.active_bytes, 0) + COALESCE(q.snapshot_bytes, 0)) ASC, u.created_at DESC",
			"(pu.active_bytes + pu.snapshot_bytes) ASC, pu.created_at DESC"
	case "created_desc":
		return "u.created_at DESC, u.id DESC",
			"pu.created_at DESC, pu.id DESC"
	case "snapshots_desc":
		return "COALESCE(q.snapshot_count, 0) DESC, (COALESCE(q.active_bytes, 0) + COALESCE(q.snapshot_bytes, 0)) DESC",
			"pu.snapshot_count DESC, (pu.active_bytes + pu.snapshot_bytes) DESC"
	case "last_active_desc":
		return "COALESCE(last_active_sort, '') DESC, u.created_at DESC",
			"COALESCE(pu.last_active_sort, '') DESC, pu.created_at DESC"
	default: // storage_desc
		return "(COALESCE(q.active_bytes, 0) + COALESCE(q.snapshot_bytes, 0)) DESC, u.created_at DESC",
			"(pu.active_bytes + pu.snapshot_bytes) DESC, pu.created_at DESC"
	}
}

func maxTimestampPtr(a, b sql.NullString) *string {
	var best string
	if a.Valid && a.String != "" {
		best = a.String
	}
	if b.Valid && b.String != "" && b.String > best {
		best = b.String
	}
	if best == "" {
		return nil
	}
	return &best
}

func (s *SQLiteStore) ListAdminUsers(ctx context.Context, query, filter, sortKey string, limit, offset int, now time.Time, defaultQuota int64) ([]domain.AdminUserSummary, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	nowStr := formatTime(now)
	q := strings.TrimSpace(query)
	f := strings.ToLower(strings.TrimSpace(filter))
	innerOrder, outerOrder := resolveUserOrderBy(sortKey)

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

	// Only compute last_active_sort in inner CTE when sorting by last_active_desc, otherwise keep pagination ultra-fast.
	lastActiveExpr := "''"
	if strings.ToLower(strings.TrimSpace(sortKey)) == "last_active_desc" {
		lastActiveExpr = `MAX(
			COALESCE((SELECT MAX(s.last_used_at) FROM sessions s WHERE s.user_id = u.id), ''),
			COALESCE((SELECT MAX(b.updated_at) FROM vault_blobs b WHERE b.user_id = u.id), '')
		)`
	}

	listSQL := `
		WITH page_users AS (
			SELECT u.id, u.email, u.disabled_at, u.created_at, u.updated_at, u.quota_bytes_override,
			       COALESCE(vm.initialized, 0) AS vault_initialized,
			       COALESCE(vm.vault_version, 0) AS vault_version,
			       COALESCE(q.active_bytes, 0) AS active_bytes,
			       COALESCE(q.snapshot_bytes, 0) AS snapshot_bytes,
			       COALESCE(q.slot_count, 0) AS slot_count,
			       COALESCE(q.snapshot_count, 0) AS snapshot_count,
			       ` + lastActiveExpr + ` AS last_active_sort
			FROM users u
			LEFT JOIN vault_meta vm ON vm.user_id = u.id
			LEFT JOIN usage_quotas q ON q.user_id = u.id` + whereSQL + `
			ORDER BY ` + innerOrder + `
			LIMIT ? OFFSET ?
		)
		SELECT pu.id, pu.email, pu.disabled_at, pu.created_at, pu.updated_at, pu.quota_bytes_override,
		       pu.vault_initialized, pu.vault_version,
		       pu.active_bytes, pu.snapshot_bytes,
		       pu.slot_count, pu.snapshot_count,
		       COALESCE(sc.cnt, 0),
		       ls.last_sync_at,
		       sa.last_session_at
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
		LEFT JOIN (
			SELECT user_id, MAX(last_used_at) AS last_session_at
			FROM sessions
			WHERE user_id IN (SELECT id FROM page_users)
			GROUP BY user_id
		) sa ON sa.user_id = pu.id
		ORDER BY ` + outerOrder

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
			lastSessStr sql.NullString
		)
		if err := rows.Scan(
			&u.ID, &u.Email, &disabledStr, &u.CreatedAt, &u.UpdatedAt, &quotaOvr,
			&vaultInit, &u.VaultVersion,
			&u.ActiveBytes, &u.SnapshotBytes,
			&u.SlotCount, &u.SnapshotCount,
			&u.ActiveSessions, &lastSyncStr, &lastSessStr,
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
		u.QuotaUtilizationPct = roundPct(u.TotalBytes, u.EffectiveQuota)
		if lastSyncStr.Valid && lastSyncStr.String != "" {
			s := lastSyncStr.String
			u.LastSyncAt = &s
		}
		u.LastActiveAt = maxTimestampPtr(lastSyncStr, lastSessStr)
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
		lastSessStr sql.NullString
	)

	err := s.db.QueryRowContext(ctx,
		`SELECT u.id, u.email, u.disabled_at, u.created_at, u.updated_at, u.quota_bytes_override,
		        COALESCE(vm.initialized, 0), COALESCE(vm.vault_version, 0),
		        COALESCE(vm.vault_id, ''), COALESCE(vm.key_wrap_version, 0),
		        COALESCE(vm.kdf_alg, ''), COALESCE(vm.kdf_iterations, 0),
		        COALESCE(q.active_bytes, 0), COALESCE(q.snapshot_bytes, 0),
		        COALESCE(q.slot_count, 0), COALESCE(q.snapshot_count, 0),
		        (SELECT COUNT(*) FROM sessions s WHERE s.user_id = u.id AND s.revoked_at IS NULL AND s.expires_at > ?),
		        (SELECT MAX(b.updated_at) FROM vault_blobs b WHERE b.user_id = u.id),
		        (SELECT MAX(s.last_used_at) FROM sessions s WHERE s.user_id = u.id)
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
		&detail.User.ActiveSessions, &lastSyncStr, &lastSessStr,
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
	detail.User.QuotaUtilizationPct = roundPct(detail.User.TotalBytes, detail.User.EffectiveQuota)
	if lastSyncStr.Valid && lastSyncStr.String != "" {
		v := lastSyncStr.String
		detail.User.LastSyncAt = &v
	}
	detail.User.LastActiveAt = maxTimestampPtr(lastSyncStr, lastSessStr)

	// Safe zero-knowledge slot metadata ONLY (never return raw ciphertext, IV, or HKDF salt in admin API).
	slotRows, err := s.db.QueryContext(ctx,
		`SELECT slot, vault_version, revision, etag, byte_size, sha256_hex, updated_at, payload
		 FROM vault_blobs
		 WHERE user_id = ?
		 ORDER BY slot ASC`,
		userID,
	)
	if err != nil {
		return domain.AdminUserDetail{}, err
	}
	defer slotRows.Close()

	detail.Slots = make([]domain.AdminSlotMeta, 0)
	for slotRows.Next() {
		var (
			sm      domain.AdminSlotMeta
			shaHex  string
			payload []byte
		)
		if err := slotRows.Scan(&sm.Slot, &sm.VaultVersion, &sm.Revision, &sm.ETag, &sm.ByteSize, &shaHex, &sm.UpdatedAt, &payload); err != nil {
			return domain.AdminUserDetail{}, err
		}
		sm.SHA256Prefix = sha256Prefix12(shaHex)
		sm.SchemaVersion, sm.CipherFingerprint = extractEnvelopeProof(payload)
		sm.IsOpaqueCiphertext = true
		clear(payload)
		detail.Slots = append(detail.Slots, sm)
	}
	if err := slotRows.Err(); err != nil {
		return domain.AdminUserDetail{}, err
	}

	// Snapshot metadata ONLY (never return payload ciphertext in admin API).
	snapRows, err := s.db.QueryContext(ctx,
		`SELECT id, slot, vault_version, revision, etag, byte_size, sha256_hex, created_at, payload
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
			sm      domain.AdminSnapshotMeta
			shaHex  string
			payload []byte
		)
		if err := snapRows.Scan(&sm.ID, &sm.Slot, &sm.VaultVersion, &sm.Revision, &sm.ETag, &sm.ByteSize, &shaHex, &sm.CreatedAt, &payload); err != nil {
			return domain.AdminUserDetail{}, err
		}
		sm.SHA256Prefix = sha256Prefix12(shaHex)
		sm.SchemaVersion, sm.CipherFingerprint = extractEnvelopeProof(payload)
		sm.IsOpaqueCiphertext = true
		clear(payload)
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

	// Recent audit events targeting this user (by user_id or legacy target match).
	maskedEmail := maskEmailForLookup(detail.User.Email)
	auditRows, err := s.db.QueryContext(ctx,
		`SELECT id, created_at, actor, action, target, status, detail
		 FROM audit_logs
		 WHERE user_id = ? OR target = ? OR target = ?
		 ORDER BY id DESC
		 LIMIT 20`,
		userID, userID, maskedEmail,
	)
	if err != nil {
		return domain.AdminUserDetail{}, err
	}
	defer auditRows.Close()

	detail.RecentAudit = make([]domain.AuditLogEntry, 0)
	for auditRows.Next() {
		var e domain.AuditLogEntry
		if err := auditRows.Scan(&e.ID, &e.CreatedAt, &e.Actor, &e.Action, &e.Target, &e.Status, &e.Detail); err != nil {
			return domain.AdminUserDetail{}, err
		}
		e.ActorType = e.Actor
		detail.RecentAudit = append(detail.RecentAudit, e)
	}
	if err := auditRows.Err(); err != nil {
		return domain.AdminUserDetail{}, err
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

// PreviewPurgeExpired returns exact counts and an estimated byte reclaim without modifying any data.
func (s *SQLiteStore) PreviewPurgeExpired(ctx context.Context, now time.Time) (store.PurgeStats, int64, error) {
	var stats store.PurgeStats
	nowStr := formatTime(now)
	cutoff24h := formatTime(now.Add(-24 * time.Hour))
	cutoff7d := formatTime(now.Add(-7 * 24 * time.Hour))
	cutoff30d := formatTime(now.Add(-30 * 24 * time.Hour))

	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM otp_challenges WHERE expires_at <= ? OR (consumed_at IS NOT NULL AND consumed_at <= ?)`,
		cutoff24h, cutoff24h,
	).Scan(&stats.OTPChallengesDeleted); err != nil {
		return stats, 0, fmt.Errorf("preview otp_challenges: %w", err)
	}

	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM refresh_tokens WHERE expires_at <= ? OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
		cutoff7d, cutoff7d,
	).Scan(&stats.RefreshTokensDeleted); err != nil {
		return stats, 0, fmt.Errorf("preview refresh_tokens: %w", err)
	}

	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sessions WHERE expires_at <= ? OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
		cutoff7d, cutoff7d,
	).Scan(&stats.SessionsDeleted); err != nil {
		return stats, 0, fmt.Errorf("preview sessions: %w", err)
	}

	var idemBytes int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(LENGTH(response_json)), 0)
		 FROM idempotency_keys
		 WHERE (expires_at != '' AND expires_at <= ?) OR (expires_at = '' AND created_at <= ?)`,
		nowStr, cutoff24h,
	).Scan(&stats.IdempotencyKeysDeleted, &idemBytes); err != nil {
		return stats, 0, fmt.Errorf("preview idempotency_keys: %w", err)
	}

	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM refresh_tokens
		 WHERE grace_next_token_enc != '' AND (grace_until IS NULL OR grace_until < ?)`,
		nowStr,
	).Scan(&stats.GraceTokensScrubbed); err != nil {
		return stats, 0, fmt.Errorf("preview grace tokens: %w", err)
	}

	var oldAudit, totalAudit int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM audit_logs WHERE created_at <= ?`,
		cutoff30d,
	).Scan(&oldAudit); err != nil {
		return stats, 0, fmt.Errorf("preview old audit_logs: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs WHERE created_at > ?`, cutoff30d).Scan(&totalAudit); err != nil {
		return stats, 0, fmt.Errorf("preview excess audit_logs: %w", err)
	}
	excessAudit := int64(0)
	if totalAudit > maxAuditLogRows {
		excessAudit = totalAudit - maxAuditLogRows
	}
	stats.AuditLogsDeleted = oldAudit + excessAudit

	var expiredAdminRevoked, expiredAdminSessions int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM admin_revoked_sessions WHERE expires_at <= ?`,
		nowStr,
	).Scan(&expiredAdminRevoked); err != nil {
		return stats, 0, fmt.Errorf("preview admin_revoked_sessions: %w", err)
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM admin_sessions WHERE expires_at <= ? OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
		cutoff7d, cutoff7d,
	).Scan(&expiredAdminSessions); err != nil {
		return stats, 0, fmt.Errorf("preview admin_sessions: %w", err)
	}
	stats.AdminRevokedDeleted = expiredAdminRevoked + expiredAdminSessions

	// Conservative per-row byte estimate for SQLite B-tree pages + actual idempotency payload bytes.
	estBytes := stats.OTPChallengesDeleted*220 +
		stats.SessionsDeleted*240 +
		stats.RefreshTokensDeleted*260 +
		stats.IdempotencyKeysDeleted*180 + idemBytes +
		stats.GraceTokensScrubbed*128 +
		stats.AuditLogsDeleted*240 +
		stats.AdminRevokedDeleted*96

	return stats, estBytes, nil
}

func (s *SQLiteStore) GetAdminStorageStats(ctx context.Context, now time.Time) (domain.AdminStorageStats, error) {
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
		SQLite: domain.AdminSQLiteMetrics{
			JournalMode:   dbSizes.JournalMode,
			PageSize:      dbSizes.PageSize,
			PageCount:     dbSizes.PageCount,
			FreelistCount: dbSizes.FreelistCount,
			SecureDelete:  true,
			FileBacked:    s.filePath != "",
		},
		TableRowCounts: s.tableRowCounts(ctx),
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

	preview, estBytes, err := s.PreviewPurgeExpired(ctx, now)
	if err != nil {
		return out, err
	}
	out.Reclaimable = domain.AdminReclaimableCounts{
		ExpiredOTPs:            preview.OTPChallengesDeleted,
		ExpiredSessions:        preview.SessionsDeleted,
		ExpiredRefreshTokens:   preview.RefreshTokensDeleted,
		ExpiredIdempotencyKeys: preview.IdempotencyKeysDeleted,
		ExpiredGraceTokens:     preview.GraceTokensScrubbed,
		ExpiredAdminRevoked:    preview.AdminRevokedDeleted,
		OldAuditLogs:           preview.AuditLogsDeleted,
		TotalRows: preview.OTPChallengesDeleted +
			preview.SessionsDeleted +
			preview.RefreshTokensDeleted +
			preview.IdempotencyKeysDeleted +
			preview.GraceTokensScrubbed +
			preview.AdminRevokedDeleted +
			preview.AuditLogsDeleted,
		EstimatedReclaimBytes: estBytes,
	}

	// Maintenance metadata & compacted backup size estimate.
	estBackup := dbSizes.MainBytes - dbSizes.FreelistBytes
	if estBackup < 0 {
		estBackup = dbSizes.MainBytes
	}
	out.Maintenance.EstimatedBackupBytes = estBackup
	if meta, err := s.GetSystemMeta(ctx, "last_gc_at", "last_checkpoint_at", "last_backup_at"); err == nil {
		if v, ok := meta["last_gc_at"]; ok && v != "" {
			vv := v
			out.Maintenance.LastGCAt = &vv
		}
		if v, ok := meta["last_checkpoint_at"]; ok && v != "" {
			vv := v
			out.Maintenance.LastCheckpointAt = &vv
		}
		if v, ok := meta["last_backup_at"]; ok && v != "" {
			vv := v
			out.Maintenance.LastBackupAt = &vv
		}
	}

	// Ensure deterministic slot ordering.
	sort.SliceStable(out.BySlot, func(i, j int) bool {
		return i < j
	})

	return out, nil
}
