package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/httpapi"
	"fluentread-cloud/internal/mailer"
	"fluentread-cloud/internal/service"
	"fluentread-cloud/internal/store"
	"fluentread-cloud/internal/store/sqlite"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "fluentread-cloud fatal: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cfg, err := config.Load(args, os.LookupEnv)
	if err != nil {
		return err
	}

	var logHandler slog.Handler
	if cfg.Env == config.EnvProd {
		logHandler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	} else {
		logHandler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	}
	logger := slog.New(logHandler)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := sqlite.Open(ctx, cfg.DBDSN)
	if err != nil {
		return fmt.Errorf("init sqlite store: %w", err)
	}
	defer func() {
		if closeErr := st.Close(); closeErr != nil {
			logger.Error("close sqlite store", slog.String("error", closeErr.Error()))
		}
	}()

	var m mailer.Mailer
	switch cfg.MailerMode {
	case "console":
		m = &mailer.ConsoleMailer{Logger: logger, Out: os.Stdout}
	case "stub":
		m = mailer.NewStubMailer()
	case "resend":
		m = mailer.NewResendMailer(cfg.MailerAPIKey, cfg.MailerFrom)
	case "smtp":
		m = &mailer.SMTPMailer{
			Host: cfg.SMTPHost,
			Port: cfg.SMTPPort,
			User: cfg.SMTPUser,
			Pass: cfg.SMTPPass,
			From: cfg.MailerFrom,
		}
	default:
		return fmt.Errorf("unsupported MAILER_MODE %q", cfg.MailerMode)
	}

	authSvc := service.NewAuthService(cfg, st, m)
	vaultSvc := service.NewVaultService(cfg, st, authSvc)
	apiServer := httpapi.NewServer(cfg, st, authSvc, vaultSvc, logger)

	var janitorWG sync.WaitGroup
	janitorCtx, cancelJanitor := context.WithCancel(ctx)
	defer func() {
		cancelJanitor()
		janitorWG.Wait()
	}()
	if cfg.Env != config.EnvTest && cfg.JanitorInterval > 0 {
		janitorWG.Add(1)
		go func() {
			defer janitorWG.Done()
			runJanitor(janitorCtx, st, cfg.JanitorInterval, logger)
		}()
	}

	httpServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10, // 16 KiB
	}

	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.HTTPAddr, err)
	}

	logger.Info("fluentread-cloud server started",
		slog.String("env", cfg.Env),
		slog.String("addr", ln.Addr().String()),
		slog.String("mailer", cfg.MailerMode),
		slog.Int("trusted_proxies", len(cfg.TrustedProxies)),
		slog.Int64("max_user_storage_bytes", cfg.MaxUserStorageBytes),
		slog.Int64("max_payload_bytes", cfg.MaxPayloadBytes),
	)

	errCh := make(chan error, 1)
	go func() {
		if serveErr := httpServer.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received; draining connections")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		return <-errCh
	case err := <-errCh:
		return err
	}
}

func runJanitor(ctx context.Context, st store.Store, interval time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	runPass := func() {
		passCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		stats, err := st.PurgeExpired(passCtx, time.Now().UTC())
		if err != nil {
			if logger != nil && ctx.Err() == nil {
				logger.Warn("gc_janitor_failed", slog.String("error", err.Error()))
			}
			return
		}
		totalPurged := stats.OTPChallengesDeleted + stats.SessionsDeleted + stats.RefreshTokensDeleted + stats.IdempotencyKeysDeleted + stats.GraceTokensScrubbed + stats.AuditLogsDeleted + stats.AdminRevokedDeleted
		if totalPurged > 0 {
			_ = st.RecordAuditLog(passCtx, domain.AuditLogEntry{
				Actor:  "system",
				Action: "system_gc_run",
				Target: "sqlite",
				Status: "ok",
				Detail: fmt.Sprintf("janitor reclaimed %d expired rows", totalPurged),
			})
			if logger != nil {
				logger.Info("gc_janitor_purged",
					slog.Int64("otp_challenges", stats.OTPChallengesDeleted),
					slog.Int64("sessions", stats.SessionsDeleted),
					slog.Int64("refresh_tokens", stats.RefreshTokensDeleted),
					slog.Int64("idempotency_keys", stats.IdempotencyKeysDeleted),
					slog.Int64("grace_scrubbed", stats.GraceTokensScrubbed),
					slog.Int64("audit_logs", stats.AuditLogsDeleted),
					slog.Int64("admin_revoked", stats.AdminRevokedDeleted),
				)
			}
		}
	}

	runPass()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runPass()
		}
	}
}
