package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/log"
	_ "github.com/joho/godotenv/autoload"
)

type SshConfig struct {
	Host    string
	Port    int
	HostKey string
}

func (s SshConfig) Address() string {
	return s.Host + ":" + fmt.Sprint(s.Port)
}

type ProxyConfig struct {
	Host string
	Port int
}

func (p ProxyConfig) Address() string {
	return p.Host + ":" + fmt.Sprint(p.Port)
}

type DatabaseConfig struct {
	Url         string
	Driver      string
	AutoMigrate bool
}

type TunnelTransport string

const (
	TransportSSH       TunnelTransport = "ssh"
	TransportWebSocket TunnelTransport = "websocket"
)

type AdminConfig struct {
	Port                   int
	Domain                 string
	TunnelDomain           string // may include a port
	TunnelsUseHTTP         bool   // only for local development
	Region                 string // where this server runs its tunnels, such as "in"
	ReservedSubdomainLimit int
	Debug                  bool
	UseVite                bool
	GithubClientID         string
	GithubSecret           string
	ServerURL              string
	SshURL                 string
	WsURL                  string
	Transport              TunnelTransport
	SshHostKeyVerification bool
	Version                string
}

func (c *AdminConfig) DomainAddress() string {
	if c.Debug || c.Domain == "localhost:8000" {
		return "http://" + c.Domain
	}
	return "https://" + c.Domain
}

// HTTPTunnelURL returns the public address of an http tunnel.
func (c *AdminConfig) HTTPTunnelURL(subdomain string) string {
	scheme := "https"
	if c.TunnelsUseHTTP {
		scheme = "http"
	}
	return scheme + "://" + subdomain + "." + c.TunnelDomain
}

// TCPTunnelHost returns the public host of tcp tunnels, without a port.
func (c *AdminConfig) TCPTunnelHost() string {
	host, _, _ := strings.Cut(c.TunnelDomain, ":")
	return host
}

// ServesOnlyTunnels reports whether the dashboard must not answer on host. With
// one domain for both, the web server in front of Portr separates them.
func (c *AdminConfig) ServesOnlyTunnels(host string) bool {
	if c.TunnelDomain == "" || c.TunnelDomain == c.Domain || strings.EqualFold(host, c.Domain) {
		return false
	}
	_, isTunnel := cutDomain(host, c.TunnelDomain)
	return isTunnel || strings.EqualFold(host, c.TunnelDomain)
}

// cutDomain returns the part of host before domain.
func cutDomain(host, domain string) (string, bool) {
	return strings.CutSuffix(strings.ToLower(host), "."+strings.ToLower(domain))
}

type Config struct {
	Ssh          SshConfig
	Proxy        ProxyConfig
	Domain       string // serves the dashboard
	TunnelDomain string // serves the tunnels; the same as Domain unless set
	UseLocalHost bool
	Debug        bool
	Transport    TunnelTransport
	Database     DatabaseConfig
	Admin        AdminConfig
}

