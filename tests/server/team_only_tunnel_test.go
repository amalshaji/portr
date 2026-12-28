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
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	serverconfig "github.com/amalshaji/portr/internal/server/config"
	serverdb "github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/proxy"
	"github.com/amalshaji/portr/internal/server/service"
	"github.com/amalshaji/portr/internal/server/visitors"
	"github.com/amalshaji/portr/internal/server/wstunnel"
	netwebsocket "golang.org/x/net/websocket"
)

func TestTeamOnlyTunnel(t *testing.T) {
	for _, hosted := range []bool{false, true} {
		t.Run(fmt.Sprintf("hosted=%v", hosted), func(t *testing.T) { testTeamOnlyTunnel(t, hosted) })
	}
}

func testTeamOnlyTunnel(t *testing.T, hosted bool) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	useOneConnection(t, db)
	const host, dashboardURL = "shop.example.test", "http://localhost:8000"

	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, ownerMember := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	givePlan(t, db, team, models.PlanTeam)
	colleague := CreateTestUser(t, db, "colleague@example.com", false)
	membership := &models.TeamUser{TeamID: team.ID, UserID: colleague.ID, Role: models.RoleMember}
	if err := db.Create(membership).Error; err != nil {
		t.Fatal(err)
	}
	stranger := CreateTestUser(t, db, "stranger@example.com", false)
	CreateTeamAndTeamUser(t, db, "Other", stranger, models.RoleOwner)
	staff := CreateTestUser(t, db, "staff@example.com", true)
	subdomain := "shop"
	reserved := models.NewConnection(models.ConnectionTypeHTTP, &subdomain, ownerMember)
	if err := db.Create(reserved).Error; err != nil {
		t.Fatal(err)
	}

	// The app shows the cookies it gets.
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/socket" {
			netwebsocket.Server{Handler: func(conn *netwebsocket.Conn) {
				_ = netwebsocket.Message.Send(conn, "cookies:"+conn.Request().Header.Get("Cookie"))
				_, _ = io.Copy(conn, conn)
			}}.ServeHTTP(w, r)
			return
		}
		_, _ = fmt.Fprintf(w, "app %s cookies:%s", r.URL.RequestURI(), r.Header.Get("Cookie"))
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
	gate := visitors.New(db, cfg)
	tunnels.Visitors, proxyServer.Visitors = gate, gate
	front := httptest.NewServer(proxyServer)
	defer front.Close()
	dashboard := NewTestServerWithConfig(t, db, func(settings *serverconfig.AdminConfig) {
		settings.Hosted, settings.TunnelDomain, settings.ReservedSubdomainLimit = hosted, admin.TunnelDomain, 3
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startHTTPClient(t, ctx, manager, newClientTestDB(t), strings.TrimPrefix(front.URL, "http://"), ownerMember.SecretKey, reserved.ID, subdomain, localURL.Hostname(), localPort)
	waitFor(t, "the tunnel to open", func() bool { return manager.HasHTTPBackend(subdomain) })

	noRedirects := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	visit := func(path, accept, cookies string) (*http.Response, string) {
		t.Helper()
		r, err := http.NewRequest("GET", front.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Host = host
		r.Header.Set("Accept", accept)
		if cookies != "" {
			r.Header.Set("Cookie", cookies)
		}
		response, err := noRedirects.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return response, string(body)
	}
	refresh := func() {
		t.Helper()
		if err := gate.Refresh(ctx, manager); err != nil {
			t.Fatal(err)
		}
	}
	ownerSession := CreateSessionForUser(t, db, owner)
	change := func(path, body string, session *models.Session) int {
		status, _, _ := callJSON(t, dashboard, "PATCH", path, body, session, team.Slug)
		return status
	}

	if response, body := visit("/", "text/html", "a=1"); response.StatusCode != 200 || body != "app / cookies:a=1" {
		t.Fatalf("public tunnel: %d %s", response.StatusCode, body)
	}

	if status := change("/api/v1/team/tunnel-access", `{"tunnel_access":"team"}`, CreateSessionForUser(t, db, colleague)); status != http.StatusForbidden {
		t.Fatalf("a member changed the rule: %d", status)
	}
	if status := change("/api/v1/team/tunnel-access", `{"tunnel_access":"secret"}`, ownerSession); status != http.StatusBadRequest {
		t.Fatalf("unknown rule: %d", status)
	}
	if status := change("/api/v1/team/tunnel-access", `{"tunnel_access":"team"}`, ownerSession); status != http.StatusOK {
		t.Fatalf("change the rule: %d", status)
	}
	refresh()

	if response, _ := visit("/api", "*/*", ""); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("webhook: %d", response.StatusCode)
	}
	if conn, err := openSocket(t, front.URL, host, ""); err == nil {
		conn.Close()
		t.Fatal("a stranger opened a WebSocket")
	}

	cookieFrom := func(response *http.Response) string {
		t.Helper()
		for _, cookie := range response.Cookies() {
			if !strings.HasPrefix(cookie.Name, "__Host-") || !cookie.HttpOnly || !cookie.Secure || cookie.Path != "/" || cookie.Domain != "" || cookie.SameSite != http.SameSiteLaxMode {
				t.Errorf("cookie is not tied to the tunnel: %+v", cookie)
			}
			return cookie.Name + "=" + cookie.Value
		}
		t.Fatalf("no cookie, status %d", response.StatusCode)
		return ""
	}
	// atDashboard follows the tunnel's redirect as the given person.
	atDashboard := func(address string, user *models.User) *http.Response {
		t.Helper()
		if !strings.HasPrefix(address, dashboardURL+"/tunnel-login?") {
			t.Fatalf("sent to %s", address)
		}
		r := httptest.NewRequest("GET", strings.TrimPrefix(address, dashboardURL), nil)
		if user != nil {
			r.Header.Set("Cookie", SessionCookieValue(CreateSessionForUser(t, db, user)))
		}
		return DoRequest(t, dashboard, r)
	}
	begin := func() (state, address string) {
		t.Helper()
		response, _ := visit("/orders?id=1", "text/html", "")
		if response.StatusCode != http.StatusFound {
			t.Fatalf("page load: %d", response.StatusCode)
		}
		return cookieFrom(response), response.Header.Get("Location")
	}
	callback := func(response *http.Response) string {
		t.Helper()
		location := response.Header.Get("Location")
		if response.StatusCode != http.StatusFound || !strings.HasPrefix(location, "https://"+host+"/_portr/auth/callback?") {
			t.Fatalf("dashboard answered %d, %s", response.StatusCode, location)
		}
		return strings.TrimPrefix(location, "https://"+host)
	}

	state, address := begin()
	if response := atDashboard(address, nil); response.StatusCode != http.StatusFound || response.Header.Get("Location") != "/?next="+url.QueryEscape(strings.TrimPrefix(address, dashboardURL)) {
		t.Fatalf("signed out: %d %s", response.StatusCode, response.Header.Get("Location"))
	}
	for name, user := range map[string]*models.User{"stranger": stranger, "staff": staff} {
		if response := atDashboard(address, user); response.StatusCode != http.StatusForbidden {
			t.Fatalf("%s: %d", name, response.StatusCode)
		}
	}
	for name, broken := range map[string]string{
		"another host":     strings.Replace(address, "shop.example.test", "evil.example", 1),
		"unused subdomain": strings.Replace(address, "shop.example.test", "none.example.test", 1),
	} {
		if response := atDashboard(broken, colleague); response.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, response.StatusCode, response.Header.Get("Location"))
		}
	}

	path := callback(atDashboard(address, colleague))
	if response, _ := visit(path, "text/html", ""); response.StatusCode != http.StatusBadRequest {
		t.Fatalf("the link worked in another browser: %d", response.StatusCode)
	}
	otherState := state[:strings.Index(state, "=")+1] + strings.Repeat("A", 26)
	if response, _ := visit(path, "text/html", otherState); response.StatusCode != http.StatusBadRequest {
		t.Fatalf("the link worked with another browser's cookie: %d", response.StatusCode)
	}
	// That used up the code.
	path = callback(atDashboard(address, colleague))
	response, _ := visit(path, "text/html", state)
	if response.StatusCode != http.StatusFound || response.Header.Get("Location") != "/orders?id=1" {
		t.Fatalf("callback: %d %s", response.StatusCode, response.Header.Get("Location"))
	}
	pass := cookieFrom(response)
	if response, _ := visit(path, "text/html", state); response.StatusCode != http.StatusBadRequest {
		t.Fatalf("the code worked twice: %d", response.StatusCode)
	}
	var codes int64
	db.Model(&models.TunnelLoginCode{}).Count(&codes)
	if codes != 0 {
		t.Errorf("%d codes left", codes)
	}

	if response, body := visit("/orders", "text/html", "a=1; "+pass+"; "+state+"; b=2"); response.StatusCode != 200 || body != "app /orders cookies:a=1; b=2" {
		t.Fatalf("member: %d %s", response.StatusCode, body)
	}
	if response, _ := visit("/orders", "*/*", pass+"x"); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("changed cookie: %d", response.StatusCode)
	}
	// Browsers send the cookie for pages of other tunnels too.
	if conn, err := openSocketFrom(t, "https://evil.example.test", front.URL, host, pass); err == nil {
		conn.Close()
		t.Fatal("another tunnel's page opened a WebSocket")
	}
	conn, err := openSocket(t, front.URL, host, "a=1; "+pass)
	if err != nil {
		t.Fatalf("a member's WebSocket: %v", err)
	}
	defer conn.Close()
	var message string
	if err := netwebsocket.Message.Receive(conn, &message); err != nil || message != "cookies:a=1" {
		t.Fatalf("WebSocket: %q %v", message, err)
	}

	// The name's own rule wins, and only admins can drop it.
	if status, _, _ := callJSON(t, dashboard, "POST", "/api/v1/reserved-subdomains/", `{"subdomain":"shop"}`, ownerSession, team.Slug); status != http.StatusCreated {
		t.Fatalf("reserve: %d", status)
	}
	if status := change("/api/v1/reserved-subdomains/shop", `{"access":"public"}`, CreateSessionForUser(t, db, colleague)); status != http.StatusForbidden {
		t.Fatalf("a member opened a subdomain: %d", status)
	}
	if status := change("/api/v1/reserved-subdomains/shop", `{"access":"public"}`, ownerSession); status != http.StatusOK {
		t.Fatalf("open one subdomain: %d", status)
	}
	refresh()
	if response, body := visit("/hook", "*/*", pass); response.StatusCode != 200 || body != "app /hook cookies:" {
		t.Fatalf("webhook on an open subdomain: %d %s", response.StatusCode, body)
	}
	if status := change("/api/v1/reserved-subdomains/shop", `{"access":""}`, ownerSession); status != http.StatusOK {
		t.Fatalf("follow the team again: %d", status)
	}
	refresh()

	if err := db.Delete(membership).Error; err != nil {
		t.Fatal(err)
	}
	refresh()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := netwebsocket.Message.Receive(conn, &message); err == nil || strings.Contains(err.Error(), "timeout") {
		t.Fatalf("a removed member's WebSocket stayed open: %v", err)
	}
	if response, _ := visit("/orders", "*/*", pass); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("removed member: %d", response.StatusCode)
	}
	if response := atDashboard(address, colleague); response.StatusCode != http.StatusForbidden {
		t.Fatalf("removed member at the dashboard: %d", response.StatusCode)
	}
}

// openSocket connects to the proxy as if host pointed at it.
func openSocket(t *testing.T, front, host, cookies string) (*netwebsocket.Conn, error) {
	t.Helper()
	return openSocketFrom(t, "https://"+host, front, host, cookies)
}

func openSocketFrom(t *testing.T, origin, front, host, cookies string) (*netwebsocket.Conn, error) {
	t.Helper()
	config, err := netwebsocket.NewConfig("ws://"+host+"/socket", origin)
	if err != nil {
		t.Fatal(err)
	}
	config.Header.Set("Cookie", cookies)
	raw, err := (&net.Dialer{}).Dial("tcp", strings.TrimPrefix(front, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	return netwebsocket.NewClient(config, raw)
}
