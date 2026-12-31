package tunneltransport

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync/atomic"
	"time"

	"github.com/amalshaji/portr/internal/client/tui"
	"github.com/amalshaji/portr/internal/client/tunnel"
	"github.com/amalshaji/portr/internal/constants"
	"github.com/charmbracelet/log"
)

func (s *Client) Shutdown(ctx context.Context) error {
	atomic.StoreInt32(&s.shutdown, 1)
	s.mu.Lock()
	if s.lifecycleCancel != nil {
		s.lifecycleCancel()
	}
	lifecycleDone := s.lifecycleDone
	s.mu.Unlock()

	err := s.closeTransport()
	s.closeLocalTransport()
	if lifecycleDone != nil {
		select {
		case <-lifecycleDone:
		case <-ctx.Done():
			if err == nil {
				err = ctx.Err()
			}
		}
	} else {
		s.mu.RLock()
		recorder := s.recorder
		s.mu.RUnlock()
		if recorderErr := recorder.close(ctx); recorderErr != nil && err == nil {
			err = recorderErr
		}
	}
	cfg := s.ConfigSnapshot()
	s.setTUIActive(false)
	s.emitEvent(EventStopped, nil)
	log.Info("Stopped tunnel connection", "address", cfg.GetTunnelAddr())
	return err
}

func reconnectBackoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 5 {
		attempt = 5
	}
	base := time.Second * time.Duration(1<<(attempt-1))
	// Spread clients out, so they do not all return at once after an outage.
	return base + rand.N(base/2)
}

// pausedRetry is how often a client asks whether its team's pause is over. A
// pause can last for weeks.
const pausedRetry = time.Minute

func isPaused(err error) bool {
	var paused pausedError
	return errors.As(err, &paused)
}

func reconnectDelay(attempt int, err error) time.Duration {
	if isPaused(err) {
		return pausedRetry + rand.N(pausedRetry/2)
	}
	return reconnectBackoff(attempt)
}

// maxRefusals is how many times in a row the server may refuse a reconnect
// before the client gives up. A few retries are needed because the server can
// hold the subdomain until it notices that the old connection is gone.
const maxRefusals = 10

// reconnectPolicy decides when to stop reconnecting. By default an outage never
// ends the tunnel, and neither does a pause of the team; only repeated refusals
// for other reasons do.
type reconnectPolicy struct {
	maxRetries int // 0 means no limit
	refusals   int
}

func (p *reconnectPolicy) giveUp(attempt int, err error) bool {
	if p.maxRetries > 0 {
		return attempt >= p.maxRetries
	}
	var refused refusedError
	if !errors.As(err, &refused) || isPaused(err) {
		p.refusals = 0
		return false
	}
	p.refusals++
	return p.refusals >= maxRefusals
}

// refusalReason is why the server refused the tunnel. It is empty for an
// outage, which says nothing that the person can act on.
func refusalReason(err error) string {
	var refused refusedError
	var refusedTunnel *tunnel.RefusedError
	if errors.As(err, &refused) || errors.As(err, &refusedTunnel) {
		return strings.TrimPrefix(err.Error(), "server error: ")
	}
	return ""
}

func (s *Client) startError(err error) error {
	return fmt.Errorf("failed to start tunnel '%s': %w", s.config.Tunnel.DisplayName(), err)
}

func (s *Client) Start(ctx context.Context) error {
	if atomic.LoadInt32(&s.shutdown) == 1 {
		return errClientShuttingDown
	}
	lifecycleCtx, lifecycleCancel := context.WithCancel(ctx)
	lifecycleDone := make(chan struct{})
	s.mu.Lock()
	s.lifecycleCancel = lifecycleCancel
	s.lifecycleDone = lifecycleDone
	s.mu.Unlock()
	defer func() {
		lifecycleCancel()
		_ = s.closeTransport()
		s.connections.Wait()
		s.mu.RLock()
		recorder := s.recorder
		s.mu.RUnlock()
		recorderCtx, cancelRecorder := context.WithTimeout(context.Background(), 5*time.Second)
		_ = recorder.close(recorderCtx)
		cancelRecorder()
		s.mu.Lock()
		s.lifecycleCancel = nil
		s.lifecycleDone = nil
		s.mu.Unlock()
		close(lifecycleDone)
	}()

	transport, err := s.establishWithTimeout(lifecycleCtx)
	if err != nil {
		if lifecycleCtx.Err() != nil || atomic.LoadInt32(&s.shutdown) == 1 {
			return nil
		}
		startErr := s.startError(err)
		s.emitEvent(EventFailed, startErr)
		return startErr
	}
	if !s.installTransport(lifecycleCtx, transport) {
		return nil
	}
	s.announceTransportReady(true)

	for {
		err = s.monitorTransport(lifecycleCtx, transport)
		s.clearTransport(transport)
		_ = transport.Close()
		if lifecycleCtx.Err() != nil || atomic.LoadInt32(&s.shutdown) == 1 || errors.Is(err, errClientShuttingDown) {
			return nil
		}
		s.announceTransportLost(err)

		policy := reconnectPolicy{maxRetries: s.config.HealthCheckMaxRetries}
		var reported string
		for attempt := 1; ; attempt++ {
			transport, err = s.establishWithTimeout(lifecycleCtx)
			if err == nil && s.installTransport(lifecycleCtx, transport) {
				s.announceTransportReady(false)
				break
			}
			if lifecycleCtx.Err() != nil || atomic.LoadInt32(&s.shutdown) == 1 {
				return nil
			}
			if s.config.Debug {
				s.logDebug(fmt.Sprintf("Failed to reconnect tunnel transport (attempt %d)", attempt), err)
			}
			if reason := refusalReason(err); reason != "" && reason != reported {
				reported = reason
				s.announceRefusal(err, reason)
			}
			if policy.giveUp(attempt, err) {
				return fmt.Errorf("failed to reconnect tunnel '%s' after %d attempts: %w", s.config.Tunnel.DisplayName(), attempt, err)
			}
			if !waitForReconnect(lifecycleCtx, reconnectDelay(attempt, err)) {
				return nil
			}
		}
	}
}

