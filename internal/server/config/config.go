package config

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"os"
	"strconv"
	"strings"

	"github.com/amalshaji/portr/internal/server/support"
	"github.com/charmbracelet/log"
	"github.com/jackc/pgx/v5/pgconn"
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

// defaultMaxConnections fits a small managed database, which allows about 22. It
// leaves room for migrations and for the old server during a deploy.
const defaultMaxConnections = 15

type DatabaseConfig struct {
	Url         string
	Driver      string
	AutoMigrate bool
	// MaxConnections only applies to PostgreSQL.
	MaxConnections int
}

type TunnelTransport string

const (
	TransportSSH       TunnelTransport = "ssh"
	TransportWebSocket TunnelTransport = "websocket"
)

// SMTPConfig is the mail server used for sign-in codes and invites. Email is off without a
// host and a sender.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
}

func (c SMTPConfig) IsConfigured() bool {
	return c.Host != "" && c.From != ""
}

// RazorpayConfig takes payments on hosted servers. APIURL is only set in tests.
type RazorpayConfig struct {
	KeyID     string
	KeySecret string
	// WebhookSecret signs the messages that Razorpay sends about payments.
	WebhookSecret string
	APIURL        string
}

// TestMode reports whether payments are only pretended.
func (c RazorpayConfig) TestMode() bool {
	return strings.HasPrefix(c.KeyID, "rzp_test_")
}

type AdminConfig struct {
	Port           int
	Domain         string
	TunnelDomain   string // may include a port
	TunnelsUseHTTP bool   // only for local development
	Region         string // where this server runs its tunnels, such as "in"
	// ReservedSubdomainLimit is for each member, or for the whole team on
	// hosted servers.
	ReservedSubdomainLimit int
	// ClientIPHeader is where the reverse proxy puts the visitor's address.
	ClientIPHeader         string
	Debug                  bool
	UseVite                bool
	GithubClientID         string
	GithubSecret           string
	GoogleClientID         string
	GoogleSecret           string
	ServerURL              string
	SshURL                 string
	WsURL                  string
	Transport              TunnelTransport
	SshHostKeyVerification bool
	Version                string
	// Hosted runs one server for many unrelated teams: anyone can sign up and
	// create a team, and nothing in a team reaches the server itself.
	Hosted   bool
	SMTP     SMTPConfig
	Razorpay RazorpayConfig
}

// BillingEnabled is false on every self-hosted server, whatever keys are set.
func (c *AdminConfig) BillingEnabled() bool {
	return c.Hosted && c.Razorpay.KeyID != "" && c.Razorpay.KeySecret != ""
}

func (c *AdminConfig) GithubEnabled() bool {
	return c.GithubClientID != "" && c.GithubSecret != ""
}

func (c *AdminConfig) GoogleEnabled() bool {
	return c.GoogleClientID != "" && c.GoogleSecret != ""
}

