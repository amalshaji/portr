package proxy

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/config"
)

// waitTest is a proxy with one app, whose tunnel on "shop" can drop.
type waitTest struct {
	*Proxy
	backend string
	url     string
	bodies  chan string // what the app got
}

func newWaitTest(t *testing.T, maxRequests int) *waitTest {
	t.Helper()
	test := &waitTest{bodies: make(chan string, 1000)}
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		test.bodies <- string(body)
	}))
	t.Cleanup(app.Close)
	test.backend = strings.TrimPrefix(app.URL, "http://")
	test.Proxy = New(&config.Config{TunnelDomain: "example.com", MaxHTTPRequests: maxRequests})
	front := httptest.NewServer(test.Proxy)
	t.Cleanup(front.Close)
	test.url = front.URL
	return test
}

func (w *waitTest) open(team uint) {
	w.SetTeam("shop", team)
	_ = w.AddBackend("shop", w.backend)
}

func (w *waitTest) end(dropped bool) { _ = w.RemoveBackend("shop", w.backend, dropped) }

type answer struct {
	status int
	header http.Header
	took   time.Duration
	err    error
}

func (w *waitTest) send(ctx context.Context, body string, headers ...string) answer {
	r, _ := http.NewRequestWithContext(ctx, "POST", w.url+"/orders", strings.NewReader(body))
	r.Host = "shop.example.com"
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	started := time.Now()
	response, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(r)
	if err != nil {
		return answer{err: err, took: time.Since(started)}
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	return answer{status: response.StatusCode, header: response.Header, took: time.Since(started)}
}

func (w *waitTest) waitingNow() int {
	w.waiting.mu.Lock()
	defer w.waiting.mu.Unlock()
	return w.waiting.total.requests
}

func (w *waitTest) waitFor(t *testing.T, requests int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); w.waitingNow() != requests; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d requests wait, want %d", w.waitingNow(), requests)
		}
	}
}

func (w *waitTest) checkEmpty(t *testing.T) {
	t.Helper()
	w.waitFor(t, 0)
	if w.waiting.total.bytes != 0 || len(w.waiting.tunnels) != 0 {
		t.Fatalf("room still taken: %+v", w.waiting.total)
	}
}

func TestRequestWaitsForADroppedTunnel(t *testing.T) {
	large := strings.Repeat("x", 2*maxBufferedBody)
	for name, body := range map[string]string{"small": "order 1", "larger than what is read ahead": large, "empty": ""} {
		t.Run(name, func(t *testing.T) {
			w := newWaitTest(t, 0)
			w.open(1)
			w.end(true)
			answers := make(chan answer, 1)
			go func() { answers <- w.send(context.Background(), body) }()
			w.waitFor(t, 1)
			if len(body) > maxBufferedBody && w.waiting.total.bytes > maxBufferedBody {
				t.Fatalf("read %d bytes ahead", w.waiting.total.bytes)
			}
			time.Sleep(200 * time.Millisecond)
			w.open(1)
			if got := <-answers; got.err != nil || got.status != 200 || got.took < 200*time.Millisecond {
				t.Fatalf("answer: %+v", got)
			}
			if got := <-w.bodies; got != body {
				t.Fatalf("the app got %d bytes, want %d", len(got), len(body))
			}
			if len(w.bodies) != 0 {
				t.Fatal("the app got the request twice")
			}
			w.checkEmpty(t)
		})
	}
}

func TestWhoDoesNotWait(t *testing.T) {
	for name, tt := range map[string]struct {
		prepare func(*waitTest)
		headers []string
		status  int
	}{
		"never had a tunnel":   {prepare: func(*waitTest) {}, status: 404},
		"stopped on purpose":   {prepare: func(w *waitTest) { w.open(1); w.end(false) }, status: 404},
		"stopped after a drop": {prepare: func(w *waitTest) { w.open(1); w.end(true); w.open(1); w.end(false) }, status: 404},
		"check by a client":    {prepare: func(w *waitTest) { w.open(1); w.end(true) }, headers: []string{"X-Portr-Ping-Request", "true"}, status: 404},
		"dropped a minute ago": {prepare: func(w *waitTest) {
			w.open(1)
			w.end(true)
			w.drops.tunnels["shop"] = drop{teamID: 1, at: time.Now().Add(-time.Minute)}
		}, status: 503},
		"dropped long ago": {prepare: func(w *waitTest) {
			w.open(1)
			w.end(true)
			w.drops.tunnels["shop"] = drop{teamID: 1, at: time.Now().Add(-rememberDrop - time.Second)}
		}, status: 404},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWaitTest(t, 0)
			tt.prepare(w)
			got := w.send(context.Background(), "order", tt.headers...)
			if got.status != tt.status || got.took > time.Second || (tt.status == 503) != (got.header.Get("Retry-After") != "") {
				t.Fatalf("answer: %+v", got)
			}
		})
	}
}

