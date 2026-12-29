package tunneltransport

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/amalshaji/portr/internal/client/db"
	config "github.com/amalshaji/portr/internal/clientconfig"
	"github.com/amalshaji/portr/internal/utils"
	"github.com/charmbracelet/log"
	"github.com/go-resty/resty/v2"
	"gorm.io/datatypes"

	"github.com/amalshaji/portr/internal/client/tui"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/oklog/ulid/v2"
)

var (
	ErrLocalSetupIncomplete = fmt.Errorf("local setup incomplete")
	ErrReservedSubdomain    = errors.New("This is a reserved subdomain")
	errClientShuttingDown   = errors.New("client is shutting down")
	newRestyClient          = resty.New
	tunnelStartTimeout      = 20 * time.Second
)

type Client struct {
	config          config.ClientConfig
	db              *db.Db
	transport       tunnelSession
	connect         connectSession
	tui             *tea.Program
	fatal           func(error)
	eventHandler    func(Event)
	recorder        *captureRecorder
	mu              sync.RWMutex
	connections     sync.WaitGroup
	shutdown        int32
	tuiActive       int32
	lifecycleCancel context.CancelFunc
	lifecycleDone   chan struct{}
	localMu         sync.Mutex
	localTransports map[localTarget]*http.Transport
	// localRootCAs overrides the system roots for https targets; tests only.
	localRootCAs *x509.CertPool
}

func (s *Client) setTUIActive(active bool) {
	if s.tui == nil {
		return
	}

	next := int32(0)
	delta := -1
	if active {
		next = 1
		delta = 1
	}
	if atomic.SwapInt32(&s.tuiActive, next) == next {
		return
	}

	cfg := s.ConfigSnapshot()
	s.tui.Send(tui.UpdateConnCountMsg{Port: cfg.Tunnel.StatusKey(), Delta: delta})
}

type EventType string

const (
	EventStarted     EventType = "started"
	EventStopped     EventType = "stopped"
	EventUnhealthy   EventType = "unhealthy"
	EventReconnected EventType = "reconnected"
	EventFailed      EventType = "failed"
)

type Event struct {
	Type       EventType     `json:"type"`
	Tunnel     config.Tunnel `json:"tunnel"`
	TunnelAddr string        `json:"tunnel_addr"`
	Error      string        `json:"error,omitempty"`
	At         time.Time     `json:"at"`
}

func New(config config.ClientConfig, db *db.Db, tui *tea.Program, fatal func(error)) *Client {
	return &Client{
		config:  config,
		db:      db,
		tui:     tui,
		fatal:   fatal,
		connect: connectorFor(config.Transport),
	}
}

func (s *Client) SetEventHandler(handler func(Event)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.eventHandler = handler
}

func (s *Client) ConfigSnapshot() config.ClientConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.config
}

func (s *Client) emitEvent(eventType EventType, err error) {
	s.mu.RLock()
	handler := s.eventHandler
	cfg := s.config
	s.mu.RUnlock()

	if handler == nil {
		return
	}

	event := Event{
		Type:       eventType,
		Tunnel:     cfg.Tunnel,
		TunnelAddr: cfg.GetTunnelAddr(),
		At:         time.Now().UTC(),
	}
	if err != nil {
		event.Error = err.Error()
	}
	handler(event)
}

func (s *Client) reportFatal(err error) {
	if err == nil {
		return
	}

	s.emitEvent(EventFailed, err)

	if s.fatal != nil {
		s.fatal(err)
		return
	}

	log.Error("Tunnel worker failed", "error", err, "address", s.config.GetTunnelAddr())
}

func (s *Client) recoverPanic(scope string) {
	if r := recover(); r != nil {
		s.reportFatal(fmt.Errorf("%s panic: %v", scope, r))
	}
}

func (s *Client) goSafe(scope string, fn func()) {
	go func() {
		defer s.recoverPanic(scope)
		fn()
	}()
}

func (s *Client) runConnection(scope string, fn func()) {
	s.connections.Add(1)
	s.goSafe(scope, func() {
		defer s.connections.Done()
		fn()
	})
}

func (s *Client) closeTransport() error {
	s.mu.Lock()
	transport := s.transport
	s.transport = nil
	s.mu.Unlock()
	if transport == nil {
		return nil
	}
	return stopSession(transport)
}

