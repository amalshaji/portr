package services

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/charmbracelet/log"
)

const smtpTimeout = 15 * time.Second

type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// NewMailer returns nil when email is not available on this server.
func NewMailer(cfg *serverConfig.AdminConfig) Mailer {
	switch {
	case cfg.SMTP.IsConfigured():
		return &smtpMailer{config: cfg.SMTP}
	case cfg.EmailEnabled():
		return logMailer{}
	default:
		return nil
	}
}

// logMailer stands in for a mail server during local development.
type logMailer struct{}

func (logMailer) Send(_ context.Context, to, subject, body string) error {
	log.Info("Email not sent, no mail server is configured", "to", to, "subject", subject, "body", body)
	return nil
}

type smtpMailer struct {
	config serverConfig.SMTPConfig
}

func (m *smtpMailer) Send(ctx context.Context, to, subject, body string) error {
	from, err := mail.ParseAddress(m.config.From)
	if err != nil {
		return fmt.Errorf("invalid sender address: %w", err)
	}
	message, err := buildMessage(from, to, subject, body)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, smtpTimeout)
	defer cancel()
	client, err := m.connect(ctx)
	if err != nil {
		return err
	}
	defer client.Close()

	if m.config.Username != "" {
		// PlainAuth refuses to send the password over an unencrypted connection.
		auth := smtp.PlainAuth("", m.config.Username, m.config.Password, m.config.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("mail server rejected the login: %w", err)
		}
	}
	if err := client.Mail(from.Address); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := writer.Write(message); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	// The message is accepted once the data is closed, so a failed goodbye is
	// not a failed send.
	_ = client.Quit()
	return nil
}

func (m *smtpMailer) connect(ctx context.Context) (*smtp.Client, error) {
	address := net.JoinHostPort(m.config.Host, strconv.Itoa(m.config.Port))
	tlsConfig := &tls.Config{ServerName: m.config.Host, MinVersion: tls.VersionTLS12}

	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("failed to reach the mail server: %w", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	// Port 465 speaks TLS from the first byte. Other ports upgrade.
	if m.config.Port == 465 {
		conn = tls.Client(conn, tlsConfig)
	}

	client, err := smtp.NewClient(conn, m.config.Host)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if ok, _ := client.Extension("STARTTLS"); ok && m.config.Port != 465 {
		if err := client.StartTLS(tlsConfig); err != nil {
			client.Close()
			return nil, err
		}
	} else if m.config.Port != 465 && !isLocalHost(m.config.Host) {
		client.Close()
		return nil, errors.New("the mail server does not offer an encrypted connection")
	}
	return client, nil
}

func isLocalHost(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

func buildMessage(from *mail.Address, to, subject, body string) ([]byte, error) {
	if strings.ContainsAny(to+subject, "\r\n") {
		return nil, errors.New("email headers cannot contain line breaks")
	}
	headers := []string{
		"From: " + from.String(),
		"To: " + to,
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8",
		"Content-Transfer-Encoding: 8bit",
	}
	return []byte(strings.Join(headers, "\r\n") + "\r\n\r\n" + strings.ReplaceAll(body, "\n", "\r\n")), nil
}
