package connection

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/amalshaji/portr/internal/utils"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
	"gorm.io/gorm"
)

type Handler struct {
	db           *gorm.DB
	store        *session.Store
	connections  *services.ConnectionService
	limit        *middleware.RequestLimit
	tunnelDomain string
	config       *serverConfig.AdminConfig
}

func NewHandler(db *gorm.DB, store *session.Store, cfg *serverConfig.AdminConfig) *Handler {
	return &Handler{
		db:           db,
		store:        store,
		config:       cfg,
		connections:  services.NewConnectionService(db, cfg.Hosted, cfg.Region),
		tunnelDomain: cfg.TunnelDomain,
		limit: middleware.NewRequestLimit(cfg.ClientIPHeader,
			ratelimit.Rule{Burst: 100, Every: 2 * time.Second},
			ratelimit.Rule{Burst: 300, Every: 500 * time.Millisecond}),
	}
}

type CreateConnectionInput struct {
	SecretKey      string  `json:"secret_key" validate:"required"`
	ConnectionType string  `json:"connection_type" validate:"required,oneof=http tcp"`
	Subdomain      *string `json:"subdomain"`
	// PreviousConnectionID is the connection of a tunnel that dropped.
	PreviousConnectionID string `json:"previous_connection_id"`
}

// createConnectionResponse tells the client where its tunnel will be. The port
// of a tcp tunnel is only known once the client connects.
type createConnectionResponse struct {
	ConnectionID string `json:"connection_id"`
	TunnelURL    string `json:"tunnel_url,omitempty"`
	TunnelHost   string `json:"tunnel_host,omitempty"`
	// CustomURLs are the team's own addresses for the same tunnel.
	CustomURLs []string `json:"custom_urls,omitempty"`
}

type ConnectionResponse struct {
	ID        string           `json:"id"`
	Type      string           `json:"type"`
	Subdomain *string          `json:"subdomain"`
	Port      *uint32          `json:"port"`
	Status    string           `json:"status"`
	CreatedAt string           `json:"created_at"`
	StartedAt *string          `json:"started_at"`
	ClosedAt  *string          `json:"closed_at"`
	CreatedBy TeamUserResponse `json:"created_by"`
	Team      TeamResponse     `json:"team"`
	Duration  *string          `json:"duration"`
}

type TeamUserResponse struct {
	ID   uint         `json:"id"`
	User UserResponse `json:"user"`
	Role string       `json:"role"`
}

type UserResponse struct {
	ID        uint    `json:"id"`
	Email     string  `json:"email"`
	FirstName *string `json:"first_name"`
	LastName  *string `json:"last_name"`
}

type TeamResponse struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// GetConnections returns paginated list of connections for the team
func (h *Handler) GetConnections(c *fiber.Ctx) error {
	teamUser := middleware.GetCurrentTeamUser(c)
	if teamUser == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Team context required",
		})
	}

	// Parse query parameters
	queryType := c.Query("type", "recent") // active or recent
	page := c.QueryInt("page", 1)
	if page < 1 {
		page = 1
	}
	pageSize := c.QueryInt("page_size", 10)
	if pageSize < 1 {
		pageSize = 10
	}
	if pageSize > 100 {
		pageSize = 100
	}

	offset := (page - 1) * pageSize

	// Build query
	query := h.db.Model(&models.Connection{}).Where("team_id = ?", teamUser.TeamID)

	if queryType == "active" {
		query = query.Where("status = ?", models.ConnectionStatusActive)
	}

	var total int64
	query.Count(&total)

	var connections []models.Connection
	err := query.Preload("CreatedBy").Preload("CreatedBy.User").Preload("Team").
		Order("created_at DESC").
		Limit(pageSize).Offset(offset).
		Find(&connections).Error

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load connections",
		})
	}

	// Build response
	var items []ConnectionResponse
	for _, conn := range connections {
		item := ConnectionResponse{
			ID:        conn.ID,
			Type:      conn.Type,
			Subdomain: conn.Subdomain,
			Port:      conn.Port,
			Status:    conn.Status,
			CreatedAt: conn.CreatedAt.Format("2006-01-02T15:04:05Z"),
			CreatedBy: TeamUserResponse{
				ID: conn.CreatedBy.ID,
				User: UserResponse{
					ID:        conn.CreatedBy.User.ID,
					Email:     conn.CreatedBy.User.Email,
					FirstName: conn.CreatedBy.User.FirstName,
					LastName:  conn.CreatedBy.User.LastName,
				},
				Role: conn.CreatedBy.Role,
			},
			Team: TeamResponse{
				ID:   conn.Team.ID,
				Name: conn.Team.Name,
				Slug: conn.Team.Slug,
			},
		}

		if conn.StartedAt != nil {
			startedAtStr := conn.StartedAt.Format("2006-01-02T15:04:05Z")
			item.StartedAt = &startedAtStr
		}

		if conn.ClosedAt != nil {
			closedAtStr := conn.ClosedAt.Format("2006-01-02T15:04:05Z")
			item.ClosedAt = &closedAtStr
		}

		// Calculate duration if connection was started
		if duration := conn.Duration(); duration != nil {
			durationStr := formatDuration(*duration)
			item.Duration = &durationStr
		}

		items = append(items, item)
	}

	return c.JSON(fiber.Map{
		"count":       total,
		"data":        items,
		"base_domain": h.tunnelDomain,
	})
}