func (s *Client) establishWithTimeout(ctx context.Context) (tunnelSession, error) {
	setupCtx, cancel := context.WithTimeout(ctx, tunnelStartTimeout)
	defer cancel()
	return s.establishTransport(setupCtx)
}

func waitForReconnect(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (s *Client) monitorTransport(ctx context.Context, transport tunnelSession) error {
	serveErr := make(chan error, 1)
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				serveErr <- fmt.Errorf("tunnel listener panic: %v", recovered)
			}
		}()
		serveErr <- s.serveTransport(ctx, transport)
	}()

	interval := time.Duration(s.config.HealthCheckInterval) * time.Second
	if interval <= 0 {
		interval = 3 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = stopSession(transport)
			<-serveErr
			return errClientShuttingDown
		case err := <-serveErr:
			return err
		case <-ticker.C:
			if err := transport.HealthCheck(5 * time.Second); err != nil {
				_ = transport.Close()
				<-serveErr
				return err
			}
			if s.tui != nil {
				s.tui.Send(tui.UpdateHealthMsg{Port: s.config.Tunnel.StatusKey(), Healthy: true})
			}
		}
	}
}

func (s *Client) announceTransportReady(initial bool) {
	cfg := s.ConfigSnapshot()
	if initial {
		if s.tui != nil {
			s.tui.Send(tui.AddTunnelMsg{Config: &cfg.Tunnel, ClientConfig: &cfg, Healthy: true})
		} else if !cfg.DisableTerminalLogs {
			fmt.Printf("✅ Tunnel started: %s → %s\n", cfg.Tunnel.GetLocalAddr(), cfg.GetTunnelAddr())
			for _, url := range cfg.CustomURLs {
				fmt.Printf("   Also at %s\n", url)
			}
			if cfg.Tunnel.Type == constants.Tcp {
				fmt.Printf("⚠️  %s\n", tui.TCPWarning)
			}
		}
		s.emitEvent(EventStarted, nil)
	} else {
		if s.tui != nil {
			s.tui.Send(tui.UpdateHealthMsg{Port: cfg.Tunnel.StatusKey(), Healthy: true})
		} else if !cfg.DisableTerminalLogs {
			fmt.Printf("🔄 Tunnel reconnected: %s\n", cfg.GetTunnelAddr())
		}
		s.emitEvent(EventReconnected, nil)
	}
	s.setTUIActive(true)
}

func (s *Client) announceTransportLost(err error) {
	cfg := s.ConfigSnapshot()
	if s.config.Debug {
		s.logDebug("Tunnel transport failed", err)
	}
	if s.tui != nil {
		s.setTUIActive(false)
		s.tui.Send(tui.UpdateHealthMsg{Port: cfg.Tunnel.StatusKey(), Healthy: false})
	} else if !cfg.DisableTerminalLogs {
		fmt.Printf("❌ Tunnel unhealthy: %s (attempting reconnect)\n", cfg.GetTunnelAddr())
	}
	s.emitEvent(EventUnhealthy, err)
}

// announceRefusal says why a tunnel does not come back. The client keeps
// trying, because the reason can go away, such as a plan that is full.
func (s *Client) announceRefusal(err error, reason string) {
	if s.tui != nil {
		s.tui.Send(tui.UpdateHealthMsg{Port: s.config.Tunnel.StatusKey(), Healthy: false, Reason: reason})
	} else if !s.config.DisableTerminalLogs {
		fmt.Printf("❌ %s: %s\n", s.config.Tunnel.DisplayName(), reason)
	}
	s.emitEvent(EventUnhealthy, err)
}

func (s *Client) HealthCheck() error {
	s.mu.RLock()
	transport := s.transport
	s.mu.RUnlock()
	if transport == nil {
		return fmt.Errorf("tunnel transport is not connected")
	}
	return transport.HealthCheck(5 * time.Second)
}

func (s *Client) logDebug(message string, err error) {
	if !s.config.Debug {
		return
	}
	errString := ""
	if err != nil {
		errString = err.Error()
	}
	if s.tui != nil {
		s.tui.Send(tui.AddDebugLogMsg{
			Time: time.Now().Format("15:04:05"), Level: "DEBUG", Message: message, Error: errString,
		})
	}
}
