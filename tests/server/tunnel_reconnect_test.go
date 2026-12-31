package server_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/client/tunneltransport"
	"github.com/amalshaji/portr/internal/clientconfig"
	"github.com/amalshaji/portr/internal/constants"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverconfig "github.com/amalshaji/portr/internal/server/config"
	serverdb "github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/proxy"
	"github.com/amalshaji/portr/internal/server/service"
	sshd "github.com/amalshaji/portr/internal/server/ssh"
	"github.com/amalshaji/portr/internal/server/wstunnel"
	"gorm.io/gorm"
)

// flakyNetwork carries connections to a server until it is told to lose them.
type flakyNetwork struct {
	listener net.Listener
	mu       sync.Mutex
	links    []*link
}

type link struct {
	client, server net.Conn
	silent         chan struct{}
}

func newFlakyNetwork(t *testing.T, address string) *flakyNetwork {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	n := &flakyNetwork{listener: listener}
	t.Cleanup(func() { _ = listener.Close(); n.cut() })
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", address)
			if err != nil {
				_ = client.Close()
				continue
			}
			l := &link{client: client, server: server, silent: make(chan struct{})}
			n.mu.Lock()
			n.links = append(n.links, l)
			n.mu.Unlock()
			go l.carry(client, server)
			go l.carry(server, client)
		}
	}()
	return n
}

func (l *link) carry(to, from net.Conn) {
	buffer := make([]byte, 32<<10)
	for {
		count, err := from.Read(buffer)
		select {
		case <-l.silent:
			return // the other side never hears of it
		default:
		}
		if _, writeErr := to.Write(buffer[:count]); err != nil || writeErr != nil {
			_ = l.client.Close()
			_ = l.server.Close()
			return
		}
	}
}

func (n *flakyNetwork) lost() []*link {
	n.mu.Lock()
	defer n.mu.Unlock()
	links := n.links
	n.links = nil
	return links
}

// cut ends the open connections, and both sides notice.
func (n *flakyNetwork) cut() {
	for _, l := range n.lost() {
		_ = l.client.Close()
		_ = l.server.Close()
	}
}

// silence stops carrying anything, and neither side is told.
func (n *flakyNetwork) silence() {
	for _, l := range n.lost() {
		close(l.silent)
	}
}

func TestTunnelContinuesOnItsConnectionAfterADrop(t *testing.T) {
	for _, transport := range []clientconfig.Transport{clientconfig.TransportWebSocket, clientconfig.TransportSSH} {
		for _, kind := range []constants.ConnectionType{constants.Http, constants.Tcp} {
			t.Run(fmt.Sprintf("%s %s", transport, kind), func(t *testing.T) {
				testTunnelContinues(t, transport, kind)
			})
		}
	}
}

