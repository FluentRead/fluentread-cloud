package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/mail"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	EnvDev  = "dev"
	EnvTest = "test"
	EnvProd = "prod"

	RegistrationOpen      = "open"
	RegistrationAllowlist = "allowlist"
	RegistrationClosed    = "closed"

	DefaultDevJWTSecret = "dev-insecure-jwt-secret-change-in-production-32b!"
	DefaultDevOTPPepper = "dev-insecure-otp-pepper-change-in-production-32b!"
)

// Config holds all runtime configuration for the FluentRead Cloud backend.
type Config struct {
	Env string

	Version     string
	SiteName    string
	PublicURL   string
	DocsURL     string
	HomepageURL string

	HTTPAddr string
	DBDSN    string

	JWTSecret  string
	OTPPepper  string
	AdminToken string

	MailerMode   string // console | stub | resend | smtp
	MailerAPIKey string
	MailerFrom   string
	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPass     string

	CORSOrigins    []string
	TrustedProxies []string

	RegistrationMode    string   // open | allowlist | closed
	AllowedEmails       []string // normalized lowercase
	AllowedEmailDomains []string // normalized lowercase
	PortalShowAdminLink bool

	MaxUsers             int
	MaxTotalStorageBytes int64
	MaxUserStorageBytes  int64
	MaxPayloadBytes      int64
	MaxSnapshotsPerSlot  int
	MaxSlotsPerUser      int
	MaxSessionsPerUser   int

	RateLimitAuthIPRPM         int
	RateLimitSyncUserRPM       int
	RateLimitOTPVerifyEmailRPM int
	OTPEmailCooldown           time.Duration
	OTPEmailMaxPerHour         int
	GlobalOTPMaxPerHour        int

	AccessTokenTTL     time.Duration
	RefreshTokenTTL    time.Duration
	SessionMaxLifetime time.Duration
	RefreshGraceWindow time.Duration
	OTPTTL          time.Duration
	OTPMaxAttempts  int
	AdminSessionTTL time.Duration
	JanitorInterval time.Duration
}

// AppVersion can be overridden at build time via -ldflags "-X fluentread-cloud/internal/config.AppVersion=v1.x.y".
var AppVersion = "1.3.0"

// DefaultForEnv returns environment-appropriate defaults for dev, test, or prod.
func DefaultForEnv(env string) Config {
	e := strings.ToLower(strings.TrimSpace(env))
	if e == "" {
		e = EnvDev
	}

	cfg := Config{
		Env:                  e,
		Version:              AppVersion,
		SiteName:             "FluentRead Cloud",
		MailerFrom:           "FluentRead Cloud <noreply@fluentread.app>",
		RegistrationMode:     RegistrationOpen,
		MaxUsers:             0,
		MaxTotalStorageBytes: 0,
		MaxUserStorageBytes:  500 * 1024,          // 500 KiB (512,000 B)
		MaxPayloadBytes:      500 * 1024,          // 500 KiB (512,000 B)
		MaxSnapshotsPerSlot:  5,                   // 1 active + 4 archived
		MaxSlotsPerUser:      4,                   // settings, vocabulary, corrections, materials
		MaxSessionsPerUser:   10,                  // max active device sessions
		AccessTokenTTL:       15 * time.Minute,    // 900s
		RefreshTokenTTL:      30 * 24 * time.Hour, // 2592000s
		SessionMaxLifetime:   90 * 24 * time.Hour, // absolute session cap
		RefreshGraceWindow:   15 * time.Second,
		OTPTTL:               10 * time.Minute, // 600s
		OTPMaxAttempts:       5,
		AdminSessionTTL:      8 * time.Hour,
	}

	switch e {
	case EnvDev:
		cfg.HTTPAddr = "127.0.0.1:8787"
		cfg.DBDSN = "./data/dev.db"
		cfg.JWTSecret = DefaultDevJWTSecret
		cfg.OTPPepper = DefaultDevOTPPepper
		cfg.MailerMode = "console"
		cfg.CORSOrigins = defaultDevCORSOrigins()
		cfg.PortalShowAdminLink = true
		cfg.RateLimitAuthIPRPM = 10
		cfg.RateLimitSyncUserRPM = 30
		cfg.RateLimitOTPVerifyEmailRPM = 10
		cfg.OTPEmailCooldown = 60 * time.Second
		cfg.OTPEmailMaxPerHour = 5
		cfg.GlobalOTPMaxPerHour = 60
		cfg.JanitorInterval = 10 * time.Minute
	case EnvTest:
		cfg.HTTPAddr = "127.0.0.1:0"
		cfg.DBDSN = ":memory:"
		cfg.JWTSecret = DefaultDevJWTSecret
		cfg.OTPPepper = DefaultDevOTPPepper
		cfg.MailerMode = "stub"
		cfg.CORSOrigins = defaultDevCORSOrigins()
		cfg.PortalShowAdminLink = true
		cfg.RateLimitAuthIPRPM = 1000
		cfg.RateLimitSyncUserRPM = 1000
		cfg.RateLimitOTPVerifyEmailRPM = 1000
		cfg.OTPEmailCooldown = 0
		cfg.OTPEmailMaxPerHour = 1000
		cfg.GlobalOTPMaxPerHour = 10000
		cfg.JanitorInterval = 0
	case EnvProd:
		cfg.HTTPAddr = ":8080"
		cfg.DBDSN = ""
		cfg.JWTSecret = ""
		cfg.OTPPepper = ""
		cfg.MailerMode = "resend"
		cfg.CORSOrigins = nil
		cfg.PortalShowAdminLink = false
		cfg.RateLimitAuthIPRPM = 10
		cfg.RateLimitSyncUserRPM = 12
		cfg.RateLimitOTPVerifyEmailRPM = 10
		cfg.OTPEmailCooldown = 60 * time.Second
		cfg.OTPEmailMaxPerHour = 5
		cfg.GlobalOTPMaxPerHour = 60
		cfg.JanitorInterval = 10 * time.Minute
	default:
		// Keep invalid env so Validate() reports a clear error.
		cfg.Env = e
	}

	return cfg
}

