// Package mailer defines the outbound-email boundary used by password reset
// (P-017) and any future email-driven flow. The default Sender logs instead
// of delivering — the same "notifier logs, real channel is post-MVP" posture
// as retraining (P-083, docs/17) — so this plan does not block on choosing an
// SMTP/SES/provider integration. Swap in a real Sender by implementing this
// interface; callers never need to change.
package mailer

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Sender delivers a single plain-text email. Implementations must be safe for
// concurrent use.
type Sender interface {
	Send(ctx context.Context, to, subject, body string) error
}

// LogSender logs the email instead of delivering it. This is the default in
// every environment until a real provider is wired in; it keeps password
// reset (and any future email flow) functional in dev/CI without credentials.
type LogSender struct {
	log *slog.Logger
}

// NewLogSender builds a LogSender writing through log.
func NewLogSender(log *slog.Logger) *LogSender {
	return &LogSender{log: log}
}

// Send logs the email at info level and always succeeds.
func (s *LogSender) Send(_ context.Context, to, subject, body string) error {
	s.log.Info("mailer: email not delivered (log-only sender)", "to", to, "subject", subject, "body", body)
	return nil
}

// SMTPSender delivers plain-text mail through an SMTP relay. It supports both
// connection modes, chosen by port: 465 = implicit TLS (the connection is TLS
// from the first byte); anything else (587 submission, 25, or a provider's
// custom port like 2525) = plaintext dial then STARTTLS upgrade. Each Send opens
// a fresh connection, so the type is safe for concurrent use.
type SMTPSender struct {
	host          string // TLS ServerName and PLAIN auth host
	port          int
	addr          string // host:port
	auth          smtp.Auth
	from          string
	implicitTLS   bool
	allowInsecure bool // permit PLAIN auth on a connection with no TLS (provider choice)
	log           *slog.Logger
}

// NewSMTPSender builds an SMTPSender. When username or password is set, PLAIN
// auth is used — credentials are only ever sent over TLS (implicit on 465, or
// after STARTTLS otherwise). from is the envelope + header From.
//
// allowInsecure permits PLAIN auth over a plaintext connection when the relay
// offers no TLS at all (e.g. RuangMail's transactional port 2525). This sends
// the credentials un-encrypted, so it is off unless explicitly enabled.
func NewSMTPSender(host string, port int, username, password, from string, allowInsecure bool, log *slog.Logger) *SMTPSender {
	var auth smtp.Auth
	if username != "" || password != "" {
		if allowInsecure {
			auth = insecurePlainAuth{username: username, password: password}
		} else {
			auth = smtp.PlainAuth("", username, password, host)
		}
	}
	return &SMTPSender{
		host:          host,
		port:          port,
		addr:          net.JoinHostPort(host, strconv.Itoa(port)),
		auth:          auth,
		from:          from,
		implicitTLS:   port == 465,
		allowInsecure: allowInsecure,
		log:           log,
	}
}

// insecurePlainAuth is the SASL PLAIN mechanism WITHOUT net/smtp's TLS guard, so
// it can authenticate to a relay that offers no TLS (some cheap transactional
// providers, e.g. RuangMail:2525). Only wired in when the operator sets
// AIFORGE_SMTP_ALLOW_INSECURE — the credentials cross the wire base64-encoded
// but un-encrypted.
type insecurePlainAuth struct {
	username string
	password string
}

func (a insecurePlainAuth) Start(_ *smtp.ServerInfo) (string, []byte, error) {
	return "PLAIN", []byte("\x00" + a.username + "\x00" + a.password), nil
}

func (a insecurePlainAuth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return nil, fmt.Errorf("unexpected server challenge in PLAIN auth")
	}
	return nil, nil
}

// Send delivers one message over a freshly dialed connection, upgrading to TLS
// (implicit on 465, STARTTLS otherwise) before authenticating. A failure is
// returned so callers can log it (all current callers treat mail as best-effort
// and never fail the request on a delivery error).
func (s *SMTPSender) Send(_ context.Context, to, subject, body string) error {
	c, err := s.dial()
	if err != nil {
		return fmt.Errorf("smtp connect %s: %w", s.addr, err)
	}
	defer c.Close()

	if err := c.Hello(clientHostname(s.from)); err != nil {
		return fmt.Errorf("smtp EHLO %s: %w", s.addr, err)
	}
	if !s.implicitTLS {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: s.host}); err != nil {
				return fmt.Errorf("smtp STARTTLS %s: %w", s.addr, err)
			}
		} else if s.auth != nil && !s.allowInsecure {
			// No TLS available but we hold credentials — refuse rather than send
			// the password in cleartext (override with AIFORGE_SMTP_ALLOW_INSECURE).
			return fmt.Errorf("smtp %s: server does not offer STARTTLS; refusing to send credentials unencrypted (set AIFORGE_SMTP_ALLOW_INSECURE=true to permit, or use port 465 for implicit TLS)", s.addr)
		}
	}
	if s.auth != nil {
		if err := c.Auth(s.auth); err != nil {
			return fmt.Errorf("smtp AUTH %s: %w", s.addr, err)
		}
	}
	if err := c.Mail(s.from); err != nil {
		return fmt.Errorf("smtp MAIL FROM: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("smtp RCPT TO %s: %w", to, err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA: %w", err)
	}
	if _, err := w.Write(buildMessage(s.from, to, subject, body)); err != nil {
		return fmt.Errorf("smtp write body: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp close body: %w", err)
	}
	return c.Quit()
}

// dial opens the transport: a TLS socket on 465, a plaintext socket otherwise
// (upgraded via STARTTLS in Send). A 30s timeout bounds a hung relay.
func (s *SMTPSender) dial() (*smtp.Client, error) {
	d := net.Dialer{Timeout: 30 * time.Second}
	if s.implicitTLS {
		conn, err := tls.DialWithDialer(&d, "tcp", s.addr, &tls.Config{ServerName: s.host})
		if err != nil {
			return nil, err
		}
		return smtp.NewClient(conn, s.host)
	}
	conn, err := d.Dial("tcp", s.addr)
	if err != nil {
		return nil, err
	}
	return smtp.NewClient(conn, s.host)
}

// clientHostname derives the EHLO name from the From domain (some relays reject
// a bare "localhost"). Falls back to "localhost" when the address has no domain.
func clientHostname(from string) string {
	if at := strings.LastIndex(from, "@"); at >= 0 && at+1 < len(from) {
		if d := strings.Trim(from[at+1:], "<> "); d != "" {
			return d
		}
	}
	return "localhost"
}

// buildMessage assembles a minimal RFC 5322 plain-text message with CRLF line
// endings. Date and Message-ID are included for deliverability (spam filters
// penalize their absence). Subjects/bodies here are ASCII, so no MIME
// word-encoding of the header is needed.
func buildMessage(from, to, subject, body string) []byte {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\n", "\r\n")

	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", from)
	fmt.Fprintf(&b, "To: %s\r\n", to)
	fmt.Fprintf(&b, "Subject: %s\r\n", subject)
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Message-ID: %s\r\n", messageID(from))
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=\"utf-8\"\r\n")
	b.WriteString("\r\n")
	b.WriteString(body)
	return []byte(b.String())
}

// messageID builds a random, domain-scoped Message-ID from the From address's
// domain (falling back to "localhost" if it has none).
func messageID(from string) string {
	domain := "localhost"
	if at := strings.LastIndex(from, "@"); at >= 0 && at+1 < len(from) {
		domain = strings.Trim(from[at+1:], "<> ")
	}
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return fmt.Sprintf("<%s@%s>", hex.EncodeToString(buf), domain)
}
