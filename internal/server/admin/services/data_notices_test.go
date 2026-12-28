package services

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/usage"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type noticeMailer struct {
	sent []string
	fail bool
}

func (m *noticeMailer) Send(_ context.Context, to, subject, body string) error {
	if m.fail {
		return errors.New("mail server is down")
	}
	m.sent = append(m.sent, to+"\n"+subject+"\n"+body)
	return nil
}

func TestDataNotices(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "notices.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Team{}, &models.TeamUser{}, &models.Subscription{}, &models.Plan{}, &models.UsageTeamDaily{}); err != nil {
		t.Fatal(err)
	}
	owner, member := models.User{Email: "owner@example.com"}, models.User{Email: "member@example.com"}
	team := models.Team{Name: "Acme\nInc", Slug: "acme", GivenPlan: models.PlanSolo}
	for _, row := range []any{
		&[]models.Plan{{ID: models.PlanSolo, Name: "Solo", MaxDataGB: 10}, {ID: models.PlanTeam, Name: "Team", MaxDataGB: 50}},
		&owner, &member, &team,
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []models.TeamUser{
		{UserID: member.ID, TeamID: team.ID, Role: models.RoleMember, SecretKey: "m"},
		{UserID: owner.ID, TeamID: team.ID, Role: models.RoleOwner, SecretKey: "o"},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	mailer := &noticeMailer{}
	service := &DataNoticeService{db: db, mailer: mailer, url: "https://app.example.com"}
	// used sets the team's data and returns the emails that two runs send.
	used := func(gb float64) []string {
		t.Helper()
		if err := db.Save(&models.UsageTeamDaily{TeamID: team.ID, Day: time.Now().In(usage.Zone(true)).Format(time.DateOnly), Bytes: int64(gb * 1e9)}).Error; err != nil {
			t.Fatal(err)
		}
		mailer.sent = nil
		for range 2 {
			if err := service.Send(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		return mailer.sent
	}
	expect := func(name string, sent []string, parts ...string) {
		t.Helper()
		if len(sent) != 1 {
			t.Fatalf("%s: %d emails", name, len(sent))
		}
		for _, part := range append(parts, "owner@example.com\n", `"Acme Inc"`, "https://app.example.com/acme/") {
			if !strings.Contains(sent[0], part) {
				t.Errorf("%s: %q is missing in\n%s", name, part, sent[0])
			}
		}
	}

	if sent := used(7.9); len(sent) != 0 {
		t.Fatalf("below 80%%: %v", sent)
	}
	mailer.fail = true
	if err := db.Model(&models.UsageTeamDaily{}).Where("1 = 1").Update("bytes", int64(8.5e9)).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.Send(context.Background()); err == nil {
		t.Fatal("a failed email was not reported")
	}
	mailer.fail = false
	expect("80%", used(8.5), "used 85% of the 10 GB", "Solo plan", "The Team plan has more data")
	if sent := used(9.9); len(sent) != 0 {
		t.Fatalf("second warning: %v", sent)
	}
	expect("all used", used(10), "tunnels are paused", "The Team plan has more data")

	if err := db.Model(&team).Update("given_plan", models.PlanTeam).Error; err != nil {
		t.Fatal(err)
	}
	if sent := used(39); len(sent) != 0 {
		t.Fatalf("below 80%% of the new plan: %v", sent)
	}
	expect("80% of the new plan", used(40), "used 80% of the 50 GB", "contact support")

	if err := db.Model(&team).Update("suspended_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	if sent := used(60); len(sent) != 0 {
		t.Fatalf("suspended team: %v", sent)
	}
}
