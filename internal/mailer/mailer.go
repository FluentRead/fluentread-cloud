package mailer

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"sync"
	"time"

	"fluentread-cloud/internal/domain"
)

// Mailer delivers one-time verification codes and security alert notifications.
type Mailer interface {
	SendOTP(ctx context.Context, email, purpose, code string, ttl time.Duration) error
	SendSecurityAlert(ctx context.Context, email, event, message string) error
}

func otpSubjectForPurpose(purpose string) string {
	switch purpose {
	case domain.OTPPurposeVaultReset:
		return "Confirm FluentRead vault reset"
	case domain.OTPPurposeAccountDelete:
		return "Confirm FluentRead account deletion"
	default:
		return "Your FluentRead verification code"
	}
}

func otpBodyForPurpose(purpose, code string, ttl time.Duration) string {
	mins := int(ttl.Minutes())
	if mins < 1 {
		mins = 1
	}
	switch purpose {
	case domain.OTPPurposeVaultReset:
		return fmt.Sprintf(
			"Your FluentRead Cloud vault reset verification code is %s. It expires in %d minutes.\n\n"+
				"Warning: Resetting your vault permanently deletes all encrypted cloud backups and revokes other devices.\n"+
				"If you did not request this, ignore this email and sign out of all sessions.",
			code, mins,
		)
	case domain.OTPPurposeAccountDelete:
		return fmt.Sprintf(
			"Your FluentRead Cloud account deletion verification code is %s. It expires in %d minutes.\n\n"+
				"Warning: Deleting your account permanently erases your email, sessions, and all encrypted cloud data.\n"+
				"If you did not request this, ignore this email.",
			code, mins,
		)
	default:
		return fmt.Sprintf(
			"Your FluentRead Cloud verification code is %s. It expires in %d minutes.\n\n"+
				"If you did not request this code, you can safely ignore this email.",
			code, mins,
		)
	}
}

func securityAlertSubject(event string) string {
	switch event {
	case "vault_reset":
		return "FluentRead Cloud security alert: Vault reset"
	case "mailer_test":
		return "FluentRead Cloud — Test email delivery"
	default:
		return "FluentRead Cloud security alert"
	}
}

// ConsoleMailer prints OTP codes and security alerts to stdout/slog for local development only.
type ConsoleMailer struct {
	Logger *slog.Logger
	Out    io.Writer
}

func (m *ConsoleMailer) SendOTP(_ context.Context, email, purpose, code string, ttl time.Duration) error {
	if purpose == "" {
		purpose = domain.OTPPurposeLogin
	}
	if m.Out != nil {
		_, _ = fmt.Fprintf(m.Out, "\n[DEV OTP] email=%s purpose=%s code=%s ttl=%s\n\n", email, purpose, code, ttl)
	}
	if m.Logger != nil {
		m.Logger.Info("dev otp issued",
			slog.String("email", email),
			slog.String("purpose", purpose),
			slog.String("otp_code", code),
			slog.Int("ttl_sec", int(ttl.Seconds())),
		)
	}
	return nil
}

func (m *ConsoleMailer) SendSecurityAlert(_ context.Context, email, event, message string) error {
	if m.Out != nil {
		_, _ = fmt.Fprintf(m.Out, "\n[DEV SECURITY ALERT] email=%s event=%s message=%s\n\n", email, event, message)
	}
	if m.Logger != nil {
		m.Logger.Info("dev security alert",
			slog.String("email", email),
			slog.String("event", event),
		)
	}
	return nil
}

// SentOTP records a captured OTP delivery in test mode.
type SentOTP struct {
	Email   string
	Purpose string
	Code    string
	TTL     time.Duration
	SentAt  time.Time
}

// SentAlert records a captured security alert in test mode.
type SentAlert struct {
	Email   string
	Event   string
	Message string
	SentAt  time.Time
}

// StubMailer captures OTP codes and security alerts in memory for automated tests.
type StubMailer struct {
	mu       sync.Mutex
	messages []SentOTP
	alerts   []SentAlert
	FailNext error // optional error injection for testing mailer failure handling
}

func NewStubMailer() *StubMailer {
	return &StubMailer{}
}

func (m *StubMailer) SendOTP(_ context.Context, email, purpose, code string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailNext != nil {
		err := m.FailNext
		m.FailNext = nil
		return err
	}
	if purpose == "" {
		purpose = domain.OTPPurposeLogin
	}
	m.messages = append(m.messages, SentOTP{
		Email:   email,
		Purpose: purpose,
		Code:    code,
		TTL:     ttl,
		SentAt:  time.Now().UTC(),
	})
	return nil
}

