package httpapi

import (
	"net/http"
	"net/http/httptest"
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
