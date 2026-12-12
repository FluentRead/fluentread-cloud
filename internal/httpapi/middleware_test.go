package httpapi

import (
	"bytes"
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"fluentread-cloud/internal/config"
)

func TestClientIPTrustedProxiesAndIPv6Bucketing(t *testing.T) {
	makeReq := func(remoteAddr string, xff ...string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/v1/auth/otp/request", nil)
		r.RemoteAddr = remoteAddr
		for _, v := range xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		return r
	}

	t.Run("default empty TRUSTED_PROXIES never trusts X-Forwarded-For", func(t *testing.T) {
		s := &Server{}
		r := makeReq("198.51.100.10:54321", "203.0.113.5")
		if got := s.clientIP(r); got != "198.51.100.10" {
			t.Fatalf("expected RemoteAddr 198.51.100.10, got %q", got)
		}
	})

	t.Run("untrusted RemoteAddr ignores X-Forwarded-For even when TRUSTED_PROXIES set", func(t *testing.T) {
		cfg := config.DefaultForEnv(config.EnvTest)
		cfg.TrustedProxies = []string{"10.0.0.0/8", "127.0.0.1/32"}
		trusted, _ := cfg.ParsedTrustedProxies()
		s := &Server{trustedProxies: trusted}

		r := makeReq("198.51.100.22:44444", "203.0.113.9")
		if got := s.clientIP(r); got != "198.51.100.22" {
			t.Fatalf("expected untrusted peer IP 198.51.100.22, got %q", got)
		}
	})

	t.Run("trusted RemoteAddr extracts rightmost untrusted IP ignoring spoofed left entries", func(t *testing.T) {
		cfg := config.DefaultForEnv(config.EnvTest)
		cfg.TrustedProxies = []string{"10.0.0.0/8", "127.0.0.1/32"}
		trusted, _ := cfg.ParsedTrustedProxies()
		s := &Server{trustedProxies: trusted}

		// Attacker sent "1.1.1.1", edge proxy appended real client "203.0.113.99", internal LB appended "10.0.0.5".
		r := makeReq("127.0.0.1:50000", "1.1.1.1, 203.0.113.99, 10.0.0.5")
		if got := s.clientIP(r); got != "203.0.113.99" {
			t.Fatalf("expected rightmost untrusted IP 203.0.113.99, got %q", got)
		}
	})

	t.Run("IPv6 addresses bucketed by /64 prefix", func(t *testing.T) {
		cfg := config.DefaultForEnv(config.EnvTest)
		cfg.TrustedProxies = []string{"::1/128"}
		trusted, _ := cfg.ParsedTrustedProxies()
		s := &Server{trustedProxies: trusted}

		r1 := makeReq("[::1]:51000", "2001:db8:abcd:1234::1")
		r2 := makeReq("[::1]:51001", "2001:db8:abcd:1234:ffff:eeee:dddd:cccc")
		k1 := s.clientIP(r1)
		k2 := s.clientIP(r2)
		if k1 != "2001:db8:abcd:1234::/64" || k1 != k2 {
			t.Fatalf("expected both IPv6 hosts to share /64 bucket, got k1=%q k2=%q", k1, k2)
		}
	})
}

func TestMatchCORSOriginRejectsPrefixBypass(t *testing.T) {
	allowedProd := []string{
		"https://app.fluentread.app",
		"chrome-extension://abcdefghijklmnopabcdefghijklmnop",
	}

	// Exact matches allowed in prod.
	if !matchCORSOrigin("https://app.fluentread.app", allowedProd, config.EnvProd) {
		t.Fatal("exact https origin should match in prod")
	}
	if !matchCORSOrigin("chrome-extension://abcdefghijklmnopabcdefghijklmnop", allowedProd, config.EnvProd) {
		t.Fatal("pinned extension ID should match in prod")
	}

	// Prefix bypass / evil subdomains / wildcard must be rejected!
	evil := []string{
		"https://app.fluentread.app.evil.com",
		"https://app.fluentread.app:8443",
		"http://app.fluentread.app",
		"https://app.fluentread.app/path",
		"chrome-extension://otherextensionid",
		"https://evil.example",
	}
	for _, o := range evil {
		if matchCORSOrigin(o, allowedProd, config.EnvProd) {
			t.Fatalf("origin %q must NOT match in prod", o)
		}
	}

	// Even if someone passes naive wildcard patterns, prefix bypass must NEVER succeed!
	naiveWildcards := []string{"https://app.fluentread.app*", "*", "chrome-extension://*"}
	if matchCORSOrigin("https://app.fluentread.app.evil.com", naiveWildcards, config.EnvDev) {
		t.Fatal("naive prefix wildcard bypass must be rejected even in dev")
	}
	if matchCORSOrigin("https://evil.example", naiveWildcards, config.EnvDev) {
		t.Fatal("bare '*' must not reflect arbitrary origins")
	}
	if matchCORSOrigin("chrome-extension://anyid", naiveWildcards, config.EnvProd) {
		t.Fatal("chrome-extension://* must NOT match in prod")
	}
	if !matchCORSOrigin("chrome-extension://anyid", naiveWildcards, config.EnvDev) {
		t.Fatal("chrome-extension://* should match in dev")
	}
}

func TestParseIPRejectsZonedIPv6AndAdminCORSBlocked(t *testing.T) {
	if _, ok := parseIPFromRemoteAddr("fe80::1%eth0"); ok {
		t.Fatal("expected zoned IPv6 address to be rejected")
	}
	if _, ok := parseIPFromRemoteAddr("[fe80::1%eth0]:8080"); ok {
		t.Fatal("expected zoned IPv6 host:port to be rejected")
	}

	s := &Server{
		cfg: config.DefaultForEnv(config.EnvDev),
	}
	handler := s.corsMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Cross-origin preflight to /api/admin/* must be rejected with 403 and no ACAO.
	req := httptest.NewRequest(http.MethodOptions, "http://cloud.local/api/admin/overview", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-origin OPTIONS /api/admin/overview, got %d", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("admin endpoint must never emit Access-Control-Allow-Origin")
	}
}

func TestGzipMiddlewareAndRecoveryRequestID(t *testing.T) {
	var logBuf bytes.Buffer
	s := &Server{
		cfg:    config.DefaultForEnv(config.EnvTest),
		logger: slog.New(slog.NewJSONHandler(&logBuf, nil)),
	}

	// 1. Gzip compresses JSON when Accept-Encoding: gzip is set.
	gzHandler := s.gzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"message": strings.Repeat("hello-fluentread ", 20)})
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/public/info", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	rec := httptest.NewRecorder()
	gzHandler.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected Content-Encoding: gzip, got %q", rec.Header().Get("Content-Encoding"))
	}
	gr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("open gzip reader: %v", err)
	}
	plain, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil || !strings.Contains(string(plain), "hello-fluentread") {
		t.Fatalf("unexpected gunzipped body: %q err=%v", string(plain), err)
	}

	// 2. Recovery inside RequestID logs real request_id on panic.
	panicHandler := s.requestIDMiddleware(s.accessLogMiddleware(s.recoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom-test-panic")
	}))))
	req2 := httptest.NewRequest(http.MethodGet, "/panic-test", nil)
	req2.Header.Set("X-Request-Id", "req-panic-12345")
	rec2 := httptest.NewRecorder()
	panicHandler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on panic, got %d", rec2.Code)
	}
	if !strings.Contains(logBuf.String(), `"request_id":"req-panic-12345"`) {
		t.Fatalf("expected real request_id in panic log, got: %s", logBuf.String())
	}
}
