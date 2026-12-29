package sshd

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/amalshaji/portr/internal/constants"
	"github.com/charmbracelet/log"

	"github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/keylock"
	"github.com/amalshaji/portr/internal/server/netutil"
	"github.com/amalshaji/portr/internal/server/proxy"
	"github.com/amalshaji/portr/internal/server/service"
	"github.com/gliderlabs/ssh"
	gossh "golang.org/x/crypto/ssh"
)

type SshServer struct {
	config      *config.SshConfig
	proxy       *proxy.Proxy
	service     *service.Service
	serverMu    sync.Mutex
	server      *ssh.Server
	transitions *keylock.Locks // orders a connection's status writes
	leaseMu     sync.Mutex
	forwards    map[string]map[string]forwardLease // connection ID -> backend -> lease
	sessions    sync.Map                           // ssh.Context -> *db.Connection

	loginTimeout time.Duration
	tcpLimits    *netutil.Limits
}

type forwardLease struct {
	connectionType string
	subdomain      string
}

type reservedConnectionContextKey struct{}

type loginTimerContextKey struct{}

// stoppedContextKey marks a client whose tunnel ends on purpose.
type stoppedContextKey struct{}

// defaultLoginTimeout bounds how long a client may take to log in, so half-open
// connections cannot pile up.
const defaultLoginTimeout = 30 * time.Second

func New(config *config.SshConfig, proxy *proxy.Proxy, service *service.Service) *SshServer {
	return &SshServer{
		config:      config,
		proxy:       proxy,
		service:     service,
		transitions: keylock.New(),
		forwards:    make(map[string]map[string]forwardLease),

		loginTimeout: defaultLoginTimeout,
		tcpLimits:    netutil.NewLimits("open TCP connections", config.MaxTCPConnections),
	}
}

func (s *SshServer) GetServerAddr() string {
	return ":" + fmt.Sprint(s.config.Port)
}

func (s *SshServer) GetReservedConnectionFromSshContext(ctx ssh.Context) (*db.Connection, error) {
	if cached, ok := ctx.Value(reservedConnectionContextKey{}).(*db.Connection); ok && cached != nil {
		return cached, nil
	}
	reservedConnection, err := s.authenticateConnection(ctx)
	if err != nil {
		return nil, err
	}
	ctx.SetValue(reservedConnectionContextKey{}, reservedConnection)
	return reservedConnection, nil
}

func (s *SshServer) authenticateConnection(ctx ssh.Context) (*db.Connection, error) {
	connectionID, secretKey, err := connectionCredentials(ctx)
	if err != nil {
		return nil, err
	}

	reservedConnection, err := s.service.GetReservedConnectionById(ctx, connectionID)
	if err != nil {
		log.Error("Failed to get reserved connection", "error", err)
		return nil, fmt.Errorf("failed to get reserved connection")
	}

	if reservedConnection.CreatedBy.SecretKey != secretKey {
		log.Error("Connection not created by the user", "connection_id", connectionID)
		return nil, fmt.Errorf("connection not created by the user")
	}

	return reservedConnection, nil
}

func connectionCredentials(ctx ssh.Context) (string, string, error) {
	userSplit := strings.SplitN(ctx.User(), ":", 2)
	if len(userSplit) != 2 {
		return "", "", fmt.Errorf("invalid user format")
	}
	return userSplit[0], userSplit[1], nil
}

// httpListenHost keeps HTTP tunnels reachable for the proxy only, which decides
// who may open them.
const httpListenHost = "127.0.0.1"

func (s *SshServer) listenHost(ctx ssh.Context, requested string) (string, error) {
	connection, err := s.GetReservedConnectionFromSshContext(ctx)
	if err != nil {
		return "", err
	}
	if connection.Type == string(constants.Http) {
		return httpListenHost, nil
	}
	return requested, nil
}