func defaultDevCORSOrigins() []string {
	return []string{
		"chrome-extension://*",
		"moz-extension://*",
		"safari-web-extension://*",
		"http://localhost:*",
		"http://127.0.0.1:*",
	}
}

// Load parses configuration with strict precedence: CLI flags > env vars > APP_ENV defaults.
// Secrets (JWT_SECRET, OTP_PEPPER, MAILER_API_KEY, SMTP_PASS) are strictly env-only and
// never accepted via CLI flags to avoid exposure in process command lines.
func Load(args []string, getenv func(string) (string, bool)) (Config, error) {
	if getenv == nil {
		getenv = func(string) (string, bool) { return "", false }
	}

	// Determine effective APP_ENV first (flag > env > dev).
	env := EnvDev
	if v, ok := getenv("APP_ENV"); ok && strings.TrimSpace(v) != "" {
		env = strings.TrimSpace(v)
	}
	if flagEnv, ok := peekEnvFlag(args); ok {
		env = flagEnv
	}

	cfg := DefaultForEnv(env)

	// Overlay environment variables.
	if err := applyEnv(&cfg, getenv); err != nil {
		return Config{}, err
	}

	// Overlay CLI flags (only those explicitly supplied).
	if err := applyFlags(&cfg, args); err != nil {
		return Config{}, err
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func peekEnvFlag(args []string) (string, bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if a == "--env" || a == "-env" {
			if i+1 < len(args) {
				return strings.TrimSpace(args[i+1]), true
			}
		} else if strings.HasPrefix(a, "--env=") {
			return strings.TrimSpace(strings.TrimPrefix(a, "--env=")), true
		} else if strings.HasPrefix(a, "-env=") {
			return strings.TrimSpace(strings.TrimPrefix(a, "-env=")), true
		}
	}
	return "", false
}

func applyEnv(cfg *Config, getenv func(string) (string, bool)) error {
	if v, ok := getenv("SITE_NAME"); ok && strings.TrimSpace(v) != "" {
		cfg.SiteName = strings.TrimSpace(v)
	}
	if v, ok := getenv("PUBLIC_URL"); ok && strings.TrimSpace(v) != "" {
		cfg.PublicURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := getenv("DOCS_URL"); ok && strings.TrimSpace(v) != "" {
		cfg.DocsURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := getenv("HOMEPAGE_URL"); ok && strings.TrimSpace(v) != "" {
		cfg.HomepageURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := getenv("HTTP_ADDR"); ok && strings.TrimSpace(v) != "" {
		cfg.HTTPAddr = strings.TrimSpace(v)
	}
	if v, ok := getenv("DB_DSN"); ok && strings.TrimSpace(v) != "" {
		cfg.DBDSN = strings.TrimSpace(v)
	}
	if v, ok := getenv("JWT_SECRET"); ok && v != "" {
		cfg.JWTSecret = v
	}
	if v, ok := getenv("OTP_PEPPER"); ok && v != "" {
		cfg.OTPPepper = v
	}
	if v, ok := getenv("ADMIN_TOKEN"); ok && strings.TrimSpace(v) != "" {
		cfg.AdminToken = strings.TrimSpace(v)
	}
	if v, ok := getenv("MAILER_MODE"); ok && strings.TrimSpace(v) != "" {
		cfg.MailerMode = strings.ToLower(strings.TrimSpace(v))
	}
	if v, ok := getenv("MAILER_API_KEY"); ok {
		cfg.MailerAPIKey = strings.TrimSpace(v)
	}
	if v, ok := getenv("MAILER_FROM"); ok && strings.TrimSpace(v) != "" {
		cfg.MailerFrom = strings.TrimSpace(v)
	}
	if v, ok := getenv("SMTP_HOST"); ok {
		cfg.SMTPHost = strings.TrimSpace(v)
	}
	if v, ok := getenv("SMTP_PORT"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid SMTP_PORT: %w", err)
		}
		cfg.SMTPPort = n
	}
	if v, ok := getenv("SMTP_USER"); ok {
		cfg.SMTPUser = strings.TrimSpace(v)
	}
	if v, ok := getenv("SMTP_PASS"); ok {
		cfg.SMTPPass = v
	}
	if v, ok := getenv("CORS_ORIGINS"); ok {
		cfg.CORSOrigins = splitCSV(v)
	}
	if v, ok := getenv("TRUSTED_PROXIES"); ok {
		cfg.TrustedProxies = splitCSV(v)
	}
	if v, ok := getenv("REGISTRATION_MODE"); ok && strings.TrimSpace(v) != "" {
		cfg.RegistrationMode = strings.ToLower(strings.TrimSpace(v))
	}
	if v, ok := getenv("ALLOWED_EMAILS"); ok {
		cfg.AllowedEmails = splitLowerCSV(v)
	}
	if v, ok := getenv("ALLOWED_EMAIL_DOMAINS"); ok {
		cfg.AllowedEmailDomains = splitDomainCSV(v)
	}
	if v, ok := getenv("PORTAL_SHOW_ADMIN_LINK"); ok && strings.TrimSpace(v) != "" {
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid PORTAL_SHOW_ADMIN_LINK: %w", err)
		}
		cfg.PortalShowAdminLink = b
	}
	if v, ok := getenv("PUBLIC_SHOW_ADMIN_LINK"); ok && strings.TrimSpace(v) != "" {
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid PUBLIC_SHOW_ADMIN_LINK: %w", err)
		}
		cfg.PortalShowAdminLink = b
	}
	if v, ok := getenv("MAX_USERS"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid MAX_USERS: %w", err)
		}
		cfg.MaxUsers = n
	}
	if v, ok := getenv("MAX_TOTAL_STORAGE_BYTES"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return fmt.Errorf("invalid MAX_TOTAL_STORAGE_BYTES: %w", err)
		}
		cfg.MaxTotalStorageBytes = n
	}
	if v, ok := getenv("MAX_USER_STORAGE_BYTES"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return fmt.Errorf("invalid MAX_USER_STORAGE_BYTES: %w", err)
		}
		cfg.MaxUserStorageBytes = n
	}
	if v, ok := getenv("MAX_PAYLOAD_BYTES"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return fmt.Errorf("invalid MAX_PAYLOAD_BYTES: %w", err)
		}
		cfg.MaxPayloadBytes = n
	}
	if v, ok := getenv("MAX_SNAPSHOTS_PER_SLOT"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid MAX_SNAPSHOTS_PER_SLOT: %w", err)
		}
		cfg.MaxSnapshotsPerSlot = n
	}
	if v, ok := getenv("MAX_SLOTS_PER_USER"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid MAX_SLOTS_PER_USER: %w", err)
		}
		cfg.MaxSlotsPerUser = n
	}
	if v, ok := getenv("MAX_SESSIONS_PER_USER"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid MAX_SESSIONS_PER_USER: %w", err)
		}
		cfg.MaxSessionsPerUser = n
	}
	if v, ok := getenv("RATE_LIMIT_AUTH_IP_RPM"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid RATE_LIMIT_AUTH_IP_RPM: %w", err)
		}
		cfg.RateLimitAuthIPRPM = n
	}
	if v, ok := getenv("RATE_LIMIT_SYNC_USER_RPM"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid RATE_LIMIT_SYNC_USER_RPM: %w", err)
		}
		cfg.RateLimitSyncUserRPM = n
	}
	if v, ok := getenv("RATE_LIMIT_OTP_VERIFY_EMAIL_RPM"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid RATE_LIMIT_OTP_VERIFY_EMAIL_RPM: %w", err)
		}
		cfg.RateLimitOTPVerifyEmailRPM = n
	}
	if v, ok := getenv("OTP_EMAIL_COOLDOWN_SEC"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid OTP_EMAIL_COOLDOWN_SEC: %w", err)
		}
		cfg.OTPEmailCooldown = time.Duration(n) * time.Second
	}
	if v, ok := getenv("OTP_EMAIL_MAX_PER_HOUR"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid OTP_EMAIL_MAX_PER_HOUR: %w", err)
		}
		cfg.OTPEmailMaxPerHour = n
	}
	if v, ok := getenv("GLOBAL_OTP_MAX_PER_HOUR"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid GLOBAL_OTP_MAX_PER_HOUR: %w", err)
		}
		cfg.GlobalOTPMaxPerHour = n
	}
	return nil
}

