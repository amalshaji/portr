package proxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/netutil"
	"github.com/amalshaji/portr/internal/utils"
	"github.com/charmbracelet/log"
)

type Proxy struct {
	config    *config.Config
	routes    map[string][]string // subdomain -> list of backends (host:port)
	rrIdx     map[string]int      // round-robin index per subdomain
	lock      sync.RWMutex
	server    *http.Server
	transport *http.Transport
	tunnel    TunnelBackend
	requests  *netutil.Limits
	teams     map[string]uint // subdomain -> team of its backends

	drops    drops
	waiting  waitingRoom
	stopping chan struct{} // closed when the server shuts down
	stopOnce sync.Once

	// Visitors decides who may open a tunnel. Nil lets everyone in.
	Visitors Visitors
	// Domains knows the addresses that customers brought. Nil serves none.
	Domains CustomDomains
}

// CertificateCheckPath is where the web server in front of Portr asks, with
// ?domain=, whether it may get a certificate for a name.
const CertificateCheckPath = "/_portr/certificate-check"

type CustomDomains interface {
	Find(domain string) (teamID uint, subdomain string, ok bool)
	MayHaveCertificate(ctx context.Context, domain string) (bool, error)
}

// Visitors answers a visitor who may not open the tunnel and returns nil, or
// returns the request to pass on.
type Visitors interface {
	Admit(w http.ResponseWriter, r *http.Request, subdomain string, teamID uint) (admitted *http.Request, done func())
}

type TunnelBackend interface {
	Endpoint() string
	Handler() http.Handler
	HasHTTPBackend(string) bool
	// HTTPReady reports whether a client of the subdomain can take a request now.
	HTTPReady(string) bool
	HTTPTeam(string) (uint, bool)
	// OnHTTPEnd sets what to call when the last client of a subdomain is gone.
	// dropped is false if the tunnel was stopped on purpose.
	OnHTTPEnd(func(subdomain string, teamID uint, dropped bool))
	ServeHTTPStream(string, http.ResponseWriter, *http.Request)
}

func (p *Proxy) GetServerAddr() string {
	return ":" + fmt.Sprint(p.config.Proxy.Port)
}

func New(config *config.Config) *Proxy {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          256,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	p := &Proxy{
		config:    config,
		routes:    make(map[string][]string),
		rrIdx:     make(map[string]int),
		teams:     make(map[string]uint),
		transport: transport,
		requests:  netutil.NewLimits("requests at once", config.MaxHTTPRequests),
		stopping:  make(chan struct{}),
	}
	p.server = &http.Server{
		Addr:              p.GetServerAddr(),
		Handler:           p,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	return p
}

func (p *Proxy) SetTunnelBackend(backend TunnelBackend) {
	p.tunnel = backend
	backend.OnHTTPEnd(p.drops.ended)
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p.tunnel != nil && r.URL.Path == p.tunnel.Endpoint() {
		p.tunnel.Handler().ServeHTTP(w, r)
		return
	}
	p.handleRequest(w, r)
}

// SetTeam records whose tunnel serves a subdomain, until its last backend goes.
func (p *Proxy) SetTeam(subdomain string, teamID uint) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.teams[subdomain] = teamID
}

func (p *Proxy) teamOf(subdomain string) (uint, bool) {
	if p.tunnel != nil {
		if teamID, ok := p.tunnel.HTTPTeam(subdomain); ok {
			return teamID, true
		}
	}
	p.lock.RLock()
	defer p.lock.RUnlock()
	teamID, ok := p.teams[subdomain]
	return teamID, ok
}

// AddBackend adds a backend to a subdomain, creating the subdomain entry if needed.
func (p *Proxy) AddBackend(src, dst string) error {
	p.lock.Lock()
	defer p.lock.Unlock()

	list, ok := p.routes[src]
	if !ok {
		p.routes[src] = []string{dst}
		p.rrIdx[src] = 0
		return nil
	}
	// Prevent duplicate backend entries
	if slices.Contains(list, dst) {
		return nil
	}
	p.routes[src] = append(list, dst)
	return nil
}

// RemoveBackend removes a single backend from a subdomain. If it is the last
// backend, the subdomain is removed. dropped says that nobody asked for it, so
// the backend may soon be back.
func (p *Proxy) RemoveBackend(src, dst string, dropped bool) error {
	p.lock.Lock()
	defer p.lock.Unlock()

	list, ok := p.routes[src]
	if !ok {
		return fmt.Errorf("route not found")
	}
	idx := -1
	for i, b := range list {
		if b == dst {
			idx = i
			break
		}
	}
	if idx == -1 {
		return fmt.Errorf("backend not found")
	}
	list = append(list[:idx], list[idx+1:]...)
	if len(list) == 0 {
		p.drops.ended(src, p.teams[src], dropped)
		delete(p.routes, src)
		delete(p.rrIdx, src)
		delete(p.teams, src)
		return nil
	}
	p.routes[src] = list
	// Keep rrIdx within bounds
	if p.rrIdx[src] >= len(list) {
		p.rrIdx[src] = 0
	}
	return nil
}

