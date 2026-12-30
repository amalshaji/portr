package sshd

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/amalshaji/portr/internal/server/netutil"
	"github.com/charmbracelet/log"
	sshserver "github.com/gliderlabs/ssh"
	gossh "golang.org/x/crypto/ssh"
)

const forwardedTCPChannelType = "forwarded-tcpip"

type remoteForwardRequest struct {
	BindAddr string
	BindPort uint32
}

type remoteForwardSuccess struct {
	BindPort uint32
}

type remoteForwardCancelRequest struct {
	BindAddr string
	BindPort uint32
}

type remoteForwardChannelData struct {
	DestAddr   string
	DestPort   uint32
	OriginAddr string
	OriginPort uint32
}

type boundForward struct {
	closed sync.Once
	close  func()
}

// forwardID names a forward by the address the client asked for and the client's
// connection, so that each connection only finds its own.
type forwardID struct {
	connection sshserver.Context
	address    string
}

type forwardedTCPHandler struct {
	mu       sync.Mutex
	forwards map[forwardID]*boundForward
	onBound  func(sshserver.Context, string, uint32) error
	onClosed func(sshserver.Context, string, uint32)
	// admit decides whether another visitor may connect. Nil lets everyone in.
	admit func(sshserver.Context) (release func(), ok bool)
	// listenHost picks the address to listen on. Nil uses the client's. onBound
	// and onClosed get this address.
	listenHost func(ctx sshserver.Context, requested string) (string, error)

	keepAliveInterval time.Duration
	keepAliveTimeout  time.Duration
}

// A client whose network disappeared keeps its subdomain claimed until the
// server notices, and it cannot reconnect in the meantime. TCP keepalive alone
// takes over two minutes, longer than clients retry by default.
const (
	keepAliveInterval = 15 * time.Second
	keepAliveTimeout  = 45 * time.Second
)

func (h *forwardedTCPHandler) HandleSSHRequest(ctx sshserver.Context, _ *sshserver.Server, req *gossh.Request) (bool, []byte) {
	switch req.Type {
	case "tcpip-forward":
		return h.open(ctx, req)
	case "cancel-tcpip-forward":
		return h.cancel(ctx, req)
	default:
		return false, nil
	}
}

func (h *forwardedTCPHandler) open(ctx sshserver.Context, req *gossh.Request) (bool, []byte) {
	var payload remoteForwardRequest
	if err := gossh.Unmarshal(req.Payload, &payload); err != nil {
		return false, nil
	}
	if h.onBound == nil {
		return false, []byte("port forwarding is disabled")
	}

	host := payload.BindAddr
	if h.listenHost != nil {
		var err error
		if host, err = h.listenHost(ctx, host); err != nil {
			return false, nil
		}
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(int(payload.BindPort))))
	if err != nil {
		return false, nil
	}

	_, portString, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		_ = listener.Close()
		return false, nil
	}
	port, err := strconv.ParseUint(portString, 10, 32)
	if err != nil {
		_ = listener.Close()
		return false, nil
	}
	boundPort := uint32(port)
	boundAddr := net.JoinHostPort(payload.BindAddr, portString)

	if err := h.onBound(ctx, host, boundPort); err != nil {
		_ = listener.Close()
		log.Error("Failed to register bound SSH forward", "address", boundAddr, "error", err)
		return false, nil
	}

	id := forwardID{connection: ctx, address: boundAddr}
	forward := &boundForward{}
	h.mu.Lock()
	if h.forwards == nil {
		h.forwards = make(map[forwardID]*boundForward)
	}
	h.forwards[id] = forward
	h.mu.Unlock()

	closeForward := func() {
		forward.closed.Do(func() {
			_ = listener.Close()
			h.mu.Lock()
			current := h.forwards[id]
			if current == forward {
				delete(h.forwards, id)
			}
			h.mu.Unlock()
			if current == forward && h.onClosed != nil {
				h.onClosed(ctx, host, boundPort)
			}
		})
	}
	forward.close = closeForward

	go func() {
		<-ctx.Done()
		closeForward()
	}()
	if connection, ok := ctx.Value(sshserver.ContextKeyConn).(*gossh.ServerConn); ok && h.keepAliveInterval > 0 {
		go keepAlive(ctx, connection, h.keepAliveInterval, h.keepAliveTimeout)
	}
	go h.accept(ctx, listener, payload.BindAddr, boundPort, closeForward)

	return true, gossh.Marshal(&remoteForwardSuccess{BindPort: boundPort})
}