// CreateConnection creates a new connection (used by tunnel client)
func (h *Handler) CreateConnection(c *fiber.Ctx) error {
	var input CreateConnectionInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid input",
		})
	}

	secretKey := strings.TrimSpace(input.SecretKey)
	if secretKey == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "Secret key is required",
		})
	}
	if input.ConnectionType != models.ConnectionTypeHTTP && input.ConnectionType != models.ConnectionTypeTCP {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "Connection type must be either 'http' or 'tcp'",
		})
	}
	if input.ConnectionType == models.ConnectionTypeHTTP {
		if input.Subdomain == nil || strings.TrimSpace(*input.Subdomain) == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"message": "Subdomain is required for HTTP connections",
			})
		}

		subdomain := utils.NormalizeSubdomain(*input.Subdomain)
		if err := utils.ValidateSubdomain(subdomain); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"message": "Invalid subdomain",
			})
		}
		input.Subdomain = &subdomain
	}

	if wait, ok := h.limit.AllowNetwork(c); !ok {
		return tooManyTunnels(c, wait)
	}

	// Find team user by secret key
	var teamUser models.TeamUser
	err := h.db.Preload("Team").Preload("User").Where("secret_key = ?", secretKey).First(&teamUser).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		// Clients stop retrying on a rejected key, so a database outage must not
		// look like one.
		log.Error("Failed to look up secret key", "error", err)
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"message": "Service unavailable, please try again later",
		})
	}
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"message": "Invalid secret key",
		})
	}

	if wait, ok := h.limit.AllowPerson(teamUser.ID); !ok {
		return tooManyTunnels(c, wait)
	}

	connection, err := h.connections.Create(c.UserContext(), &teamUser, input.ConnectionType, input.Subdomain, input.PreviousConnectionID)
	if err != nil {
		return handleCreateConnectionError(c, err)
	}

	response := createConnectionResponse{ConnectionID: connection.ID}
	if connection.Subdomain != nil {
		response.TunnelURL = h.config.HTTPTunnelURL(*connection.Subdomain)
		// They are only shown to the person, so the tunnel opens without them.
		if response.CustomURLs, err = services.CustomTunnelURLs(c.UserContext(), h.db, teamUser.TeamID, *connection.Subdomain); err != nil {
			log.Error("Failed to find the custom domains of a tunnel", "error", err)
		}
	} else {
		response.TunnelHost = h.config.TCPTunnelHost()
	}
	return c.JSON(response)
}

func tooManyTunnels(c *fiber.Ctx, wait time.Duration) error {
	message := middleware.TooManyRequests(c, wait)
	return c.JSON(fiber.Map{"code": "rate_limited", "message": message})
}

func handleCreateConnectionError(c *fiber.Ctx, err error) error {
	if refusal := (*teamrules.Refusal)(nil); errors.As(err, &refusal) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"code": refusal.Code, "message": refusal.Message})
	}
	switch {
	case errors.Is(err, services.ErrSubdomainBlocked):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"code":    "subdomain_blocked",
			"message": services.BlockedSubdomainMessage,
		})
	case errors.Is(err, services.ErrSubdomainReserved):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"code":    "reserved_subdomain",
			"message": "This is a reserved subdomain",
		})
	case errors.Is(err, services.ErrSubdomainInUse):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"code":    "subdomain_in_use",
			"message": "Subdomain already in use",
		})
	case errors.Is(err, services.ErrReservationUnavailable):
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"message": "Subdomain claims are busy; try again",
		})
	default:
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"message": "Failed to create connection",
		})
	}
}

// formatDuration formats a duration in a human-readable way
func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return d.Round(time.Second).String()
	}
	if d < time.Hour {
		return d.Round(time.Minute).String()
	}
	if d < 24*time.Hour {
		return d.Round(time.Minute).String()
	}
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	minutes := int(d.Minutes()) % 60

	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, minutes)
	}
	return fmt.Sprintf("%dh %dm", hours, minutes)
}
