package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html"
	"log"
	"mime"
	"net"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"
)

// ErrNotConfigured is returned in production when SMTP settings are missing.
var ErrNotConfigured = errors.New("serviço SMTP não configurado no servidor")

// Sender delivers transactional e-mails (such as password reset links).
type Sender interface {
	SendPasswordReset(ctx context.Context, toEmail, userName, resetURL string) error
	IsConfigured() bool
	ProviderName() string
}

// SMTPConfig holds runtime SMTP connection and sender settings.
type SMTPConfig struct {
	Host         string
	Port         int
	Username     string
	Password     string
	FromEmail    string
	FromName     string
	TLSMode      string // auto | tls | starttls | none (none allowed only for 127.0.0.1/localhost)
	IsProduction bool
	Timeout      time.Duration
}

// SMTPSender sends transactional e-mails over SMTP with TLS/STARTTLS.
type SMTPSender struct {
	cfg SMTPConfig
}

// NewSMTPFromEnv constructs an SMTPSender from OTZI_SMTP_* / OTZI_MAIL_* environment variables.
func NewSMTPFromEnv() *SMTPSender {
	port := 587
	if rawPort := strings.TrimSpace(os.Getenv("OTZI_SMTP_PORT")); rawPort != "" {
		if parsed, err := strconv.Atoi(rawPort); err == nil && parsed > 0 && parsed <= 65535 {
			port = parsed
		}
	}
	user := strings.TrimSpace(os.Getenv("OTZI_SMTP_USER"))
	fromEmail := strings.TrimSpace(os.Getenv("OTZI_MAIL_FROM"))
	if fromEmail == "" && strings.Contains(user, "@") {
		fromEmail = user
	}
	fromName := strings.TrimSpace(os.Getenv("OTZI_MAIL_FROM_NAME"))
	if fromName == "" {
		fromName = "Ötzi Tattoo"
	}
	tlsMode := strings.ToLower(strings.TrimSpace(os.Getenv("OTZI_SMTP_TLS_MODE")))
	if tlsMode == "" {
		tlsMode = "auto"
	}
	return NewSMTPSender(SMTPConfig{
		Host:         strings.TrimSpace(os.Getenv("OTZI_SMTP_HOST")),
		Port:         port,
		Username:     user,
		Password:     os.Getenv("OTZI_SMTP_PASS"),
		FromEmail:    fromEmail,
		FromName:     fromName,
		TLSMode:      tlsMode,
		IsProduction: strings.EqualFold(strings.TrimSpace(os.Getenv("OTZI_ENV")), "production"),
		Timeout:      12 * time.Second,
	})
}

// NewSMTPSender builds an SMTPSender from explicit configuration.
func NewSMTPSender(cfg SMTPConfig) *SMTPSender {
	if cfg.Port <= 0 {
		cfg.Port = 587
	}
	if strings.TrimSpace(cfg.FromName) == "" {
		cfg.FromName = "Ötzi Tattoo"
	}
	if strings.TrimSpace(cfg.TLSMode) == "" {
		cfg.TLSMode = "auto"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 12 * time.Second
	}
	return &SMTPSender{cfg: cfg}
}

func (s *SMTPSender) IsConfigured() bool {
	return s != nil && strings.TrimSpace(s.cfg.Host) != "" && strings.TrimSpace(s.cfg.FromEmail) != ""
}

func (s *SMTPSender) ProviderName() string {
	if !s.IsConfigured() {
		if s != nil && !s.cfg.IsProduction {
			return "dev-log"
		}
		return "none"
	}
	return fmt.Sprintf("smtp:%s:%d", s.cfg.Host, s.cfg.Port)
}

