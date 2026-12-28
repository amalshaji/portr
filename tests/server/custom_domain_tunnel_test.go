package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	serverconfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/customdomains"
	serverdb "github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/proxy"
	"github.com/amalshaji/portr/internal/server/service"
	"github.com/amalshaji/portr/internal/server/visitors"
	"github.com/amalshaji/portr/internal/server/wstunnel"
	netwebsocket "golang.org/x/net/websocket"
)

func TestTunnelOnCustomDomain(t *testing.T) {
	for _, hosted := range []bool{false, true} {
		t.Run(fmt.Sprintf("hosted=%v", hosted), func(t *testing.T) { testTunnelOnCustomDomain(t, hosted) })
	}
}

func testTunnelOnCustomDomain(t *testing.T, hosted bool) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	useOneConnection(t, db)
	const domain, dashboardURL = "dev.customer.com", "http://localhost:8000"

	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, member := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	givePlan(t, db, team, models.PlanTeam)
	reservation := &models.SubdomainReservation{TeamID: team.ID, TeamUserID: &member.ID, Subdomain: "shop"}
	if err := db.Create(reservation).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := db.Create(&models.CustomDomain{TeamID: team.ID, Domain: domain, ReservationID: &reservation.ID, Token: "one", VerifiedAt: &now, CheckedAt: &now}).Error; err != nil {
		t.Fatal(err)
	}
	other := CreateTestUser(t, db, "other@example.com", false)
	otherTeam, _ := CreateTeamAndTeamUser(t, db, "Other", other, models.RoleOwner)
	// Another team that also asked for the address changes nothing.
	if err := db.Create(&models.CustomDomain{TeamID: otherTeam.ID, Domain: domain, Token: "two"}).Error; err != nil {
		t.Fatal(err)
	}

	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/socket" {
			netwebsocket.Server{Handler: func(conn *netwebsocket.Conn) {
				_ = netwebsocket.Message.Send(conn, conn.Request().Host)
			}}.ServeHTTP(w, r)
			return
		}
		_, _ = fmt.Fprintf(w, "%s%s", r.Host, r.URL.RequestURI())
	}))
	defer local.Close()
	localURL, _ := url.Parse(local.URL)
	localPort, _ := strconv.Atoi(localURL.Port())

	admin := DefaultAdminConfig()
	cfg := &serverconfig.Config{Domain: admin.Domain, TunnelDomain: admin.TunnelDomain, Admin: *admin}
	tunnels := service.New(&serverdb.Db{Conn: db})
	tunnels.Hosted = hosted
	manager := wstunnel.New(cfg, tunnels)
	proxyServer := proxy.New(cfg)
	proxyServer.SetTunnelBackend(manager)
	gate, domains := visitors.New(db, cfg), customdomains.New(db)
	tunnels.Visitors, proxyServer.Visitors, proxyServer.Domains = gate, gate, domains
	if err := domains.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(proxyServer)
	defer front.Close()
	dashboard := NewTestServerWithConfig(t, db, func(settings *serverconfig.AdminConfig) {
		settings.Hosted, settings.TunnelDomain = hosted, admin.TunnelDomain
	})

	// The client hears of the address when it asks for the tunnel.
	r := httptest.NewRequest("POST", "/api/v1/connections/", strings.NewReader(fmt.Sprintf(`{"secret_key":%q,"connection_type":"http","subdomain":"shop"}`, member.SecretKey)))
	r.Header.Set("Content-Type", "application/json")
	response := DoRequest(t, dashboard, r)
	var created struct {
		ConnectionID string   `json:"connection_id"`
		TunnelURL    string   `json:"tunnel_url"`
		CustomURLs   []string `json:"custom_urls"`
	}
	if err := json.NewDecoder(response.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.TunnelURL != "https://shop.example.test" || len(created.CustomURLs) != 1 || created.CustomURLs[0] != "https://"+domain {
		t.Fatalf("addresses: %+v", created)
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	visit := func(host, path, cookies string) (*http.Response, string) {
		t.Helper()
		r, err := http.NewRequest("GET", front.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Host = host
		r.Header.Set("Accept", "text/html")
		if cookies != "" {
			r.Header.Set("Cookie", cookies)
		}
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return response, string(body)
	}
	if response, _ := visit(domain, "/", ""); response.StatusCode != http.StatusNotFound {
		t.Fatalf("before the tunnel opens: %d", response.StatusCode)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startHTTPClient(t, ctx, manager, newClientTestDB(t), strings.TrimPrefix(front.URL, "http://"), member.SecretKey, created.ConnectionID, "shop", localURL.Hostname(), localPort)
	waitFor(t, "the tunnel to open", func() bool { return manager.HasHTTPBackend("shop") })

	for _, host := range []string{domain, "shop.example.test"} {
		if response, body := visit(host, "/orders?id=1", ""); response.StatusCode != 200 || body != host+"/orders?id=1" {
			t.Fatalf("%s: %d %s", host, response.StatusCode, body)
		}
	}
	conn, err := openSocket(t, front.URL, domain, "")
	if err != nil {
		t.Fatal(err)
	}
	var message string
	if err := netwebsocket.Message.Receive(conn, &message); err != nil || message != domain {
		t.Fatalf("WebSocket: %q %v", message, err)
	}
	conn.Close()
	if response, _ := visit("other.customer.com", "/", ""); response.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown domain: %d", response.StatusCode)
	}

	// A team-only tunnel is private on the custom domain too, with a sign-in of
	// its own.
	if err := db.Model(team).Update("tunnel_access", models.TunnelAccessTeam).Error; err != nil {
		t.Fatal(err)
	}
	if err := gate.Refresh(ctx, manager); err != nil {
		t.Fatal(err)
	}
	signIn, _ := visit(domain, "/orders", "")
	address := signIn.Header.Get("Location")
	if signIn.StatusCode != http.StatusFound || !strings.HasPrefix(address, dashboardURL+"/tunnel-login?") || len(signIn.Cookies()) != 1 {
		t.Fatalf("signed out: %d %s", signIn.StatusCode, address)
	}
	atDashboard := func(user *models.User) *http.Response {
		r := httptest.NewRequest("GET", strings.TrimPrefix(address, dashboardURL), nil)
		r.Header.Set("Cookie", SessionCookieValue(CreateSessionForUser(t, db, user)))
		return DoRequest(t, dashboard, r)
	}
	if response := atDashboard(other); response.StatusCode != http.StatusForbidden {
		t.Fatalf("another team's owner: %d", response.StatusCode)
	}
	back := atDashboard(owner).Header.Get("Location")
	if !strings.HasPrefix(back, "https://"+domain+"/_portr/auth/callback?") {
		t.Fatalf("sent back to %s", back)
	}
	state := signIn.Cookies()[0]
	signedIn, _ := visit(domain, strings.TrimPrefix(back, "https://"+domain), state.Name+"="+state.Value)
	if signedIn.StatusCode != http.StatusFound || signedIn.Header.Get("Location") != "/orders" || len(signedIn.Cookies()) != 1 {
		t.Fatalf("callback: %d %v", signedIn.StatusCode, signedIn.Header)
	}
	pass := signedIn.Cookies()[0].Name + "=" + signedIn.Cookies()[0].Value
	if response, body := visit(domain, "/orders", pass); response.StatusCode != 200 || body != domain+"/orders" {
		t.Fatalf("member: %d %s", response.StatusCode, body)
	}
	if response, _ := visit("shop.example.test", "/orders", pass); response.StatusCode != http.StatusFound {
		t.Fatalf("the pass worked on another address: %d", response.StatusCode)
	}

	// Without the reservation the address opens nothing.
	if err := db.Delete(reservation).Error; err != nil {
		t.Fatal(err)
	}
	if err := domains.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if response, _ := visit(domain, "/orders", pass); response.StatusCode != http.StatusNotFound {
		t.Fatalf("released subdomain: %d", response.StatusCode)
	}
}