// refusedError is an answer from the portr server that retrying is unlikely to
// change, such as a revoked secret key. During an outage a load balancer may
// answer with the same status codes, but without portr's error message.
type refusedError struct{ error }

func (e refusedError) Unwrap() error { return e.error }

// pausedError is a refusal that ends without a change on this computer: the
// next data period starts, the team pays, or its suspension is lifted.
type pausedError struct{ error }

func (e pausedError) Unwrap() error { return e.error }

func isPause(code string) bool {
	return code == "data_limit" || code == "no_plan" || code == "team_suspended"
}

func isRefusal(status int) bool {
	switch status {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict:
		return true
	default:
		return false
	}
}

func CreateNewConnection(cfg config.ClientConfig) (config.ClientConfig, error) {
	return CreateNewConnectionWithContext(context.Background(), cfg)
}

// CreateNewConnectionWithContext requests a tunnel from the server and returns
// cfg with the connection's ID and public address filled in.
func CreateNewConnectionWithContext(ctx context.Context, cfg config.ClientConfig) (config.ClientConfig, error) {
	client := newRestyClient().SetTimeout(10 * time.Second)
	var reqErr struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	}
	var response struct {
		ConnectionId string   `json:"connection_id"`
		TunnelURL    string   `json:"tunnel_url"`
		TunnelHost   string   `json:"tunnel_host"`
		CustomURLs   []string `json:"custom_urls"`
	}

	payload := map[string]any{
		"connection_type": string(cfg.Tunnel.Type.WireType()),
		"secret_key":      cfg.SecretKey,
		"subdomain":       nil,
	}
	// Servers that don't know it start a new connection.
	if cfg.PreviousConnectionID != "" {
		payload["previous_connection_id"] = cfg.PreviousConnectionID
	}
	request := client.R().
		SetError(&reqErr).
		SetResult(&response)

	if cfg.Tunnel.Type.IsHTTPLike() {
		payload["subdomain"] = cfg.Tunnel.Subdomain
	}

	resp, err := request.SetContext(ctx).SetBody(payload).Post(cfg.GetServerAddr() + "/api/v1/connections/")

	if err != nil {
		return cfg, err
	}

	if resp.StatusCode() != 200 {
		if reqErr.Code == "reserved_subdomain" {
			return cfg, refusedError{ErrReservedSubdomain}
		}
		refused := reqErr.Message != "" && isRefusal(resp.StatusCode())
		if reqErr.Message == "" {
			reqErr.Message = resp.Status()
		}
		err := fmt.Errorf("server error: %s", reqErr.Message)
		if refused && isPause(reqErr.Code) {
			return cfg, refusedError{pausedError{err}}
		}
		if refused {
			return cfg, refusedError{err}
		}
		return cfg, err
	}
	cfg.ConnectionID = response.ConnectionId
	// Servers released before the tunnel domain setting send no address; the
	// client then uses its own tunnel_url, as it does for a local server.
	if !cfg.UseLocalHost {
		cfg.PublicURL, cfg.PublicHost, cfg.CustomURLs = response.TunnelURL, response.TunnelHost, response.CustomURLs
	}
	return cfg, nil
}

func (s *Client) createNewConnection(ctx context.Context) (string, error) {
	cfg := s.ConfigSnapshot()
	if cfg.ConnectionID != "" {
		return cfg.ConnectionID, nil
	}
	created, err := CreateNewConnectionWithContext(ctx, cfg)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.config.PublicURL, s.config.PublicHost, s.config.CustomURLs = created.PublicURL, created.PublicHost, created.CustomURLs
	s.config.PreviousConnectionID = created.ConnectionID
	s.mu.Unlock()
	return created.ConnectionID, nil
}

func (s *Client) httpTunnel(src net.Conn, localEndpoint string) {
	s.httpTunnelReverseProxy(src, localEndpoint)
}

func writeLocalServerUnavailable(writer io.Writer, localEndpoint string) error {
	return writeLocalError(writer, "local-server-not-online", utils.LocalServerNotOnline(localEndpoint))
}

func writeLocalTLSError(writer io.Writer) error {
	return writeLocalError(writer, "local-tls-error", utils.LocalTLSError())
}