func (m *StubMailer) SendSecurityAlert(_ context.Context, email, event, message string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailNext != nil {
		err := m.FailNext
		m.FailNext = nil
		return err
	}
	m.alerts = append(m.alerts, SentAlert{
		Email:   email,
		Event:   event,
		Message: message,
		SentAt:  time.Now().UTC(),
	})
	return nil
}

func (m *StubMailer) LastFor(email string) (SentOTP, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.messages) - 1; i >= 0; i-- {
		if m.messages[i].Email == email {
			return m.messages[i], true
		}
	}
	return SentOTP{}, false
}

func (m *StubMailer) LastForPurpose(email, purpose string) (SentOTP, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.messages) - 1; i >= 0; i-- {
		if m.messages[i].Email == email && m.messages[i].Purpose == purpose {
			return m.messages[i], true
		}
	}
	return SentOTP{}, false
}

func (m *StubMailer) Messages() []SentOTP {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]SentOTP, len(m.messages))
	copy(out, m.messages)
	return out
}

func (m *StubMailer) Alerts() []SentAlert {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]SentAlert, len(m.alerts))
	copy(out, m.alerts)
	return out
}

func (m *StubMailer) LastAlertFor(email string) (SentAlert, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.alerts) - 1; i >= 0; i-- {
		if m.alerts[i].Email == email {
			return m.alerts[i], true
		}
	}
	return SentAlert{}, false
}

// ResendMailer delivers OTP and security alert emails via the Resend HTTP API.
type ResendMailer struct {
	APIKey     string
	From       string
	Endpoint   string
	HTTPClient *http.Client
}

func NewResendMailer(apiKey, from string) *ResendMailer {
	return &ResendMailer{
		APIKey:   apiKey,
		From:     from,
		Endpoint: "https://api.resend.com/emails",
		HTTPClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func (m *ResendMailer) SendOTP(ctx context.Context, email, purpose, code string, ttl time.Duration) error {
	return m.sendEmail(ctx, email, otpSubjectForPurpose(purpose), otpBodyForPurpose(purpose, code, ttl))
}

func (m *ResendMailer) SendSecurityAlert(ctx context.Context, email, event, message string) error {
	return m.sendEmail(ctx, email, securityAlertSubject(event), message)
}

func (m *ResendMailer) sendEmail(ctx context.Context, email, subject, text string) error {
	if m.APIKey == "" {
		return errors.New("resend mailer requires API key")
	}
	endpoint := m.Endpoint
	if endpoint == "" {
		endpoint = "https://api.resend.com/emails"
	}
	client := m.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	payload := map[string]any{
		"from":    m.From,
		"to":      []string{email},
		"subject": subject,
		"text":    text,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal resend payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build resend request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+m.APIKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("send resend request: %w", err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("resend API returned HTTP %d", resp.StatusCode)
	}
	return nil
}

// SMTPMailer delivers OTP and security alert emails via standard SMTP with
// STARTTLS (port 587/25) or implicit TLS (port 465).
type SMTPMailer struct {
	Host                   string
	Port                   int
	User                   string
	Pass                   string
	From                   string
	UseImplicitTLS         bool        // automatically enabled when Port == 465
	TLSConfig              *tls.Config // optional override (tests); defaults to MinVersion TLS 1.2 + ServerName=Host
	DialTimeout            time.Duration
	DialContext            func(ctx context.Context, network, addr string) (net.Conn, error) // optional override for tests
	AllowInsecurePlaintext bool // defaults to false; refuses cleartext SMTP unless explicitly allowed
}

func (m *SMTPMailer) SendOTP(ctx context.Context, email, purpose, code string, ttl time.Duration) error {
	return m.sendMail(ctx, email, otpSubjectForPurpose(purpose), otpBodyForPurpose(purpose, code, ttl))
}

func (m *SMTPMailer) SendSecurityAlert(ctx context.Context, email, event, message string) error {
	return m.sendMail(ctx, email, securityAlertSubject(event), message)
}

func (m *SMTPMailer) sendMail(ctx context.Context, toEmail, subject, body string) error {
	if strings.TrimSpace(m.Host) == "" || m.Port <= 0 || m.Port > 65535 {
		return errors.New("smtp mailer not configured")
	}
	fromHeader := strings.TrimSpace(m.From)
	if fromHeader == "" {
		return errors.New("smtp mailer requires From address")
	}
	fromAddr, err := mail.ParseAddress(fromHeader)
	if err != nil || fromAddr.Address == "" {
		return fmt.Errorf("invalid smtp From address: %w", err)
	}
	toAddr, err := mail.ParseAddress(strings.TrimSpace(toEmail))
	if err != nil || toAddr.Address == "" {
		return fmt.Errorf("invalid recipient email: %w", err)
	}

	if hasCRLF(fromHeader) || hasCRLF(toAddr.Address) || hasCRLF(subject) {
		return errors.New("smtp header contains forbidden newline characters")
	}

	timeout := m.DialTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	tlsCfg := m.tlsConfig()
	addr := net.JoinHostPort(m.Host, strconv.Itoa(m.Port))
	dialFn := m.DialContext
	if dialFn == nil {
		dialer := &net.Dialer{Timeout: timeout}
		dialFn = dialer.DialContext
	}

	rawConn, err := dialFn(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("smtp dial %s: %w", addr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = rawConn.SetDeadline(deadline)
	} else {
		_ = rawConn.SetDeadline(time.Now().Add(timeout))
	}

	var conn net.Conn = rawConn
	implicitTLS := m.UseImplicitTLS || m.Port == 465
	if implicitTLS {
		tlsConn := tls.Client(rawConn, tlsCfg)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return fmt.Errorf("smtp implicit tls handshake %s: %w", addr, err)
		}
		conn = tlsConn
	}

	client, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp new client: %w", err)
	}
	defer func() {
		_ = client.Close()
	}()

	if !implicitTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("smtp starttls: %w", err)
			}
		} else if !m.AllowInsecurePlaintext {
			return errors.New("smtp server does not support STARTTLS and plaintext delivery is disabled")
		}
	}

	if m.User != "" {
		auth := smtp.PlainAuth("", m.User, m.Pass, m.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}

	if err := client.Mail(fromAddr.Address); err != nil {
		return fmt.Errorf("smtp MAIL FROM: %w", err)
	}
	if err := client.Rcpt(toAddr.Address); err != nil {
		return fmt.Errorf("smtp RCPT TO: %w", err)
	}

	wc, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA: %w", err)
	}

	msg := buildRFC5322Message(fromHeader, toAddr.Address, subject, body, time.Now().UTC())
	if _, err := wc.Write([]byte(msg)); err != nil {
		_ = wc.Close()
		return fmt.Errorf("smtp write body: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("smtp close data: %w", err)
	}
	// Mail has already been accepted by the MTA after wc.Close() succeeded;
	// treat QUIT errors (e.g. abrupt peer close) as non-fatal.
	_ = client.Quit()
	return nil
}