func new() *Config {
	sshPortStr := os.Getenv("PORTR_SSH_PORT")
	if sshPortStr == "" {
		sshPortStr = "2222"
	}
	sshPort, err := strconv.Atoi(sshPortStr)
	if err != nil {
		log.Fatal("Invalid PORTR_SSH_PORT", "port", sshPortStr, "error", err)
	}

	proxyPortStr := os.Getenv("PORTR_PROXY_PORT")
	if proxyPortStr == "" {
		proxyPortStr = "8001"
	}
	proxyPort, err := strconv.Atoi(proxyPortStr)
	if err != nil {
		log.Fatal("Invalid PORTR_PROXY_PORT", "port", proxyPortStr, "error", err)
	}

	domain := os.Getenv("PORTR_DOMAIN")
	if domain == "" {
		domain = "localhost:8001"
	}

	dbUrl := os.Getenv("PORTR_DB_URL")
	if dbUrl == "" {
		log.Fatal("PORTR_DB_URL is required")
	}

	dbDriver := strings.Split(os.Getenv("PORTR_DB_URL"), "://")[0]

	// Admin configuration
	adminPortStr := os.Getenv("PORTR_ADMIN_PORT")
	if adminPortStr == "" {
		adminPortStr = "8000"
	}
	adminPort, err := strconv.Atoi(adminPortStr)
	if err != nil {
		log.Fatal("Invalid PORTR_ADMIN_PORT", "port", adminPortStr, "error", err)
	}

	adminDomain := os.Getenv("PORTR_DOMAIN")
	if adminDomain == "" {
		adminDomain = "localhost:8000"
	}

	serverURL := os.Getenv("PORTR_SERVER_URL")
	if serverURL == "" {
		serverURL = "http://localhost:8001"
	}

	sshURL := os.Getenv("PORTR_SSH_URL")
	if sshURL == "" {
		sshURL = "localhost:2222"
	}

	wsURL := os.Getenv("PORTR_WS_URL")
	if wsURL == "" {
		wsURL = "localhost:8001"
	}

	transport := TunnelTransport(strings.ToLower(strings.TrimSpace(os.Getenv("PORTR_TRANSPORT"))))
	if transport == "" {
		transport = TransportSSH
	}
	if transport != TransportSSH && transport != TransportWebSocket {
		log.Fatal("Invalid PORTR_TRANSPORT", "transport", transport, "supported", "ssh, websocket")
	}

	sshHostKey := os.Getenv("PORTR_SSH_HOST_KEY")
	useLocalHost := os.Getenv("PORTR_TUNNEL_USE_LOCALHOST") == "true"
	tunnelDomain := normalizeDomain(os.Getenv("PORTR_TUNNEL_DOMAIN"))
	if tunnelDomain == "" {
		tunnelDomain = domain
	}
	if useLocalHost {
		tunnelDomain = fmt.Sprintf("localhost:%d", proxyPort)
	}

	reservedSubdomainLimitStr := os.Getenv("PORTR_RESERVED_SUBDOMAIN_LIMIT")
	if reservedSubdomainLimitStr == "" {
		reservedSubdomainLimitStr = "3"
	}
	reservedSubdomainLimit, err := strconv.Atoi(reservedSubdomainLimitStr)
	if err != nil || reservedSubdomainLimit < 0 {
		log.Fatal("Invalid PORTR_RESERVED_SUBDOMAIN_LIMIT", "limit", reservedSubdomainLimitStr)
	}

	return &Config{
		Ssh: SshConfig{
			Host:    "localhost",
			Port:    sshPort,
			HostKey: sshHostKey,
		},
		Proxy: ProxyConfig{
			Host: "localhost",
			Port: proxyPort,
		},
		Domain:       adminDomain,
		TunnelDomain: tunnelDomain,
		UseLocalHost: useLocalHost,
		Debug:        os.Getenv("PORTR_TUNNEL_DEBUG") == "true",
		Transport:    transport,
		Database: DatabaseConfig{
			Url:         dbUrl,
			Driver:      dbDriver,
			AutoMigrate: os.Getenv("PORTR_AUTO_MIGRATE") == "true",
		},
		Admin: AdminConfig{
			Port:                   adminPort,
			Domain:                 adminDomain,
			TunnelDomain:           tunnelDomain,
			TunnelsUseHTTP:         useLocalHost,
			Region:                 strings.ToLower(strings.TrimSpace(os.Getenv("PORTR_REGION"))),
			ReservedSubdomainLimit: reservedSubdomainLimit,
			Debug:                  os.Getenv("PORTR_ADMIN_DEBUG") == "true",
			UseVite:                os.Getenv("PORTR_ADMIN_USE_VITE") == "true",
			GithubClientID:         os.Getenv("PORTR_ADMIN_GITHUB_CLIENT_ID"),
			GithubSecret:           os.Getenv("PORTR_ADMIN_GITHUB_CLIENT_SECRET"),
			ServerURL:              serverURL,
			SshURL:                 sshURL,
			WsURL:                  wsURL,
			Transport:              transport,
			SshHostKeyVerification: sshHostKey != "",
		},
	}
}

func normalizeDomain(domain string) string {
	domain = strings.ToLower(strings.TrimSpace(domain))
	domain = strings.TrimPrefix(strings.TrimPrefix(domain, "https://"), "http://")
	return strings.TrimSuffix(domain, "/")
}

// TunnelSubdomain returns the subdomain that a visitor asked for. It reports
// false when host is not a tunnel address.
func (c *Config) TunnelSubdomain(host string) (string, bool) {
	// The dashboard may be on a subdomain of the tunnel domain.
	if strings.EqualFold(host, c.Domain) {
		return "", false
	}
	domain := c.TunnelDomain
	if c.UseLocalHost {
		domain = c.Proxy.Address()
	}
	return cutDomain(host, domain)
}

func Load(path string) *Config {
	return new()
}