func writeLocalError(writer io.Writer, reason, page string) error {
	htmlContent := []byte(page)
	response := &http.Response{
		Status:        "503 Service Unavailable",
		StatusCode:    http.StatusServiceUnavailable,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        make(http.Header),
		ContentLength: int64(len(htmlContent)),
		Body:          io.NopCloser(bytes.NewReader(htmlContent)),
	}
	response.Header.Set("Content-Type", "text/html")
	response.Header.Set("X-Portr-Error", "true")
	response.Header.Set("X-Portr-Error-Reason", reason)
	return response.Write(writer)
}

// isLocalTLSError reports whether err comes from the TLS handshake with an
// https target, as opposed to the target being unreachable.
func isLocalTLSError(err error) bool {
	var verifyErr *tls.CertificateVerificationError
	var recordErr tls.RecordHeaderError
	// crypto/tls reports an alert sent by the server as a net.OpError.
	var opErr *net.OpError
	return errors.As(err, &verifyErr) || errors.As(err, &recordErr) ||
		(errors.As(err, &opErr) && opErr.Op == "remote error")
}

type localTarget struct {
	scheme   string
	endpoint string
}

func (s *Client) localTargetFor(path, defaultEndpoint string) localTarget {
	if route := s.config.Tunnel.RouteFor(path); route != nil {
		return localTarget{scheme: route.LocalScheme(), endpoint: route.GetLocalAddr()}
	}
	return localTarget{scheme: s.config.Tunnel.LocalScheme(), endpoint: defaultEndpoint}
}

// localHTTPTransport returns the transport shared by every tunnel stream, so
// connections to the local server are reused across streams and requests.
func (s *Client) localHTTPTransport(target localTarget) *http.Transport {
	s.localMu.Lock()
	defer s.localMu.Unlock()
	if transport, ok := s.localTransports[target]; ok {
		return transport
	}
	// The dial is pinned to the local endpoint, so a proxy CONNECT cannot work
	// for https targets.
	proxy := http.ProxyFromEnvironment
	if target.scheme == "https" {
		proxy = nil
	}
	transport := &http.Transport{
		Proxy:               proxy,
		ForceAttemptHTTP2:   false,
		TLSClientConfig:     s.localTLSConfig(target.endpoint),
		TLSHandshakeTimeout: 10 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			d := net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
			return d.DialContext(ctx, network, target.endpoint)
		},
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 64,
		IdleConnTimeout:     90 * time.Second,
	}
	if s.localTransports == nil {
		s.localTransports = make(map[localTarget]*http.Transport)
	}
	s.localTransports[target] = transport
	return transport
}

// localTLSConfig verifies an https target against the system roots, using the
// target's hostname for SNI.
func (s *Client) localTLSConfig(localEndpoint string) *tls.Config {
	host, _, err := net.SplitHostPort(localEndpoint)
	if err != nil {
		host = localEndpoint
	}
	return &tls.Config{ServerName: host, RootCAs: s.localRootCAs}
}

func (s *Client) closeLocalTransport() {
	s.localMu.Lock()
	defer s.localMu.Unlock()
	for _, transport := range s.localTransports {
		transport.CloseIdleConnections()
	}
}

func (s *Client) localReverseProxy(target localTarget) *httputil.ReverseProxy {
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: target.scheme, Host: target.endpoint})
	proxy.Transport = s.localHTTPTransport(target)

	hostHeader := s.config.Tunnel.ResolvedHostHeader(target.endpoint)

	defaultDirector := proxy.Director
	proxy.Director = func(request *http.Request) {
		host := request.Host
		if hostHeader != "" {
			host = hostHeader
		}
		defaultDirector(request)
		request.Host = host
	}

	proxy.ModifyResponse = func(response *http.Response) error {
		logData, ok := response.Request.Context().Value(requestLogContextKey{}).(*requestLogData)
		if !ok || logData == nil || logData.request == nil {
			return nil
		}

		responseSnapshot := *response
		responseSnapshot.Header = response.Header.Clone()
		responseSnapshot.Body = nil
		responseSnapshot.Request = nil
		responseCapture := &bodyCapture{}
		response.Body = &capturingReadCloser{
			ReadCloser: response.Body,
			capture:    responseCapture,
			onDone: func() {
				durationMs := time.Since(logData.startTime).Milliseconds()
				s.submitCapture(httpCaptureTask{
					id:           logData.id,
					request:      logData.request,
					requestBody:  logData.body.Bytes(),
					response:     &responseSnapshot,
					responseBody: responseCapture.Bytes(),
					durationMs:   durationMs,
					bytesIn:      logData.body.Size(),
					bytesOut:     responseCapture.Size(),
				})
			},
		}
		return nil
	}

	proxy.ErrorHandler = func(writer http.ResponseWriter, request *http.Request, err error) {
		if s.config.Debug {
			s.logDebug("HTTP reverse proxy failed", err)
		}

		reason, htmlContent := "local-server-not-online", utils.LocalServerNotOnline(target.endpoint)
		if isLocalTLSError(err) {
			reason, htmlContent = "local-tls-error", utils.LocalTLSError()
		}
		writer.Header().Set("X-Portr-Error", "true")
		writer.Header().Set("X-Portr-Error-Reason", reason)
		writer.Header().Set("Content-Type", "text/html")
		writer.WriteHeader(http.StatusServiceUnavailable)
		_, _ = writer.Write([]byte(htmlContent))
	}

	return proxy
}

