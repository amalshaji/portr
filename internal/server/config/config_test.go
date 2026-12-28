package config

import "testing"

func TestValidateHosted(t *testing.T) {
	smtp := SMTPConfig{Host: "smtp.example.com", From: "hello@example.com"}
	tests := []struct {
		name      string
		transport TunnelTransport
		admin     AdminConfig
		valid     bool
	}{
		{"self-hosted is not checked", TransportSSH, AdminConfig{}, true},
		{"email signup", TransportWebSocket, AdminConfig{Hosted: true, SMTP: smtp}, true},
		{"github signup", TransportWebSocket, AdminConfig{Hosted: true, GithubClientID: "id", GithubSecret: "secret"}, true},
		{"ssh transport", TransportSSH, AdminConfig{Hosted: true, SMTP: smtp}, false},
		{"no way to sign up", TransportWebSocket, AdminConfig{Hosted: true}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := (&Config{Transport: tt.transport, Admin: tt.admin}).validateHosted()
			if (err == nil) != tt.valid {
				t.Fatalf("valid = %v, got error %v", tt.valid, err)
			}
		})
	}
}
