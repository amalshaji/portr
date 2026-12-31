package tunneltransport

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	clientcfg "github.com/amalshaji/portr/internal/clientconfig"
	"github.com/amalshaji/portr/internal/constants"
	"github.com/go-resty/resty/v2"
)

func TestReconnectOutlastsOutagesButNotRefusals(t *testing.T) {
	outage := errors.New("connection refused")
	refusal := refusedError{errors.New("server error: Invalid secret key")}

	unlimited := reconnectPolicy{}
	for attempt := 1; attempt <= 1000; attempt++ {
		if unlimited.giveUp(attempt, outage) {
			t.Fatalf("gave up on an outage after %d attempts", attempt)
		}
	}
	for refusals := 1; refusals < maxRefusals; refusals++ {
		if unlimited.giveUp(1000+refusals, refusal) {
			t.Fatalf("gave up after only %d refusals", refusals)
		}
	}
	if !unlimited.giveUp(2000, refusal) {
		t.Fatalf("expected to give up after %d refusals in a row", maxRefusals)
	}

	paused := refusedError{pausedError{errors.New("server error: This team has no active plan")}}
	for attempt := 1; attempt <= 1000; attempt++ {
		if unlimited.giveUp(attempt, paused) {
			t.Fatalf("gave up on a paused team after %d attempts", attempt)
		}
	}
	if delay := reconnectDelay(1, paused); delay < pausedRetry {
		t.Fatalf("asks a paused team's server again after %s", delay)
	}
	if delay := reconnectDelay(1000, refusal); delay >= pausedRetry {
		t.Fatalf("waits %s after an outage", delay)
	}

	limited := reconnectPolicy{maxRetries: 2}
	if limited.giveUp(1, outage) || !limited.giveUp(2, outage) {
		t.Fatal("expected a configured limit to apply to every error")
	}
}

func TestOnlyPortrRefusalsCountAsRefused(t *testing.T) {
	cases := map[string]struct {
		status  int
		body    string
		refused bool
		paused  bool
	}{
		"rotated key":                  {401, `{"message":"Invalid secret key"}`, true, false},
		"subdomain taken":              {409, `{"message":"Subdomain already in use"}`, true, false},
		"reserved subdomain":           {409, `{"message":"reserved","code":"reserved_subdomain"}`, true, false},
		"data used up":                 {403, `{"message":"This team has used its data","code":"data_limit"}`, true, true},
		"no plan":                      {403, `{"message":"This team has no active plan","code":"no_plan"}`, true, true},
		"suspended":                    {403, `{"message":"This team is suspended","code":"team_suspended"}`, true, true},
		"plan is full":                 {403, `{"message":"The Solo plan allows 3 tunnels","code":"http_tunnel_limit"}`, true, false},
		"server database down":         {503, `{"message":"Service unavailable"}`, false, false},
		"load balancer without server": {404, `not found`, false, false},
		"load balancer with same code": {403, `<html></html>`, false, false},
	}
	defer func() { newRestyClient = resty.New }()
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			newRestyClient = func() *resty.Client {
				return resty.NewWithClient(&http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: test.status,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(strings.NewReader(test.body)),
					}, nil
				})})
			}
			_, err := CreateNewConnection(clientcfg.ClientConfig{Tunnel: clientcfg.Tunnel{Type: constants.Http}})
			if err == nil {
				t.Fatal("expected an error")
			}
			var refused refusedError
			if got := errors.As(err, &refused); got != test.refused {
				t.Fatalf("refused=%v, want %v (%v)", got, test.refused, err)
			}
			if got := isPaused(err); got != test.paused {
				t.Fatalf("paused=%v, want %v (%v)", got, test.paused, err)
			}
			if want := "server error: "; test.paused && !strings.HasPrefix(err.Error(), want) {
				t.Fatalf("message changed: %v", err)
			}
		})
	}
}
