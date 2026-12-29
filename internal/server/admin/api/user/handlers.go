package user

import (
	"strconv"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/admin/services"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
	"gorm.io/gorm"
)

// A person without a password can add one only shortly after signing in.
const recentSignIn = 15 * time.Minute

type Handler struct {
	db            *gorm.DB
	store         *session.Store
	passwordLimit *ratelimit.Limiter
}

func NewHandler(db *gorm.DB, store *session.Store) *Handler {
	return &Handler{
		db:            db,
		store:         store,
		passwordLimit: ratelimit.New(ratelimit.Rule{Burst: 10, Every: time.Minute}),
	}
}

type UserUpdateInput struct {
	FirstName *string `json:"first_name"`
	LastName  *string `json:"last_name"`
}

type ChangePasswordInput struct {
	CurrentPassword string `json:"current_password"`
	Password        string `json:"password" validate:"required,min=8"`
}

type TeamUserResponse struct {
	ID        uint         `json:"id"`
	User      UserResponse `json:"user"`
	Team      TeamResponse `json:"team"`
	Role      string       `json:"role"`
	SecretKey string       `json:"secret_key"`
	CreatedAt string       `json:"created_at"`
}

type UserResponse struct {
	ID          uint                `json:"id"`
	Email       string              `json:"email"`
	FirstName   *string             `json:"first_name"`
	LastName    *string             `json:"last_name"`
	IsSuperuser bool                `json:"is_superuser"`
	HasPassword bool                `json:"has_password"`
	GithubUser  *GithubUserResponse `json:"github_user,omitempty"`
}

type GithubUserResponse struct {
	GithubAvatarURL string `json:"github_avatar_url"`
}

type TeamResponse struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
	// Suspended teams cannot run tunnels. It is only sent for them.
	Suspended bool `json:"suspended,omitempty"`
}

// GetCurrentUser returns current user info with team context
func (h *Handler) GetCurrentUser(c *fiber.Ctx) error {
	teamUser := middleware.GetCurrentTeamUser(c)
	if teamUser == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Team context required",
		})
	}

	// Load full user and team data including GitHub user
	if err := h.db.Preload("User").Preload("User.Identities").Preload("Team").First(teamUser, teamUser.ID).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load user data",
		})
	}

	// Build user response with optional GitHub data
	userResponse := UserResponse{
		ID:          teamUser.User.ID,
		Email:       teamUser.User.Email,
		FirstName:   teamUser.User.FirstName,
		LastName:    teamUser.User.LastName,
		IsSuperuser: teamUser.User.IsSuperuser,
		HasPassword: teamUser.User.Password != nil,
	}

	// Add GitHub user data if it exists
	if github := teamUser.User.GitHub(); github != nil {
		userResponse.GithubUser = &GithubUserResponse{
			GithubAvatarURL: github.AvatarURL,
		}
	}

	response := TeamUserResponse{
		ID:   teamUser.ID,
		User: userResponse,
		Team: TeamResponse{
			ID:        teamUser.Team.ID,
			Name:      teamUser.Team.Name,
			Slug:      teamUser.Team.Slug,
			Suspended: teamUser.Team.SuspendedAt != nil,
		},
		Role:      teamUser.Role,
		SecretKey: teamUser.SecretKey,
		CreatedAt: teamUser.CreatedAt.Format("2006-01-02T15:04:05Z"),
	}

	return c.JSON(response)
}

// GetUserTeams returns all teams the current user belongs to
func (h *Handler) GetUserTeams(c *fiber.Ctx) error {
	user := middleware.GetCurrentUser(c)
	if user == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	var teams []models.Team
	err := h.db.Joins("JOIN team_users ON team_users.team_id = team.id").
		Where("team_users.user_id = ?", user.ID).
		Find(&teams).Error

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load teams",
		})
	}

	var response []TeamResponse
	for _, team := range teams {
		response = append(response, TeamResponse{
			ID:        team.ID,
			Name:      team.Name,
			Slug:      team.Slug,
			Suspended: team.SuspendedAt != nil,
		})
	}

	return c.JSON(response)
}

// UpdateUser updates the current user's profile
func (h *Handler) UpdateUser(c *fiber.Ctx) error {
	user := middleware.GetCurrentUser(c)
	if user == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	var input UserUpdateInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid input",
		})
	}

	// Update user fields
	if input.FirstName != nil {
		user.FirstName = input.FirstName
	}
	if input.LastName != nil {
		user.LastName = input.LastName
	}

	if err := h.db.Model(&models.User{}).Where("id = ?", user.ID).Updates(map[string]interface{}{
		"first_name": user.FirstName,
		"last_name":  user.LastName,
	}).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update user",
		})
	}

	response := UserResponse{
		ID:          user.ID,
		Email:       user.Email,
		FirstName:   user.FirstName,
		LastName:    user.LastName,
		IsSuperuser: user.IsSuperuser,
		HasPassword: user.Password != nil,
	}

	return c.JSON(response)
}

// ChangePassword changes the current user's password
func (h *Handler) ChangePassword(c *fiber.Ctx) error {
	user := middleware.GetCurrentUser(c)
	session := middleware.GetCurrentSession(c)
	if user == nil || session == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	var input ChangePasswordInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid input",
		})
	}

	if strings.TrimSpace(input.Password) == "" || len(input.Password) < 8 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Password must be at least 8 characters",
		})
	}

	if user.Password == nil {
		var recent int64
		// The database compares the times, like it does for expires_at, because
		// it can return them in another time zone.
		if err := h.db.Model(&models.Session{}).
			Where("id = ? AND created_at > ?", session.ID, time.Now().Add(-recentSignIn)).
			Count(&recent).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to update password",
			})
		}
		if recent == 0 {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Sign out and in again, then add a password",
			})
		}
	} else {
		limitKey := strconv.FormatUint(uint64(user.ID), 10)
		if wait, ok := h.passwordLimit.Take(limitKey); !ok {
			return c.JSON(fiber.Map{"current_password": middleware.TooManyRequests(c, wait)})
		}
		if !user.CheckPassword(input.CurrentPassword) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"current_password": "Current password is incorrect",
			})
		}
		h.passwordLimit.Reset(limitKey)
	}

	if err := services.ChangePassword(h.db, user, input.Password, session.ID); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update password",
		})
	}

	response := UserResponse{
		ID:          user.ID,
		Email:       user.Email,
		FirstName:   user.FirstName,
		LastName:    user.LastName,
		IsSuperuser: user.IsSuperuser,
		HasPassword: user.Password != nil,
	}

	return c.JSON(response)
}

// RotateSecretKey generates a new secret key for the current team user
func (h *Handler) RotateSecretKey(c *fiber.Ctx) error {
	teamUser := middleware.GetCurrentTeamUser(c)
	if teamUser == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Team context required",
		})
	}

	// Generate new secret key
	teamUser.SecretKey = models.GenerateSecretKey()

	if err := h.db.Save(teamUser).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to rotate secret key",
		})
	}

	return c.JSON(fiber.Map{
		"secret_key": teamUser.SecretKey,
	})
}