func applyFlags(cfg *Config, args []string) error {
	fs := flag.NewFlagSet("fluentread-cloud", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		envFlag            = fs.String("env", cfg.Env, "runtime environment (dev|test|prod)")
		siteNameFlag       = fs.String("site-name", cfg.SiteName, "display name shown on the built-in web portal")
		publicURLFlag      = fs.String("public-url", cfg.PublicURL, "optional public HTTPS URL displayed on the status portal")
		docsURLFlag        = fs.String("docs-url", cfg.DocsURL, "optional documentation URL displayed on the status portal")
		homepageURLFlag    = fs.String("homepage-url", cfg.HomepageURL, "optional official homepage URL displayed on the status portal")
		addrFlag           = fs.String("addr", cfg.HTTPAddr, "HTTP listen address")
		dbDSNFlag          = fs.String("db-dsn", cfg.DBDSN, "SQLite database DSN")
		mailerFlag         = fs.String("mailer", cfg.MailerMode, "mailer mode (console|stub|resend|smtp)")
		mailerFromFlag     = fs.String("mailer-from", cfg.MailerFrom, "From email address")
		smtpHostFlag       = fs.String("smtp-host", cfg.SMTPHost, "SMTP host")
		smtpPortFlag       = fs.Int("smtp-port", cfg.SMTPPort, "SMTP port")
		smtpUserFlag       = fs.String("smtp-user", cfg.SMTPUser, "SMTP username")
		corsFlag             = fs.String("cors-origins", strings.Join(cfg.CORSOrigins, ","), "comma-separated allowed CORS origins")
		trustedProxiesFlag   = fs.String("trusted-proxies", strings.Join(cfg.TrustedProxies, ","), "comma-separated trusted reverse-proxy CIDRs")
		regModeFlag          = fs.String("registration-mode", cfg.RegistrationMode, "registration policy (open|allowlist|closed)")
		allowedEmailsFlag    = fs.String("allowed-emails", strings.Join(cfg.AllowedEmails, ","), "comma-separated allowlisted email addresses")
		allowedDomainsFlag   = fs.String("allowed-email-domains", strings.Join(cfg.AllowedEmailDomains, ","), "comma-separated allowlisted email domains")
		showAdminLinkFlag       = fs.Bool("portal-show-admin-link", cfg.PortalShowAdminLink, "legacy alias for --public-show-admin-link")
		publicShowAdminLinkFlag = fs.Bool("public-show-admin-link", cfg.PortalShowAdminLink, "show Admin Console link on public status portal")
		maxUsersFlag         = fs.Int("max-users", cfg.MaxUsers, "maximum registered users (0 = unlimited)")
		maxTotalStorageFlag  = fs.Int64("max-total-storage-bytes", cfg.MaxTotalStorageBytes, "maximum total instance storage bytes (0 = unlimited)")
		maxUserBytesFlag     = fs.Int64("max-user-bytes", cfg.MaxUserStorageBytes, "max storage bytes per user")
		maxPayloadFlag       = fs.Int64("max-payload-bytes", cfg.MaxPayloadBytes, "max payload bytes per slot")
		maxSnapshotsFlag     = fs.Int("max-snapshots", cfg.MaxSnapshotsPerSlot, "max snapshots per slot (including active)")
		maxSlotsFlag         = fs.Int("max-slots", cfg.MaxSlotsPerUser, "max slots per user")
		maxSessionsFlag      = fs.Int("max-sessions", cfg.MaxSessionsPerUser, "max sessions per user")
		rlAuthIPFlag         = fs.Int("rl-auth-ip", cfg.RateLimitAuthIPRPM, "auth rate limit per IP (requests/min)")
		rlSyncUserFlag       = fs.Int("rl-sync-user", cfg.RateLimitSyncUserRPM, "sync rate limit per user (requests/min)")
		rlOTPVerifyFlag      = fs.Int("rl-otp-verify-email", cfg.RateLimitOTPVerifyEmailRPM, "OTP verify rate limit per email (requests/min)")
		otpCooldownFlag      = fs.Int("otp-email-cooldown-sec", int(cfg.OTPEmailCooldown.Seconds()), "per-email OTP send cooldown in seconds")
		otpMaxPerHourFlag    = fs.Int("otp-email-max-per-hour", cfg.OTPEmailMaxPerHour, "per-email max OTP sends per hour")
		globalOTPMaxHourFlag = fs.Int("global-otp-max-per-hour", cfg.GlobalOTPMaxPerHour, "global max OTP sends per hour across all emails")
	)

	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}

	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "env":
			cfg.Env = strings.ToLower(strings.TrimSpace(*envFlag))
		case "site-name":
			cfg.SiteName = strings.TrimSpace(*siteNameFlag)
		case "public-url":
			cfg.PublicURL = strings.TrimRight(strings.TrimSpace(*publicURLFlag), "/")
		case "docs-url":
			cfg.DocsURL = strings.TrimRight(strings.TrimSpace(*docsURLFlag), "/")
		case "homepage-url":
			cfg.HomepageURL = strings.TrimRight(strings.TrimSpace(*homepageURLFlag), "/")
		case "addr":
			cfg.HTTPAddr = strings.TrimSpace(*addrFlag)
		case "db-dsn":
			cfg.DBDSN = strings.TrimSpace(*dbDSNFlag)
		case "mailer":
			cfg.MailerMode = strings.ToLower(strings.TrimSpace(*mailerFlag))
		case "mailer-from":
			cfg.MailerFrom = strings.TrimSpace(*mailerFromFlag)
		case "smtp-host":
			cfg.SMTPHost = strings.TrimSpace(*smtpHostFlag)
		case "smtp-port":
			cfg.SMTPPort = *smtpPortFlag
		case "smtp-user":
			cfg.SMTPUser = strings.TrimSpace(*smtpUserFlag)
		case "cors-origins":
			cfg.CORSOrigins = splitCSV(*corsFlag)
		case "trusted-proxies":
			cfg.TrustedProxies = splitCSV(*trustedProxiesFlag)
		case "registration-mode":
			cfg.RegistrationMode = strings.ToLower(strings.TrimSpace(*regModeFlag))
		case "allowed-emails":
			cfg.AllowedEmails = splitLowerCSV(*allowedEmailsFlag)
		case "allowed-email-domains":
			cfg.AllowedEmailDomains = splitDomainCSV(*allowedDomainsFlag)
		case "portal-show-admin-link":
			cfg.PortalShowAdminLink = *showAdminLinkFlag
		case "public-show-admin-link":
			cfg.PortalShowAdminLink = *publicShowAdminLinkFlag
		case "max-users":
			cfg.MaxUsers = *maxUsersFlag
		case "max-total-storage-bytes":
			cfg.MaxTotalStorageBytes = *maxTotalStorageFlag
		case "max-user-bytes":
			cfg.MaxUserStorageBytes = *maxUserBytesFlag
		case "max-payload-bytes":
			cfg.MaxPayloadBytes = *maxPayloadFlag
		case "max-snapshots":
			cfg.MaxSnapshotsPerSlot = *maxSnapshotsFlag
		case "max-slots":
			cfg.MaxSlotsPerUser = *maxSlotsFlag
		case "max-sessions":
			cfg.MaxSessionsPerUser = *maxSessionsFlag
		case "rl-auth-ip":
			cfg.RateLimitAuthIPRPM = *rlAuthIPFlag
		case "rl-sync-user":
			cfg.RateLimitSyncUserRPM = *rlSyncUserFlag
		case "rl-otp-verify-email":
			cfg.RateLimitOTPVerifyEmailRPM = *rlOTPVerifyFlag
		case "otp-email-cooldown-sec":
			cfg.OTPEmailCooldown = time.Duration(*otpCooldownFlag) * time.Second
		case "otp-email-max-per-hour":
			cfg.OTPEmailMaxPerHour = *otpMaxPerHourFlag
		case "global-otp-max-per-hour":
			cfg.GlobalOTPMaxPerHour = *globalOTPMaxHourFlag
		}
	})

	return nil
}