func (s *SshServer) activateForward(ctx ssh.Context, host string, port uint32) error {
	reservedConnection, err := s.GetReservedConnectionFromSshContext(ctx)
	if err != nil {
		return err
	}

	backend := forwardKey(host, port)
	lease := forwardLease{connectionType: reservedConnection.Type}
	switch reservedConnection.Type {
	case string(constants.Tcp):
	case string(constants.Http):
		if reservedConnection.Subdomain == nil || *reservedConnection.Subdomain == "" {
			return fmt.Errorf("http connection has no subdomain")
		}
		lease.subdomain = *reservedConnection.Subdomain
	default:
		return fmt.Errorf("unsupported connection type %q", reservedConnection.Type)
	}

	connectionID := reservedConnection.ID
	if reservedConnection.Reconnecting {
		s.closeLostSessions(ctx, connectionID)
		reservedConnection.Reconnecting = false
	}
	defer s.transitions.Lock(connectionID)()

	active := s.leases(connectionID)
	if _, exists := active[backend]; exists {
		return nil
	}
	if reservedConnection.Type == string(constants.Tcp) {
		if len(active) > 0 {
			return fmt.Errorf("tcp connection already has an active forward")
		}
		if err := s.service.MarkTCPConnectionAsActive(ctx, connectionID, port); err != nil {
			return err
		}
	} else {
		// Claim the subdomain in the database before routing visitors to it.
		if len(active) == 0 {
			if err := s.service.MarkConnectionAsActive(ctx, connectionID); err != nil {
				return err
			}
		}
		s.proxy.SetTeam(lease.subdomain, uint(reservedConnection.CreatedBy.TeamID))
		if err := s.proxy.AddBackend(lease.subdomain, backend); err != nil {
			if len(active) == 0 {
				s.markClosed(connectionID)
			}
			return err
		}
	}

	s.leaseMu.Lock()
	defer s.leaseMu.Unlock()
	if s.forwards[connectionID] == nil {
		s.forwards[connectionID] = make(map[string]forwardLease)
	}
	s.forwards[connectionID][backend] = lease
	return nil
}

// admitVisitor applies the limit on TCP tunnels. Connections of an HTTP tunnel
// come from the proxy, which limits requests instead.
func (s *SshServer) admitVisitor(ctx ssh.Context) (release func(), ok bool) {
	connection, err := s.GetReservedConnectionFromSshContext(ctx)
	if err != nil {
		return nil, false
	}
	if connection.Type != string(constants.Tcp) {
		return func() {}, true
	}
	return s.tcpLimits.Acquire(connection.ID)
}

func (s *SshServer) leases(connectionID string) map[string]forwardLease {
	s.leaseMu.Lock()
	defer s.leaseMu.Unlock()
	return maps.Clone(s.forwards[connectionID])
}

func (s *SshServer) closeForward(ctx ssh.Context, host string, port uint32) {
	connectionID, _, err := connectionCredentials(ctx)
	if err != nil {
		return
	}
	backend := forwardKey(host, port)
	defer s.transitions.Lock(connectionID)()

	s.leaseMu.Lock()
	lease, exists := s.forwards[connectionID][backend]
	delete(s.forwards[connectionID], backend)
	remaining := len(s.forwards[connectionID])
	if remaining == 0 {
		delete(s.forwards, connectionID)
	}
	s.leaseMu.Unlock()
	if !exists {
		return
	}

	if lease.connectionType != string(constants.Tcp) {
		if err := s.proxy.RemoveBackend(lease.subdomain, backend, ctx.Value(stoppedContextKey{}) == nil); err != nil {
			log.Error("Failed to remove tunnel backend", "connection_id", connectionID, "backend", backend, "error", err)
		}
	}
	if remaining == 0 {
		s.markClosed(connectionID)
	}
}

