package server_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	serverAdmin "github.com/amalshaji/portr/internal/server/admin"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverdb "github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/service"
	"gorm.io/gorm"
)

const teamPath = "/api/v1/team/"

// deletionTest has a team with an owner, an admin and a member, and a row in
// every table that belongs to a team.
type deletionTest struct {
	t                    *testing.T
	db                   *gorm.DB
	srv                  *serverAdmin.Server
	team                 *models.Team
	owner, admin, member *models.TeamUser
	connection           *models.Connection
}

func newDeletionTest(t *testing.T) *deletionTest {
	t.Helper()
	db, cleanup := NewTestDB(t)
	t.Cleanup(cleanup)
	d := &deletionTest{t: t, db: db, srv: newHostedServer(t, db)}
	d.team, d.owner = CreateTeamAndTeamUser(t, db, "Acme", CreateTestUser(t, db, "owner@example.com", false), models.RoleOwner)
	join := func(email, role string) *models.TeamUser {
		member := &models.TeamUser{TeamID: d.team.ID, UserID: CreateTestUser(t, db, email, false).ID, Role: role}
		d.create(member)
		return member
	}
	d.admin, d.member = join("admin@example.com", models.RoleAdmin), join("member@example.com", models.RoleMember)

	name := "acme"
	d.connection = models.NewConnection(models.ConnectionTypeHTTP, &name, d.member)
	d.connection.Status = models.ConnectionStatusActive
	reservation := &models.SubdomainReservation{Subdomain: name, TeamID: d.team.ID, TeamUserID: &d.member.ID}
	now := time.Now().UTC()
	d.create(d.connection, reservation)
	d.create(
		&models.CustomDomain{TeamID: d.team.ID, Domain: "dev.acme.com", ReservationID: &reservation.ID, Token: "t", VerifiedAt: &now, CheckedAt: &now},
		&models.TeamInvite{TeamID: d.team.ID, Email: "new@example.com", Role: models.RoleMember, TokenHash: "h", ExpiresAt: now.Add(time.Hour)},
		&models.TeamHandover{TeamID: d.team.ID, TeamUserID: d.admin.ID, ExpiresAt: time.Now().Add(time.Hour)},
		&models.TeamDomain{TeamID: d.team.ID, Domain: "acme.com", Token: "t", FoundAt: &now},
		&models.TeamRemoval{TeamID: d.team.ID, UserID: CreateTestUser(t, db, "gone@example.com", false).ID},
		&models.AutoSignupDomain{TeamID: d.team.ID, Domain: "acme.com"},
		&models.UsageDaily{TeamID: d.team.ID, Day: "2026-01-02", Address: "acme", UserID: d.member.UserID},
		&models.UsageTeamDaily{TeamID: d.team.ID, Day: "2026-01-02"},
		&models.TunnelLoginCode{TeamID: d.team.ID, UserID: d.owner.UserID, CodeHash: "x"},
		&models.UsageHourly{TeamID: d.team.ID, Hour: now, Address: "acme", UserID: d.member.UserID},
		&models.CLILoginCode{CodeHash: "c", SecretHash: "s", TeamUserID: d.member.ID, ExpiresAt: now.Add(time.Hour)},
		&models.Subscription{TeamID: d.team.ID, RazorpayID: "sub_1", Plan: models.PlanTeam, Status: "cancelled", StatusAt: now},
		&models.Invoice{TeamID: d.team.ID, SubscriptionID: 1, RazorpayPaymentID: "pay_1", Plan: models.PlanTeam, Amount: 49900, Currency: "INR", PaidAt: now},
	)
	if err := db.Model(d.team).Update("auto_signup", true).Error; err != nil {
		t.Fatal(err)
	}
	return d
}

func (d *deletionTest) create(rows ...any) {
	d.t.Helper()
	for _, row := range rows {
		if err := d.db.Create(row).Error; err != nil {
			d.t.Fatal(err)
		}
	}
}

func (d *deletionTest) call(as uint, method, path, body string, want int) map[string]any {
	d.t.Helper()
	status, response, _ := callJSON(d.t, d.srv, method, path, body, CreateSessionForUser(d.t, d.db, &models.User{Model: models.Model{ID: as}}), d.team.Slug)
	if status != want {
		d.t.Fatalf("%s %s %s: %d %v, want %d", method, path, body, status, response, want)
	}
	return response
}

