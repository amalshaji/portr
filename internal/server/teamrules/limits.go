package teamrules

import (
	"fmt"

	"github.com/amalshaji/portr/internal/constants"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/support"
)

// CodePeopleLimit is the code of a refusal because the team is full.
const CodePeopleLimit = "people_limit"

// limitsOf returns the row of a plan. Without a plan it returns the most that
// any plan allows.
func limitsOf(plans []models.Plan, id string) models.Plan {
	var most models.Plan
	for _, plan := range plans {
		if plan.ID == id {
			return plan
		}
		most.MaxPeople = max(most.MaxPeople, plan.MaxPeople)
		most.MaxHTTPTunnels = max(most.MaxHTTPTunnels, plan.MaxHTTPTunnels)
		most.MaxTCPTunnels = max(most.MaxTCPTunnels, plan.MaxTCPTunnels)
		most.MaxCustomDomains = max(most.MaxCustomDomains, plan.MaxCustomDomains)
		most.MaxDataGB = max(most.MaxDataGB, plan.MaxDataGB)
	}
	return most
}

// MaxTunnels is how many tunnels of a connection type the team may have open.
// On self-hosted servers, which load no rules, it is 0 and there is no limit.
func (r Rules) MaxTunnels(connectionType string) int {
	if connectionType == string(constants.Tcp) {
		return r.Limits.MaxTCPTunnels
	}
	return r.Limits.MaxHTTPTunnels
}

// RefuseTunnel returns why the team may not open one more tunnel of this type,
// or nil.
func (r Rules) RefuseTunnel(connectionType string, open int) error {
	limit := r.MaxTunnels(connectionType)
	if limit == 0 || open < limit {
		return nil
	}
	kind := "HTTP"
	if connectionType == string(constants.Tcp) {
		kind = "TCP"
	}
	return r.full("tunnel_limit", count(limit, kind+" tunnel")+" at once")
}

// RefusePerson returns why nobody else can join the team, or nil. People counts
// its members, and its open invites where those should hold a place.
func (r Rules) RefusePerson(people int64) error {
	if people < int64(r.Limits.MaxPeople) {
		return nil
	}
	allowed := count(r.Limits.MaxPeople, "person")
	return r.full(CodePeopleLimit, allowed)
}

// RefuseCustomDomain returns why the team may not add a domain, or nil.
func (r Rules) RefuseCustomDomain(domains int64) error {
	if domains < int64(r.Limits.MaxCustomDomains) {
		return nil
	}
	return r.full("custom_domain_limit", count(r.Limits.MaxCustomDomains, "custom domain"))
}

func (r Rules) full(code, allowed string) *Refusal {
	switch r.Plan {
	case "":
		return &Refusal{code, fmt.Sprintf("A team can have %s", allowed)}
	case models.PlanSolo:
		// The Team plan does not raise every limit.
		if code == "custom_domain_limit" {
			break
		}
		return &Refusal{code, fmt.Sprintf("The %s plan allows %s. The team's owner can move to the Team plan in the dashboard", r.Limits.Name, allowed)}
	}
	return &Refusal{code, fmt.Sprintf("The %s plan allows %s. %s if your team needs more", r.Limits.Name, allowed, support.Contact())}
}

func count(number int, thing string) string {
	if number == 1 {
		return "1 " + thing
	}
	if thing == "person" {
		return fmt.Sprintf("%d people", number)
	}
	return fmt.Sprintf("%d %ss", number, thing)
}