func testTunnelContinues(t *testing.T, transport clientconfig.Transport, kind constants.ConnectionType) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	useOneConnection(t, db)
	hosted := transport == clientconfig.TransportWebSocket
	team, member := CreateTeamAndTeamUser(t, db, "Acme", CreateTestUser(t, db, "dev@example.com", false), models.RoleOwner)
	// Solo has room for one tcp tunnel, so a lost one must not hold its place.
	givePlan(t, db, team, models.PlanSolo)

	var orders sync.Map // number -> times that the app got it
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if number := r.Header.Get("X-Order"); number != "" {
			times, _ := orders.LoadOrStore(number, new(atomic.Int32))
			times.(*atomic.Int32).Add(1)
		}
		_, _ = w.Write([]byte("hello"))
	}))
	defer local.Close()
	localURL, _ := url.Parse(local.URL)
	localPort, _ := strconv.Atoi(localURL.Port())

	admin := DefaultAdminConfig()
	admin.Hosted = hosted
	cfg := &serverconfig.Config{Domain: admin.Domain, TunnelDomain: admin.TunnelDomain, Admin: *admin}
	tunnels := service.New(&serverdb.Db{Conn: db})
	tunnels.Hosted = hosted
	proxyServer := proxy.New(cfg)
	front := httptest.NewServer(proxyServer)
	defer front.Close()

	dashboard := NewTestServerWithConfig(t, db, func(settings *serverconfig.AdminConfig) { settings.Hosted = hosted })
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		inner := httptest.NewRequest(r.Method, r.URL.Path, strings.NewReader(string(body)))
		inner.Header = r.Header
		response := DoRequest(t, dashboard, inner)
		defer response.Body.Close()
		w.Header().Set("Content-Type", response.Header.Get("Content-Type"))
		w.WriteHeader(response.StatusCode)
		_, _ = io.Copy(w, response.Body)
	}))
	defer api.Close()

	settings := clientconfig.ClientConfig{
		ServerUrl: strings.TrimPrefix(api.URL, "http://"), UseLocalHost: true, Transport: transport, SecretKey: member.SecretKey,
		HealthCheckInterval: 1, DisableTerminalLogs: true, InsecureSkipHostKeyVerification: true,
		Tunnel: clientconfig.Tunnel{Name: "app", Type: kind, Host: localURL.Hostname(), Port: localPort},
	}
	if kind == constants.Http {
		settings.Tunnel.Subdomain = "shop"
	}
	var network *flakyNetwork
	if transport == clientconfig.TransportSSH {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		server := sshd.New(&cfg.Ssh, proxyServer, tunnels).Build()
		go func() { _ = server.Serve(listener) }()
		defer server.Close()
		network = newFlakyNetwork(t, listener.Addr().String())
		settings.SshUrl = network.listener.Addr().String()
	} else {
		proxyServer.SetTunnelBackend(wstunnel.New(cfg, tunnels))
		network = newFlakyNetwork(t, front.Listener.Addr().String())
		settings.WsUrl = network.listener.Addr().String()
	}

	events := make(chan tunneltransport.Event, 100)
	client := tunneltransport.New(settings, newClientTestDB(t), nil, nil)
	client.SetEventHandler(func(event tunneltransport.Event) { events <- event })
	stopped := make(chan error, 1)
	go func() { stopped <- client.Start(context.Background()) }()
	defer func() {
		_ = client.Shutdown(context.Background())
		<-stopped
	}()
	waitForEvent := func(want tunneltransport.EventType) {
		t.Helper()
		deadline := time.After(20 * time.Second)
		for {
			select {
			case event := <-events:
				if event.Type == want {
					return
				}
			case err := <-stopped:
				stopped <- err
				t.Fatalf("client stopped: %v", err)
			case <-deadline:
				t.Fatalf("no %q event", want)
			}
		}
	}
	check := func(when string, first *models.Connection) models.Connection {
		t.Helper()
		var connections []models.Connection
		if err := db.Find(&connections).Error; err != nil {
			t.Fatal(err)
		}
		if len(connections) != 1 {
			t.Fatalf("%s: %d connections, want 1", when, len(connections))
		}
		got := connections[0]
		if got.Status != models.ConnectionStatusActive || got.ClosedAt != nil || got.StartedAt == nil || got.Reconnecting {
			t.Fatalf("%s: %+v", when, got)
		}
		if first != nil && !got.StartedAt.Equal(*first.StartedAt) {
			t.Fatalf("%s: started at %v, first at %v", when, got.StartedAt, first.StartedAt)
		}
		address, host := front.Listener.Addr().String(), "shop."+cfg.TunnelDomain
		if kind == constants.Tcp {
			address, host = fmt.Sprintf("127.0.0.1:%d", *got.Port), "localhost"
		}
		for range 4 {
			r, _ := http.NewRequest("GET", "http://"+address, nil)
			r.Host = host
			response, err := (&http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(r)
			if err != nil {
				t.Fatalf("%s: %v", when, err)
			}
			body, _ := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if string(body) != "hello" {
				t.Fatalf("%s: %d %s", when, response.StatusCode, body)
			}
		}
		return got
	}

	// Orders come in all the time, also while the tunnel is away.
	type order struct {
		number string
		sent   time.Time
		status int
	}
	placed := make(chan order, 10000)
	stopOrders := make(chan struct{})
	var senders sync.WaitGroup
	send := func(number string) order {
		r, _ := http.NewRequest("POST", front.URL, strings.NewReader("order"))
		r.Host = "shop." + cfg.TunnelDomain
		r.Header.Set("X-Order", number)
		o := order{number: number, sent: time.Now()}
		if response, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(r); err == nil {
			o.status = response.StatusCode
			_ = response.Body.Close()
		}
		return o
	}
	takeOrders := func() {
		for i := 0; ; i++ {
			select {
			case <-stopOrders:
				return
			case <-time.After(80 * time.Millisecond):
			}
			senders.Go(func() { placed <- send(strconv.Itoa(i)) })
		}
	}

	waitForEvent(tunneltransport.EventStarted)
	first := check("at first", nil)
	if kind == constants.Http {
		senders.Go(takeOrders)
	}
	cutAt := time.Now()
	network.cut()
	waitForEvent(tunneltransport.EventReconnected)
	check("after a cut", &first)
	silentAt := time.Now()
	network.silence()
	waitForEvent(tunneltransport.EventReconnected)
	check("after a silent loss", &first)
	time.Sleep(200 * time.Millisecond) // the end of the old tunnel must not close the entry
	check("a moment later", &first)
	if kind != constants.Http {
		return
	}

	close(stopOrders)
	senders.Wait()
	close(placed)
	served, lost := 0, 0
	for o := range placed {
		times := int32(0)
		if got, ok := orders.Load(o.number); ok {
			times = got.(*atomic.Int32).Load()
		}
		if times > 1 || (o.status == 200 && times != 1) || (o.status != 200 && o.status != 503) {
			t.Errorf("order %s: status %d, the app got it %d times", o.number, o.status, times)
		}
		if o.status == 200 {
			served++
			continue
		}
		lost++
		// Orders that were on their way are lost. Over WebSocket the server can
		// tell after 2.5 seconds that the client is silent, over SSH it can't.
		sinceCut, sinceSilent := o.sent.Sub(cutAt), o.sent.Sub(silentAt)
		onItsWay := sinceCut.Abs() < 200*time.Millisecond || sinceSilent > -200*time.Millisecond
		if !onItsWay || (hosted && sinceSilent > 2700*time.Millisecond) {
			t.Errorf("order %s was lost, sent %v after the cut and %v after the silent loss", o.number, sinceCut, sinceSilent)
		}
	}
	t.Logf("%d orders served, %d lost", served, lost)
	if hosted && served < 40 {
		t.Errorf("only %d orders served", served)
	}

	_ = client.Shutdown(context.Background())
	if o := send("late"); o.status != http.StatusNotFound || time.Since(o.sent) > time.Second {
		t.Fatalf("after the client stopped: status %d after %v", o.status, time.Since(o.sent))
	}
}