// rows counts what each table with a team_id column holds for the team.
func (d *deletionTest) rows() map[string]int64 {
	d.t.Helper()
	var tables []string
	if err := d.db.Raw("SELECT m.name FROM sqlite_master m JOIN pragma_table_info(m.name) c WHERE m.type = 'table' AND c.name = 'team_id'").
		Scan(&tables).Error; err != nil {
		d.t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, table := range tables {
		var count int64
		if err := d.db.Table(table).Where("team_id = ?", d.team.ID).Count(&count).Error; err != nil {
			d.t.Fatal(err)
		}
		counts[table] = count
	}
	return counts
}

func (d *deletionTest) removeDeleted() {
	d.t.Helper()
	if err := services.NewTeamService(d.db, true).RemoveDeleted(context.Background()); err != nil {
		d.t.Fatal(err)
	}
}

func TestDeleteTeam_OnlyByTheOwnerWithItsName(t *testing.T) {
	d := newDeletionTest(t)
	d.call(d.admin.UserID, "DELETE", teamPath, `{"name":"Acme"}`, http.StatusForbidden)
	d.call(d.member.UserID, "DELETE", teamPath, `{"name":"Acme"}`, http.StatusForbidden)
	for _, name := range []string{"", "acme", "Acme 2"} {
		if body := d.call(d.owner.UserID, "DELETE", teamPath, fmt.Sprintf(`{"name":%q}`, name), http.StatusBadRequest); body["code"] != "name_mismatch" {
			t.Fatalf("typed %q: %v", name, body)
		}
	}
	for _, status := range []string{"created", "authenticated", "active", "pending", "halted", "paused"} {
		d.db.Model(&models.Subscription{}).Where("razorpay_id = 'sub_1'").Update("status", status)
		if body := d.call(d.owner.UserID, "DELETE", teamPath, `{"name":"Acme"}`, http.StatusConflict); body["code"] != "subscription_active" {
			t.Fatalf("with a subscription that is %s: %v", status, body)
		}
	}
	d.call(d.member.UserID, "GET", teamPath+"users", "", http.StatusOK)
}

func TestDeleteTeam_IgnoresASubscriptionNobodyPaidInTime(t *testing.T) {
	d := newDeletionTest(t)
	set := func(status string, age time.Duration) {
		d.db.Model(&models.Subscription{}).Where("razorpay_id = 'sub_1'").
			Updates(map[string]any{"status": status, "status_at": time.Now().UTC().Add(-age)})
	}
	set("active", 60*24*time.Hour)
	d.call(d.owner.UserID, "DELETE", teamPath, `{"name":"Acme"}`, http.StatusConflict)
	set("created", 24*time.Hour)
	d.call(d.owner.UserID, "DELETE", teamPath, `{"name":"Acme"}`, http.StatusConflict)
	set("created", 26*time.Hour)
	d.call(d.owner.UserID, "DELETE", teamPath, `{"name":"Acme"}`, http.StatusOK)
}

func TestDeleteTeam_EndsAccessAndKeepsTheAddresses(t *testing.T) {
	d := newDeletionTest(t)
	tunnels := service.New(&serverdb.Db{Conn: d.db})
	d.call(d.owner.UserID, "DELETE", teamPath, `{"name":" Acme "}`, http.StatusOK)

	// The tunnel server closes the tunnels of members that are missing here.
	members, err := tunnels.Members(context.Background(), []uint{d.owner.ID, d.admin.ID, d.member.ID})
	if err != nil || len(members) != 0 {
		t.Fatalf("members left: %v, error %v", members, err)
	}
	if _, err := tunnels.GetReservedConnectionById(context.Background(), d.connection.ID); err == nil {
		t.Fatal("a tunnel can reconnect")
	}
	d.call(d.owner.UserID, "GET", teamPath+"users", "", http.StatusForbidden)
	request := httptest.NewRequest("GET", "/api/v1/user/me/teams", nil)
	request.Header.Set("Cookie", SessionCookieValue(CreateSessionForUser(t, d.db, &models.User{Model: models.Model{ID: d.owner.UserID}})))
	if body := readBody(t, DoRequest(t, d.srv, request)); strings.Contains(body, "acme") {
		t.Fatalf("the owner still sees %s", body)
	}

	stranger := CreateTestUser(t, d.db, "stranger@acme.com", false)
	if open, err := services.NewTeamDomainService(d.db, nil).Open(context.Background(), stranger); err != nil || len(open) != 0 {
		t.Fatalf("open to %v, error %v", open, err)
	}
	next, err := services.NewTeamService(d.db, true).Create(context.Background(), stranger.ID, "Acme", "")
	if err != nil || next.Slug == d.team.Slug {
		t.Fatalf("the next Acme is at %v, error %v", next, err)
	}
	var other models.TeamUser
	d.db.Where("team_id = ?", next.ID).First(&other)
	if _, err := services.NewSubdomainService(d.db, true).Reserve(context.Background(), &other, "acme", 10); err != services.ErrSubdomainUnavailable {
		t.Fatalf("reserving the old name: %v", err)
	}
	givePlan(t, d.db, next, models.PlanTeam)
	name := "acme"
	if _, err := services.NewConnectionService(d.db, true, "").Create(context.Background(), &other, models.ConnectionTypeHTTP, &name, ""); err != services.ErrSubdomainReserved {
		t.Fatalf("opening the old name: %v", err)
	}
}

func TestRestoreTeam(t *testing.T) {
	d := newDeletionTest(t)
	staff := CreateTestUser(t, d.db, "staff@example.com", true)
	d.call(staff.ID, "POST", teamPath+"restore", `{"slug":"acme"}`, http.StatusNotFound)
	d.call(d.owner.UserID, "DELETE", teamPath, `{"name":"Acme"}`, http.StatusOK)
	d.call(d.owner.UserID, "POST", teamPath+"restore", `{"slug":"acme"}`, http.StatusForbidden)
	d.call(staff.ID, "POST", teamPath+"restore", `{"slug":"acme"}`, http.StatusOK)

	for _, before := range []*models.TeamUser{d.owner, d.admin, d.member} {
		var after models.TeamUser
		if err := d.db.Where("team_id = ? AND user_id = ?", d.team.ID, before.UserID).First(&after).Error; err != nil {
			t.Fatal(err)
		}
		if after.Role != before.Role || after.SecretKey == before.SecretKey {
			t.Fatalf("%s came back as %s, same key %v", before.Role, after.Role, after.SecretKey == before.SecretKey)
		}
	}
	d.call(d.member.UserID, "GET", "/api/v1/reserved-subdomains", "", http.StatusOK)
	d.db.Model(d.team).Update("created_at", time.Now().AddDate(-1, 0, 0))
	d.removeDeleted()
	d.call(d.owner.UserID, "DELETE", teamPath, `{"name":"Acme"}`, http.StatusOK)
}

func TestRemoveDeletedTeams_AfterThirtyDays(t *testing.T) {
	d := newDeletionTest(t)
	other, _ := CreateTeamAndTeamUser(t, d.db, "Other", CreateTestUser(t, d.db, "other@example.com", false), models.RoleOwner)
	before := d.rows()
	d.call(d.owner.UserID, "DELETE", teamPath, `{"name":"Acme"}`, http.StatusOK)
	after := d.rows()
	for table := range before {
		// A new table with a team_id has to be removed with the team too.
		if before[table] == 0 && after[table] == 0 {
			t.Errorf("add a row of %s to this test", table)
		}
	}

	age := func(days int) {
		d.db.Unscoped().Model(d.team).Update("deleted_at", time.Now().UTC().AddDate(0, 0, -days))
		d.removeDeleted()
	}
	age(29)
	if left := d.rows(); left["subdomain_reservation"] != 1 || left["custom_domain"] != 1 {
		t.Fatalf("removed too early: %v", left)
	}
	age(31)
	for table, count := range d.rows() {
		kept := slices.Contains([]string{"subscription", "invoice"}, table)
		if kept != (count > 0) {
			t.Errorf("%s has %d rows", table, count)
		}
	}
	var teams []models.Team
	if err := d.db.Unscoped().Find(&teams).Error; err != nil || len(teams) != 1 || teams[0].ID != other.ID {
		t.Fatalf("teams left: %v, error %v", teams, err)
	}
	if err := d.db.First(&models.User{}, d.owner.UserID).Error; err != nil {
		t.Fatalf("the owner's account: %v", err)
	}
}

func TestDeleteTeam_IsHostedOnly(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	user := CreateTestUser(t, db, "admin@example.com", true)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", user, models.RoleAdmin)
	status, _, _ := callJSON(t, NewTestServer(t, db), "DELETE", teamPath, `{"name":"Acme"}`, CreateSessionForUser(t, db, user), team.Slug)
	if status != http.StatusMethodNotAllowed && status != http.StatusNotFound {
		t.Fatalf("status %d", status)
	}
	if err := db.First(&models.Team{}, team.ID).Error; err != nil {
		t.Fatal(err)
	}
}
