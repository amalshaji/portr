package config

import (
	"strings"
	"testing"
)

func TestValidateHosted(t *testing.T) {
	smtp := SMTPConfig{Host: "smtp.example.com", From: "hello@example.com"}
	valid := AdminConfig{Hosted: true, SMTP: smtp, GithubClientID: "id", GithubSecret: "secret", GoogleClientID: "id", GoogleSecret: "secret"}
	without := func(change func(*AdminConfig)) AdminConfig {
		admin := valid
		change(&admin)
		return admin
	}
	tests := []struct {
		name      string
		transport TunnelTransport
		admin     AdminConfig
		valid     bool
	}{
		{"self-hosted is not checked", TransportSSH, AdminConfig{}, true},
		{"complete", TransportWebSocket, valid, true},
		{"ssh transport", TransportSSH, valid, false},
		{"no email", TransportWebSocket, without(func(c *AdminConfig) { c.SMTP = SMTPConfig{} }), false},
		{"no github", TransportWebSocket, without(func(c *AdminConfig) { c.GithubSecret = "" }), false},
		{"no google", TransportWebSocket, without(func(c *AdminConfig) { c.GoogleSecret = "" }), false},
		{"development", TransportWebSocket, AdminConfig{Hosted: true, Debug: true}, true},
		{"test payments", TransportWebSocket, without(func(c *AdminConfig) {
			c.Razorpay = RazorpayConfig{KeyID: "rzp_test_x", KeySecret: "s", WebhookSecret: "w"}
		}), true},
		{"payments without messages", TransportWebSocket, without(func(c *AdminConfig) { c.Razorpay = RazorpayConfig{KeyID: "rzp_test_x", KeySecret: "s"} }), false},
		{"live payments", TransportWebSocket, without(func(c *AdminConfig) {
			c.Razorpay = RazorpayConfig{KeyID: "rzp_live_x", KeySecret: "s", WebhookSecret: "w"}
		}), true},
		{"payments with something else as the key", TransportWebSocket, without(func(c *AdminConfig) {
			c.Razorpay = RazorpayConfig{KeyID: "x", KeySecret: "s", WebhookSecret: "w"}
		}), false},
		{"payments without a secret", TransportWebSocket, without(func(c *AdminConfig) { c.Razorpay = RazorpayConfig{KeyID: "rzp_test_x"} }), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := (&Config{Transport: tt.transport, Admin: tt.admin, Database: DatabaseConfig{Driver: "sqlite"}}).validateHosted()
			if (err == nil) != tt.valid {
				t.Fatalf("valid = %v, got error %v", tt.valid, err)
			}
		})
	}
}

func TestSupportEmailSetting(t *testing.T) {
	admin := AdminConfig{Hosted: true, Debug: true, SMTP: SMTPConfig{Host: "smtp.example.com", From: "hello@example.com"}}
	config := &Config{Transport: TransportWebSocket, Admin: admin, Database: DatabaseConfig{Driver: "sqlite"}}
	for email, valid := range map[string]bool{"": true, "help@example.com": true, "help": false, "Help <help@example.com>": false} {
		t.Setenv("PORTR_SUPPORT_EMAIL", email)
		if err := config.validateHosted(); (err == nil) != valid {
			t.Errorf("%q: valid = %v, got error %v", email, valid, err)
		}
	}
}

func TestHostedNeedsAPrivateDatabaseConnection(t *testing.T) {
	for _, name := range []string{"PGSSLMODE", "PGHOST", "PGSSLROOTCERT"} {
		t.Setenv(name, "")
	}
	for url, valid := range map[string]bool{
		"postgres://u:p@db.example.com/portr":                             false,
		"postgres://u:p@db.example.com/portr?sslmode=disable":             false,
		"postgres://u:p@db.example.com/portr?sslmode=prefer":              false,
		"postgres://u:p@db.example.com/portr?sslmode=allow":               false,
		"postgres://u:p@localhost,db.example.com/portr?sslmode=disable":   false,
		"postgres://u:p@10.0.0.5/portr?sslmode=disable":                   false,
		"postgres://u:p@db.example.com/portr?sslmode=require":             true,
		"postgresql://u:p@db.example.com:25060/portr?sslmode=verify-full": true,
		"postgres://u:p@localhost:5432/portr?sslmode=disable":             true,
		"postgres://u:p@127.0.0.1/portr":                                  true,
		"postgres://u:p@/portr?host=/var/run/postgresql&sslmode=disable":  true,
		"sqlite:///data/db.sqlite":                                        true,
	} {
		config := Config{
			Transport: TransportWebSocket,
			Admin:     AdminConfig{Hosted: true, Debug: true},
			Database:  DatabaseConfig{Url: url, Driver: strings.Split(url, "://")[0]},
		}
		if err := config.validateHosted(); (err == nil) != valid {
			t.Errorf("%s: valid = %v, got error %v", url, valid, err)
		}
		config.Admin.Hosted = false
		if err := config.validateHosted(); err != nil {
			t.Errorf("%s: self-hosted servers must not be checked: %v", url, err)
		}
	}
}

func TestMaxConnectionsSetting(t *testing.T) {
	t.Setenv("PORTR_DB_URL", "sqlite://test.db")
	for value, want := range map[string]int{"": 15, "40": 40} {
		t.Setenv("PORTR_DB_MAX_CONNECTIONS", value)
		if got := Load("").Database.MaxConnections; got != want {
			t.Errorf("setting %q: got %d, want %d", value, got, want)
		}
	}
}
