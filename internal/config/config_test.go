package config

import (
	"strings"
	"testing"
	"time"
)

func envMap(kv map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := kv[k]
		return v, ok
	}
}

func TestLoadDefaultsPerEnv(t *testing.T) {
	devCfg, err := Load(nil, envMap(nil))
	if err != nil {
		t.Fatalf("dev default load failed: %v", err)
	}
	if devCfg.Env != EnvDev || devCfg.HTTPAddr != "127.0.0.1:8787" || devCfg.MailerMode != "console" || devCfg.RateLimitSyncUserRPM != 30 {
		t.Fatalf("unexpected dev defaults: %+v", devCfg)
	}
	if devCfg.OTPEmailCooldown != 60*time.Second || devCfg.OTPEmailMaxPerHour != 5 || len(devCfg.TrustedProxies) != 0 {
		t.Fatalf("unexpected dev security defaults: %+v", devCfg)
	}
	if devCfg.MaxUserStorageBytes != 512000 || devCfg.MaxPayloadBytes != 512000 {
		t.Fatalf("expected dev 500 KB quota defaults (512000), got max_user=%d max_payload=%d", devCfg.MaxUserStorageBytes, devCfg.MaxPayloadBytes)
	}

	testCfg, err := Load(nil, envMap(map[string]string{"APP_ENV": "test"}))
	if err != nil {
		t.Fatalf("test default load failed: %v", err)
	}
	if testCfg.Env != EnvTest || testCfg.HTTPAddr != "127.0.0.1:0" || testCfg.MailerMode != "stub" || testCfg.RateLimitAuthIPRPM != 1000 || testCfg.RateLimitSyncUserRPM != 1000 {
		t.Fatalf("unexpected test defaults: %+v", testCfg)
	}
	if testCfg.MaxUserStorageBytes != 512000 || testCfg.MaxPayloadBytes != 512000 {
		t.Fatalf("expected test 500 KB quota defaults (512000), got max_user=%d max_payload=%d", testCfg.MaxUserStorageBytes, testCfg.MaxPayloadBytes)
	}
}

func TestPrecedenceFlagsOverEnvOverDefaults(t *testing.T) {
	cfg, err := Load(
		[]string{"--addr=127.0.0.1:9999", "--max-snapshots=7", "--max-user-bytes=10485760", "--trusted-proxies=10.0.0.0/8,::1"},
		envMap(map[string]string{
			"APP_ENV":                "dev",
			"HTTP_ADDR":              "127.0.0.1:8888",
			"MAX_USER_STORAGE_BYTES": "5242880",
			"MAX_PAYLOAD_BYTES":      "2097152",
			"MAX_SNAPSHOTS_PER_SLOT": "3",
			"MAX_SLOTS_PER_USER":     "4",
			"TRUSTED_PROXIES":        "127.0.0.1/32",
		}),
	)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if cfg.HTTPAddr != "127.0.0.1:9999" {
		t.Fatalf("expected flag --addr to win, got %q", cfg.HTTPAddr)
	}
	if cfg.MaxUserStorageBytes != 10485760 {
		t.Fatalf("expected flag --max-user-bytes to win, got %d", cfg.MaxUserStorageBytes)
	}
	if cfg.MaxPayloadBytes != 2097152 {
		t.Fatalf("expected env MAX_PAYLOAD_BYTES=2097152, got %d", cfg.MaxPayloadBytes)
	}
	if cfg.MaxSnapshotsPerSlot != 7 {
		t.Fatalf("expected flag --max-snapshots to win, got %d", cfg.MaxSnapshotsPerSlot)
	}
	if cfg.MaxSlotsPerUser != 4 {
		t.Fatalf("expected env MAX_SLOTS_PER_USER=4, got %d", cfg.MaxSlotsPerUser)
	}
	prefixes, err := cfg.ParsedTrustedProxies()
	if err != nil || len(prefixes) != 2 {
		t.Fatalf("expected 2 parsed trusted proxies, got %v err=%v", prefixes, err)
	}
}

func TestSecretCLIFlagsAreRejected(t *testing.T) {
	secretFlags := []string{
		"--jwt-secret=abc",
		"--otp-pepper=abc",
		"--mailer-api-key=abc",
		"--smtp-pass=abc",
	}
	for _, fl := range secretFlags {
		t.Run(fl, func(t *testing.T) {
			_, err := Load([]string{fl}, envMap(map[string]string{"APP_ENV": "dev"}))
			if err == nil {
				t.Fatalf("expected CLI secret flag %s to be rejected", fl)
			}
		})
	}
}