// ReconcileConnection marks the connection closed unless a forward still
// serves it.
func (s *SshServer) ReconcileConnection(connectionID string) {
	if len(s.leases(connectionID)) > 0 {
		return
	}
	defer s.transitions.Lock(connectionID)()
	// A reconnect may have activated it while this call waited for the lock.
	if len(s.leases(connectionID)) == 0 {
		s.markClosed(connectionID)
	}
}

func (s *SshServer) markClosed(connectionID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.service.MarkConnectionAsClosed(ctx, connectionID); err != nil {
		log.Error("Failed to mark connection as closed", "connection_id", connectionID, "error", err)
	}
}

func (s *SshServer) Start() {
	srv := s.Build()

	hostKeyOption, err := loadHostKey(s.config.HostKey)
	if err != nil {
		log.Fatal("Failed to load host key", "error", err)
	}
	if hostKeyOption != nil {
		hostKeyOption(srv)
	} else {
		log.Warn("PORTR_SSH_HOST_KEY is not set; using an ephemeral SSH host key that changes on every restart. Clients that verify host keys will reject this server after a restart.")
	}

	s.serverMu.Lock()
	s.server = srv
	s.serverMu.Unlock()

	log.Info("Starting SSH server", "port", s.GetServerAddr())

	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, ssh.ErrServerClosed) {
		log.Fatal("Failed to start SSH server", "error", err)
	}
}

// Shutdown closes the listener and every tunnel. Tunnels stay open until one
// side hangs up, so waiting for them to finish would only use up the time
// before the process is killed. Clients reconnect by themselves.
func (s *SshServer) Shutdown(ctx context.Context) error {
	s.serverMu.Lock()
	server := s.server
	s.serverMu.Unlock()
	if server == nil {
		return nil
	}

	if err := server.Close(); err != nil {
		log.Warn("Error closing SSH connections", "error", err)
	}
	if err := server.Shutdown(ctx); err != nil && !errors.Is(err, net.ErrClosed) {
		log.Error("Failed to stop SSH server", "error", err)
		return err
	}

	log.Info("Stopped SSH server")
	return nil
}

// Build constructs the ssh.Server with all handlers, without starting it.
func (s *SshServer) Build() *ssh.Server {
	forwardHandler := &forwardedTCPHandler{
		onBound:  s.activateForward,
		onClosed: s.closeForward,
		admit:    s.admitVisitor,

		listenHost: s.listenHost,

		keepAliveInterval: keepAliveInterval,
		keepAliveTimeout:  keepAliveTimeout,
	}

	requestHandlers := map[string]ssh.RequestHandler{
		"tcpip-forward":        forwardHandler.HandleSSHRequest,
		"cancel-tcpip-forward": forwardHandler.HandleSSHRequest,
	}

	// Respond OK to ssh application keepalive requests (global request)
	requestHandlers["keepalive@openssh.com"] = func(ssh.Context, *ssh.Server, *gossh.Request) (bool, []byte) {
		return true, nil
	}

	server := &ssh.Server{
		Addr: s.GetServerAddr(),
		Handler: ssh.Handler(func(sh ssh.Session) {
			<-sh.Context().Done()
		}),
		RequestHandlers: requestHandlers,
		ConnCallback: func(ctx ssh.Context, conn net.Conn) net.Conn {
			// A deadline on conn would not hold: the ssh library clears it on
			// every read and write.
			timer := time.AfterFunc(s.loginTimeout, func() { _ = conn.Close() })
			ctx.SetValue(loginTimerContextKey{}, timer)
			return conn
		},
		PasswordHandler: func(ctx ssh.Context, _ string) bool {
			reservedConnection, err := s.authenticateConnection(ctx)
			if err == nil {
				ctx.SetValue(reservedConnectionContextKey{}, reservedConnection)
				if timer, ok := ctx.Value(loginTimerContextKey{}).(*time.Timer); ok {
					timer.Stop()
				}
				s.trackSession(ctx, reservedConnection)
			}
			return err == nil
		},
	}

	return server
}
