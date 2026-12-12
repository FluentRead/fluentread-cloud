package mailer

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"fluentread-cloud/internal/domain"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestResendMailerNeutralSubjectAndSecurityAlert(t *testing.T) {
	var captured []map[string]any
	m := NewResendMailer("re_test_key", "FluentRead Cloud <noreply@fluentread.app>")
	m.HTTPClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") != "Bearer re_test_key" {
				t.Errorf("unexpected auth header: %q", r.Header.Get("Authorization"))
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode resend payload: %v", err)
			}
			captured = append(captured, body)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"id":"msg_1"}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	if err := m.SendOTP(context.Background(), "user@example.com", domain.OTPPurposeLogin, "482910", 10*time.Minute); err != nil {
		t.Fatalf("SendOTP failed: %v", err)
	}
	if err := m.SendSecurityAlert(context.Background(), "user@example.com", "vault_reset", "Your vault was reset."); err != nil {
		t.Fatalf("SendSecurityAlert failed: %v", err)
	}

	if len(captured) != 2 {
		t.Fatalf("expected 2 requests, got %d", len(captured))
	}

	subject, _ := captured[0]["subject"].(string)
	text, _ := captured[0]["text"].(string)
	if strings.Contains(subject, "482910") {
		t.Fatalf("OTP code must NOT appear in email Subject, got %q", subject)
	}
	if !strings.Contains(text, "482910") {
		t.Fatalf("OTP code must appear in email body, got %q", text)
	}

	alertSubj, _ := captured[1]["subject"].(string)
	if !strings.Contains(strings.ToLower(alertSubj), "vault reset") {
		t.Fatalf("unexpected alert subject: %q", alertSubj)
	}
}

func generateSelfSignedCert(t *testing.T) tls.Certificate {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "smtp.example.test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"smtp.example.test"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}
}

type pipeSMTPMock struct {
	mu          sync.Mutex
	receivedMsg string
	sawAuth     bool
	sawTLS      bool
	wg          sync.WaitGroup
}

func (s *pipeSMTPMock) dialFn(cert tls.Certificate, implicitTLS bool, offerSTARTTLS bool) func(context.Context, string, string) (net.Conn, error) {
	tlsCfg := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	return func(_ context.Context, _, _ string) (net.Conn, error) {
		clientConn, serverConn := net.Pipe()
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.handleConn(serverConn, tlsCfg, implicitTLS, offerSTARTTLS)
		}()
		return clientConn, nil
	}
}

func (s *pipeSMTPMock) handleConn(conn net.Conn, tlsCfg *tls.Config, implicitTLS bool, offerSTARTTLS bool) {
	defer conn.Close()

	if implicitTLS {
		tlsConn := tls.Server(conn, tlsCfg)
		if err := tlsConn.Handshake(); err != nil {
			return
		}
		conn = tlsConn
		s.mu.Lock()
		s.sawTLS = true
		s.mu.Unlock()
	}

	r := bufio.NewReader(conn)
	writeLine := func(line string) {
		_, _ = conn.Write([]byte(line + "\r\n"))
	}

	writeLine("220 smtp.example.test ESMTP mock")

	inTLS := implicitTLS
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(line)

		switch {
		case strings.HasPrefix(upper, "EHLO "):
			writeLine("250-smtp.example.test")
			if !inTLS && offerSTARTTLS {
				writeLine("250-STARTTLS")
			}
			writeLine("250 AUTH PLAIN")
		case upper == "STARTTLS":
			writeLine("220 Ready to start TLS")
			tlsConn := tls.Server(conn, tlsCfg)
			if err := tlsConn.Handshake(); err != nil {
				return
			}
			conn = tlsConn
			r = bufio.NewReader(conn)
			inTLS = true
			s.mu.Lock()
			s.sawTLS = true
			s.mu.Unlock()
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			s.mu.Lock()
			s.sawAuth = true
			s.mu.Unlock()
			writeLine("235 Authentication succeeded")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			writeLine("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			writeLine("250 OK")
		case upper == "DATA":
			writeLine("354 End data with <CR><LF>.<CR><LF>")
			var msg strings.Builder
			for {
				dl, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if dl == ".\r\n" || dl == ".\n" {
					break
				}
				msg.WriteString(dl)
			}
			s.mu.Lock()
			s.receivedMsg = msg.String()
			s.mu.Unlock()
			writeLine("250 Queued")
		case upper == "QUIT":
			writeLine("221 Bye")
			// Wait for client TLS closeNotify / EOF before closing the synchronous net.Pipe.
			_, _ = io.Copy(io.Discard, r)
			return
		default:
			writeLine("250 OK")
		}
	}
}