// ParsedTrustedProxies parses TrustedProxies entries (CIDRs or single IP addresses) into netip.Prefixes.
func (c Config) ParsedTrustedProxies() ([]netip.Prefix, error) {
	if len(c.TrustedProxies) == 0 {
		return nil, nil
	}
	out := make([]netip.Prefix, 0, len(c.TrustedProxies))
	for _, entry := range c.TrustedProxies {
		p, err := ParseProxyCIDR(entry)
		if err != nil {
			return nil, fmt.Errorf("invalid TRUSTED_PROXIES entry %q: %w", entry, err)
		}
		out = append(out, p)
	}
	return out, nil
}

// ParseProxyCIDR parses either a CIDR prefix (e.g. 10.0.0.0/8) or a bare IP (normalized to /32 or /128).
func ParseProxyCIDR(raw string) (netip.Prefix, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return netip.Prefix{}, errors.New("empty entry")
	}
	if strings.Contains(trimmed, "/") {
		p, err := netip.ParsePrefix(trimmed)
		if err != nil {
			return netip.Prefix{}, err
		}
		if p.Addr().Zone() != "" {
			return netip.Prefix{}, errors.New("zoned IPv6 prefixes are not allowed")
		}
		addr := p.Addr().Unmap()
		if addr.Is4() && p.Addr().Is4In6() {
			bits := p.Bits() - 96
			if bits <= 0 {
				return netip.Prefix{}, errors.New("wildcard /0 proxy prefix is forbidden")
			}
			return netip.PrefixFrom(addr, bits).Masked(), nil
		}
		if p.Bits() == 0 {
			return netip.Prefix{}, errors.New("wildcard /0 proxy prefix is forbidden")
		}
		return p.Masked(), nil
	}
	addr, err := netip.ParseAddr(trimmed)
	if err != nil {
		return netip.Prefix{}, err
	}
	if addr.Zone() != "" {
		return netip.Prefix{}, errors.New("zoned IPv6 addresses are not allowed")
	}
	addr = addr.Unmap()
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

