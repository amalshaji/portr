package main

import "testing"

func TestParseLocalTarget(t *testing.T) {
	cases := []struct {
		in       string
		wantHost string
		wantPort int
		wantErr  bool
	}{
		{"8000", "", 8000, false},
		{"192.168.1.50:8000", "192.168.1.50", 8000, false},
		{"localhost:8000", "localhost", 8000, false},
		{"[::1]:8000", "::1", 8000, false},
		{"", "", 0, true},
		{"abc", "", 0, true},
		{"::1:8000", "", 0, true},
		{":8000", "", 0, true},
		{"192.168.1.50", "", 0, true},
		{"192.168.1.50:abc", "", 0, true},
		{"8000:", "", 0, true},
		{"1", "", 1, false},
		{"65535", "", 65535, false},
		{"localhost:65535", "localhost", 65535, false},
		{"0", "", 0, true},
		{"65536", "", 0, true},
		{"-1", "", 0, true},
		{"localhost:0", "", 0, true},
		{"localhost:70000", "", 0, true},
		{"https://host.test", "", 0, true},
	}

	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			host, port, err := parseLocalTarget(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseLocalTarget(%q) = %q, %d; want error", tc.in, host, port)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseLocalTarget(%q) unexpected error: %v", tc.in, err)
			}
			if host != tc.wantHost || port != tc.wantPort {
				t.Fatalf("parseLocalTarget(%q) = %q, %d; want %q, %d", tc.in, host, port, tc.wantHost, tc.wantPort)
			}
		})
	}
}

func TestParseHTTPTarget(t *testing.T) {
	cases := []struct {
		in         string
		wantScheme string
		wantHost   string
		wantPort   int
		wantErr    bool
	}{
		{"8000", "", "", 8000, false},
		{"localhost:8000", "", "localhost", 8000, false},
		{"https://myapp.test", "https", "myapp.test", 443, false},
		{"https://myapp.test/", "https", "myapp.test", 443, false},
		{"https://host.test:8443", "https", "host.test", 8443, false},
		{"http://host.test", "http", "host.test", 80, false},
		{"HTTPS://host.test", "https", "host.test", 443, false},
		{"https://[::1]:8443", "https", "::1", 8443, false},
		{"ftp://host", "", "", 0, true},
		{"https://", "", "", 0, true},
		{"https://host.test/admin", "", "", 0, true},
		{"https://host.test?x=1", "", "", 0, true},
		{"https://host.test#top", "", "", 0, true},
		{"https://u@host.test", "", "", 0, true},
		{"https://host.test:0", "", "", 0, true},
		{"https://host.test:70000", "", "", 0, true},
		{"abc", "", "", 0, true},
	}

	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			scheme, host, port, err := parseHTTPTarget(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseHTTPTarget(%q) = %q, %q, %d; want error", tc.in, scheme, host, port)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseHTTPTarget(%q) unexpected error: %v", tc.in, err)
			}
			if scheme != tc.wantScheme || host != tc.wantHost || port != tc.wantPort {
				t.Fatalf("parseHTTPTarget(%q) = %q, %q, %d; want %q, %q, %d",
					tc.in, scheme, host, port, tc.wantScheme, tc.wantHost, tc.wantPort)
			}
		})
	}
}