func TestWaitingEndsWithoutTheTunnel(t *testing.T) {
	for name, tt := range map[string]struct {
		then   func(*waitTest)
		status int
	}{
		"someone else opens the subdomain": {func(w *waitTest) { w.open(2) }, 503},
		"the server stops":                 {func(w *waitTest) { close(w.stopping) }, 503},
		"it is stopped on purpose":         {func(w *waitTest) { w.drops.ended("shop", 1, false) }, 404},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWaitTest(t, 0)
			w.open(1)
			w.end(true)
			answers := make(chan answer, 1)
			go func() { answers <- w.send(context.Background(), "order") }()
			w.waitFor(t, 1)
			tt.then(w)
			if got := <-answers; got.status != tt.status || got.took > 2*time.Second {
				t.Fatalf("answer: %+v", got)
			}
			if len(w.bodies) != 0 {
				t.Fatal("the app got the request")
			}
			w.checkEmpty(t)
		})
	}
}

func TestVisitorWhoLeftIsNotSentToTheApp(t *testing.T) {
	w := newWaitTest(t, 0)
	w.open(1)
	w.end(true)
	ctx, leave := context.WithCancel(context.Background())
	done := make(chan answer, 1)
	go func() { done <- w.send(ctx, "order") }()
	w.waitFor(t, 1)
	leave()
	<-done
	w.waitFor(t, 0)
	w.open(1)
	time.Sleep(100 * time.Millisecond)
	if len(w.bodies) != 0 {
		t.Fatal("the app got a request that its sender gave up on")
	}
}

func TestWaitRunsOut(t *testing.T) {
	w := newWaitTest(t, 0)
	w.open(1)
	w.end(true)
	got := w.send(context.Background(), "order")
	if got.status != 503 || got.header.Get("Retry-After") == "" || got.took < maxWait || got.took > maxWait+2*time.Second {
		t.Fatalf("answer: %+v", got)
	}
	w.checkEmpty(t)
}

func TestLimitsOnWaitingRequests(t *testing.T) {
	for name, tt := range map[string]struct{ maxRequests, send, waits int }{
		"per tunnel":                  {send: maxWaitingPerTunnel + 20, waits: maxWaitingPerTunnel},
		"the tunnel's requests limit": {maxRequests: 5, send: 8, waits: 5},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWaitTest(t, tt.maxRequests)
			w.open(1)
			w.end(true)
			var served, refused atomic.Int32
			var senders sync.WaitGroup
			for range tt.send {
				senders.Go(func() {
					switch got := w.send(context.Background(), "order"); got.status {
					case 200:
						served.Add(1)
					case 503:
						refused.Add(1)
					default:
						t.Errorf("answer: %+v", got)
					}
				})
			}
			for deadline := time.Now().Add(5 * time.Second); int(refused.Load()) != tt.send-tt.waits; time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("%d refused, %d wait", refused.Load(), w.waitingNow())
				}
			}
			w.waitFor(t, tt.waits)
			w.open(1)
			senders.Wait()
			if int(served.Load()) != tt.waits || len(w.bodies) != tt.waits {
				t.Fatalf("%d served, the app got %d, want %d", served.Load(), len(w.bodies), tt.waits)
			}
			w.checkEmpty(t)
		})
	}

	var room waitingRoom
	if room.add("a", 1, maxWaitingBytesPerTunnel+1) {
		t.Error("one tunnel took too much memory")
	}
	for i := range maxWaiting {
		if !room.add(string(rune('A'+i/50)), 1, 10) {
			t.Fatalf("request %d refused", i)
		}
	}
	if room.add("one more", 1, 10) {
		t.Error("too many requests wait on the server")
	}
}

// quietBackend looks connected, but its client stopped answering.
type quietBackend struct {
	fakeTunnelBackend
	ready atomic.Bool
	got   bytes.Buffer
}

func (b *quietBackend) HTTPReady(string) bool { return b.ready.Load() }
func (b *quietBackend) ServeHTTPStream(_ string, w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(&b.got, r.Body)
	w.WriteHeader(http.StatusAccepted)
}

func TestRequestWaitsForAQuietClient(t *testing.T) {
	backend := &quietBackend{}
	p := New(&config.Config{TunnelDomain: "example.com"})
	p.SetTunnelBackend(backend)
	front := httptest.NewServer(p)
	defer front.Close()
	address, _ := url.Parse(front.URL)
	time.AfterFunc(200*time.Millisecond, func() { backend.ready.Store(true) })
	r, _ := http.NewRequest("POST", address.String(), strings.NewReader("order"))
	r.Host = "demo.example.com"
	started := time.Now()
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusAccepted || time.Since(started) < 200*time.Millisecond || backend.got.String() != "order" {
		t.Fatalf("status %d after %v, app got %q", response.StatusCode, time.Since(started), backend.got.String())
	}
}
