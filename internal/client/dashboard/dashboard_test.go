package dashboard

import (
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/client/db"
	config "github.com/amalshaji/portr/internal/clientconfig"
)

func TestDashboardListensOnThisComputerOnly(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := probe.Addr().(*net.TCPAddr).Port
	probe.Close()

	cfg := &config.Config{DashboardPort: port}
	dash := New(&db.Db{}, cfg)
	go func() { _ = dash.Start() }()
	defer dash.app.Shutdown()

	var response *http.Response
	for range 100 {
		if response, err = http.Get(cfg.GetDashboardAddress() + "/is-this-portr-server"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("got status %d", response.StatusCode)
	}

	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range addresses {
		network, ok := address.(*net.IPNet)
		if !ok || network.IP.IsLoopback() || network.IP.To4() == nil {
			continue
		}
		if conn, err := net.DialTimeout("tcp", net.JoinHostPort(network.IP.String(), strconv.Itoa(port)), time.Second); err == nil {
			conn.Close()
			t.Fatalf("the dashboard also listens on %s", network.IP)
		}
	}

	request, _ := http.NewRequest(http.MethodGet, cfg.GetDashboardAddress()+"/api/tunnels/", nil)
	request.Host = "example.com"
	if response, err = http.DefaultClient.Do(request); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("a request for another host name got status %d", response.StatusCode)
	}
}