func TestTrustedProxiesValidation(t *testing.T) {
	badProxies := []string{
		"not-an-ip",
		"0.0.0.0/0",
		"::/0",
		"fe80::1%eth0",
	}
	for _, p := range badProxies {
		t.Run(p, func(t *testing.T) {
			_, err := Load(nil, envMap(map[string]string{
				"APP_ENV":         "dev",
				"TRUSTED_PROXIES": p,
			}))
			if err == nil || !strings.Contains(err.Error(), "TRUSTED_PROXIES") {
				t.Fatalf("expected TRUSTED_PROXIES validation error for %q, got %v", p, err)
			}
		})
	}
}

func TestV12ConfigOptionsAndValidation(t *testing.T) {
	// Dev defaults
	devCfg, err := Load(nil, envMap(nil))
	if err != nil {
		t.Fatalf("dev load: %v", err)
	}
	if devCfg.RegistrationMode != RegistrationOpen || !devCfg.PortalShowAdminLink || devCfg.GlobalOTPMaxPerHour != 60 {
		t.Fatalf("unexpected dev v1.2 defaults: %+v", devCfg)
	}

	// Prod defaults (PORTAL_SHOW_ADMIN_LINK defaults false in prod)
	validSecret := strings.Repeat("a", 32)
	validPepper := strings.Repeat("b", 32)
	prodCfg, err := Load(nil, envMap(map[string]string{
		"APP_ENV":                "prod",
		"JWT_SECRET":             validSecret,
		"OTP_PEPPER":             validPepper,
		"DB_DSN":                 "/var/lib/fr/prod.db",
		"MAILER_MODE":            "resend",
		"MAILER_API_KEY":         "re_test",
		"CORS_ORIGINS":           "https://app.fluentread.example",
		"REGISTRATION_MODE":      "allowlist",
		"ALLOWED_EMAILS":         "Alice@Example.COM, bob@example.com ",
		"ALLOWED_EMAIL_DOMAINS":  "@Company.ORG, team.io",
		"MAX_USERS":              "50",
		"MAX_TOTAL_STORAGE_BYTES": "104857600",
		"GLOBAL_OTP_MAX_PER_HOUR": "120",
	}))
	if err != nil {
		t.Fatalf("prod v1.2 load: %v", err)
	}
	if prodCfg.PortalShowAdminLink {
		t.Fatal("expected PORTAL_SHOW_ADMIN_LINK to default false in prod")
	}
	if prodCfg.RegistrationMode != RegistrationAllowlist || len(prodCfg.AllowedEmails) != 2 || prodCfg.AllowedEmails[0] != "alice@example.com" {
		t.Fatalf("unexpected allowlist config: %+v", prodCfg)
	}
	if len(prodCfg.AllowedEmailDomains) != 2 || prodCfg.AllowedEmailDomains[0] != "company.org" {
		t.Fatalf("unexpected allowed domains: %+v", prodCfg.AllowedEmailDomains)
	}
	if prodCfg.MaxUsers != 50 || prodCfg.MaxTotalStorageBytes != 104857600 || prodCfg.GlobalOTPMaxPerHour != 120 {
		t.Fatalf("unexpected caps: %+v", prodCfg)
	}

	// Invalid REGISTRATION_MODE rejected.
	if _, err := Load(nil, envMap(map[string]string{"REGISTRATION_MODE": "invite"})); err == nil || !strings.Contains(err.Error(), "REGISTRATION_MODE") {
		t.Fatalf("expected REGISTRATION_MODE error, got %v", err)
	}

	// Invalid MAILER_FROM rejected (CRLF and malformed).
	if _, err := Load(nil, envMap(map[string]string{"MAILER_FROM": "noreply@example.com\r\nBcc: evil@example.com"})); err == nil || !strings.Contains(err.Error(), "MAILER_FROM") {
		t.Fatalf("expected MAILER_FROM CRLF error, got %v", err)
	}
	if _, err := Load(nil, envMap(map[string]string{"MAILER_FROM": "not-an-email"})); err == nil || !strings.Contains(err.Error(), "MAILER_FROM") {
		t.Fatalf("expected MAILER_FROM RFC5322 error, got %v", err)
	}

	// Optional DOCS_URL and HOMEPAGE_URL parsing, trailing slash trimming, CLI override, and unsafe scheme rejection.
	linkCfg, err := Load([]string{"--docs-url=https://docs.example.com/guide/"}, envMap(map[string]string{
		"HOMEPAGE_URL": "https://fluentread.example.com/",
		"DOCS_URL":     "https://ignored.example.com/",
	}))
	if err != nil {
		t.Fatalf("valid link URLs failed: %v", err)
	}
	if linkCfg.DocsURL != "https://docs.example.com/guide" || linkCfg.HomepageURL != "https://fluentread.example.com" {
		t.Fatalf("unexpected link URLs: docs=%q homepage=%q", linkCfg.DocsURL, linkCfg.HomepageURL)
	}
	if _, err := Load(nil, envMap(map[string]string{"DOCS_URL": "javascript:alert(1)"})); err == nil || !strings.Contains(err.Error(), "DOCS_URL") {
		t.Fatalf("expected DOCS_URL javascript: scheme rejection, got %v", err)
	}
	if _, err := Load(nil, envMap(map[string]string{"HOMEPAGE_URL": "ftp://example.com"})); err == nil || !strings.Contains(err.Error(), "HOMEPAGE_URL") {
		t.Fatalf("expected HOMEPAGE_URL ftp: scheme rejection, got %v", err)
	}

	// PUBLIC_SHOW_ADMIN_LINK overrides legacy PORTAL_SHOW_ADMIN_LINK and CLI --public-show-admin-link overrides env.
	pubCfg, err := Load(nil, envMap(map[string]string{
		"PORTAL_SHOW_ADMIN_LINK": "true",
		"PUBLIC_SHOW_ADMIN_LINK": "false",
	}))
	if err != nil {
		t.Fatalf("PUBLIC_SHOW_ADMIN_LINK load failed: %v", err)
	}
	if pubCfg.PortalShowAdminLink {
		t.Fatalf("expected PUBLIC_SHOW_ADMIN_LINK=false to override PORTAL_SHOW_ADMIN_LINK=true")
	}
	pubFlagCfg, err := Load([]string{"--public-show-admin-link=true"}, envMap(map[string]string{
		"PUBLIC_SHOW_ADMIN_LINK": "false",
	}))
	if err != nil || !pubFlagCfg.PortalShowAdminLink {
		t.Fatalf("expected --public-show-admin-link=true flag to win, got cfg=%+v err=%v", pubFlagCfg, err)
	}
}

