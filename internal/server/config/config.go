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
	// MaxTCPConnections is the same setting as in Config.
	MaxTCPConnections int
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
	TunnelDomain           string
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

type Config struct {
	Ssh          SshConfig
	Proxy        ProxyConfig
	Domain       string
	UseLocalHost bool
	Debug        bool
	Transport    TunnelTransport
	Database     DatabaseConfig
	Admin        AdminConfig

	// Most open visitor connections per TCP tunnel, and most requests at once
	// per HTTP tunnel. 0 means no limit.
	MaxTCPConnections int
	MaxHTTPRequests   int
}

// limitFromEnv reads a limit that is off unless set.
func limitFromEnv(name string) int {
	value := os.Getenv(name)
	if value == "" {
		return 0
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit < 0 {
		log.Fatal("Invalid "+name, "limit", value)
	}
	return limit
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
	tunnelDomain := domain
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

	maxTCPConnections := limitFromEnv("PORTR_MAX_TCP_CONNECTIONS_PER_TUNNEL")

	return &Config{
		MaxTCPConnections: maxTCPConnections,
		MaxHTTPRequests:   limitFromEnv("PORTR_MAX_HTTP_REQUESTS_PER_TUNNEL"),
		Ssh: SshConfig{
			Host:    "localhost",
			Port:    sshPort,
			HostKey: sshHostKey,

			MaxTCPConnections: maxTCPConnections,
		},
		Proxy: ProxyConfig{
			Host: "localhost",
			Port: proxyPort,
		},
		Domain:       domain,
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

func (c *Config) HttpTunnelUrl(subdomain string) string {
	if !c.UseLocalHost {
		return "https://" + subdomain + "." + c.Domain
	}
	return "http://" + subdomain + "." + c.Proxy.Address()
}

func (c *Config) TcpTunnelUrl(port uint32) string {
	if !c.UseLocalHost {
		return c.Domain + ":" + fmt.Sprint(port)
	}
	return "localhost:" + fmt.Sprint(port)
}

func (c Config) Protocol() string {
	if !c.UseLocalHost {
		return "https"
	}
	return "http"
}

func (c Config) ExtractSubdomain(url string) string {
	withoutProtocol := strings.ReplaceAll(url, c.Protocol()+"://", "")
	if !c.UseLocalHost {
		return strings.ReplaceAll(withoutProtocol, "."+c.Domain, "")
	}
	return strings.ReplaceAll(withoutProtocol, "."+c.Proxy.Address(), "")
}

func Load(path string) *Config {
	return new()
}