func (s *Client) httpTunnelReverseProxy(src net.Conn, localEndpoint string) {
	defer src.Close()

	authGate := newBasicAuthGate(s.config.Tunnel.ResolvedBasicAuth())

	handler := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-Portr-Ping-Request") == "true" {
			writer.WriteHeader(http.StatusOK)
			return
		}

		// The gate sits above the websocket branch so upgrades are covered by
		// the same check, and because writer is still an ordinary
		// ResponseWriter here rather than a hijacked connection.
		//
		// Pings stay above the gate on purpose: they never reach the local
		// server, and the portr server answers them itself whenever it has a
		// backend, so gating them would only break the reconciliation cron.
		if !authGate.allow(request) {
			s.rejectUnauthorized(writer, request)
			return
		}

		target := s.localTargetFor(request.URL.Path, localEndpoint)

		if isWebSocketUpgrade(request) {
			hijacker, ok := writer.(http.Hijacker)
			if !ok {
				http.Error(writer, "websocket proxy unsupported", http.StatusInternalServerError)
				return
			}

			conn, rw, err := hijacker.Hijack()
			if err != nil {
				if s.config.Debug {
					s.logDebug("Failed to hijack websocket connection", err)
				}
				return
			}
			defer conn.Close()

			if err := s.handleWebSocketRequest(conn, rw.Reader, rw.Writer, request, target); err != nil && s.config.Debug {
				s.logDebug("Failed to proxy websocket request", err)
			}
			return
		}

		requestForLog := cloneRequestForLog(request)

		requestCapture := &bodyCapture{}
		if request.Body != nil {
			request.Body = &capturingReadCloser{
				ReadCloser: request.Body,
				capture:    requestCapture,
				onDone:     func() {},
			}
		}

		logCtx := context.WithValue(request.Context(), requestLogContextKey{}, &requestLogData{
			id:        ulid.Make().String(),
			request:   requestForLog,
			body:      requestCapture,
			startTime: time.Now(),
		})

		// Without this, net/http closes the request body once the response
		// starts. If the proxy has not seen the end of the body yet, it drops
		// the local connection and the response is cut off.
		_ = http.NewResponseController(writer).EnableFullDuplex()
		request = request.WithContext(logCtx)
		if s.config.DisableCompression {
			s.localReverseProxy(target).ServeHTTP(writer, request)
			return
		}
		compressing := newCompressingWriter(writer, request)
		s.localReverseProxy(target).ServeHTTP(compressing, request)
		// Not deferred: when a response is cut off the proxy panics, and the
		// body must stay unfinished.
		compressing.finish()
	})

	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
	}

	listener := &singleConnListener{conn: src}
	err := server.Serve(listener)
	if err != nil && err != net.ErrClosed {
		if s.config.Debug {
			s.logDebug("Reverse proxy tunnel closed with error", err)
		}
	}
}

// redactHeaderValues expects the tunnel's resolved redaction list; see
// Config.ClientConfigForTunnel.
func redactHeaderValues(headers http.Header, redactNames []string) map[string][]string {
	redactSet := make(map[string]struct{}, len(redactNames))
	for _, name := range redactNames {
		redactSet[strings.ToLower(name)] = struct{}{}
	}

	redacted := make(map[string][]string, len(headers))
	for key, values := range headers {
		copiedValues := make([]string, len(values))
		if _, ok := redactSet[strings.ToLower(key)]; ok {
			for i := range copiedValues {
				copiedValues[i] = "[redacted]"
			}
		} else {
			copy(copiedValues, values)
		}
		redacted[key] = copiedValues
	}

	return redacted
}