func TestProdValidationFailFast(t *testing.T) {
	validSecret := strings.Repeat("a", 32)
	validPepper := strings.Repeat("b", 32)
	validCORS := "https://app.fluentread.example,chrome-extension://abcdefghijklmnopabcdefghijklmnop"

	cases := []struct {
		name    string
		env     map[string]string
		wantSub string
	}{
		{
			name:    "rejects default secrets and empty db",
			env:     map[string]string{"APP_ENV": "prod", "JWT_SECRET": DefaultDevJWTSecret, "OTP_PEPPER": DefaultDevOTPPepper, "DB_DSN": ":memory:", "MAILER_MODE": "console", "CORS_ORIGINS": validCORS},
			wantSub: "default development secret",
		},
		{
			name:    "rejects short secrets",
			env:     map[string]string{"APP_ENV": "prod", "JWT_SECRET": "short", "OTP_PEPPER": validPepper, "DB_DSN": "/var/lib/fr/prod.db", "MAILER_MODE": "resend", "MAILER_API_KEY": "re_123", "CORS_ORIGINS": validCORS},
			wantSub: "at least 32 bytes",
		},
		{
			name:    "rejects :memory: db in prod",
			env:     map[string]string{"APP_ENV": "prod", "JWT_SECRET": validSecret, "OTP_PEPPER": validPepper, "DB_DSN": ":memory:", "MAILER_MODE": "resend", "MAILER_API_KEY": "re_123", "CORS_ORIGINS": validCORS},
			wantSub: "in-memory SQLite",
		},
		{
			name:    "rejects file::memory: db in prod",
			env:     map[string]string{"APP_ENV": "prod", "JWT_SECRET": validSecret, "OTP_PEPPER": validPepper, "DB_DSN": "file::memory:?cache=shared", "MAILER_MODE": "resend", "MAILER_API_KEY": "re_123", "CORS_ORIGINS": validCORS},
			wantSub: "in-memory SQLite",
		},
		{
			name:    "rejects mode=memory db in prod",
			env:     map[string]string{"APP_ENV": "prod", "JWT_SECRET": validSecret, "OTP_PEPPER": validPepper, "DB_DSN": "file:memdb1?mode=memory&cache=shared", "MAILER_MODE": "resend", "MAILER_API_KEY": "re_123", "CORS_ORIGINS": validCORS},
			wantSub: "in-memory SQLite",
		},
		{
			name:    "rejects stub mailer in prod",
			env:     map[string]string{"APP_ENV": "prod", "JWT_SECRET": validSecret, "OTP_PEPPER": validPepper, "DB_DSN": "/var/lib/fr/prod.db", "MAILER_MODE": "stub", "CORS_ORIGINS": validCORS},
			wantSub: "forbidden in prod",
		},
		{
			name:    "requires resend api key in prod",
			env:     map[string]string{"APP_ENV": "prod", "JWT_SECRET": validSecret, "OTP_PEPPER": validPepper, "DB_DSN": "/var/lib/fr/prod.db", "MAILER_MODE": "resend", "CORS_ORIGINS": validCORS},
			wantSub: "MAILER_API_KEY is required",
		},
		{
			name:    "requires smtp host and port in prod",
			env:     map[string]string{"APP_ENV": "prod", "JWT_SECRET": validSecret, "OTP_PEPPER": validPepper, "DB_DSN": "/var/lib/fr/prod.db", "MAILER_MODE": "smtp", "CORS_ORIGINS": validCORS},
			wantSub: "SMTP_HOST and SMTP_PORT",
		},
		{
			name:    "requires non-empty CORS_ORIGINS in prod",
			env:     map[string]string{"APP_ENV": "prod", "JWT_SECRET": validSecret, "OTP_PEPPER": validPepper, "DB_DSN": "/var/lib/fr/prod.db", "MAILER_MODE": "resend", "MAILER_API_KEY": "re_123"},
			wantSub: "CORS_ORIGINS must not be empty",
		},
		{
			name:    "rejects wildcard CORS_ORIGINS in prod",
			env:     map[string]string{"APP_ENV": "prod", "JWT_SECRET": validSecret, "OTP_PEPPER": validPepper, "DB_DSN": "/var/lib/fr/prod.db", "MAILER_MODE": "resend", "MAILER_API_KEY": "re_123", "CORS_ORIGINS": "*"},
			wantSub: "wildcards (*) are forbidden",
		},
		{
			name:    "rejects extension wildcard in prod",
			env:     map[string]string{"APP_ENV": "prod", "JWT_SECRET": validSecret, "OTP_PEPPER": validPepper, "DB_DSN": "/var/lib/fr/prod.db", "MAILER_MODE": "resend", "MAILER_API_KEY": "re_123", "CORS_ORIGINS": "chrome-extension://*"},
			wantSub: "wildcards (*) are forbidden",
		},
		{
			name:    "rejects http:// CORS_ORIGINS in prod",
			env:     map[string]string{"APP_ENV": "prod", "JWT_SECRET": validSecret, "OTP_PEPPER": validPepper, "DB_DSN": "/var/lib/fr/prod.db", "MAILER_MODE": "resend", "MAILER_API_KEY": "re_123", "CORS_ORIGINS": "http://app.fluentread.example"},
			wantSub: "insecure http:// origins are forbidden",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(nil, envMap(tc.env))
			if err == nil {
				t.Fatalf("expected prod validation error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("expected error containing %q, got %q", tc.wantSub, err.Error())
			}
		})
	}

	// Valid prod config with Resend should pass.
	okCfg, err := Load(nil, envMap(map[string]string{
		"APP_ENV":         "prod",
		"JWT_SECRET":      validSecret,
		"OTP_PEPPER":      validPepper,
		"DB_DSN":          "/var/lib/fluentread/prod.db",
		"MAILER_MODE":     "resend",
		"MAILER_API_KEY":  "re_live_example_key",
		"CORS_ORIGINS":    validCORS,
		"TRUSTED_PROXIES": "127.0.0.1/32,10.0.0.0/8",
	}))
	if err != nil {
		t.Fatalf("expected valid prod config to pass, got %v", err)
	}
	if okCfg.HTTPAddr != ":8080" || okCfg.RateLimitSyncUserRPM != 12 {
		t.Fatalf("unexpected prod defaults: %+v", okCfg)
	}
	if okCfg.MaxUserStorageBytes != 512000 || okCfg.MaxPayloadBytes != 512000 {
		t.Fatalf("expected prod 500 KB quota defaults (512000), got max_user=%d max_payload=%d", okCfg.MaxUserStorageBytes, okCfg.MaxPayloadBytes)
	}

	// Valid prod config with SMTP should pass.
	_, err = Load(nil, envMap(map[string]string{
		"APP_ENV":      "prod",
		"JWT_SECRET":   validSecret,
		"OTP_PEPPER":   validPepper,
		"DB_DSN":       "/var/lib/fluentread/prod.db",
		"MAILER_MODE":  "smtp",
		"SMTP_HOST":    "smtp.example.com",
		"SMTP_PORT":    "587",
		"SMTP_USER":    "noreply@example.com",
		"SMTP_PASS":    "super-secret-smtp-pass",
		"CORS_ORIGINS": validCORS,
	}))
	if err != nil {
		t.Fatalf("expected valid prod SMTP config to pass, got %v", err)
	}
}
