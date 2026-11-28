package mail

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBuildPasswordResetMIMERejectsHeaderInjectionAndEscapesHTML(t *testing.T) {
	if _, err := BuildPasswordResetMIME("noreply@otzi.local", "Ötzi", "user@test.com\r\nBcc: evil@attacker.com", "Ana", "https://app.otzi.test/#reset_token=abc"); err == nil {
		t.Fatal("expected CRLF in recipient header to be rejected")
	}

	raw, err := BuildPasswordResetMIME(
		"noreply@otzi.local",
		"Ötzi Tattoo",
		"user@test.com",
		`<script>alert(1)</script>`,
		`https://app.otzi.test/#reset_token=abc" onclick="evil()`,
	)
	if err != nil {
		t.Fatalf("BuildPasswordResetMIME failed: %v", err)
	}
	msg := string(raw)
	htmlIdx := strings.Index(msg, `Content-Type: text/html`)
	if htmlIdx < 0 {
		t.Fatalf("expected text/html part in multipart MIME, got: %s", msg)
	}
	htmlPart := msg[htmlIdx:]
	if strings.Contains(htmlPart, "<script>") {
		t.Fatalf("expected HTML script tag in userName to be escaped in HTML part, got: %s", htmlPart)
	}
	if !strings.Contains(htmlPart, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("expected escaped script entity in HTML part, got: %s", htmlPart)
	}
	if !strings.Contains(msg, "multipart/alternative") {
		t.Fatalf("expected multipart/alternative message, got: %s", msg)
	}
}

func TestSMTPSenderSendPasswordResetLocalhost(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen 127.0.0.1:0 failed: %v", err)
	}
	defer ln.Close()

	var (
		mu       sync.Mutex
		mailFrom string
		rcptTo   string
		body     string
	)
	done := make(chan struct{})

	go func() {
		defer close(done)
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

		rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
		writeLine := func(line string) {
			_, _ = rw.WriteString(line + "\r\n")
			_ = rw.Flush()
		}
		writeLine("220 127.0.0.1 ESMTP Test")

		for {
			line, readErr := rw.ReadString('\n')
			if readErr != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			upper := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				writeLine("250-127.0.0.1")
				writeLine("250 OK")
			case strings.HasPrefix(upper, "MAIL FROM:"):
				mu.Lock()
				mailFrom = line
				mu.Unlock()
				writeLine("250 OK")
			case strings.HasPrefix(upper, "RCPT TO:"):
				mu.Lock()
				rcptTo = line
				mu.Unlock()
				writeLine("250 OK")
			case upper == "DATA":
				writeLine("354 End data with <CR><LF>.<CR><LF>")
				var dataBuf strings.Builder
				for {
					dataLine, dataErr := rw.ReadString('\n')
					if dataErr != nil {
						return
					}
					if strings.TrimRight(dataLine, "\r\n") == "." {
						break
					}
					dataBuf.WriteString(dataLine)
				}
				mu.Lock()
				body = dataBuf.String()
				mu.Unlock()
				writeLine("250 Queued")
			case upper == "QUIT":
				writeLine("221 Bye")
				return
			default:
				writeLine("250 OK")
			}
		}
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	sender := NewSMTPSender(SMTPConfig{
		Host:         "127.0.0.1",
		Port:         port,
		FromEmail:    "noreply@otzi.local",
		FromName:     "Ötzi Tattoo",
		TLSMode:      "none",
		IsProduction: false,
		Timeout:      3 * time.Second,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	resetURL := "https://app.otzi.test/#reset_token=tok_1234567890"
	if err := sender.SendPasswordReset(ctx, "cliente@estudio.com", "Joao Ink", resetURL); err != nil {
		t.Fatalf("SendPasswordReset failed: %v", err)
	}
	<-done

	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(mailFrom, "noreply@otzi.local") {
		t.Fatalf("unexpected MAIL FROM: %q", mailFrom)
	}
	if !strings.Contains(rcptTo, "cliente@estudio.com") {
		t.Fatalf("unexpected RCPT TO: %q", rcptTo)
	}
	if !strings.Contains(body, resetURL) || !strings.Contains(body, "Joao Ink") {
		t.Fatalf("expected reset URL and name in SMTP DATA, got:\n%s", fmt.Sprintf("%.500s", body))
	}
}
