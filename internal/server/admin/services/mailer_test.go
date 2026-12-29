package services

import (
	"context"
	"net"
	"net/textproto"
	"strings"
	"testing"

	serverConfig "github.com/amalshaji/portr/internal/server/config"
)

// startMailServer accepts mail without encryption and returns each message.
func startMailServer(t *testing.T) (int, <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	messages := make(chan string, 1)

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		text := textproto.NewConn(conn)
		_ = text.PrintfLine("220 test")
		for {
			line, err := text.ReadLine()
			if err != nil {
				return
			}
			switch strings.ToUpper(line) {
			case "DATA":
				_ = text.PrintfLine("354 go")
				body, err := text.ReadDotBytes()
				if err != nil {
					return
				}
				messages <- string(body)
				_ = text.PrintfLine("250 ok")
			case "QUIT":
				_ = text.PrintfLine("221 bye")
				return
			default:
				_ = text.PrintfLine("250 ok")
			}
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, messages
}

func TestMailerSends(t *testing.T) {
	port, messages := startMailServer(t)
	mailer := NewMailer(&serverConfig.AdminConfig{SMTP: serverConfig.SMTPConfig{
		Host: "127.0.0.1", Port: port, From: "Portr <hello@example.com>",
	}})
	if err := mailer.Send(context.Background(), "dev@example.com", "Héllo", "first\nsecond\n"); err != nil {
		t.Fatal(err)
	}
	message := <-messages
	for _, want := range []string{"From: \"Portr\" <hello@example.com>\n", "To: dev@example.com\n", "Subject: =?utf-8?q?H=C3=A9llo?=\n", "\n\nfirst\nsecond\n"} {
		if !strings.Contains(message, want) {
			t.Errorf("expected %q in:\n%s", want, message)
		}
	}
}

func TestMailerRefusesExtraHeaders(t *testing.T) {
	port, _ := startMailServer(t)
	mailer := NewMailer(&serverConfig.AdminConfig{SMTP: serverConfig.SMTPConfig{Host: "127.0.0.1", Port: port, From: "hello@example.com"}})
	if err := mailer.Send(context.Background(), "dev@example.com\r\nBcc: all@example.com", "Hi", "text"); err == nil {
		t.Fatal("expected an address with a line break to be refused")
	}
}

func TestMailerNeedsEncryptionForRemoteServers(t *testing.T) {
	for host, local := range map[string]bool{"localhost": true, "127.0.0.1": true, "::1": true, "smtp.example.com": false, "10.0.0.5": false} {
		if isLocalHost(host) != local {
			t.Errorf("isLocalHost(%q) = %v", host, !local)
		}
	}
}

func TestMailerIsOffWithoutSettings(t *testing.T) {
	if NewMailer(&serverConfig.AdminConfig{}) != nil {
		t.Error("expected no mailer")
	}
	if NewMailer(&serverConfig.AdminConfig{Debug: true}) == nil {
		t.Error("expected debug servers to log email")
	}
}
