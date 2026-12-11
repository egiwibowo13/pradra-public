package mailer

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestBuildMessageHeadersAndCRLF(t *testing.T) {
	msg := string(buildMessage("noreply@pradra.com", "user@example.com", "Verify your email", "Hello\nWorld"))

	for _, want := range []string{
		"From: noreply@pradra.com\r\n",
		"To: user@example.com\r\n",
		"Subject: Verify your email\r\n",
		"MIME-Version: 1.0\r\n",
		"Content-Type: text/plain; charset=\"utf-8\"\r\n",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing header %q\n---\n%s", want, msg)
		}
	}
	// Headers end with a blank line, then the body with CRLF endings.
	if !strings.Contains(msg, "\r\n\r\nHello\r\nWorld") {
		t.Errorf("body not CRLF-normalized after header separator:\n%s", msg)
	}
	if strings.Contains(strings.ReplaceAll(msg, "\r\n", ""), "\n") {
		t.Error("message contains a bare LF (must be CRLF only)")
	}
}

func TestMessageIDUsesFromDomain(t *testing.T) {
	id := messageID("noreply@pradra.com")
	if !strings.HasSuffix(id, "@pradra.com>") || !strings.HasPrefix(id, "<") {
		t.Errorf("message-id = %q, want <hex@pradra.com>", id)
	}
	if got := messageID("no-domain"); !strings.HasSuffix(got, "@localhost>") {
		t.Errorf("message-id without domain = %q, want @localhost", got)
	}
}

// TestSMTPSenderDeliversViaFakeServer drives the real net/smtp wire path
// (EHLO → MAIL FROM → RCPT TO → DATA) against a minimal in-process SMTP server,
// with auth disabled (empty creds) so no TLS is required for the test.
func TestSMTPSenderDeliversViaFakeServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	var (
		mu       sync.Mutex
		gotFrom  string
		gotRcpt  string
		gotData  string
		serverWG sync.WaitGroup
	)
	serverWG.Add(1)
	go func() {
		defer serverWG.Done()
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		w := bufio.NewWriter(conn)
		writeLine := func(s string) { _, _ = w.WriteString(s + "\r\n"); _ = w.Flush() }

		writeLine("220 fake ESMTP")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				writeLine("250-fake")
				writeLine("250 OK")
			case strings.HasPrefix(cmd, "MAIL FROM"):
				mu.Lock()
				gotFrom = strings.TrimSpace(line[len("MAIL FROM:"):])
				mu.Unlock()
				writeLine("250 OK")
			case strings.HasPrefix(cmd, "RCPT TO"):
				mu.Lock()
				gotRcpt = strings.TrimSpace(line[len("RCPT TO:"):])
				mu.Unlock()
				writeLine("250 OK")
			case cmd == "DATA":
				writeLine("354 End data with <CR><LF>.<CR><LF>")
				var sb strings.Builder
				for {
					dl, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if dl == ".\r\n" {
						break
					}
					sb.WriteString(dl)
				}
				mu.Lock()
				gotData = sb.String()
				mu.Unlock()
				writeLine("250 OK queued")
			case cmd == "QUIT":
				writeLine("221 Bye")
				return
			default:
				writeLine("250 OK")
			}
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}

	s := NewSMTPSender(host, port, "", "", "noreply@pradra.com", false, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.Send(context.Background(), "user@example.com", "Verify your email", "click here"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	serverWG.Wait()

	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(gotFrom, "noreply@pradra.com") {
		t.Errorf("MAIL FROM = %q, want noreply@pradra.com", gotFrom)
	}
	if !strings.Contains(gotRcpt, "user@example.com") {
		t.Errorf("RCPT TO = %q, want user@example.com", gotRcpt)
	}
	if !strings.Contains(gotData, "Subject: Verify your email") || !strings.Contains(gotData, "click here") {
		t.Errorf("DATA missing subject/body:\n%s", gotData)
	}
}
