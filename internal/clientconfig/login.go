package clientconfig

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-resty/resty/v2"
)

// HostedServer is the server that Portr runs for its customers.
const HostedServer = "app.portr.dev"

const loginTimeout = 5 * time.Minute

var (
	ErrLoginCancelled = errors.New("the login was cancelled in the browser")
	ErrLoginTimeout   = errors.New("nobody approved the login within 5 minutes; run `portr auth login` again")
)

// LoginRemote is the server to log in to when none is named: the one in the
// config file, or else the hosted one.
func LoginRemote() string {
	if checkDefaultConfigFileExists() {
		if current, err := readConfig(DefaultConfigPath); err == nil && current.ServerUrl != "" {
			return current.ServerUrl
		}
	}
	return HostedServer
}

// BrowserLogin has someone approve this computer in the browser, saves the key
// and returns the name of the team. show gets the address to open.
func BrowserLogin(ctx context.Context, remote string, show func(address string)) (string, error) {
	base := strings.TrimRight(remoteAddress(remote), "/")
	if err := checkBrowserLogin(ctx, base); err != nil {
		return "", err
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("could not wait for the browser: %w", err)
	}
	login := &browserLogin{base: base, remote: remote, secret: rand.Text(), state: rand.Text(), done: make(chan struct{})}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", login.callback)
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer func() {
		// Let the browser get its answer before the listener goes.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()

	show(login.address(listener.Addr().(*net.TCPAddr).Port))

	ctx, cancel := context.WithTimeoutCause(ctx, loginTimeout, ErrLoginTimeout)
	defer cancel()
	select {
	case <-login.done:
		return login.team, login.err
	case <-ctx.Done():
		return "", context.Cause(ctx)
	}
}

type browserLogin struct {
	base, remote  string
	secret, state string

	once sync.Once
	done chan struct{}
	team string
	err  error
}

func (l *browserLogin) address(port int) string {
	challenge := sha256.Sum256([]byte(l.secret))
	return l.base + "/cli/login?" + url.Values{
		"port":      {strconv.Itoa(port)},
		"state":     {l.state},
		"challenge": {hex.EncodeToString(challenge[:])},
		"name":      {computerName()},
	}.Encode()
}

// callback gets the browser back from the dashboard. Anything on this computer
// can call it, so requests without the right state change nothing.
func (l *browserLogin) callback(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(l.state)) != 1 {
		http.Error(w, "This login link is not valid. Run portr auth login again.", http.StatusBadRequest)
		return
	}
	l.once.Do(func() {
		defer close(l.done)
		if query.Get("error") != "" {
			l.err = ErrLoginCancelled
			return
		}
		var key string
		key, l.team, l.err = exchangeLoginCode(l.base, query.Get("code"), l.secret)
		if l.err == nil {
			l.err = GetConfig(key, l.remote)
		}
	})

	result := "connected"
	switch {
	case errors.Is(l.err, ErrLoginCancelled):
		result = "cancelled"
	case l.err != nil:
		result = "failed"
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, l.base+"/cli/login?result="+result, http.StatusSeeOther)
}

func exchangeLoginCode(base, code, secret string) (key, team string, err error) {
	var result struct {
		SecretKey string `json:"secret_key"`
		TeamName  string `json:"team_name"`
	}
	var failure apiError
	resp, err := resty.New().SetTimeout(30 * time.Second).R().
		SetResult(&result).
		SetError(&failure).
		SetBody(map[string]string{"code": code, "secret": secret}).
		Post(base + "/api/v1/cli/token")
	if err != nil {
		return "", "", err
	}
	if resp.IsError() {
		if message := failure.String(); message != "" {
			return "", "", errors.New(message)
		}
		return "", "", errors.New(resp.Status())
	}
	if result.SecretKey == "" {
		return "", "", errors.New("the server sent no key")
	}
	return result.SecretKey, result.TeamName, nil
}

// checkBrowserLogin finds out before the browser opens that a server cannot be
// reached, or is too old to have the page.
func checkBrowserLogin(ctx context.Context, base string) error {
	resp, err := resty.New().SetTimeout(15 * time.Second).R().
		SetContext(ctx).
		SetBody(map[string]string{}).
		Post(base + "/api/v1/cli/token")
	if err != nil {
		return fmt.Errorf("could not reach %s: %w", base, err)
	}
	switch resp.StatusCode() {
	case http.StatusBadRequest, http.StatusTooManyRequests:
		return nil
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return fmt.Errorf("%s does not support browser login; copy the `portr auth set` command from its dashboard", base)
	default:
		return fmt.Errorf("%s answered %s", base, resp.Status())
	}
}

func computerName() string {
	system := map[string]string{"darwin": "macOS", "linux": "Linux", "windows": "Windows"}[runtime.GOOS]
	if system == "" {
		system = runtime.GOOS
	}
	host, err := os.Hostname()
	if err != nil || host == "" {
		return system
	}
	return strings.TrimSuffix(host, ".local") + ", " + system
}