func unregisteredSubdomainError(w http.ResponseWriter, subdomain string) {
	w.Header().Set("X-Portr-Error", "true")
	w.Header().Set("X-Portr-Error-Reason", "unregistered-subdomain")
	w.WriteHeader(http.StatusNotFound)
	w.Write([]byte(utils.UnregisteredSubdomain(subdomain)))
}

// noTunnelOnDomainError is for visitors of a customer's own address. They don't
// need to know which subdomain is behind it.
func noTunnelOnDomainError(w http.ResponseWriter) {
	w.Header().Set("X-Portr-Error", "true")
	w.Header().Set("X-Portr-Error-Reason", "unregistered-subdomain")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(utils.NoticePage("Nothing is open here right now", "The tunnel for this address is not running.", "", "")))
}

const (
	websiteURL = "https://portr.dev"
	docsURL    = websiteURL + "/docs"
)

// serveRoot answers on the tunnel domain itself, which is not a tunnel.
func (p *Proxy) serveRoot(w http.ResponseWriter, r *http.Request) {
	if p.config.Admin.Hosted {
		http.Redirect(w, r, websiteURL, http.StatusFound)
		return
	}
	// Anything but opening the page is meant for a tunnel, so it must not look
	// like it worked.
	status := http.StatusNotFound
	if r.URL.Path == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		status = http.StatusOK
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(utils.NoticePage("This is a Portr tunnel server", "Tunnels run on subdomains of this address.", docsURL, "Read the docs")))
}

func connectionLostError(w http.ResponseWriter) {
	w.Header().Set("X-Portr-Error", "true")
	w.Header().Set("X-Portr-Error-Reason", "connection-lost")
	w.WriteHeader(http.StatusServiceUnavailable)
	w.Write([]byte(utils.ConnectionLost()))
}

func tooManyRequestsError(w http.ResponseWriter) {
	w.Header().Set("X-Portr-Error", "true")
	w.Header().Set("X-Portr-Error-Reason", "tunnel-busy")
	w.Header().Set("Retry-After", "1")
	http.Error(w, "This tunnel is handling too many requests. Try again in a moment.", http.StatusServiceUnavailable)
}

func (p *Proxy) handleRequest(w http.ResponseWriter, r *http.Request) {
	if strings.EqualFold(r.Host, p.config.TunnelDomain) {
		p.serveRoot(w, r)
		return
	}
	subdomain, ok := p.config.TunnelSubdomain(r.Host)
	var customTeam uint
	isCustom := false
	if !ok {
		if p.Domains != nil {
			customTeam, subdomain, isCustom = p.Domains.Find(hostname(r.Host))
		}
		if !isCustom {
			if p.isCertificateCheck(r) {
				p.checkCertificate(w, r)
				return
			}
			unregisteredSubdomainError(w, r.Host)
			return
		}
	}

	var release func()
	if r.Header.Get("X-Portr-Ping-Request") != "true" {
		var result waitResult
		r, release, result = p.awaitTunnel(w, r, subdomain, customTeam)
		switch result {
		case waitBusy:
			tooManyRequestsError(w)
			return
		case waitTryAgain:
			reconnectingError(w)
			return
		case waitVisitorLeft:
			return
		}
		if release != nil {
			defer release()
		}
	}

	// Only names with a tunnel are counted, so made-up names use no memory.
	teamID, hasTeam := p.teamOf(subdomain)
	if isCustom && (!p.hasHTTPBackend(subdomain) || !hasTeam || teamID != customTeam) {
		noTunnelOnDomainError(w)
		return
	}
	if !p.hasHTTPBackend(subdomain) {
		unregisteredSubdomainError(w, subdomain)
		return
	}
	if r.Header.Get("X-Portr-Ping-Request") == "true" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if p.Visitors != nil {
		if !hasTeam {
			unregisteredSubdomainError(w, subdomain)
			return
		}
		admitted, done := p.Visitors.Admit(w, r, subdomain, teamID)
		if admitted == nil {
			return
		}
		defer done()
		r = admitted
	}
	if release == nil {
		if release, ok = p.requests.Acquire(subdomain); !ok {
			tooManyRequestsError(w)
			return
		}
		defer release()
	}

	if p.tunnel != nil && p.tunnel.HasHTTPBackend(subdomain) {
		enableFullDuplex(w)
		p.tunnel.ServeHTTPStream(subdomain, w, r)
		return
	}

	backends, err := p.nextBackends(subdomain, 3)
	if err != nil {
		unregisteredSubdomainError(w, subdomain)
		return
	}
	if isUpgradeRequest(r) || !isReplaySafe(r) {
		backends = backends[:1]
	}

	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: backends[0]})
	proxy.Transport = &backendTransport{
		base:      p.transport,
		backends:  backends,
		subdomain: subdomain,
	}
	proxy.ErrorHandler = func(res http.ResponseWriter, _ *http.Request, err error) {
		if !errors.Is(err, io.EOF) {
			log.Error("Error from proxy", "error", err, "subdomain", subdomain)
		}
		connectionLostError(res)
	}
	enableFullDuplex(w)
	proxy.ServeHTTP(w, r)
}