func TestSMTPMailerSTARTTLSAndImplicitTLS(t *testing.T) {
	cert := generateSelfSignedCert(t)
	clientTLS := &tls.Config{InsecureSkipVerify: true, ServerName: "smtp.example.test"}

	t.Run("STARTTLS delivery with auth and neutral subject", func(t *testing.T) {
		mock := &pipeSMTPMock{}
		m := &SMTPMailer{
			Host:        "smtp.example.test",
			Port:        587,
			User:        "smtp-user",
			Pass:        "smtp-pass",
			From:        "FluentRead Cloud <noreply@example.com>",
			TLSConfig:   clientTLS,
			DialContext: mock.dialFn(cert, false, true),
		}
		if err := m.SendOTP(context.Background(), "alice@example.com", domain.OTPPurposeVaultReset, "654321", 10*time.Minute); err != nil {
			t.Fatalf("STARTTLS SendOTP failed: %v", err)
		}
		mock.wg.Wait()
		mock.mu.Lock()
		defer mock.mu.Unlock()
		if !mock.sawTLS || !mock.sawAuth {
			t.Fatalf("expected STARTTLS + AUTH, got tls=%v auth=%v", mock.sawTLS, mock.sawAuth)
		}
		if !strings.Contains(mock.receivedMsg, "Subject: Confirm FluentRead vault reset\r\n") {
			t.Fatalf("unexpected subject in message:\n%s", mock.receivedMsg)
		}
		if strings.Contains(strings.Split(mock.receivedMsg, "\r\n\r\n")[0], "654321") {
			t.Fatalf("OTP code must NOT appear in SMTP headers:\n%s", mock.receivedMsg)
		}
		if !strings.Contains(mock.receivedMsg, "654321") {
			t.Fatalf("expected OTP code in body:\n%s", mock.receivedMsg)
		}
	})

	t.Run("Implicit TLS (port 465) delivery and security alert", func(t *testing.T) {
		mock := &pipeSMTPMock{}
		m := &SMTPMailer{
			Host:        "smtp.example.test",
			Port:        465,
			User:        "smtp-user",
			Pass:        "smtp-pass",
			From:        "noreply@example.com",
			TLSConfig:   clientTLS,
			DialContext: mock.dialFn(cert, true, false),
		}
		if err := m.SendSecurityAlert(context.Background(), "alice@example.com", "vault_reset", "Vault reset complete."); err != nil {
			t.Fatalf("Implicit TLS SendSecurityAlert failed: %v", err)
		}
		mock.wg.Wait()
		mock.mu.Lock()
		defer mock.mu.Unlock()
		if !mock.sawTLS || !mock.sawAuth || !strings.Contains(mock.receivedMsg, "Vault reset complete.") {
			t.Fatalf("expected implicit TLS alert delivery, got tls=%v auth=%v msg=%q", mock.sawTLS, mock.sawAuth, mock.receivedMsg)
		}
	})

	t.Run("Refuses plaintext SMTP when STARTTLS unavailable", func(t *testing.T) {
		mock := &pipeSMTPMock{}
		m := &SMTPMailer{
			Host:        "smtp.example.test",
			Port:        587,
			From:        "noreply@example.com",
			DialContext: mock.dialFn(cert, false, false),
		}
		err := m.SendOTP(context.Background(), "alice@example.com", domain.OTPPurposeLogin, "111222", 10*time.Minute)
		mock.wg.Wait()
		if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
			t.Fatalf("expected STARTTLS refusal error, got %v", err)
		}
	})

	t.Run("Rejects invalid config and CRLF injection", func(t *testing.T) {
		m := &SMTPMailer{}
		if err := m.SendOTP(context.Background(), "a@example.com", domain.OTPPurposeLogin, "123456", time.Minute); err == nil {
			t.Fatal("expected error for unconfigured SMTPMailer")
		}
		m2 := &SMTPMailer{Host: "smtp.example.test", Port: 587, From: "noreply@example.com\r\nBcc: evil@example.com"}
		if err := m2.SendOTP(context.Background(), "a@example.com", domain.OTPPurposeLogin, "123456", time.Minute); err == nil {
			t.Fatal("expected CRLF rejection")
		}
	})
}

func TestSanitizeMailerErrorStripsPIIAndHosts(t *testing.T) {
	cases := []struct {
		raw      string
		want     string
		mustHide string
	}{
		{"smtp dial 10.20.30.40:587: dial tcp 10.20.30.40:587: connection refused", "smtp connection failed", "10.20.30.40"},
		{"smtp RCPT TO: 550 5.1.1 <secret-user@private.org>: Recipient address rejected", "smtp recipient rejected", "secret-user@private.org"},
		{"smtp auth: 535 Authentication credentials invalid for relay.internal", "smtp authentication failed", "relay.internal"},
		{"resend API returned HTTP 429", "resend API returned HTTP 429", ""},
	}
	for _, tc := range cases {
		got := SanitizeError(ioError(tc.raw))
		if got != tc.want {
			t.Fatalf("SanitizeError(%q) = %q, want %q", tc.raw, got, tc.want)
		}
		if tc.mustHide != "" && strings.Contains(got, tc.mustHide) {
			t.Fatalf("SanitizeError(%q) leaked %q in %q", tc.raw, tc.mustHide, got)
		}
	}
}

type ioError string

func (e ioError) Error() string { return string(e) }
