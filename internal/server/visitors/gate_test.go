package visitors

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/access"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/config"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newGate(t *testing.T) (*Gate, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "visitors.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Team{}, &models.TeamUser{}, &models.SubdomainReservation{}, &models.TunnelLoginCode{}, &models.ServerKey{}); err != nil {
		t.Fatal(err)
	}
	return New(db, &config.Config{Admin: config.AdminConfig{Domain: "app.example.com"}}), db
}

type openTunnels []access.Session

func (o openTunnels) LiveSessions() []access.Session { return o }

func TestTakeCookies(t *testing.T) {
	for _, tt := range []struct {
		name         string
		lines, want  []string
		token, state string
	}{
		{name: "none"},
		{name: "only the app's", lines: []string{`a=1;b="x; y"`, "c=3"}, want: []string{`a=1;b="x; y"`, "c=3"}},
		{name: "only ours", lines: []string{passCookie + "=t; " + stateCookie + "=s"}, token: "t", state: "s"},
		{name: "mixed", lines: []string{"a=1; " + passCookie + "=t.x=; b=2"}, want: []string{"a=1; b=2"}, token: "t.x="},
		{name: "more than once and on more lines", lines: []string{passCookie + "=one;a=1", " " + passCookie + " =two"}, want: []string{"a=1"}, token: "two"},
		{name: "a name that only starts the same", lines: []string{passCookie + "s=1"}, want: []string{passCookie + "s=1"}},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		if tt.lines != nil {
			r.Header["Cookie"] = tt.lines
		}
		token, state := takeCookies(r)
		if token != tt.token || state != tt.state || !slices.Equal(r.Header["Cookie"], tt.want) {
			t.Errorf("%s: %q, %q, left %q", tt.name, token, state, r.Header["Cookie"])
		}
	}
}

func TestPassWorksForOneHostOnly(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	p := &pass{userID: 7, teamID: 3, expires: time.Now().Add(time.Hour)}
	token := p.sign(key, "shop.example.com")
	if got := readPass(key, "Shop.example.com", token); got == nil || got.userID != 7 || got.teamID != 3 || got.expires.Unix() != p.expires.Unix() {
		t.Fatalf("own pass: %+v", got)
	}
	for name, got := range map[string]*pass{
		"another host": readPass(key, "api.example.com", token),
		"another key":  readPass([]byte("another"), "shop.example.com", token),
		"changed user": readPass(key, "shop.example.com", "8"+token[1:]),
		"no signature": readPass(key, "shop.example.com", "7.3.99999999999"),
		"empty":        readPass(key, "shop.example.com", ""),
		"cut off":      readPass(key, "shop.example.com", token[:len(token)-1]),
	} {
		if got != nil {
			t.Errorf("%s was accepted: %+v", name, got)
		}
	}
}

func TestLocalPath(t *testing.T) {
	for raw, want := range map[string]string{
		"/orders?id=1&next=/x": "/orders?id=1&next=/x", "/": "/", "": "/", "orders": "/",
		"//evil.example": "/", `/\evil.example`: "/", "https://evil.example/": "/", "/a\r\nSet-Cookie: x": "/",
		"/a\tb": "/", CallbackPath + "?code=1": "/", "/caf%C3%A9": "/caf%C3%A9",
	} {
		if got := localPath(raw); got != want {
			t.Errorf("%q: %q", raw, got)
		}
	}
}