func (s *Client) logHttpRequest(
	id string,
	request *http.Request,
	requestBody []byte,
	response *http.Response,
	responseBody []byte,
	durationMs int64,
) {
	s.logHttpRequestSized(
		id,
		request,
		requestBody,
		response,
		responseBody,
		durationMs,
		int64(len(requestBody)),
		int64(len(responseBody)),
	)
}

func (s *Client) logHttpRequestSized(
	id string,
	request *http.Request,
	requestBody []byte,
	response *http.Response,
	responseBody []byte,
	durationMs int64,
	bytesIn int64,
	bytesOut int64,
) {
	if !s.requestLoggingEnabled() {
		return
	}

	if request.Header.Get("X-Portr-Ping-Request") == "true" {
		return
	}

	var replayedRequestId string
	var isReplayedRequest bool
	if replayedHeader := request.Header.Values("X-Portr-Replayed-Request-Id"); len(replayedHeader) > 0 {
		replayedRequestId = replayedHeader[0]
		isReplayedRequest = true
	}

	requestHeaders := redactHeaderValues(request.Header, s.config.RedactHeaders)
	delete(requestHeaders, "X-Portr-Replayed-Request-Id")

	requestHeadersBytes, err := json.Marshal(requestHeaders)
	if err != nil {
		if s.config.Debug {
			s.logDebug("Failed to marshal request headers", err)
		}
		return
	}

	responseHeaders := redactHeaderValues(response.Header, s.config.RedactHeaders)

	responseHeadersBytes, err := json.Marshal(responseHeaders)
	if err != nil {
		if s.config.Debug {
			s.logDebug("Failed to marshal request headers", err)
		}
		return
	}

	req := db.Request{
		ID:                 id,
		Host:               request.Host,
		Url:                request.URL.String(),
		Subdomain:          s.config.Tunnel.Subdomain,
		Localport:          s.config.Tunnel.Port,
		Method:             request.Method,
		Headers:            datatypes.JSON(requestHeadersBytes),
		Body:               requestBody,
		ResponseHeaders:    datatypes.JSON(responseHeadersBytes),
		ResponseBody:       responseBody,
		ResponseStatusCode: response.StatusCode,
		LoggedAt:           time.Now().UTC(),
		IsReplayed:         isReplayedRequest,
		ParentID:           replayedRequestId,
		DurationMs:         durationMs,
		BytesIn:            bytesIn,
		BytesOut:           bytesOut,
		Protocol:           request.Proto,
	}
	result := s.db.Conn.Create(&req)
	if result.Error != nil {
		if s.config.Debug {
			s.logDebug("Failed to log request", result.Error)
		}
		return
	}

	tunnelName := s.config.Tunnel.DisplayName()

	if s.tui != nil {
		s.tui.Send(tui.AddLogMsg{
			Time:   req.LoggedAt.Local().Format("15:04:05"),
			Name:   tunnelName,
			Method: req.Method,
			Status: req.ResponseStatusCode,
			URL:    req.Url,
		})
	} else if !s.config.DisableTerminalLogs {
		fmt.Printf("[%s] %s %s → %d\n",
			req.LoggedAt.Local().Format("15:04:05"),
			req.Method,
			req.Url,
			req.ResponseStatusCode)
	}
}

func (s *Client) tcpTunnel(src, dst net.Conn) {
	defer func() {
		_ = src.Close()
		_ = dst.Close()
	}()

	results := make(chan error, 2)
	copyDirection := func(target, source net.Conn) {
		_, err := io.Copy(target, source)
		if closeWriter, ok := target.(interface{ CloseWrite() error }); ok {
			_ = closeWriter.CloseWrite()
		}
		results <- err
	}

	go copyDirection(dst, src)
	go copyDirection(src, dst)

	firstErr := <-results
	if firstErr != nil && !errors.Is(firstErr, net.ErrClosed) {
		_ = src.Close()
		_ = dst.Close()
	}
	<-results
}