func (s *SMTPSender) SendPasswordReset(ctx context.Context, toEmail, userName, resetURL string) error {
	cleanTo := strings.TrimSpace(toEmail)
	if hasHeaderControlChars(cleanTo) || !strings.Contains(cleanTo, "@") {
		return errors.New("endereço de e-mail inválido")
	}
	cleanURL := strings.TrimSpace(resetURL)
	if hasHeaderControlChars(cleanURL) || cleanURL == "" {
		return errors.New("URL de recuperação inválida")
	}
	cleanName := sanitizeDisplayName(userName)
	if cleanName == "" {
		cleanName = "Tatuador(a)"
	}

	if !s.IsConfigured() {
		if s.cfg.IsProduction {
			return ErrNotConfigured
		}
		log.Printf("[MAIL][DEV] SMTP não configurado — simulação de e-mail de recuperação reset_url=%s", cleanURL)
		return nil
	}

	if hasHeaderControlChars(s.cfg.FromEmail) || hasHeaderControlChars(s.cfg.FromName) || hasHeaderControlChars(s.cfg.Host) {
		return errors.New("configuração SMTP contém caracteres inválidos")
	}

	rawMsg, err := BuildPasswordResetMIME(s.cfg.FromEmail, s.cfg.FromName, cleanTo, cleanName, cleanURL)
	if err != nil {
		return err
	}
	return s.sendMIME(ctx, cleanTo, rawMsg)
}

