package server_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/access"
	adminmodels "github.com/amalshaji/portr/internal/server/admin/models"
	serverconfig "github.com/amalshaji/portr/internal/server/config"
	serverdb "github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/proxy"
	"github.com/amalshaji/portr/internal/server/service"
	sshd "github.com/amalshaji/portr/internal/server/ssh"
	"github.com/amalshaji/portr/internal/server/wstunnel"
	gossh "golang.org/x/crypto/ssh"
)

func TestRemovingMemberClosesTheirWebSocketTunnel(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	useOneConnection(t, db)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, adminmodels.RoleAdmin)
	member := &adminmodels.TeamUser{UserID: CreateTestUser(t, db, "member@example.com", false).ID, TeamID: team.ID, Role: adminmodels.RoleMember}
	if err := db.Create(member).Error; err != nil {
		t.Fatalf("add member: %v", err)
	}
	member.Team = *team
	subdomain := "shop"
	reserved := adminmodels.NewConnection(adminmodels.ConnectionTypeHTTP, &subdomain, member)
	if err := db.Create(reserved).Error; err != nil {
		t.Fatalf("create connection: %v", err)
	}
	local, host, port := newHTTPBodyServer(t, "local")
	defer local.Close()

	tunnels := service.New(&serverdb.Db{Conn: db})
	manager := wstunnel.New(&serverconfig.Config{}, tunnels)
	proxyServer := newWSTunnelHTTPProxy(t, manager, subdomain)
	defer proxyServer.Close()
	proxyURL, err := url.Parse(proxyServer.URL)
	if err != nil {
		t.Fatalf("parse proxy url: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startHTTPClient(t, ctx, manager, newClientTestDB(t), proxyURL.Host, member.SecretKey, reserved.ID, subdomain, host, port)
	waitFor(t, "the tunnel to open", func() bool { return manager.HasHTTPBackend(subdomain) })

	if err := access.CloseRevoked(ctx, manager, tunnels); err != nil || !manager.HasHTTPBackend(subdomain) {
		t.Fatalf("a member in good standing lost their tunnel, error %v", err)
	}
	if status := removeTeamUser(t, NewTestServer(t, db), CreateSessionForUser(t, db, owner), member); status != http.StatusOK {
		t.Fatalf("remove member: status %d", status)
	}
	if err := access.CloseRevoked(ctx, manager, tunnels); err != nil {
		t.Fatalf("close revoked: %v", err)
	}
	if manager.HasHTTPBackend(subdomain) {
		t.Fatal("the tunnel outlived the membership")
	}
	// The client keeps trying to reconnect with the same connection ID.
	time.Sleep(1500 * time.Millisecond)
	if manager.HasHTTPBackend(subdomain) {
		t.Fatal("a removed member reconnected")
	}
}

func TestRotatingKeyClosesSSHTunnel(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	useOneConnection(t, db)
	user := CreateTestUser(t, db, "dev@example.com", false)
	team, member := CreateTeamAndTeamUser(t, db, "Acme", user, adminmodels.RoleAdmin)
	reserved := adminmodels.NewConnection(adminmodels.ConnectionTypeTCP, nil, member)
	if err := db.Create(reserved).Error; err != nil {
		t.Fatalf("create connection: %v", err)
	}

	tunnels := service.New(&serverdb.Db{Conn: db})
	sshServer := sshd.New(&serverconfig.SshConfig{}, proxy.New(&serverconfig.Config{}), tunnels)
	server := sshServer.Build()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	client, err := gossh.Dial("tcp", listener.Addr().String(), &gossh.ClientConfig{
		User:            reserved.ID + ":" + member.SecretKey,
		Auth:            []gossh.AuthMethod{gossh.Password("")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer client.Close()
	waitFor(t, "the session to be listed", func() bool { return len(sshServer.LiveSessions()) == 1 })

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/user/me/rotate-secret-key", nil)
	req.Header.Set("Cookie", SessionCookieValue(CreateSessionForUser(t, db, user)))
	req.Header.Set("X-Team-Slug", team.Slug)
	resp := DoRequest(t, NewTestServer(t, db), req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rotate key: status %d", resp.StatusCode)
	}
	if err := access.CloseRevoked(context.Background(), sshServer, tunnels); err != nil {
		t.Fatalf("close revoked: %v", err)
	}
	closed := make(chan struct{})
	go func() { _ = client.Wait(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the tunnel outlived the key")
	}
	waitFor(t, "the session to be forgotten", func() bool { return len(sshServer.LiveSessions()) == 0 })
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTeamRulesStopTunnels(t *testing.T) {
	suspended := map[string]any{"suspended_at": time.Now()}
	unpaid := map[string]any{"given_plan": ""}
	for name, tt := range map[string]struct {
		hosted bool
		change map[string]any
		code   string
	}{
		"suspended":             {true, suspended, "team_suspended"},
		"unpaid":                {true, unpaid, "no_plan"},
		"self-hosted suspended": {false, suspended, ""},
		"self-hosted unpaid":    {false, unpaid, ""},
	} {
		t.Run(name, func(t *testing.T) {
			hosted := tt.hosted
			db, cleanup := NewTestDB(t)
			defer cleanup()
			useOneConnection(t, db)
			team, member := CreateTeamAndTeamUser(t, db, "Acme", CreateTestUser(t, db, "owner@example.com", false), adminmodels.RoleOwner)
			if hosted {
				givePlan(t, db, team, adminmodels.PlanSolo)
			}
			subdomain := "shop"
			reserved := adminmodels.NewConnection(adminmodels.ConnectionTypeHTTP, &subdomain, member)
			if err := db.Create(reserved).Error; err != nil {
				t.Fatal(err)
			}
			local, host, port := newHTTPBodyServer(t, "local")
			defer local.Close()

			tunnels := service.New(&serverdb.Db{Conn: db})
			tunnels.Hosted = hosted
			manager := wstunnel.New(&serverconfig.Config{}, tunnels)
			proxyServer := newWSTunnelHTTPProxy(t, manager, subdomain)
			defer proxyServer.Close()
			proxyURL, err := url.Parse(proxyServer.URL)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			startHTTPClient(t, ctx, manager, newClientTestDB(t), proxyURL.Host, member.SecretKey, reserved.ID, subdomain, host, port)
			waitFor(t, "the tunnel to open", func() bool { return manager.HasHTTPBackend(subdomain) })

			if err := access.CloseRevoked(ctx, manager, tunnels); err != nil || !manager.HasHTTPBackend(subdomain) {
				t.Fatalf("a team in good standing lost its tunnel, error %v", err)
			}
			if err := db.Model(team).Updates(tt.change).Error; err != nil {
				t.Fatal(err)
			}
			if err := access.CloseRevoked(ctx, manager, tunnels); err != nil {
				t.Fatal(err)
			}
			if got := manager.HasHTTPBackend(subdomain); got == hosted {
				t.Fatalf("tunnel open after the change = %v", got)
			}

			server := NewTestServerWithConfig(t, db, func(cfg *serverconfig.AdminConfig) { cfg.Hosted = hosted })
			request := httptest.NewRequest("POST", "/api/v1/connections/", strings.NewReader(`{"connection_type":"tcp","secret_key":"`+member.SecretKey+`"}`))
			request.Header.Set("Content-Type", "application/json")
			response := DoRequest(t, server, request)
			body, _ := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if hosted && (response.StatusCode != http.StatusForbidden || !strings.Contains(string(body), tt.code)) {
				t.Fatalf("request for a tunnel: %d %s", response.StatusCode, body)
			}
			if !hosted && response.StatusCode != http.StatusOK {
				t.Fatalf("self-hosted request for a tunnel: %d %s", response.StatusCode, body)
			}

			if !hosted {
				return
			}
			// The client keeps trying to come back with the same connection ID.
			time.Sleep(1500 * time.Millisecond)
			if manager.HasHTTPBackend(subdomain) {
				t.Fatal("the team reconnected")
			}
			if err := db.Model(team).Updates(map[string]any{"suspended_at": nil, "given_plan": adminmodels.PlanSolo}).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := tunnels.GetReservedConnectionById(ctx, reserved.ID); err != nil {
				t.Fatalf("undoing the change did not help: %v", err)
			}
		})
	}
}