// EmailEnabled reports whether email can be sent. Debug servers
// without a mail server write them to the log.
func (c *AdminConfig) EmailEnabled() bool {
	return c.SMTP.IsConfigured() || c.Debug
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

// TunnelName returns the subdomain of an http tunnel's host, with its port if
// that is part of the tunnel domain.
func (c *AdminConfig) TunnelName(host string) (string, bool) {
	if strings.EqualFold(host, c.Domain) {
		return "", false
	}
	return cutDomain(host, c.TunnelDomain)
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

	// Most open visitor connections per TCP tunnel, and most requests at once
	// per HTTP tunnel. 0 means no limit.
	MaxTCPConnections int
	MaxHTTPRequests   int
	// MaxClientsPerTunnel is the most client connections, which pool_size sets,
	// that can serve one tunnel. 0 means no limit.
	MaxClientsPerTunnel int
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

// validateHosted rejects settings that are unsafe or unusable when strangers
// share the server.
func (c *Config) validateHosted() error {
	if !c.Admin.Hosted {
		return nil
	}
	if c.Transport != TransportWebSocket {
		return errors.New("PORTR_HOSTED needs PORTR_TRANSPORT=websocket, because the ssh transport lets clients choose their public port")
	}
	if !c.Admin.EmailEnabled() {
		return errors.New("PORTR_HOSTED needs to send email for sign-in codes: set PORTR_SMTP_HOST and PORTR_EMAIL_FROM")
	}
	if email := support.Email(); email != "" {
		if parsed, err := mail.ParseAddress(email); err != nil || parsed.Address != email {
			return errors.New("PORTR_SUPPORT_EMAIL must be an email address, without a name")
		}
	}
	if !c.Admin.Debug && (!c.Admin.GithubEnabled() || !c.Admin.GoogleEnabled()) {
		return errors.New("PORTR_HOSTED needs both GitHub and Google sign-in: set the PORTR_ADMIN_GITHUB_CLIENT_* and PORTR_ADMIN_GOOGLE_CLIENT_* settings")
	}
	if !c.Database.isPrivate() {
		return errors.New("PORTR_HOSTED needs an encrypted database connection: add sslmode=verify-full, or sslmode=require, to PORTR_DB_URL")
	}
	if (c.Admin.Razorpay.KeyID == "") != (c.Admin.Razorpay.KeySecret == "") {
		return errors.New("set both PORTR_RAZORPAY_KEY_ID and PORTR_RAZORPAY_KEY_SECRET, or neither")
	}
	if c.Admin.BillingEnabled() && c.Admin.Razorpay.WebhookSecret == "" {
		return errors.New("payments need PORTR_RAZORPAY_WEBHOOK_SECRET, or the server never hears that someone paid")
	}
	if id := c.Admin.Razorpay.KeyID; id != "" && !c.Admin.Razorpay.TestMode() && !strings.HasPrefix(id, "rzp_live_") {
		return errors.New("PORTR_RAZORPAY_KEY_ID must start with rzp_test_ or rzp_live_")
	}
	return nil
}

// isPrivate reports whether nobody between Portr and the database can read the
// traffic: it is encrypted, or never leaves the machine.
func (c DatabaseConfig) isPrivate() bool {
	if c.Driver != "postgres" && c.Driver != "postgresql" {
		return true
	}
	config, err := pgconn.ParseConfig(c.Url)
	if err != nil {
		return false
	}
	private := func(host string, tlsConfig *tls.Config) bool {
		ip := net.ParseIP(host)
		return tlsConfig != nil || host == "localhost" || strings.HasPrefix(host, "/") || (ip != nil && ip.IsLoopback())
	}
	if !private(config.Host, config.TLSConfig) {
		return false
	}
	// Fallbacks are tried when the first attempt fails. With sslmode=prefer, the
	// default, one of them is not encrypted.
	for _, fallback := range config.Fallbacks {
		if !private(fallback.Host, fallback.TLSConfig) {
			return false
		}
	}
	return true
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
		if os.Getenv("PORTR_HOSTED") == "true" {
			// Plans do not limit names. This only stops one team from taking
			// very many, and staff can raise it for a team.
			reservedSubdomainLimitStr = "100"
		}
	}
	reservedSubdomainLimit, err := strconv.Atoi(reservedSubdomainLimitStr)
	if err != nil || reservedSubdomainLimit < 0 {
		log.Fatal("Invalid PORTR_RESERVED_SUBDOMAIN_LIMIT", "limit", reservedSubdomainLimitStr)
	}

	maxConnections := defaultMaxConnections
	if value := os.Getenv("PORTR_DB_MAX_CONNECTIONS"); value != "" {
		maxConnections, err = strconv.Atoi(value)
		if err != nil || maxConnections < 1 {
			log.Fatal("Invalid PORTR_DB_MAX_CONNECTIONS", "limit", value)
		}
	}

	maxTCPConnections := limitFromEnv("PORTR_MAX_TCP_CONNECTIONS_PER_TUNNEL")

	smtpPort := 587
	if value := os.Getenv("PORTR_SMTP_PORT"); value != "" {
		smtpPort, err = strconv.Atoi(value)
		if err != nil {
			log.Fatal("Invalid PORTR_SMTP_PORT", "port", value, "error", err)
		}
	}

	config := &Config{
		MaxTCPConnections:   maxTCPConnections,
		MaxHTTPRequests:     limitFromEnv("PORTR_MAX_HTTP_REQUESTS_PER_TUNNEL"),
		MaxClientsPerTunnel: limitFromEnv("PORTR_MAX_CLIENTS_PER_TUNNEL"),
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
		Domain:       adminDomain,
		TunnelDomain: tunnelDomain,
		UseLocalHost: useLocalHost,
		Debug:        os.Getenv("PORTR_TUNNEL_DEBUG") == "true",
		Transport:    transport,
		Database: DatabaseConfig{
			Url:            dbUrl,
			Driver:         dbDriver,
			AutoMigrate:    os.Getenv("PORTR_AUTO_MIGRATE") == "true",
			MaxConnections: maxConnections,
		},
		Admin: AdminConfig{
			Port:                   adminPort,
			Domain:                 adminDomain,
			TunnelDomain:           tunnelDomain,
			TunnelsUseHTTP:         useLocalHost,
			Region:                 strings.ToLower(strings.TrimSpace(os.Getenv("PORTR_REGION"))),
			ReservedSubdomainLimit: reservedSubdomainLimit,
			ClientIPHeader:         clientIPHeader(),
			Debug:                  os.Getenv("PORTR_ADMIN_DEBUG") == "true",
			UseVite:                os.Getenv("PORTR_ADMIN_USE_VITE") == "true",
			GithubClientID:         os.Getenv("PORTR_ADMIN_GITHUB_CLIENT_ID"),
			GithubSecret:           os.Getenv("PORTR_ADMIN_GITHUB_CLIENT_SECRET"),
			GoogleClientID:         os.Getenv("PORTR_ADMIN_GOOGLE_CLIENT_ID"),
			GoogleSecret:           os.Getenv("PORTR_ADMIN_GOOGLE_CLIENT_SECRET"),
			ServerURL:              serverURL,
			SshURL:                 sshURL,
			WsURL:                  wsURL,
			Transport:              transport,
			SshHostKeyVerification: sshHostKey != "",
			Hosted:                 os.Getenv("PORTR_HOSTED") == "true",
			SMTP: SMTPConfig{
				Host:     os.Getenv("PORTR_SMTP_HOST"),
				Port:     smtpPort,
				Username: os.Getenv("PORTR_SMTP_USERNAME"),
				Password: os.Getenv("PORTR_SMTP_PASSWORD"),
				From:     os.Getenv("PORTR_EMAIL_FROM"),
			},
			Razorpay: RazorpayConfig{
				KeyID:         os.Getenv("PORTR_RAZORPAY_KEY_ID"),
				KeySecret:     os.Getenv("PORTR_RAZORPAY_KEY_SECRET"),
				WebhookSecret: os.Getenv("PORTR_RAZORPAY_WEBHOOK_SECRET"),
			},
		},
	}
	if err := config.validateHosted(); err != nil {
		log.Fatal("Invalid hosted configuration", "error", err)
	}
	return config
}

// clientIPHeader defaults to Fly-Client-IP on Fly.io, which ends X-Forwarded-For
// with the app's own address.
func clientIPHeader() string {
	if header := strings.TrimSpace(os.Getenv("PORTR_CLIENT_IP_HEADER")); header != "" {
		return header
	}
	if os.Getenv("FLY_APP_NAME") != "" {
		return "Fly-Client-IP"
	}
	return "X-Forwarded-For"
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