func TestIsPageLoad(t *testing.T) {
	request := func(method string, headers ...string) *http.Request {
		r := httptest.NewRequest(method, "/", nil)
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		return r
	}
	for name, r := range map[string]*http.Request{
		"browser":     request("GET", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document", "Accept", "text/html"),
		"old browser": request("GET", "Accept", "text/html,*/*"),
	} {
		if !isPageLoad(r) {
			t.Errorf("%s is not a page load", name)
		}
	}
	for name, r := range map[string]*http.Request{
		"curl":      request("GET", "Accept", "*/*"),
		"script":    request("GET", "Sec-Fetch-Mode", "cors", "Sec-Fetch-Dest", "empty", "Accept", "text/html"),
		"frame":     request("GET", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe", "Accept", "text/html"),
		"form":      request("POST", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document", "Accept", "text/html"),
		"websocket": request("GET", "Upgrade", "websocket", "Accept", "text/html"),
	} {
		if isPageLoad(r) {
			t.Errorf("%s is a page load", name)
		}
	}
}

func TestRules(t *testing.T) {
	g, db := newGate(t)
	for _, rows := range []any{
		&[]models.Team{{Name: "Open", Slug: "open"}, {Name: "Closed", Slug: "closed", TunnelAccess: models.TunnelAccessTeam}, {Name: "Odd", Slug: "odd", TunnelAccess: "nobody"}},
		&models.TeamUser{TeamID: 2, UserID: 20, SecretKey: "a"},
		&models.TeamUser{TeamID: 1, UserID: 10, SecretKey: "b"},
		&[]models.SubdomainReservation{
			{TeamID: 1, Subdomain: "Private", Access: models.TunnelAccessTeam},
			{TeamID: 2, Subdomain: "hooks", Access: models.TunnelAccessPublic},
			{TeamID: 1, Subdomain: "app", Access: models.TunnelAccessPublic},
		},
	} {
		if err := db.Create(rows).Error; err != nil {
			t.Fatal(err)
		}
	}
	host := "x.example.com"
	key, err := g.signingKey(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	status := func(teamID uint, subdomain string, p *pass) int {
		t.Helper()
		w, r := httptest.NewRecorder(), httptest.NewRequest("GET", "http://"+host+"/", nil)
		if p != nil {
			r.AddCookie(&http.Cookie{Name: passCookie, Value: p.sign(key, host)})
		}
		admitted, done := g.Admit(w, r, subdomain, teamID)
		if admitted == nil {
			return w.Code
		}
		done()
		if admitted.Header.Get("Cookie") != "" {
			t.Errorf("the app got %q", admitted.Header.Get("Cookie"))
		}
		return http.StatusOK
	}
	member := func(user, team uint, valid time.Duration) *pass {
		return &pass{userID: user, teamID: team, expires: time.Now().Add(valid)}
	}
	for _, tt := range []struct {
		name      string
		team      uint
		subdomain string
		pass      *pass
		want      int
	}{
		{"public team", 1, "shop", nil, 200},
		{"private name of a public team", 1, "private", nil, 401},
		{"private name, member", 1, "PRIVATE", member(10, 1, time.Hour), 200},
		{"private team", 2, "shop", nil, 401},
		{"private team, member", 2, "shop", member(20, 2, time.Hour), 200},
		{"private team, old pass", 2, "shop", member(20, 2, -time.Second), 401},
		{"private team, stranger", 2, "shop", member(10, 2, time.Hour), 401},
		{"private team, pass of another team", 2, "shop", member(20, 1, time.Hour), 401},
		{"public name of a private team", 2, "hooks", nil, 200},
		{"another team's public name", 2, "app", nil, 401},
		{"unknown rule", 3, "shop", nil, 401},
		{"no such team", 9, "shop", nil, 503},
	} {
		if got := status(tt.team, tt.subdomain, tt.pass); got != tt.want {
			t.Errorf("%s: %d", tt.name, got)
		}
	}

	// Another tunnel server process, or a restart, reads the same cookies.
	if again, err := New(db, g.config).signingKey(context.Background()); err != nil || string(again) != string(key) {
		t.Errorf("the key changed: %v", err)
	}

	// Without a database, what is known stays true and the rest is refused.
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	_ = sqlDB.Close()
	if err := g.Refresh(context.Background(), openTunnels{{TeamID: 1}, {TeamID: 2}}); err == nil {
		t.Fatal("refreshed without a database")
	}
	if got := status(1, "shop", nil); got != 200 {
		t.Errorf("public tunnel during an outage: %d", got)
	}
	if got := status(2, "shop", nil); got != 401 {
		t.Errorf("private tunnel during an outage: %d", got)
	}
	if got := status(2, "shop", member(20, 2, time.Hour)); got != 200 {
		t.Errorf("member during a short outage: %d", got)
	}
	g.teams[2].loadedAt = time.Now().Add(-rulesTrusted)
	if got := status(2, "shop", member(20, 2, time.Hour)); got != 401 {
		t.Errorf("member during a long outage: %d", got)
	}
	if got := New(db, g.config); got.rules(context.Background(), 1) != nil {
		t.Error("unknown rules were trusted")
	}
}

func TestSignInOnlyWorksForOwnPages(t *testing.T) {
	g, db := newGate(t)
	if err := db.Create(&models.Team{Name: "Acme", Slug: "acme", TunnelAccess: models.TunnelAccessTeam}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.TeamUser{TeamID: 1, UserID: 10, SecretKey: "a"}).Error; err != nil {
		t.Fatal(err)
	}
	key, err := g.signingKey(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	const host, own, evil = "shop.example.com", "https://shop.example.com", "https://evil.example.com"
	signedIn := (&pass{userID: 10, teamID: 1, expires: time.Now().Add(time.Hour)}).sign(key, host)
	for _, tt := range []struct {
		name    string
		method  string
		headers []string
		want    int
	}{
		{"typed address", "GET", []string{"Sec-Fetch-Site", "none", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document"}, 200},
		{"own script", "POST", []string{"Sec-Fetch-Site", "same-origin", "Sec-Fetch-Mode", "cors", "Origin", own}, 200},
		{"own form without a referrer", "POST", []string{"Sec-Fetch-Site", "same-origin", "Sec-Fetch-Mode", "navigate", "Origin", "null"}, 200},
		{"own frame", "GET", []string{"Sec-Fetch-Site", "same-origin", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe"}, 200},
		{"own WebSocket", "GET", []string{"Upgrade", "websocket", "Origin", own}, 200},
		{"link on another tunnel", "GET", []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document"}, 200},
		{"command line", "POST", nil, 200},
		{"old browser, own script", "POST", []string{"Origin", own}, 200},

		{"another tunnel's script", "GET", []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "cors", "Sec-Fetch-Dest", "empty", "Origin", evil}, 403},
		{"another tunnel's image", "GET", []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "no-cors", "Sec-Fetch-Dest", "image"}, 403},
		{"another tunnel's frame", "GET", []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe"}, 403},
		{"another tunnel's form", "POST", []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document", "Origin", evil}, 403},
		{"another site's form", "POST", []string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document", "Origin", "null"}, 403},
		{"another tunnel's WebSocket", "GET", []string{"Upgrade", "websocket", "Origin", evil}, 403},
		{"another tunnel's WebSocket, new browser", "GET", []string{"Upgrade", "websocket", "Origin", evil, "Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "websocket"}, 403},
		{"sandboxed WebSocket", "GET", []string{"Upgrade", "websocket", "Origin", "null"}, 403},
		{"WebSocket of the same name without HTTPS", "GET", []string{"Upgrade", "websocket", "Origin", "http://shop.example.com"}, 403},
		{"old browser, another tunnel's script", "POST", []string{"Origin", evil}, 403},
	} {
		r := httptest.NewRequest(tt.method, "http://"+host+"/", nil)
		r.AddCookie(&http.Cookie{Name: passCookie, Value: signedIn})
		for i := 0; i < len(tt.headers); i += 2 {
			r.Header.Set(tt.headers[i], tt.headers[i+1])
		}
		w := httptest.NewRecorder()
		admitted, done := g.Admit(w, r, "shop", 1)
		got := w.Code
		if admitted != nil {
			got = http.StatusOK
			done()
		}
		if got != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, got, tt.want)
		}
	}
	if len(g.visits) != 0 {
		t.Errorf("%d visits left", len(g.visits))
	}
	// A public tunnel stays open to every page.
	if err := db.Model(&models.Team{}).Where("id = 1").Update("tunnel_access", models.TunnelAccessPublic).Error; err != nil {
		t.Fatal(err)
	}
	if err := g.Load(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "http://"+host+"/", nil)
	r.Header.Set("Origin", evil)
	r.AddCookie(&http.Cookie{Name: passCookie, Value: signedIn})
	admitted, done := g.Admit(httptest.NewRecorder(), r, "shop", 1)
	if admitted == nil {
		t.Fatal("a public tunnel refused another page")
	}
	done()
}

func TestMadeUpSignInCodesAreLimited(t *testing.T) {
	g, db := newGate(t)
	g.config.Admin.ClientIPHeader = "X-Forwarded-For"
	if err := db.Create(&models.Team{Name: "Acme", Slug: "acme", TunnelAccess: models.TunnelAccessTeam}).Error; err != nil {
		t.Fatal(err)
	}
	try := func(visitor string) int {
		r := httptest.NewRequest("GET", "http://shop.example.com"+CallbackPath+"?code="+newState(), nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Forwarded-For", visitor)
		r.AddCookie(&http.Cookie{Name: stateCookie, Value: newState()})
		w := httptest.NewRecorder()
		g.Admit(w, r, "shop", 1)
		return w.Code
	}
	for _, visitor := range []string{"203.0.113.7", "192.168.1.5"} {
		for range 30 {
			if got := try(visitor); got != http.StatusBadRequest {
				t.Fatalf("made-up code from %s: %d", visitor, got)
			}
		}
		if got := try(visitor); got != http.StatusTooManyRequests {
			t.Fatalf("after many tries from %s: %d", visitor, got)
		}
	}
	if got := try("203.0.113.8"); got != http.StatusBadRequest {
		t.Fatalf("someone else: %d", got)
	}
}

func TestRefreshEndsVisits(t *testing.T) {
	g, db := newGate(t)
	if err := db.Create(&models.Team{Name: "Acme", Slug: "acme"}).Error; err != nil {
		t.Fatal(err)
	}
	member := models.TeamUser{TeamID: 1, UserID: 10, SecretKey: "a"}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	key, err := g.signingKey(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	visit := func(p *pass) *http.Request {
		r := httptest.NewRequest("GET", "http://shop.example.com/", nil)
		if p != nil {
			r.AddCookie(&http.Cookie{Name: passCookie, Value: p.sign(key, "shop.example.com")})
		}
		admitted, done := g.Admit(httptest.NewRecorder(), r, "shop", 1)
		if admitted == nil {
			t.Fatal("refused")
		}
		t.Cleanup(done)
		return admitted
	}
	refresh := func() {
		if err := g.Refresh(context.Background(), openTunnels{{TeamID: 1}}); err != nil {
			t.Fatal(err)
		}
	}
	signedIn := &pass{userID: 10, teamID: 1, expires: time.Now().Add(time.Hour)}

	stranger := visit(nil)
	refresh()
	if stranger.Context().Err() != nil {
		t.Fatal("a refresh ended an allowed visit")
	}
	if err := db.Model(&models.Team{}).Where("id = 1").Update("tunnel_access", models.TunnelAccessTeam).Error; err != nil {
		t.Fatal(err)
	}
	refresh()
	if stranger.Context().Err() == nil {
		t.Fatal("a stranger's visit outlived the change to team only")
	}
	colleague := visit(signedIn)
	refresh()
	if colleague.Context().Err() != nil {
		t.Fatal("a member's visit ended")
	}
	if err := db.Delete(&member).Error; err != nil {
		t.Fatal(err)
	}
	refresh()
	if colleague.Context().Err() == nil {
		t.Fatal("a removed member's visit went on")
	}
	// Rules of teams without a tunnel are forgotten after a while.
	g.teams[1].loadedAt = time.Now().Add(-2 * idleRules)
	if err := g.Refresh(context.Background(), openTunnels{}); err != nil || len(g.teams) != 0 {
		t.Fatalf("kept %d teams, %v", len(g.teams), err)
	}
}
