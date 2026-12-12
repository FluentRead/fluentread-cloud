package httpapi

import (
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/service"
	"fluentread-cloud/internal/store"
)

// Server wires HTTP routes, middleware, rate limiters, and domain services.
type Server struct {
	cfg                config.Config
	store              store.Store
	auth               *service.AuthService
	vault              *service.VaultService
	logger             *slog.Logger
	startedAt          time.Time
	trustedProxies     []netip.Prefix
	authIPLimiter      *service.KeyedRateLimiter
	apiIPLimiter       *service.KeyedRateLimiter
	readyzIPLimiter    *service.KeyedRateLimiter
	syncUserLimiter    *service.KeyedRateLimiter
	adminLoginLimiter  *service.KeyedRateLimiter
	adminMailerLimiter *service.KeyedRateLimiter
	adminRevoked       *adminRevocationStore
	webDistFS          fs.FS
	handler            http.Handler
}

func NewServer(cfg config.Config, st store.Store, authSvc *service.AuthService, vaultSvc *service.VaultService, logger *slog.Logger) *Server {
	trusted, _ := cfg.ParsedTrustedProxies()

	apiIPRPM := cfg.RateLimitSyncUserRPM * 10
	if apiIPRPM < 120 {
		apiIPRPM = 120
	}
	apiIPBurst := cfg.RateLimitSyncUserRPM * 2
	if apiIPBurst < 30 {
		apiIPBurst = 30
	}
	readyzRPM := 60
	adminLoginRPM := 5
	adminLoginBurst := 5
	adminMailerRPM := 3
	if cfg.Env == config.EnvTest {
		if apiIPRPM < 10000 {
			apiIPRPM = 10000
		}
		if apiIPBurst < 1000 {
			apiIPBurst = 1000
		}
		readyzRPM = 1000
		adminLoginRPM = 1000
		adminLoginBurst = 1000
		adminMailerRPM = 1000
	}

	s := &Server{
		cfg:                cfg,
		store:              st,
		auth:               authSvc,
		vault:              vaultSvc,
		logger:             logger,
		startedAt:          time.Now().UTC(),
		trustedProxies:     trusted,
		authIPLimiter:      service.NewKeyedRateLimiter(cfg.RateLimitAuthIPRPM, 0, 10000, 15*time.Minute),
		apiIPLimiter:       service.NewKeyedRateLimiter(apiIPRPM, apiIPBurst, 10000, 15*time.Minute),
		readyzIPLimiter:    service.NewKeyedRateLimiter(readyzRPM, 0, 10000, 5*time.Minute),
		syncUserLimiter:    service.NewKeyedRateLimiter(cfg.RateLimitSyncUserRPM, 0, 10000, 15*time.Minute),
		adminLoginLimiter:  service.NewKeyedRateLimiter(adminLoginRPM, adminLoginBurst, 2000, 15*time.Minute),
		adminMailerLimiter: service.NewKeyedRateLimiter(adminMailerRPM, 3, 500, 15*time.Minute),
		adminRevoked:       newAdminRevocationStore(),
		webDistFS:          resolveWebDistFS(),
	}

	mux := http.NewServeMux()

	// Health & readiness
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.withReadyzIPRateLimit(s.handleReadyz))

	// Auth & Account endpoints
	mux.HandleFunc("POST /v1/auth/otp/request", s.withAuthIPRateLimit(s.handleOTPRequest))
	mux.HandleFunc("POST /v1/auth/otp/verify", s.withAuthIPRateLimit(s.handleOTPVerify))
	mux.HandleFunc("POST /v1/auth/refresh", s.withAuthIPRateLimit(s.handleRefresh))
	mux.HandleFunc("POST /v1/auth/step-up/request", s.withBearerAuth(s.handleStepUpRequest, true))
	mux.HandleFunc("GET /v1/auth/sessions", s.withBearerAuth(s.handleListSessions, true))
	mux.HandleFunc("POST /v1/auth/logout", s.withBearerAuth(s.handleLogout, true))
	mux.HandleFunc("POST /v1/auth/logout-all", s.withBearerAuth(s.handleLogoutAll, true))
	mux.HandleFunc("DELETE /v1/account", s.withBearerAuth(s.handleDeleteAccount, true))

	// Vault endpoints
	mux.HandleFunc("GET /v1/vault/meta", s.withBearerAuth(s.handleGetVaultMeta, true))
	mux.HandleFunc("PUT /v1/vault/meta", s.withBearerAuth(s.handlePutVaultMeta, true))
	mux.HandleFunc("POST /v1/vault/reset", s.withBearerAuth(s.handleResetVault, true))
	mux.HandleFunc("GET /v1/vault/slots/{slot}", s.withBearerAuth(s.handleGetSlot, true))
	mux.HandleFunc("PUT /v1/vault/slots/{slot}", s.withBearerAuth(s.handlePutSlot, true))
	mux.HandleFunc("DELETE /v1/vault/slots/{slot}", s.withBearerAuth(s.handleDeleteSlot, true))
	mux.HandleFunc("GET /v1/vault/quota", s.withBearerAuth(s.handleGetQuota, true))

	// Public portal info
	mux.HandleFunc("GET /api/public/info", s.withReadyzIPRateLimit(s.handlePublicInfo))

	// Admin console endpoints (disabled unless ADMIN_TOKEN env var is set)
	mux.HandleFunc("GET /api/admin/session", s.handleAdminSession)
	mux.HandleFunc("POST /api/admin/login", s.handleAdminLogin)
	mux.HandleFunc("POST /api/admin/logout", s.handleAdminLogout)
	mux.HandleFunc("GET /api/admin/overview", s.withAdminAuth(s.handleAdminOverview, false))
	mux.HandleFunc("GET /api/admin/users", s.withAdminAuth(s.handleAdminListUsers, false))
	mux.HandleFunc("GET /api/admin/users/{id}", s.withAdminAuth(s.handleAdminGetUser, false))
	mux.HandleFunc("PATCH /api/admin/users/{id}/quota", s.withAdminAuth(s.handleAdminUpdateUserQuota, true))
	mux.HandleFunc("POST /api/admin/users/{id}/revoke-sessions", s.withAdminAuth(s.handleAdminRevokeUserSessions, true))
	mux.HandleFunc("DELETE /api/admin/users/{id}", s.withAdminAuth(s.handleAdminDeleteUser, true))
	mux.HandleFunc("GET /api/admin/storage", s.withAdminAuth(s.handleAdminStorage, false))
	mux.HandleFunc("POST /api/admin/maintenance/gc", s.withAdminAuth(s.handleAdminRunGC, true))
	mux.HandleFunc("GET /api/admin/audit", s.withAdminAuth(s.handleAdminAuditLogs, false))
	mux.HandleFunc("GET /api/admin/config", s.withAdminAuth(s.handleAdminConfig, false))
	mux.HandleFunc("POST /api/admin/mailer/test", s.withAdminAuth(s.handleAdminMailerTest, true))

	// Built-in Web Console SPA (and JSON 404 for unknown /api/* or /v1/* paths)
	mux.HandleFunc("/", s.handleWebUI)

	// Outer middleware chain: Recovery -> RequestID -> AccessLog -> SecurityHeaders -> CORS -> ServeMux
	s.handler = s.recoveryMiddleware(
		s.requestIDMiddleware(
			s.accessLogMiddleware(
				s.securityHeadersMiddleware(
					s.corsMiddleware(mux),
				),
			),
		),
	)

	return s
}

func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"env":    s.cfg.Env,
	})
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		s.writeError(w, r, domain.NewAPIError(http.StatusServiceUnavailable, domain.ErrCodeNotReady, "database unavailable", nil))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ready",
	})
}
