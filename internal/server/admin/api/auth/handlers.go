package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/mail"
	"net/url"
	"strings"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
)

type githubOAuthService interface {
	IsEnabled() bool
	GetAuthURL(state, verifier string) string
	ExchangeCode(ctx context.Context, code, verifier string) (*oauth2.Token, error)
	GetUser(ctx context.Context, token *oauth2.Token) (*services.GitHubUser, error)
	GetVerifiedEmail(ctx context.Context, token *oauth2.Token, publicEmail string) (string, error)
}

type Handler struct {
	db            *gorm.DB
	store         *session.Store
	githubService githubOAuthService
	config        *serverConfig.AdminConfig
	loginLimit    *loginLimit
	mailer        services.Mailer
	codes         *services.LoginCodeService
	codeLimit     *codeLimit
}

func NewHandler(db *gorm.DB, store *session.Store, cfg *serverConfig.AdminConfig) *Handler {
	var githubService githubOAuthService
	if service := services.NewGitHubService(cfg); service != nil {
		githubService = service
	}

	return &Handler{
		db:            db,
		store:         store,
		githubService: githubService,
		config:        cfg,
		loginLimit:    newLoginLimit(),
		mailer:        services.NewMailer(cfg),
		codes:         services.NewLoginCodeService(db),
		codeLimit:     newCodeLimit(),
	}
}

type LoginInput struct {
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required"`
}

func safeNextPath(raw string) (string, bool) {
	path := strings.TrimSpace(raw)
	if path == "" || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, "\\") {
		return "", false
	}

	for i := 0; i < len(path); i++ {
		if path[i] < 0x20 || path[i] == 0x7f {
			return "", false
		}
	}

	return path, true
}

func (h *Handler) GetAuthConfig(c *fiber.Ctx) error {
	var userCount int64
	if err := h.db.Model(&models.User{}).Count(&userCount).Error; err != nil {
		log.Error("Failed to count users", "error", err)
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"error": "Service unavailable, please try again later",
		})
	}

	githubEnabled := h.githubService != nil && h.githubService.IsEnabled()

	return c.JSON(fiber.Map{
		"is_first_signup":     userCount == 0 && !h.config.Hosted,
		"github_auth_enabled": githubEnabled,
		"password_enabled":    !h.config.Hosted,
		"email_code_enabled":  h.config.Hosted && h.config.EmailEnabled(),
		"hosted":              h.config.Hosted,
	})
}

func (h *Handler) Login(c *fiber.Ctx) error {
	var input LoginInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid input",
		})
	}

	input.Email = strings.TrimSpace(input.Email)
	parsedEmail, parseErr := mail.ParseAddress(input.Email)
	if input.Email == "" || len(input.Email) > maxEmailLength || parseErr != nil || parsedEmail.Address != input.Email {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"email": "Enter a valid email address",
		})
	}
	input.Email = models.NormalizeEmail(input.Email)
	if strings.TrimSpace(input.Password) == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"password": "Password is required",
		})
	}

	network := middleware.ClientNetwork(c, h.config.ClientIPHeader)
	if wait, ok := h.loginLimit.start(network, input.Email); !ok {
		return c.JSON(fiber.Map{"password": middleware.TooManyRequests(c, wait)})
	}

	// Check if this is the first user. A failed count must never be treated as
	// zero users, since the first user becomes superuser.
	var userCount int64
	if err := h.db.Model(&models.User{}).Count(&userCount).Error; err != nil {
		log.Error("Failed to count users", "error", err)
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"email": "Service unavailable, please try again later",
		})
	}
	// On a hosted server the first person to arrive is a customer, not staff.
	isFirstSignup := userCount == 0 && !h.config.Hosted
	if isFirstSignup && len(input.Password) < 8 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"password": "Password must be at least 8 characters",
		})
	}

	var user *models.User
	var err error

	if isFirstSignup {
		// Create first user as superuser
		user = &models.User{
			Email:       input.Email,
			IsSuperuser: true,
		}

		if err := user.SetPassword(input.Password); err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to create user",
			})
		}

		// Create the user, default team and membership together, so a failure
		// cannot leave a stray superuser behind
		if err := h.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(user).Error; err != nil {
				return err
			}

			team := &models.Team{
				Name: "Default Team",
			}
			if err := tx.Create(team).Error; err != nil {
				return err
			}

			return tx.Create(&models.TeamUser{
				UserID: user.ID,
				TeamID: team.ID,
				Role:   models.RoleAdmin,
			}).Error
		}); err != nil {
			log.Error("Failed to create first user", "error", err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"email": "Failed to create user",
			})
		}

		log.Info("Created first superuser", "email", input.Email)
	} else {
		// Find existing user
		err = h.db.Where("email = ?", input.Email).First(&user).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			user = nil
		} else if err != nil {
			log.Error("Failed to load user", "error", err)
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
				"email": "Service unavailable, please try again later",
			})
		}

		// The answer is the same whether the account or the password is wrong.
		if !user.CheckPassword(input.Password) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"password": "Email or password is incorrect",
			})
		}
	}
	h.loginLimit.succeeded(network, input.Email)

	if err := h.startSession(c, user.ID); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to create session",
		})
	}

	return c.JSON(fiber.Map{
		"redirect_to": h.landingPath(user.ID),
	})
}

func (h *Handler) startSession(c *fiber.Ctx, userID uint) error {
	session := models.NewSession(userID)
	if err := h.db.Create(session).Error; err != nil {
		return err
	}

	middleware.SetSessionCookies(c, session.Token)
	return nil
}