func (h *forwardedTCPHandler) cancel(ctx sshserver.Context, req *gossh.Request) (bool, []byte) {
	var payload remoteForwardCancelRequest
	if err := gossh.Unmarshal(req.Payload, &payload); err != nil {
		return false, nil
	}

	addr := net.JoinHostPort(payload.BindAddr, strconv.Itoa(int(payload.BindPort)))
	h.mu.Lock()
	forward := h.forwards[forwardID{connection: ctx, address: addr}]
	h.mu.Unlock()
	if forward == nil {
		return true, nil
	}
	ctx.SetValue(stoppedContextKey{}, true)
	forward.close()
	return true, nil
}

func (h *forwardedTCPHandler) accept(
	ctx sshserver.Context,
	listener net.Listener,
	destAddr string,
	destPort uint32,
	closeForward func(),
) {
	defer closeForward()
	connection, ok := ctx.Value(sshserver.ContextKeyConn).(*gossh.ServerConn)
	if !ok || connection == nil {
		return
	}

	var backoff netutil.AcceptBackoff
	for {
		localConn, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// Running out of file descriptors is temporary; giving up here would
			// leave the tunnel connected but unreachable.
			log.Error("Failed to accept forwarded connection", "port", destPort, "error", err)
			if !backoff.Wait(ctx.Done()) {
				return
			}
			continue
		}
		backoff.Reset()

		originHost, originPortString, err := net.SplitHostPort(localConn.RemoteAddr().String())
		if err != nil {
			_ = localConn.Close()
			continue
		}
		originPort, err := strconv.ParseUint(originPortString, 10, 32)
		if err != nil {
			_ = localConn.Close()
			continue
		}

		payload := gossh.Marshal(&remoteForwardChannelData{
			DestAddr:   destAddr,
			DestPort:   destPort,
			OriginAddr: originHost,
			OriginPort: uint32(originPort),
		})
		release := func() {}
		if h.admit != nil {
			var ok bool
			if release, ok = h.admit(ctx); !ok {
				_ = localConn.Close()
				continue
			}
		}
		go func() {
			defer release()
			proxyForwardedConnection(connection, localConn, payload)
		}()
	}
}

type keepAliveConn interface {
	SendRequest(name string, wantReply bool, payload []byte) (bool, []byte, error)
	Close() error
}

// keepAlive closes the connection when the client leaves a request unanswered
// for timeout. A rejected request still proves the client is there.
func keepAlive(ctx context.Context, connection keepAliveConn, interval, timeout time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}

		answered := make(chan error, 1)
		go func() {
			_, _, err := connection.SendRequest("keepalive@openssh.com", true, nil)
			answered <- err
		}()
		deadline := time.NewTimer(timeout)
		select {
		case err := <-answered:
			deadline.Stop()
			if err != nil {
				return
			}
		case <-deadline.C:
			log.Warn("SSH client stopped responding, closing its tunnel")
			_ = connection.Close()
			return
		case <-ctx.Done():
			deadline.Stop()
			return
		}
	}
}

func proxyForwardedConnection(connection *gossh.ServerConn, localConn net.Conn, payload []byte) {
	channel, requests, err := connection.OpenChannel(forwardedTCPChannelType, payload)
	if err != nil {
		_ = localConn.Close()
		return
	}
	go gossh.DiscardRequests(requests)

	results := make(chan error, 2)
	go func() {
		_, copyErr := io.Copy(channel, localConn)
		_ = channel.CloseWrite()
		results <- copyErr
	}()
	go func() {
		_, copyErr := io.Copy(localConn, channel)
		if tcp, ok := localConn.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
		results <- copyErr
	}()
	if firstErr := <-results; firstErr != nil {
		_ = channel.Close()
		_ = localConn.Close()
	}
	<-results
	_ = channel.Close()
	_ = localConn.Close()
}

func forwardKey(host string, port uint32) string {
	return net.JoinHostPort(host, strconv.Itoa(int(port)))
}
