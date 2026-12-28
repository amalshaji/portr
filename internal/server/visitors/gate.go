// Package visitors decides who may open an HTTP tunnel. A team can limit its
// tunnels to its own members, who sign in on the dashboard first.
package visitors

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/amalshaji/portr/internal/server/access"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/config"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
)

const (
	loadTimeout = 3 * time.Second
	// rulesTrusted is how long members keep access to team-only tunnels while
	// the rules cannot be read again.
	rulesTrusted = 5 * time.Minute
	// idleRules is how long the rules of a team without a tunnel are kept. A
	// tunnel that is just opening is not listed yet.
	idleRules = time.Minute
)

// Gate checks visitors against rules in memory.
type Gate struct {
	db     *gorm.DB
	config *config.Config

	codes *ratelimit.Limiter // tries to finish a sign-in, for each network

	keyMu sync.Mutex
	key   []byte

	mu     sync.Mutex
	teams  map[uint]*teamRules
	visits map[*visit]struct{}
}

type teamRules struct {
	access     string
	subdomains map[string]string // names with a rule of their own
	members    map[uint]bool     // only loaded if a rule needs them
	loadedAt   time.Time
}

// visit is one request that is being answered. WebSockets last for hours.
type visit struct {
	teamID    uint
	subdomain string
	pass      *pass // nil on a public tunnel
	end       context.CancelFunc
}

func New(db *gorm.DB, cfg *config.Config) *Gate {
	return &Gate{db: db, config: cfg, codes: ratelimit.New(ratelimit.Rule{Burst: 30, Every: 2 * time.Second}), teams: make(map[uint]*teamRules), visits: make(map[*visit]struct{})}
}

func (t *teamRules) teamOnly(subdomain string) bool {
	rule := t.subdomains[subdomain]
	if rule == "" {
		rule = t.access
	}
	// Anything unexpected counts as the stricter rule.
	return rule != models.TunnelAccessPublic
}

func (t *teamRules) allows(teamID uint, subdomain string, p *pass) bool {
	if !t.teamOnly(subdomain) {
		return true
	}
	return p != nil && p.teamID == teamID && time.Now().Before(p.expires) &&
		t.members[p.userID] && time.Since(t.loadedAt) < rulesTrusted
}

// Admit lets a visitor through to the tunnel, or answers them and returns nil.
// The caller passes the returned request on and calls done after answering it.
func (g *Gate) Admit(w http.ResponseWriter, r *http.Request, subdomain string, teamID uint) (admitted *http.Request, done func()) {
	subdomain = strings.ToLower(subdomain)
	token, state := takeCookies(r)

	rules := g.rules(r.Context(), teamID)
	if rules == nil {
		refuse(w, http.StatusServiceUnavailable, "rules-unavailable", "Try again in a moment", "Portr could not check who may open this tunnel.")
		return nil, nil
	}
	if r.URL.Path == CallbackPath {
		g.finishSignIn(w, r, subdomain, teamID, state)
		return nil, nil
	}

	var p *pass
	if rules.teamOnly(subdomain) && token != "" {
		key, err := g.signingKey(r.Context())
		if err != nil {
			log.Error("Failed to load the key for visitor cookies", "error", err)
			refuse(w, http.StatusServiceUnavailable, "rules-unavailable", "Try again in a moment", "Portr could not check who may open this tunnel.")
			return nil, nil
		}
		p = readPass(key, r.Host, token)
	}

	ctx, cancel := context.WithCancel(r.Context())
	v := &visit{teamID: teamID, subdomain: subdomain, pass: p, end: cancel}
	g.mu.Lock()
	// The rules may have changed since. Refresh looks at every visit under the
	// same lock, so none is missed.
	if current := g.teams[teamID]; current != nil {
		rules = current
	}
	allowed := rules.allows(teamID, subdomain, p)
	if allowed {
		g.visits[v] = struct{}{}
	}
	g.mu.Unlock()
	if !allowed {
		cancel()
		g.askToSignIn(w, r, state)
		return nil, nil
	}
	if p != nil && !g.fromOwnPages(r) {
		cancel()
		g.leave(v)
		refuse(w, http.StatusForbidden, "cross-origin", "This request came from another site", "Only pages of this tunnel can use the visitor's sign-in.")
		return nil, nil
	}
	return r.WithContext(ctx), func() {
		cancel()
		g.leave(v)
	}
}

func (g *Gate) leave(v *visit) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.visits, v)
}

// fromOwnPages reports whether the visitor's own click or a page of this same
// tunnel made the request. Browsers count all tunnels as one site, so they send
// the cookie along when a page of any other tunnel asks.
func (g *Gate) fromOwnPages(r *http.Request) bool {
	upgrade := r.Header.Get("Upgrade") != ""
	site := r.Header.Get("Sec-Fetch-Site")
	if site != "" && !upgrade {
		if site == "same-origin" || site == "none" {
			return true
		}
		// A link from elsewhere may open a page, but not inside another one.
		return r.Method == http.MethodGet && r.Header.Get("Sec-Fetch-Mode") == "navigate" && r.Header.Get("Sec-Fetch-Dest") == "document"
	}
	// Browsers do not send Sec-Fetch-Site with every WebSocket, and old ones
	// never do. Tools outside a browser send neither header.
	scheme := "https://"
	if g.config.Admin.TunnelsUseHTTP {
		scheme = "http://"
	}
	for _, origin := range r.Header["Origin"] {
		if !strings.EqualFold(origin, scheme+r.Host) {
			return false
		}
	}
	return site == "" || site == "same-origin" || site == "none"
}

