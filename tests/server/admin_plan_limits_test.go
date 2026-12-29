package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
)

func TestPlanLimit_InvitesHoldAPlace(t *testing.T) {
	i := newInviteTest(t)
	i.db.Model(&models.Plan{}).Where("id = ?", models.PlanTeam).Update("max_people", 3)
	givePlan(t, i.db, i.team, models.PlanTeam)

	first, _ := i.invite("one@example.com", models.RoleMember)
	i.invite("two@example.com", models.RoleMember)
	refused := i.call("POST", invitesPath, `{"email":"three@example.com","role":"member"}`, i.owner, http.StatusForbidden)
	if refused["code"] != "people_limit" || !strings.Contains(fmt.Sprint(refused["message"]), "3 people") {
		t.Fatalf("over the limit: %v", refused)
	}

	// An expired invite gives its place back, so it can't be sent again later.
	i.db.Model(&models.TeamInvite{}).Where("email = ?", "one@example.com").Update("expires_at", time.Now().UTC().Add(-time.Hour))
	i.invite("three@example.com", models.RoleMember)
	i.call("POST", first+"/resend", "", i.owner, http.StatusForbidden)

	givePlan(t, i.db, i.team, models.PlanSolo)
	i.call("PATCH", autoSignupPath, `{"enabled":false}`, i.owner, http.StatusOK)
	refused = i.call("POST", invitesPath, `{"email":"four@example.com","role":"member"}`, i.owner, http.StatusForbidden)
	if !strings.Contains(fmt.Sprint(refused["message"]), "move to the Team plan") {
		t.Fatalf("on Solo: %v", refused)
	}
}

func TestPlanLimit_AcceptingAnInviteAfterASmallerPlan(t *testing.T) {
	i := newInviteTest(t)
	givePlan(t, i.db, i.team, models.PlanTeam)
	_, token := i.invite("late@example.com", models.RoleMember)
	givePlan(t, i.db, i.team, models.PlanSolo)
	session := i.signIn("late@example.com")
	for range 2 {
		if refused := i.accept(token, session, http.StatusForbidden); refused["code"] != "people_limit" {
			t.Fatalf("accept: %v", refused)
		}
	}
	// The owner hears about it once, and the invite still works later.
	select {
	case mail := <-i.mail:
		if !strings.Contains(mail, "late@example.com tried to join") {
			t.Fatalf("mail: %s", mail)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the owner was not told")
	}
	if len(i.mail) != 0 {
		t.Fatal("the owner was told twice")
	}
	givePlan(t, i.db, i.team, models.PlanTeam)
	i.accept(token, session, http.StatusOK)
}

func TestPlanLimit_ManyPeopleJoinAtOnce(t *testing.T) {
	i := newInviteTest(t)
	useOneConnection(t, i.db)
	givePlan(t, i.db, i.team, models.PlanTeam)
	i.openTo("example.com")
	var joined sync.Map
	var wg sync.WaitGroup
	for n := range 15 {
		email := fmt.Sprintf("dev%d@example.com", n)
		session := CreateSessionForUser(t, i.db, CreateTestUser(t, i.db, email, false))
		i.prove(session, email, 0)
		wg.Go(func() {
			status, _, _ := callJSON(t, i.srv, "POST", fmt.Sprintf("/api/v1/user/me/open-teams/%d/join", i.team.ID), "", session, "")
			joined.Store(email, status)
		})
	}
	wg.Wait()
	counts := map[any]int{}
	joined.Range(func(_, status any) bool { counts[status]++; return true })
	// The owner is the tenth person.
	if counts[http.StatusOK] != 9 || counts[http.StatusForbidden] != 6 {
		t.Fatalf("answers: %v", counts)
	}
}

func TestPlanLimit_NoAutomaticSignupOnSolo(t *testing.T) {
	i := newInviteTest(t)
	givePlan(t, i.db, i.team, models.PlanTeam)
	i.openTo("example.com")
	i.call("PATCH", autoSignupPath, `{"enabled":false}`, i.owner, http.StatusOK)
	givePlan(t, i.db, i.team, models.PlanSolo)
	if refused := i.call("PATCH", autoSignupPath, `{"enabled":true}`, i.owner, http.StatusForbidden); refused["code"] != "people_limit" {
		t.Fatalf("on Solo: %v", refused)
	}
}

func TestPlanLimit_DomainsAndNames(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	givePlan(t, db, team, models.PlanSolo)
	session := CreateSessionForUser(t, db, owner)
	hosted := newHostedServer(t, db)
	call := func(path, body string, want int) map[string]any {
		t.Helper()
		status, response, _ := callJSON(t, hosted, "POST", path, body, session, team.Slug)
		if status != want {
			t.Fatalf("%s %s: %d %v, want %d", path, body, status, response, want)
		}
		return response
	}
	const names, domains = "/api/v1/reserved-subdomains/", "/api/v1/custom-domains"

	// newHostedServer allows 3 names.
	for _, name := range []string{"one", "two", "three"} {
		call(names, fmt.Sprintf(`{"subdomain":%q}`, name), http.StatusCreated)
	}
	call(names, `{"subdomain":"four"}`, http.StatusConflict)
	db.Model(team).Update("reserved_subdomain_limit", 4)
	call(names, `{"subdomain":"four"}`, http.StatusCreated)
	if refused := call(names, `{"subdomain":"five"}`, http.StatusConflict); !strings.Contains(fmt.Sprint(refused["message"]), "up to 4 subdomains") {
		t.Fatalf("names: %v", refused)
	}
	if _, list, _ := callJSON(t, hosted, "GET", names, "", session, team.Slug); list["limit"] != float64(4) {
		t.Fatalf("list: limit %v", list["limit"])
	}

	call(domains, `{"domain":"dev.customer.com","subdomain":"one"}`, http.StatusCreated)
	call(domains, `{"domain":"dev.customer.com","subdomain":"one"}`, http.StatusConflict)
	if refused := call(domains, `{"domain":"two.customer.com","subdomain":"two"}`, http.StatusForbidden); refused["code"] != "custom_domain_limit" {
		t.Fatalf("domains: %v", refused)
	}
}