// Validate enforces strict invariants, with fail-fast production checks.
func (c Config) Validate() error {
	var errs []string

	switch c.Env {
	case EnvDev, EnvTest, EnvProd:
	default:
		errs = append(errs, fmt.Sprintf("APP_ENV must be one of dev, test, prod (got %q)", c.Env))
	}

	if strings.TrimSpace(c.HTTPAddr) == "" {
		errs = append(errs, "HTTP_ADDR must not be empty")
	}
	if strings.TrimSpace(c.DBDSN) == "" {
		errs = append(errs, "DB_DSN must not be empty")
	}
	if c.JWTSecret == "" {
		errs = append(errs, "JWT_SECRET must not be empty")
	}
	if c.OTPPepper == "" {
		errs = append(errs, "OTP_PEPPER must not be empty")
	}

	switch c.MailerMode {
	case "console", "stub", "resend", "smtp":
	default:
		errs = append(errs, fmt.Sprintf("MAILER_MODE must be one of console, stub, resend, smtp (got %q)", c.MailerMode))
	}

	if strings.ContainsAny(c.MailerFrom, "\r\n") {
		errs = append(errs, "MAILER_FROM must not contain newline characters")
	} else if addr, err := mail.ParseAddress(strings.TrimSpace(c.MailerFrom)); err != nil || addr.Address == "" {
		errs = append(errs, fmt.Sprintf("MAILER_FROM must be a valid RFC 5322 email address (got %q)", c.MailerFrom))
	}

	switch c.RegistrationMode {
	case "", RegistrationOpen, RegistrationAllowlist, RegistrationClosed:
	default:
		errs = append(errs, fmt.Sprintf("REGISTRATION_MODE must be one of open, allowlist, closed (got %q)", c.RegistrationMode))
	}

	if _, err := c.ParsedTrustedProxies(); err != nil {
		errs = append(errs, err.Error())
	}

	if c.MaxUsers < 0 {
		errs = append(errs, "MAX_USERS must be >= 0")
	}
	if c.MaxTotalStorageBytes < 0 {
		errs = append(errs, "MAX_TOTAL_STORAGE_BYTES must be >= 0")
	}
	if c.MaxUserStorageBytes <= 0 {
		errs = append(errs, "MAX_USER_STORAGE_BYTES must be > 0")
	}
	if c.MaxPayloadBytes <= 0 {
		errs = append(errs, "MAX_PAYLOAD_BYTES must be > 0")
	}
	if c.MaxSnapshotsPerSlot <= 0 {
		errs = append(errs, "MAX_SNAPSHOTS_PER_SLOT must be > 0")
	}
	if c.MaxSlotsPerUser <= 0 {
		errs = append(errs, "MAX_SLOTS_PER_USER must be > 0")
	}
	if c.MaxSessionsPerUser <= 0 {
		errs = append(errs, "MAX_SESSIONS_PER_USER must be > 0")
	}
	if c.RateLimitAuthIPRPM <= 0 {
		errs = append(errs, "RATE_LIMIT_AUTH_IP_RPM must be > 0")
	}
	if c.RateLimitSyncUserRPM <= 0 {
		errs = append(errs, "RATE_LIMIT_SYNC_USER_RPM must be > 0")
	}
	if c.RateLimitOTPVerifyEmailRPM <= 0 {
		errs = append(errs, "RATE_LIMIT_OTP_VERIFY_EMAIL_RPM must be > 0")
	}
	if c.OTPEmailCooldown < 0 {
		errs = append(errs, "OTP_EMAIL_COOLDOWN_SEC must be >= 0")
	}
	if c.OTPEmailMaxPerHour <= 0 {
		errs = append(errs, "OTP_EMAIL_MAX_PER_HOUR must be > 0")
	}
	if c.GlobalOTPMaxPerHour <= 0 {
		errs = append(errs, "GLOBAL_OTP_MAX_PER_HOUR must be > 0")
	}

	if len(c.SiteName) > 64 {
		errs = append(errs, "SITE_NAME must be <= 64 characters")
	}
	if c.PublicURL != "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			errs = append(errs, fmt.Sprintf("PUBLIC_URL must be a valid http:// or https:// URL (got %q)", c.PublicURL))
		} else if c.Env == EnvProd && u.Scheme != "https" {
			errs = append(errs, "PUBLIC_URL must use https:// in prod")
		}
	}
	if c.DocsURL != "" {
		if err := validateOptionalLinkURL("DOCS_URL", c.DocsURL); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if c.HomepageURL != "" {
		if err := validateOptionalLinkURL("HOMEPAGE_URL", c.HomepageURL); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if c.Env == EnvProd && c.AdminToken != "" && len(c.AdminToken) < 24 {
		errs = append(errs, "ADMIN_TOKEN must be at least 24 characters in prod when enabled")
	}

	if c.Env == EnvProd {
		if c.JWTSecret == DefaultDevJWTSecret {
			errs = append(errs, "JWT_SECRET must not use the default development secret in prod")
		}
		if len(c.JWTSecret) < 32 {
			errs = append(errs, "JWT_SECRET must be at least 32 bytes in prod")
		}
		if c.OTPPepper == DefaultDevOTPPepper {
			errs = append(errs, "OTP_PEPPER must not use the default development pepper in prod")
		}
		if len(c.OTPPepper) < 32 {
			errs = append(errs, "OTP_PEPPER must be at least 32 bytes in prod")
		}
		if IsInMemorySQLiteDSN(c.DBDSN) {
			errs = append(errs, "DB_DSN must not use an in-memory SQLite database in prod")
		}
		if len(c.CORSOrigins) == 0 {
			errs = append(errs, "CORS_ORIGINS must not be empty in prod")
		} else {
			for _, origin := range c.CORSOrigins {
				if err := validateProdCORSOrigin(origin); err != nil {
					errs = append(errs, fmt.Sprintf("invalid CORS_ORIGINS entry %q in prod: %v", origin, err))
				}
			}
		}
		switch c.MailerMode {
		case "console", "stub":
			errs = append(errs, fmt.Sprintf("MAILER_MODE=%q is forbidden in prod (use resend or smtp)", c.MailerMode))
		case "resend":
			if strings.TrimSpace(c.MailerAPIKey) == "" {
				errs = append(errs, "MAILER_API_KEY is required when MAILER_MODE=resend in prod")
			}
		case "smtp":
			if strings.TrimSpace(c.SMTPHost) == "" || c.SMTPPort <= 0 || c.SMTPPort > 65535 {
				errs = append(errs, "SMTP_HOST and SMTP_PORT (1..65535) are required when MAILER_MODE=smtp in prod")
			}
		}
	}

	if len(errs) > 0 {
		return errors.New("invalid configuration: " + strings.Join(errs, "; "))
	}
	return nil
}

// IsInMemorySQLiteDSN detects all SQLite in-memory/temporary URI forms, including
// ":memory:", "file::memory:", "file:name?mode=memory", and empty "file:" URIs.
func IsInMemorySQLiteDSN(dsn string) bool {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return true
	}
	lower := strings.ToLower(trimmed)

	pathPart := lower
	queryPart := ""
	if idx := strings.IndexByte(lower, '?'); idx >= 0 {
		pathPart = lower[:idx]
		queryPart = lower[idx+1:]
	}

	if pathPart == ":memory:" {
		return true
	}
	if strings.HasPrefix(pathPart, "file:") {
		fileRest := strings.TrimPrefix(pathPart, "file:")
		// Strip optional authority prefix (e.g. file://localhost/:memory:)
		if strings.HasPrefix(fileRest, "//") {
			if slash := strings.IndexByte(fileRest[2:], '/'); slash >= 0 {
				fileRest = fileRest[2+slash+1:]
			} else {
				fileRest = ""
			}
		}
		if fileRest == "" || fileRest == ":memory:" {
			return true
		}
	}
	if queryPart != "" {
		vals, err := url.ParseQuery(queryPart)
		if err == nil {
			if strings.EqualFold(vals.Get("mode"), "memory") {
				return true
			}
		}
		if strings.Contains(queryPart, "mode=memory") {
			return true
		}
	}
	return false
}

