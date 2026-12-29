package visitors

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/utils"
	"github.com/charmbracelet/log"
	"gorm.io/gorm/clause"
)

const (
	// CallbackPath is where the dashboard sends visitors back to. The app behind
	// the tunnel never gets requests for it.
	CallbackPath = "/_portr/auth/callback"

	// Browsers accept a __Host- cookie only from the exact host it belongs to,
	// so no other tunnel can set or replace it.
	passCookie  = "__Host-portr_visitor"
	stateCookie = "__Host-portr_visitor_state"

	passLifetime  = 12 * time.Hour
	stateLifetime = 10 * time.Minute

	signingKeyName = "visitor-cookies"
)

var errCodeInvalid = errors.New("tunnel sign-in code is not valid")

// pass is what the cookie says about a visitor.
type pass struct {
	userID, teamID uint
	expires        time.Time
}

func (p *pass) sign(key []byte, host string) string {
	payload := fmt.Sprintf("%d.%d.%d", p.userID, p.teamID, p.expires.Unix())
	return payload + "." + signature(key, host, payload)
}

func signature(key []byte, host, payload string) string {
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "%s\n%s", strings.ToLower(host), payload)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// readPass returns nil for a cookie that this server did not make for host.
func readPass(key []byte, host, token string) *pass {
	at := strings.LastIndexByte(token, '.')
	if at < 0 || !hmac.Equal([]byte(token[at+1:]), []byte(signature(key, host, token[:at]))) {
		return nil
	}
	fields := strings.Split(token[:at], ".")
	if len(fields) != 3 {
		return nil
	}
	var numbers [3]uint64
	for i, field := range fields {
		var err error
		if numbers[i], err = strconv.ParseUint(field, 10, 63); err != nil {
			return nil
		}
	}
	return &pass{userID: uint(numbers[0]), teamID: uint(numbers[1]), expires: time.Unix(int64(numbers[2]), 0)}
}

// signingKey is kept in the database, so that a restart signs nobody out.
func (g *Gate) signingKey(ctx context.Context) ([]byte, error) {
	g.keyMu.Lock()
	defer g.keyMu.Unlock()
	if g.key != nil {
		return g.key, nil
	}
	ctx, cancel := context.WithTimeout(ctx, loadTimeout)
	defer cancel()
	db := g.db.WithContext(ctx)
	created := make([]byte, 32)
	if _, err := rand.Read(created); err != nil {
		return nil, err
	}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&models.ServerKey{Name: signingKeyName, Value: hex.EncodeToString(created)}).Error; err != nil {
		return nil, err
	}
	var saved models.ServerKey
	if err := db.Where("name = ?", signingKeyName).First(&saved).Error; err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(saved.Value)
	if err != nil || len(key) < 32 {
		return nil, errors.New("the saved key is damaged")
	}
	g.key = key
	return key, nil
}

// finishSignIn swaps the code from the dashboard for a cookie.
func (g *Gate) finishSignIn(w http.ResponseWriter, r *http.Request, subdomain string, teamID uint, state string) {
	query := r.URL.Query()
	next := localPath(query.Get("next"))
	if wait, ok := g.codes.Take(g.network(r, subdomain)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait/time.Second)+1))
		refuseWithLink(w, http.StatusTooManyRequests, "rate-limited", "Too many attempts", "Wait a moment before you sign in again.", next, "Try again")
		return
	}
	userID, err := g.useCode(r.Context(), query.Get("code"), state, r.Host, teamID)
	if errors.Is(err, errCodeInvalid) {
		refuseWithLink(w, http.StatusBadRequest, "sign-in-failed", "Sign-in did not finish",
			"The link was used already, took too long, or your browser blocks cookies.", next, "Try again")
		return
	}
	var key []byte
	if err == nil {
		key, err = g.signingKey(r.Context())
	}
	// Someone who joined a moment ago is not in memory yet.
	if err == nil {
		err = g.Load(r.Context(), teamID)
	}
	if err != nil {
		log.Error("Failed to finish a tunnel sign-in", "team_id", teamID, "error", err)
		refuseWithLink(w, http.StatusServiceUnavailable, "rules-unavailable", "Try again in a moment", "Portr could not check who may open this tunnel.", next, "Try again")
		return
	}

	p := &pass{userID: userID, teamID: teamID, expires: time.Now().Add(passLifetime)}
	g.mu.Lock()
	rules := g.teams[teamID]
	allowed := rules != nil && rules.allows(teamID, subdomain, p)
	g.mu.Unlock()
	if !allowed {
		refuse(w, http.StatusForbidden, "not-in-team", "You can't open this tunnel", "Only people in its team can open it.")
		return
	}
	setCookie(w, passCookie, p.sign(key, r.Host), passLifetime)
	redirect(w, next)
}