func (m *SMTPMailer) tlsConfig() *tls.Config {
	if m.TLSConfig != nil {
		cfg := m.TLSConfig.Clone()
		if cfg.ServerName == "" {
			cfg.ServerName = m.Host
		}
		if cfg.MinVersion == 0 {
			cfg.MinVersion = tls.VersionTLS12
		}
		return cfg
	}
	return &tls.Config{
		ServerName: m.Host,
		MinVersion: tls.VersionTLS12,
	}
}

func hasCRLF(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}

// SanitizeError classifies mailer errors into safe operator-visible summaries without
// ever echoing raw recipient email addresses, credentials, or internal SMTP host banners.
func SanitizeError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "mailer request timed out"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "mailer connection timed out"
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.HasPrefix(msg, "resend API returned HTTP "):
		return msg
	case strings.Contains(lower, "resend mailer requires api key"):
		return "resend mailer API key missing"
	case strings.Contains(lower, "send resend request"):
		return "resend HTTP request failed"
	case strings.Contains(lower, "smtp mailer not configured"):
		return "smtp mailer not configured"
	case strings.Contains(lower, "smtp dial"):
		return "smtp connection failed"
	case strings.Contains(lower, "smtp implicit tls"), strings.Contains(lower, "smtp starttls"):
		return "smtp TLS handshake failed"
	case strings.Contains(lower, "does not support starttls"):
		return "smtp server does not support STARTTLS"
	case strings.Contains(lower, "smtp auth"):
		return "smtp authentication failed"
	case strings.Contains(lower, "smtp mail from"):
		return "smtp sender rejected"
	case strings.Contains(lower, "smtp rcpt to"):
		return "smtp recipient rejected"
	case strings.Contains(lower, "smtp data"), strings.Contains(lower, "smtp write body"), strings.Contains(lower, "smtp close data"):
		return "smtp data transfer failed"
	case strings.Contains(lower, "invalid smtp from"), strings.Contains(lower, "invalid recipient"), strings.Contains(lower, "forbidden newline"):
		return "invalid email header"
	default:
		return "email delivery failed"
	}
}

func buildRFC5322Message(from, to, subject, body string, now time.Time) string {
	normalizedBody := strings.ReplaceAll(body, "\r\n", "\n")
	normalizedBody = strings.ReplaceAll(normalizedBody, "\r", "\n")
	normalizedBody = strings.ReplaceAll(normalizedBody, "\n", "\r\n")

	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Subject: " + subject + "\r\n")
	b.WriteString("Date: " + now.Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("\r\n")
	b.WriteString(normalizedBody)
	if !strings.HasSuffix(normalizedBody, "\r\n") {
		b.WriteString("\r\n")
	}
	return b.String()
}