func validateOptionalLinkURL(name, raw string) error {
	if len(raw) > 512 {
		return fmt.Errorf("%s must be <= 512 characters", name)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return fmt.Errorf("%s must be a valid http:// or https:// URL (got %q)", name, raw)
	}
	return nil
}

func validateProdCORSOrigin(origin string) error {
	if strings.Contains(origin, "*") {
		return errors.New("wildcards (*) are forbidden in prod; specify exact origins or pinned extension IDs")
	}
	u, err := url.Parse(origin)
	if err != nil {
		return err
	}
	if u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("origin must contain only scheme and host[:port]")
	}
	switch u.Scheme {
	case "http":
		return errors.New("insecure http:// origins are forbidden in prod")
	case "https", "chrome-extension", "moz-extension", "safari-web-extension":
		if u.Host == "" || u.Hostname() == "" {
			return errors.New("origin must specify a host")
		}
		return nil
	default:
		return fmt.Errorf("unsupported origin scheme %q", u.Scheme)
	}
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func splitLowerCSV(raw string) []string {
	items := splitCSV(raw)
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, strings.ToLower(item))
	}
	return out
}

func splitDomainCSV(raw string) []string {
	items := splitCSV(raw)
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		d := strings.TrimPrefix(strings.ToLower(item), "@")
		if d != "" {
			out = append(out, d)
		}
	}
	return out
}