func TestContinueOnlyOnOwnRecentConnection(t *testing.T) {
	const tcp, web = models.ConnectionTypeTCP, models.ConnectionTypeHTTP
	recently, longAgo := time.Now().Add(-time.Hour), time.Now().Add(-models.ReopenWindow-time.Hour)
	for name, tt := range map[string]struct {
		previous  models.Connection
		subdomain string // of the new tunnel, empty for tcp
		others    bool   // the connection belongs to a teammate
		taken     bool   // someone else opened the subdomain meanwhile
		same      bool
		err       error
	}{
		"closed http":               {previous: models.Connection{Type: web, Status: "closed", ClosedAt: &recently}, subdomain: "shop", same: true},
		"http the server still has": {previous: models.Connection{Type: web, Status: "active"}, subdomain: "shop", same: true},
		"http that never opened":    {previous: models.Connection{Type: web, Status: "reserved"}, subdomain: "shop", same: true},
		"closed tcp":                {previous: models.Connection{Type: tcp, Status: "closed", ClosedAt: &recently}, same: true},
		"tcp the server still has":  {previous: models.Connection{Type: tcp, Status: "active"}, same: true},
		"closed long ago":           {previous: models.Connection{Type: tcp, Status: "closed", ClosedAt: &longAgo}},
		"http closed long ago":      {previous: models.Connection{Type: web, Status: "closed", ClosedAt: &longAgo}, subdomain: "shop"},
		"another subdomain":         {previous: models.Connection{Type: web, Status: "closed", ClosedAt: &recently}, subdomain: "blog"},
		"another type":              {previous: models.Connection{Type: web, Status: "closed", ClosedAt: &recently}},
		"a teammate's tcp":          {previous: models.Connection{Type: tcp, Status: "active"}, others: true},
		"a teammate's closed http":  {previous: models.Connection{Type: web, Status: "closed", ClosedAt: &recently}, subdomain: "shop", others: true},
		"a teammate's open http":    {previous: models.Connection{Type: web, Status: "active"}, subdomain: "shop", others: true, err: services.ErrSubdomainInUse},
		"taken meanwhile":           {previous: models.Connection{Type: web, Status: "closed", ClosedAt: &recently}, subdomain: "shop", taken: true, err: services.ErrSubdomainInUse},
	} {
		t.Run(name, func(t *testing.T) {
			db, cleanup := NewTestDB(t)
			defer cleanup()
			team, member := CreateTeamAndTeamUser(t, db, "Acme", CreateTestUser(t, db, "dev@example.com", false), models.RoleOwner)
			mate := &models.TeamUser{TeamID: team.ID, UserID: CreateTestUser(t, db, "mate@example.com", false).ID, Role: models.RoleMember, SecretKey: "mate"}
			if err := db.Create(mate).Error; err != nil {
				t.Fatal(err)
			}
			add := func(connection models.Connection, owner uint) {
				if connection.Type == web {
					name := "shop"
					connection.Subdomain = &name
				}
				connection.TeamID, connection.CreatedByID = team.ID, owner
				if err := db.Omit("CreatedBy", "Team").Create(&connection).Error; err != nil {
					t.Fatal(err)
				}
			}
			tt.previous.ID = "previous"
			owner := member.ID
			if tt.others {
				owner = mate.ID
			}
			add(tt.previous, owner)
			if tt.taken {
				add(models.Connection{ID: "other", Type: web, Status: "active"}, mate.ID)
			}

			kind, subdomain := tcp, (*string)(nil)
			if tt.subdomain != "" {
				kind, subdomain = web, &tt.subdomain
			}
			got, err := services.NewConnectionService(db, false, "").Create(context.Background(), member, kind, subdomain, "previous")
			if err != tt.err {
				t.Fatalf("error %v, want %v", err, tt.err)
			}
			if err == nil && (got.ID == "previous") != tt.same {
				t.Fatalf("got connection %q", got.ID)
			}
			var previous models.Connection
			if err := db.Session(&gorm.Session{}).First(&previous, "id = 'previous'").Error; err != nil {
				t.Fatal(err)
			}
			if !tt.same && previous.Reconnecting {
				t.Fatal("the previous connection may be used again")
			}
		})
	}
}
