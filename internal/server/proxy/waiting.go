package proxy

import (
	"bytes"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/amalshaji/portr/internal/utils"
)

const (
	// maxWait is how long a request waits for a tunnel to come back.
	maxWait = 10 * time.Second
	// holdAfterDrop is how long after a drop new requests still wait. By then
	// the client has tried several times, so another try is unlikely to work.
	holdAfterDrop = 30 * time.Second
	// rememberDrop is how long visitors are told to try again after a drop.
	// Later the address answers like one without a tunnel.
	rememberDrop = 5 * time.Minute

	// Waiting requests use memory, so their number and size are limited.
	maxWaitingPerTunnel      = 100
	maxWaiting               = 1000
	maxWaitingBytesPerTunnel = 4 << 20
	maxWaitingBytes          = 64 << 20
	// maxBufferedBody is the largest body that is read while its request waits.
	maxBufferedBody = 256 << 10
)

// drops remembers the tunnels that ended without anyone asking for it.
type drops struct {
	mu       sync.Mutex
	tunnels  map[string]drop
	purgedAt time.Time
}

type drop struct {
	teamID uint
	at     time.Time
}

// ended is called when the last client of a tunnel is gone. dropped is false
// if the tunnel was stopped on purpose.
func (d *drops) ended(subdomain string, teamID uint, dropped bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !dropped {
		delete(d.tunnels, subdomain)
		return
	}
	now := time.Now()
	if now.Sub(d.purgedAt) > time.Minute {
		d.purgedAt = now
		for name, old := range d.tunnels {
			if now.Sub(old.at) > rememberDrop {
				delete(d.tunnels, name)
			}
		}
	}
	if d.tunnels == nil {
		d.tunnels = make(map[string]drop)
	}
	d.tunnels[subdomain] = drop{teamID: teamID, at: now}
}

func (d *drops) find(subdomain string) (drop, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	found, ok := d.tunnels[subdomain]
	return found, ok && time.Since(found.at) <= rememberDrop
}

// waitingRoom limits how many requests wait, and how much memory they use.
type waitingRoom struct {
	mu      sync.Mutex
	total   waiting
	tunnels map[string]waiting
}

type waiting struct {
	requests int
	bytes    int64
}

// add takes room for requests and bytes, and gives it back if they are negative.
func (w *waitingRoom) add(subdomain string, requests int, bytes int64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	tunnel, total := w.tunnels[subdomain], w.total
	tunnel.requests, tunnel.bytes = tunnel.requests+requests, tunnel.bytes+bytes
	total.requests, total.bytes = total.requests+requests, total.bytes+bytes
	if (requests > 0 || bytes > 0) && (tunnel.requests > maxWaitingPerTunnel || tunnel.bytes > maxWaitingBytesPerTunnel ||
		total.requests > maxWaiting || total.bytes > maxWaitingBytes) {
		return false
	}
	w.total = total
	if w.tunnels == nil {
		w.tunnels = make(map[string]waiting)
	}
	if tunnel.requests == 0 {
		delete(w.tunnels, subdomain)
	} else {
		w.tunnels[subdomain] = tunnel
	}
	return true
}

type waitResult int

const (
	waitReady waitResult = iota // the tunnel can take the request
	waitNoTunnel
	waitTryAgain
	waitBusy
	waitVisitorLeft
)

// awaitTunnel holds a request while its tunnel reconnects. Nothing of the
// request has been sent to the tunnel yet, so it reaches the app once. teamID,
// if not zero, is the only team whose tunnel may answer. A request that waited
// has a place among the tunnel's requests at once, until release is called.
func (p *Proxy) awaitTunnel(w http.ResponseWriter, r *http.Request, subdomain string, teamID uint) (_ *http.Request, release func(), result waitResult) {
	if p.isReady(subdomain) {
		return r, nil, waitReady
	}
	owner, _ := p.teamOf(subdomain)
	mayReturn := true
	if !p.hasHTTPBackend(subdomain) {
		dropped, found := p.drops.find(subdomain)
		if !found {
			return r, nil, waitNoTunnel
		}
		owner, mayReturn = dropped.teamID, time.Since(dropped.at) <= holdAfterDrop
	}
	if teamID != 0 && owner != teamID {
		return r, nil, waitNoTunnel
	}
	if !mayReturn {
		return r, nil, waitTryAgain
	}

	leave, ok := p.requests.Acquire(subdomain)
	if !ok {
		return r, nil, waitBusy
	}
	defer func() {
		if result != waitReady {
			leave()
		}
	}()
	size := headerSize(r)
	if !p.waiting.add(subdomain, 1, size) {
		return r, nil, waitTryAgain
	}
	defer func() { p.waiting.add(subdomain, -1, -size) }()
	deadline := time.Now().Add(maxWait)

	// Only once the body is read does the server notice that a visitor left. A
	// sender that gave up may send the same again, and the app must not get both.
	if r.ContentLength > 0 && r.ContentLength <= maxBufferedBody && p.waiting.add(subdomain, 0, r.ContentLength) {
		size += r.ContentLength
		connection := http.NewResponseController(w)
		_ = connection.SetReadDeadline(deadline)
		body, err := io.ReadAll(r.Body)
		_ = connection.SetReadDeadline(time.Time{})
		if err != nil {
			w.Header().Set("Connection", "close")
			return r, nil, waitTryAgain
		}
		r = r.Clone(r.Context())
		r.Body = io.NopCloser(bytes.NewReader(body))
	}

	timeout := time.NewTimer(time.Until(deadline))
	defer timeout.Stop()
	for pause := 5 * time.Millisecond; ; pause = min(2*pause, 50*time.Millisecond) {
		select {
		case <-r.Context().Done():
			return r, nil, waitVisitorLeft
		case <-p.stopping:
			return r, nil, waitTryAgain
		case <-timeout.C:
			return r, nil, waitTryAgain
		case <-time.After(pause):
		}
		if p.isReady(subdomain) {
			// Someone else may have opened the subdomain meanwhile.
			if now, _ := p.teamOf(subdomain); now != owner {
				return r, nil, waitTryAgain
			}
			return r, leave, waitReady
		}
		if _, dropped := p.drops.find(subdomain); !dropped && !p.hasHTTPBackend(subdomain) {
			return r, nil, waitNoTunnel // stopped on purpose
		}
	}
}

// isReady reports whether the subdomain has a tunnel whose client answers.
func (p *Proxy) isReady(subdomain string) bool {
	if p.tunnel != nil && p.tunnel.HasHTTPBackend(subdomain) {
		return p.tunnel.HTTPReady(subdomain)
	}
	return p.hasHTTPBackend(subdomain)
}

func headerSize(r *http.Request) int64 {
	size := len(r.RequestURI) + len(r.Host)
	for name, values := range r.Header {
		for _, value := range values {
			size += len(name) + len(value)
		}
	}
	return int64(size)
}

func reconnectingError(w http.ResponseWriter) {
	w.Header().Set("X-Portr-Error", "true")
	w.Header().Set("X-Portr-Error-Reason", "reconnecting")
	w.Header().Set("Retry-After", "5")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(utils.NoticePage("This tunnel is reconnecting", "Its connection dropped a moment ago. Try again in a few seconds.", "", "")))
}
