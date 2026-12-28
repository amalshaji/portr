package server_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	adminmodels "github.com/amalshaji/portr/internal/server/admin/models"
	serverconfig "github.com/amalshaji/portr/internal/server/config"
	serverdb "github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/service"
	"github.com/amalshaji/portr/internal/server/usage"
	"github.com/amalshaji/portr/internal/server/wstunnel"
	"golang.org/x/net/websocket"
)

func TestTrafficCountsMatchKnownTraffic(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	useOneConnection(t, db)
	user := CreateTestUser(t, db, "dev@example.com", false)
	_, member := CreateTeamAndTeamUser(t, db, "Acme", user, adminmodels.RoleOwner)
	subdomain := "Shop"
	reserved := adminmodels.NewConnection(adminmodels.ConnectionTypeHTTP, &subdomain, member)
	if err := db.Create(reserved).Error; err != nil {
		t.Fatal(err)
	}

	const size = 5 << 20
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/echo":
			websocket.Handler(func(conn *websocket.Conn) { _, _ = io.Copy(conn, conn) }).ServeHTTP(w, r)
		case "/slow":
			time.Sleep(120 * time.Millisecond)
		default:
			_, _ = io.Copy(io.Discard, r.Body)
			status, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/"))
			w.WriteHeader(status)
			if status == http.StatusOK {
				_, _ = w.Write(make([]byte, size))
			}
		}
	}))
	defer local.Close()
	localURL, _ := url.Parse(local.URL)
	port, _ := strconv.Atoi(localURL.Port())

	manager := wstunnel.New(&serverconfig.Config{}, service.New(&serverdb.Db{Conn: db}))
	manager.Usage = usage.NewCounter(db, false)
	proxy := newWSTunnelHTTPProxy(t, manager, subdomain)
	defer proxy.Close()
	proxyURL, _ := url.Parse(proxy.URL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startHTTPClient(t, ctx, manager, newClientTestDB(t), proxyURL.Host, member.SecretKey, reserved.ID, subdomain, localURL.Hostname(), port)

	visitor := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	send := func(path string, body io.Reader, want int) {
		t.Helper()
		response, err := visitor.Post(proxy.URL+path, "application/octet-stream", body)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if _, err := io.Copy(io.Discard, response.Body); err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != want {
			t.Fatalf("%s: status %d, want %d", path, response.StatusCode, want)
		}
	}
	send("/200", nil, 200)
	send("/204", strings.NewReader(strings.Repeat("a", size)), 204)
	send("/302", nil, 302)
	send("/404", nil, 404)
	send("/500", nil, 500)
	send("/slow", nil, 200)
	echo, err := websocket.Dial("ws://"+proxyURL.Host+"/echo", "", proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	message, answer := make([]byte, 1<<20), make([]byte, 1<<20)
	if _, err := echo.Write(message); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(echo, answer); err != nil {
		t.Fatal(err)
	}

	// The traffic of a WebSocket counts while it is still open.
	load := func() adminmodels.UsageDaily {
		manager.Usage.Save(ctx)
		var rows []adminmodels.UsageDaily
		if err := db.Find(&rows).Error; err != nil || len(rows) != 1 {
			t.Fatalf("rows %+v, error %v", rows, err)
		}
		return rows[0]
	}
	got := load()
	if got.TeamID != member.TeamID || got.UserID != user.ID || got.Address != "shop" {
		t.Errorf("counted for %d, %d, %q", got.TeamID, got.UserID, got.Address)
	}
	if got.Requests != 7 || got.Status2xx != 4 || got.Status3xx != 1 || got.Status4xx != 1 || got.Status5xx != 1 || got.Failures != 1 {
		t.Errorf("requests: %+v", got.UsageCounts)
	}
	if want := int64(12 << 20); got.Bytes < want || got.Bytes > want+want/50 {
		t.Errorf("%d bytes, want %d and a little for headers", got.Bytes, want)
	}
	timed := got.Ms25 + got.Ms50 + got.Ms100 + got.Ms200 + got.Ms400 + got.Ms800 + got.Ms1600 + got.Ms3200 + got.Ms6400 + got.MsMore
	if timed != 6 || got.Ms200+got.Ms400+got.Ms800 == 0 {
		t.Errorf("times: %+v", got.UsageCounts)
	}
	echo.Close()

	// The local app stops.
	local.CloseClientConnections()
	local.Close()
	response, err := visitor.Get(proxy.URL + "/200")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if after := load(); after.Requests != 8 || after.Failures != 2 {
		t.Errorf("with the local app stopped: status %d, counts %+v", response.StatusCode, after.UsageCounts)
	}
}
