package middleware

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type AuthMiddleware struct {
	db     *gorm.DB
	hosted bool
}

func NewAuthMiddleware(db *gorm.DB, hosted bool) *AuthMiddleware {
	return &AuthMiddleware{
		db:     db,
		hosted: hosted,
	}
}

func (m *AuthMiddleware) RequireAuth(c *fiber.Ctx) error {
	if err := m.checkAuth(c); err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	return c.Next()
}

// OptionalAuth loads the user when someone is signed in.
func (m *AuthMiddleware) OptionalAuth(c *fiber.Ctx) error {
	_ = m.checkAuth(c)
	return c.Next()
}

func (m *AuthMiddleware) RequireAPIAuth(c *fiber.Ctx) error {
	authorization := strings.Fields(c.Get("Authorization"))
	if len(authorization) != 2 || !strings.EqualFold(authorization[0], "Bearer") || authorization[1] == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	var teamUser models.TeamUser
	if err := m.db.Preload("User").Preload("Team").Where("secret_key = ?", authorization[1]).First(&teamUser).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	c.Locals("user", &teamUser.User)
	c.Locals("team_user", &teamUser)
	return c.Next()
}

// ConnectPath is the page where someone proves with an emailed code that an
// existing account is theirs.
const ConnectPath = "/link-account"

// SignUpPath is the sign-in page worded for new people.
const SignUpPath = "/signup"

// InvitePath is the page that emailed team invites open.
const InvitePath = "/invite"

// ReportAbusePath is the page where anyone can report a tunnel.
const ReportAbusePath = "/report-abuse"

// CLILoginPath is the page that portr auth login opens.
const CLILoginPath = "/cli/login"

// opensSignedOut reports whether a page handles signing in by itself.
func (m *AuthMiddleware) opensSignedOut(path string) bool {
	switch path {
	case "/", CLILoginPath:
		return true
	case SignUpPath, ConnectPath, InvitePath, ReportAbusePath:
		return m.hosted
	}
	return false
}

func (m *AuthMiddleware) RequireAuthRedirect(c *fiber.Ctx) error {
	err := m.checkAuth(c)
	if err != nil {
		if !m.opensSignedOut(c.Path()) {
			// Signing in leads back to the page they asked for.
			return c.Redirect("/?next="+url.QueryEscape(c.OriginalURL()), fiber.StatusFound)
		}
		return c.Next()
	}

	// Handle no error
	if c.Path() == "/" || (m.hosted && c.Path() == SignUpPath) {
		// Get user from locals
		user := GetCurrentUser(c)
		if user == nil {
			return c.Next()
		}

		// Find user's first team
		var teamUser models.TeamUser
		err := m.db.Preload("Team").
			Where("user_id = ?", user.ID).
			First(&teamUser).Error

		if err == nil && teamUser.Team.Slug != "" {
			return c.Redirect("/"+teamUser.Team.Slug+"/overview", fiber.StatusFound)
		}
		// Someone who has signed up but has no team yet
		if m.hosted && errors.Is(err, gorm.ErrRecordNotFound) {
			return c.Redirect("/new-team", fiber.StatusFound)
		}
	}

	return c.Next()
}

func (m *AuthMiddleware) checkAuth(c *fiber.Ctx) error {
	token := c.Cookies(SessionCookie)
	if token == "" {
		return fmt.Errorf("no session token provided")
	}

	var session models.Session
	if err := m.db.Preload("User").Where("token = ? AND expires_at > ?", token, time.Now()).First(&session).Error; err != nil {
		return fmt.Errorf("invalid or expired session: %w", err)
	}

	c.Locals("user", &session.User)
	c.Locals("session", &session)
	return nil
}

func (m *AuthMiddleware) RequireTeamUser(c *fiber.Ctx) error {
	// First check if user is authenticated
	if err := m.checkAuth(c); err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	user, ok := c.Locals("user").(*models.User)
	if !ok || user == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	teamSlug := c.Get("X-Team-Slug")

	if teamSlug == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Team slug required",
		})
	}

	// Load team user
	var teamUser models.TeamUser
	err := m.db.Preload("Team").Preload("User").
		Joins("JOIN team ON team.id = team_users.team_id").
		Where("team.slug = ? AND team_users.user_id = ?", teamSlug, user.ID).
		First(&teamUser).Error

	if err != nil {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Access denied",
		})
	}

	// Store team user in context
	c.Locals("team_user", &teamUser)
	return c.Next()
}

func (m *AuthMiddleware) RequireAdmin(c *fiber.Ctx) error {
	// First check authentication
	if err := m.checkAuth(c); err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	user, ok := c.Locals("user").(*models.User)
	if !ok || user == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	teamSlug := c.Get("X-Team-Slug")
	if teamSlug == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Team slug required",
		})
	}

	// Load team user
	var teamUser models.TeamUser
	err := m.db.Preload("Team").Preload("User").
		Joins("JOIN team ON team.id = team_users.team_id").
		Where("team.slug = ? AND team_users.user_id = ?", teamSlug, user.ID).
		First(&teamUser).Error

	if err != nil {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Access denied",
		})
	}

	// Check admin permissions
	if !teamUser.IsAdmin() && !user.IsSuperuser {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Admin access required",
		})
	}

	// Store team user in context
	c.Locals("team_user", &teamUser)
	return c.Next()
}

func (m *AuthMiddleware) RequireSuperuser(c *fiber.Ctx) error {
	// First check if user is authenticated
	if err := m.checkAuth(c); err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	user, ok := c.Locals("user").(*models.User)
	if !ok || user == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	if !user.IsSuperuser {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Superuser access required",
		})
	}

	return c.Next()
}

func GetCurrentUser(c *fiber.Ctx) *models.User {
	user, ok := c.Locals("user").(*models.User)
	if !ok {
		return nil
	}
	return user
}

func GetCurrentSession(c *fiber.Ctx) *models.Session {
	session, ok := c.Locals("session").(*models.Session)
	if !ok {
		return nil
	}
	return session
}

func GetCurrentTeamUser(c *fiber.Ctx) *models.TeamUser {
	teamUser, ok := c.Locals("team_user").(*models.TeamUser)
	if !ok {
		return nil
	}
	return teamUser
}