// BuildPasswordResetMIME creates a safe multipart/alternative RFC 5322 email message.
func BuildPasswordResetMIME(fromEmail, fromName, toEmail, userName, resetURL string) ([]byte, error) {
	if hasHeaderControlChars(fromEmail) || hasHeaderControlChars(fromName) || hasHeaderControlChars(toEmail) {
		return nil, errors.New("cabeçalho de e-mail inválido (CRLF não permitido)")
	}
	safeName := sanitizeDisplayName(userName)
	if safeName == "" {
		safeName = "Tatuador(a)"
	}
	safeURL := strings.TrimSpace(resetURL)
	if hasHeaderControlChars(safeURL) {
		return nil, errors.New("URL de recuperação inválida")
	}

	const subject = "Redefinição de senha — Ötzi Tattoo"
	encodedSubject := mime.QEncoding.Encode("utf-8", subject)
	encodedFromName := mime.QEncoding.Encode("utf-8", strings.TrimSpace(fromName))
	fromHeader := fmt.Sprintf("%s <%s>", encodedFromName, strings.TrimSpace(fromEmail))
	if encodedFromName == "" {
		fromHeader = fmt.Sprintf("<%s>", strings.TrimSpace(fromEmail))
	}

	boundary := fmt.Sprintf("otzi-boundary-%d", time.Now().UnixNano())
	plainBody := fmt.Sprintf(
		"Olá, %s!\r\n\r\n"+
			"Recebemos uma solicitação para redefinir a senha da sua conta no Ötzi Tattoo.\r\n"+
			"Abra o link abaixo (válido por 30 minutos) para cadastrar uma nova senha:\r\n\r\n"+
			"%s\r\n\r\n"+
			"Se você não pediu essa alteração, ignore este e-mail com segurança.\r\n"+
			"— Equipe Ötzi Tattoo\r\n",
		safeName,
		safeURL,
	)

	escName := html.EscapeString(safeName)
	escURL := html.EscapeString(safeURL)
	htmlBody := fmt.Sprintf(
		`<!doctype html><html lang="pt-BR"><body style="margin:0;padding:24px;background:#0a090b;color:#faf7f2;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;">`+
			`<div style="max-width:520px;margin:0 auto;background:#141317;border:1px solid #2b2930;border-radius:16px;padding:28px;">`+
			`<p style="margin:0 0 8px;font-size:11px;letter-spacing:0.18em;text-transform:uppercase;color:#fb923c;font-weight:700;">ÖTZI TATTOO · ESTÚDIO DIGITAL</p>`+
			`<h1 style="margin:0 0 16px;font-size:20px;color:#faf7f2;">Redefinição de senha</h1>`+
			`<p style="margin:0 0 14px;font-size:14px;line-height:1.6;color:#d6d3d1;">Olá, <strong>%s</strong>! Recebemos uma solicitação para alterar a senha da sua conta.</p>`+
			`<p style="margin:0 0 22px;font-size:14px;line-height:1.6;color:#d6d3d1;">Toque no botão abaixo (válido por <strong>30 minutos</strong>) para criar uma nova senha:</p>`+
			`<p style="margin:0 0 22px;"><a href="%s" style="display:inline-block;background:#ea580c;color:#ffffff;text-decoration:none;font-weight:700;font-size:14px;padding:12px 22px;border-radius:12px;">Criar nova senha</a></p>`+
			`<p style="margin:0 0 10px;font-size:12px;line-height:1.5;color:#a8a29e;word-break:break-all;">Se o botão não abrir, copie este link no navegador:<br>%s</p>`+
			`<hr style="border:none;border-top:1px solid #2b2930;margin:20px 0;">`+
			`<p style="margin:0;font-size:11px;color:#78716c;">Se você não solicitou a troca de senha, apenas ignore este e-mail.</p>`+
			`</div></body></html>`,
		escName, escURL, escURL,
	)

	var b strings.Builder
	b.WriteString("From: " + fromHeader + "\r\n")
	b.WriteString("To: <" + strings.TrimSpace(toEmail) + ">\r\n")
	b.WriteString("Subject: " + encodedSubject + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Auto-Submitted: auto-generated\r\n")
	b.WriteString("Content-Type: multipart/alternative; boundary=\"" + boundary + "\"\r\n\r\n")

	b.WriteString("--" + boundary + "\r\n")
	b.WriteString("Content-Type: text/plain; charset=\"utf-8\"\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(plainBody + "\r\n")

	b.WriteString("--" + boundary + "\r\n")
	b.WriteString("Content-Type: text/html; charset=\"utf-8\"\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(htmlBody + "\r\n")

	b.WriteString("--" + boundary + "--\r\n")
	return []byte(b.String()), nil
}

func (s *SMTPSender) sendMIME(ctx context.Context, toEmail string, msg []byte) error {
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	mode := s.resolvedTLSMode()
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: s.cfg.Host,
	}

	dialCtx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
	defer cancel()

	var (
		conn net.Conn
		err  error
	)
	dialer := &net.Dialer{Timeout: s.cfg.Timeout}
	if mode == "tls" {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = tlsDialer.DialContext(dialCtx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(dialCtx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("smtp connect %s: %w", addr, err)
	}
	defer conn.Close()

	if deadline, ok := dialCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	client, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		return fmt.Errorf("smtp client init: %w", err)
	}
	defer client.Close()

	if mode == "starttls" {
		ok, _ := client.Extension("STARTTLS")
		if !ok {
			return errors.New("servidor SMTP não suporta STARTTLS obrigatório")
		}
		if err := client.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	}

	if strings.TrimSpace(s.cfg.Username) != "" {
		auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}

	if err := client.Mail(s.cfg.FromEmail); err != nil {
		return fmt.Errorf("smtp MAIL FROM: %w", err)
	}
	if err := client.Rcpt(toEmail); err != nil {
		return fmt.Errorf("smtp RCPT TO: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		_ = w.Close()
		return fmt.Errorf("smtp write body: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp commit DATA: %w", err)
	}
	if err := client.Quit(); err != nil {
		return fmt.Errorf("smtp QUIT: %w", err)
	}
	return nil
}

func (s *SMTPSender) resolvedTLSMode() string {
	switch strings.ToLower(strings.TrimSpace(s.cfg.TLSMode)) {
	case "tls":
		return "tls"
	case "none":
		if !s.cfg.IsProduction && isLoopbackHost(s.cfg.Host) {
			return "none"
		}
		return "starttls"
	case "starttls":
		return "starttls"
	default:
		if s.cfg.Port == 465 {
			return "tls"
		}
		return "starttls"
	}
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(strings.ToLower(host))
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func hasHeaderControlChars(v string) bool {
	return strings.ContainsAny(v, "\r\n\x00")
}

func sanitizeDisplayName(raw string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == 0 || r < 32 {
			return -1
		}
		return r
	}, strings.TrimSpace(raw))
	return cleaned
}