// rules returns what is in memory, and reads the rules of a team that is
// missing there. It returns nil if that fails.
func (g *Gate) rules(ctx context.Context, teamID uint) *teamRules {
	g.mu.Lock()
	rules := g.teams[teamID]
	g.mu.Unlock()
	if rules != nil {
		return rules
	}
	if err := g.Load(ctx, teamID); err != nil {
		log.Error("Failed to load who may open a team's tunnels", "team_id", teamID, "error", err)
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.teams[teamID]
}

// Load reads the current rules of a team. Tunnels do this before they open, so
// that their visitors do not depend on the database.
func (g *Gate) Load(ctx context.Context, teamID uint) error {
	return g.load(ctx, []uint{teamID})
}

func (g *Gate) load(ctx context.Context, teamIDs []uint) error {
	ctx, cancel := context.WithTimeout(ctx, loadTimeout)
	defer cancel()
	loaded, err := loadRules(ctx, g.db, teamIDs)
	if err != nil {
		return err
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	reloaded := make(map[uint]bool, len(teamIDs))
	for _, id := range teamIDs {
		reloaded[id] = true
		if rules := loaded[id]; rules == nil {
			delete(g.teams, id)
		} else if current := g.teams[id]; current == nil || current.loadedAt.Before(rules.loadedAt) {
			g.teams[id] = rules
		}
	}
	for v := range g.visits {
		if !reloaded[v.teamID] {
			continue
		}
		if rules := g.teams[v.teamID]; rules == nil || !rules.allows(v.teamID, v.subdomain, v.pass) {
			v.end()
		}
	}
	return nil
}

// Watch keeps the rules of teams with an open tunnel current until ctx ends,
// and ends visits that they no longer allow.
func (g *Gate) Watch(ctx context.Context, tunnels access.Tunnels, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := g.Refresh(ctx, tunnels); err != nil && ctx.Err() == nil {
				log.Error("Failed to refresh who may open tunnels", "error", err)
			}
		}
	}
}

func (g *Gate) Refresh(ctx context.Context, tunnels access.Tunnels) error {
	open := make(map[uint]bool)
	for _, session := range tunnels.LiveSessions() {
		open[session.TeamID] = true
	}
	g.mu.Lock()
	for id, rules := range g.teams {
		if !open[id] && time.Since(rules.loadedAt) > idleRules {
			delete(g.teams, id)
		}
	}
	teamIDs := make([]uint, 0, len(open))
	for id := range open {
		teamIDs = append(teamIDs, id)
	}
	g.mu.Unlock()
	if len(teamIDs) == 0 {
		return nil
	}
	return g.load(ctx, teamIDs)
}

func loadRules(ctx context.Context, db *gorm.DB, teamIDs []uint) (map[uint]*teamRules, error) {
	db = db.WithContext(ctx)
	now := time.Now()
	rules := make(map[uint]*teamRules, len(teamIDs))
	for len(teamIDs) > 0 {
		ids := teamIDs[:min(len(teamIDs), 500)]
		teamIDs = teamIDs[len(ids):]

		var teams []models.Team
		if err := db.Select("id", "tunnel_access").Where("id IN ?", ids).Find(&teams).Error; err != nil {
			return nil, err
		}
		var reservations []models.SubdomainReservation
		if err := db.Select("team_id", "subdomain", "access").Where("team_id IN ? AND access <> ''", ids).Find(&reservations).Error; err != nil {
			return nil, err
		}
		for _, team := range teams {
			rules[team.ID] = &teamRules{access: team.TunnelAccess, subdomains: make(map[string]string), loadedAt: now}
		}
		needMembers := make([]uint, 0, len(teams))
		for _, reservation := range reservations {
			if team := rules[reservation.TeamID]; team != nil {
				team.subdomains[strings.ToLower(reservation.Subdomain)] = reservation.Access
			}
		}
		for _, team := range teams {
			if team.TunnelAccess != models.TunnelAccessPublic || len(rules[team.ID].subdomains) > 0 {
				rules[team.ID].members = make(map[uint]bool)
				needMembers = append(needMembers, team.ID)
			}
		}
		if len(needMembers) == 0 {
			continue
		}
		var members []models.TeamUser
		if err := db.Select("team_id", "user_id").Where("team_id IN ?", needMembers).Find(&members).Error; err != nil {
			return nil, err
		}
		for _, member := range members {
			rules[member.TeamID].members[member.UserID] = true
		}
	}
	return rules, nil
}

// askToSignIn sends a page load to the dashboard. Scripts, images, webhooks and
// command line tools cannot sign in there and get an error.
func (g *Gate) askToSignIn(w http.ResponseWriter, r *http.Request, state string) {
	if !isPageLoad(r) {
		refuse(w, http.StatusUnauthorized, "sign-in-required", "Sign in to open this tunnel", "Only people in its team can open it.")
		return
	}
	if !isState(state) {
		state = newState()
	}
	// Refreshed on every try, so that several tabs can sign in together.
	setCookie(w, stateCookie, state, stateLifetime)
	query := url.Values{"host": {strings.ToLower(r.Host)}, "challenge": {hashSecret(state)}, "next": {localPath(r.URL.RequestURI())}}
	redirect(w, g.config.Admin.DomainAddress()+models.TunnelLoginPath+"?"+query.Encode())
}

func isPageLoad(r *http.Request) bool {
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.Header.Get("Upgrade") != "" {
		return false
	}
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" {
		// The dashboard does not open inside another page.
		return mode == "navigate" && r.Header.Get("Sec-Fetch-Dest") == "document"
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}