// hostname returns the name in a Host header, as custom domains are saved.
func hostname(host string) string {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

// isCertificateCheck reports whether the web server on this machine asks, and
// not a visitor. Visitors' requests arrive with a header that it adds.
func (p *Proxy) isCertificateCheck(r *http.Request) bool {
	return p.Domains != nil && r.Method == http.MethodGet && r.URL.Path == CertificateCheckPath &&
		len(r.Header["X-Forwarded-For"]) == 0 && !p.isOwnName(r.Host)
}

// isOwnName reports whether Portr itself is reached at host.
func (p *Proxy) isOwnName(host string) bool {
	_, isTunnel := p.config.TunnelSubdomain(host)
	return isTunnel || strings.EqualFold(host, p.config.Domain) || strings.EqualFold(host, p.config.TunnelDomain)
}

func (p *Proxy) checkCertificate(w http.ResponseWriter, r *http.Request) {
	name := strings.ToLower(r.URL.Query().Get("domain"))
	if name == "" || p.isOwnName(name) {
		http.Error(w, "not a custom domain", http.StatusForbidden)
		return
	}
	allowed, err := p.Domains.MayHaveCertificate(r.Context(), name)
	switch {
	case err != nil:
		log.Error("Failed to check whether a domain may have a certificate", "domain", name, "error", err)
		http.Error(w, "try again later", http.StatusServiceUnavailable)
	case !allowed:
		http.Error(w, "not a custom domain", http.StatusForbidden)
	default:
		w.WriteHeader(http.StatusOK)
	}
}

// enableFullDuplex keeps the request body open after the response starts.
// Otherwise net/http closes it, and if the proxy has not seen the end of the
// body yet, it drops the backend connection and the response is cut off.
func enableFullDuplex(w http.ResponseWriter) {
	// Writers without support keep the default behavior.
	_ = http.NewResponseController(w).EnableFullDuplex()
}

func (p *Proxy) hasHTTPBackend(subdomain string) bool {
	if p.tunnel != nil && p.tunnel.HasHTTPBackend(subdomain) {
		return true
	}
	p.lock.RLock()
	defer p.lock.RUnlock()
	return len(p.routes[subdomain]) > 0
}

func (p *Proxy) nextBackends(src string, limit int) ([]string, error) {
	p.lock.Lock()
	defer p.lock.Unlock()

	list := p.routes[src]
	if len(list) == 0 {
		return nil, fmt.Errorf("route not found")
	}
	if limit > len(list) {
		limit = len(list)
	}

	start := p.rrIdx[src] % len(list)
	result := make([]string, 0, limit)
	for offset := 0; offset < limit; offset++ {
		result = append(result, list[(start+offset)%len(list)])
	}
	p.rrIdx[src] = (start + 1) % len(list)
	return result, nil
}

func isReplaySafe(r *http.Request) bool {
	if r.Body != nil && r.Body != http.NoBody {
		return false
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

type backendTransport struct {
	base      http.RoundTripper
	backends  []string
	subdomain string
}

func (t *backendTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	var lastErr error
	for attempt, backend := range t.backends {
		outbound := request.Clone(request.Context())
		outboundURL := *request.URL
		outboundURL.Scheme = "http"
		outboundURL.Host = backend
		outbound.URL = &outboundURL

		response, err := t.base.RoundTrip(outbound)
		if err == nil {
			return response, nil
		}
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		lastErr = err
		log.Warn("Tunnel backend transport failed", "error", err, "subdomain", t.subdomain, "backend", backend, "attempt", attempt+1)
		if request.Context().Err() != nil {
			break
		}
	}
	return nil, lastErr
}

func isUpgradeRequest(request *http.Request) bool {
	if request.Header.Get("Upgrade") == "" {
		return false
	}
	for _, token := range strings.Split(request.Header.Get("Connection"), ",") {
		if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
			return true
		}
	}
	return false
}

func (p *Proxy) Start() {
	log.Info("Starting proxy server", "port", p.GetServerAddr())

	if err := p.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal("Failed to start proxy server", "error", err)
	}
}

// drainTimeout leaves in-flight requests time to finish while the whole
// shutdown stays under the 10 seconds Docker waits before killing the process.
const drainTimeout = 5 * time.Second

func (p *Proxy) Shutdown(ctx context.Context) {
	p.stopOnce.Do(func() { close(p.stopping) })
	ctx, cancel := context.WithTimeout(ctx, drainTimeout)
	defer cancel()

	if err := p.server.Shutdown(ctx); err != nil {
		log.Warn("Closing requests that did not finish in time", "error", err)
		_ = p.server.Close()
	}
	p.transport.CloseIdleConnections()

	log.Info("Stopped proxy server")
}