// landingPath is where a person goes after signing in: their first team, or
// the page that creates one.
func (h *Handler) landingPath(userID uint) string {
	var team models.Team
	h.db.Joins("JOIN team_users ON team_users.team_id = team.id").
		Where("team_users.user_id = ?", userID).
		First(&team)

	switch {
	case team.ID != 0:
		return "/" + team.Slug + "/overview"
	case h.config.Hosted:
		return "/new-team"
	default:
		return "/"
	}
}

func (h *Handler) Logout(c *fiber.Ctx) error {
	token := c.Cookies(middleware.SessionCookie)
	if token != "" {
		h.db.Where("token = ?", token).Delete(&models.Session{})
	}

	middleware.ClearSessionCookies(c)

	return c.SendStatus(fiber.StatusOK)
}

func (h *Handler) GitHubLogin(c *fiber.Ctx) error {
	if h.githubService == nil || !h.githubService.IsEnabled() {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "GitHub authentication is not enabled",
		})
	}

	// Generate state parameter for CSRF protection
	state, err := generateRandomString(32)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to generate state",
		})
	}

	// Store state in session for verification
	sess, err := h.store.Get(c)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to get session",
		})
	}
	verifier := oauth2.GenerateVerifier()
	sess.Set("oauth_state", state)
	sess.Set("oauth_verifier", verifier)
	sess.Delete("portr_next_url")
	if nextURL, ok := safeNextPath(c.Query("next")); ok {
		sess.Set("portr_next_url", nextURL)
	}
	// The session cannot be used after saving it.
	if err := sess.Save(); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to save session",
		})
	}

	authURL := h.githubService.GetAuthURL(state, verifier)

	// Return redirect response like Python implementation
	return c.Redirect(authURL, fiber.StatusFound)
}

func (h *Handler) GitHubCallback(c *fiber.Ctx) error {
	if h.githubService == nil || !h.githubService.IsEnabled() {
		return c.Redirect("/?code=github-disabled", fiber.StatusFound)
	}

	// Verify state parameter
	sess, err := h.store.Get(c)
	if err != nil {
		return c.Redirect("/?code=invalid-session", fiber.StatusFound)
	}

	state, _ := sess.Get("oauth_state").(string)
	verifier, _ := sess.Get("oauth_verifier").(string)
	next, _ := sess.Get("portr_next_url").(string)
	// Whatever happens next, this state cannot be used again.
	if err := sess.Destroy(); err != nil {
		return c.Redirect("/?code=invalid-session", fiber.StatusFound)
	}
	if state == "" || state != c.Query("state") {
		return c.Redirect("/?code=invalid-state", fiber.StatusFound)
	}

	// Get authorization code
	code := c.Query("code")
	if code == "" {
		return c.Redirect("/?code=no-code", fiber.StatusFound)
	}

	// Exchange code for token
	ctx := context.Background()
	token, err := h.githubService.ExchangeCode(ctx, code, verifier)
	if err != nil {
		log.Error("Failed to exchange GitHub code", "error", err)
		return c.Redirect("/?code=token-exchange-failed", fiber.StatusFound)
	}

	// Get user info from GitHub
	githubUser, err := h.githubService.GetUser(ctx, token)
	if err != nil {
		log.Error("Failed to get GitHub user", "error", err)
		return c.Redirect("/?code=user-fetch-failed", fiber.StatusFound)
	}

	loginResult, err := newGitHubLoginResolver(h.db, h.config.Hosted).resolve(ctx, h.githubService, githubUser, token)
	if err != nil {
		var deniedErr githubLoginDeniedError
		if errors.As(err, &deniedErr) {
			return c.Redirect("/?code="+deniedErr.Code(), fiber.StatusFound)
		}
		var verificationErr githubEmailVerificationError
		if errors.As(err, &verificationErr) {
			log.Error("Failed to get verified GitHub email", "error", err)
			return c.Redirect("/?code=email-verification-failed", fiber.StatusFound)
		}

		log.Error("Database error during GitHub login", "error", err)
		return c.Redirect("/?code=database-error", fiber.StatusFound)
	}

	if loginResult.Connect != nil {
		attempt, err := h.codes.BeginConnect(ctx, *loginResult.Connect)
		if err != nil {
			log.Error("Failed to save GitHub account to connect", "error", err)
			return c.Redirect("/?code=database-error", fiber.StatusFound)
		}
		middleware.SetLoginAttempt(c, attempt, services.LoginCodeLifetime)
		page := middleware.ConnectPath
		if safePath, ok := safeNextPath(next); ok {
			page += "?next=" + url.QueryEscape(safePath)
		}
		return c.Redirect(page, fiber.StatusFound)
	}

	if err := h.startSession(c, loginResult.User.ID); err != nil {
		return c.Redirect("/?code=session-creation-failed", fiber.StatusFound)
	}

	if safePath, ok := safeNextPath(next); ok {
		return c.Redirect(safePath, fiber.StatusFound)
	}

	if loginResult.RedirectTeamSlug != "" {
		return c.Redirect("/"+loginResult.RedirectTeamSlug+"/overview", fiber.StatusFound)
	}

	return c.Redirect(h.landingPath(loginResult.User.ID), fiber.StatusFound)
}

// generateRandomString generates a random string of the specified length
func generateRandomString(length int) (string, error) {
	bytes := make([]byte, length)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}