// network returns the public network of a visitor. Visitors of a tunnel whose
// network is unknown share one name.
func (g *Gate) network(r *http.Request, subdomain string) string {
	if peer, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		if network := ratelimit.Network(peer.Addr(), strings.Join(r.Header.Values(g.config.Admin.ClientIPHeader), ",")); network != "" {
			return network
		}
	}
	return "unknown visitors of " + subdomain
}

// useCode returns the person that the dashboard made the code for. The code
// works once, in the browser that asked for it, and for one host and team.
func (g *Gate) useCode(ctx context.Context, code, state, host string, teamID uint) (uint, error) {
	// The dashboard makes codes the same way.
	if !isState(code) || !isState(state) {
		return 0, errCodeInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, loadTimeout)
	defer cancel()
	db := g.db.WithContext(ctx)
	var login models.TunnelLoginCode
	// Find, unlike First, does not log an error for every made-up code.
	found := db.Where("code_hash = ? AND expires_at > ?", hashSecret(code), time.Now().UTC()).Limit(1).Find(&login)
	if found.Error != nil {
		return 0, found.Error
	}
	if found.RowsAffected == 0 {
		return 0, errCodeInvalid
	}
	// Only one of several requests with the code deletes the row.
	used := db.Delete(&models.TunnelLoginCode{}, login.ID)
	if used.Error != nil {
		return 0, used.Error
	}
	if used.RowsAffected == 0 || login.TeamID != teamID || !strings.EqualFold(login.Host, host) ||
		!hmac.Equal([]byte(login.Challenge), []byte(hashSecret(state))) {
		return 0, errCodeInvalid
	}
	return login.UserID, nil
}

// takeCookies removes Portr's own cookies from the request, so that the app
// behind the tunnel never sees them, and leaves the app's cookies as they are.
func takeCookies(r *http.Request) (token, state string) {
	lines := r.Header["Cookie"]
	kept := lines[:0:0]
	found := false
	for _, line := range lines {
		var parts []string
		for part := range strings.SplitSeq(line, ";") {
			name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
			switch strings.TrimSpace(name) {
			case passCookie:
				token, found = value, true
			case stateCookie:
				state, found = value, true
			default:
				parts = append(parts, part)
			}
		}
		if rest := strings.TrimSpace(strings.Join(parts, ";")); rest != "" {
			kept = append(kept, rest)
		}
	}
	if !found {
		return "", ""
	}
	if len(kept) == 0 {
		r.Header.Del("Cookie")
	} else {
		r.Header["Cookie"] = kept
	}
	return token, state
}

func setCookie(w http.ResponseWriter, name, value string, lifetime time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: int(lifetime.Seconds()),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	})
}

func newState() string { return rand.Text() }

func isState(state string) bool {
	return len(state) == len(newState()) && !strings.ContainsFunc(state, func(r rune) bool {
		return (r < 'A' || r > 'Z') && (r < '2' || r > '7')
	})
}

func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// localPath returns raw if it is a page on this host, and "/" otherwise. Very
// long addresses would not survive the way through the dashboard.
func localPath(raw string) string {
	if len(raw) > 2000 || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.Contains(raw, `\`) ||
		strings.ContainsFunc(raw, func(r rune) bool { return r < 0x20 || r == 0x7f }) || strings.HasPrefix(raw, CallbackPath) {
		return "/"
	}
	if parsed, err := url.Parse(raw); err != nil || parsed.Host != "" || parsed.Scheme != "" {
		return "/"
	}
	return raw
}

func redirect(w http.ResponseWriter, address string) {
	w.Header().Set("Location", address)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusFound)
}

func refuse(w http.ResponseWriter, status int, reason, title, message string) {
	refuseWithLink(w, status, reason, title, message, "", "")
}

func refuseWithLink(w http.ResponseWriter, status int, reason, title, message, link, label string) {
	header := w.Header()
	header.Set("X-Portr-Error", "true")
	header.Set("X-Portr-Error-Reason", reason)
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(utils.NoticePage(title, message, link, label)))
}
