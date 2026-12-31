// Package plan shows a hosted team's plan and lets staff give one.
package plan

import (
	"errors"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type Handler struct {
	db *gorm.DB
}

func NewHandler(db *gorm.DB) *Handler {
	return &Handler{db: db}
}

type planResponse struct {
	// Plan is null while the team has none.
	Plan *models.Plan `json:"plan"`
	// Given is true for a plan from staff rather than from a payment.
	Given bool `json:"given"`
	// Until is when the paid or given time ends, or null if it has no end.
	Until     *time.Time `json:"until"`
	Suspended bool       `json:"suspended"`
	// Overdue is true when a payment failed. Tunnels pause at PausesAt, which
	// can be in the past. A given plan keeps them open.
	Overdue  bool       `json:"overdue"`
	PausesAt *time.Time `json:"pauses_at"`
	// Data is null without a plan.
	Data *teamrules.Data `json:"data"`
}

// Get answers every member, because everyone's tunnels depend on the plan.
func (h *Handler) Get(c *fiber.Ctx) error {
	return h.respond(c, middleware.GetCurrentTeamUser(c).TeamID)
}

type givePlanInput struct {
	// Plan is empty to take the given plan back.
	Plan  string     `json:"plan"`
	Until *time.Time `json:"until"`
}

// Give sets the plan that staff give a team.
func (h *Handler) Give(c *fiber.Ctx) error {
	teamID, err := c.ParamsInt("id")
	if err != nil || teamID < 1 {
		return fail(c, fiber.StatusNotFound, "Team not found")
	}
	var input givePlanInput
	if err := c.BodyParser(&input); err != nil {
		return fail(c, fiber.StatusBadRequest, "Invalid input")
	}
	err = services.GivePlan(c.UserContext(), h.db, uint(teamID), input.Plan, input.Until)
	switch {
	case errors.Is(err, services.ErrUnknownPlan):
		return fail(c, fiber.StatusBadRequest, "Choose a plan")
	case errors.Is(err, services.ErrPlanEnded):
		return fail(c, fiber.StatusBadRequest, "The end date must be in the future")
	case errors.Is(err, services.ErrTeamNotFound):
		return fail(c, fiber.StatusNotFound, "Team not found")
	case err != nil:
		return h.unavailable(c, err)
	}
	log.Info("Staff changed a team's given plan", "team_id", teamID, "plan", input.Plan, "until", input.Until, "user_id", middleware.GetCurrentUser(c).ID)
	return h.respond(c, uint(teamID))
}

func (h *Handler) respond(c *fiber.Ctx, teamID uint) error {
	rules, err := teamrules.Load(c.UserContext(), h.db, []uint{teamID})
	if err != nil {
		return h.unavailable(c, err)
	}
	team := rules[teamID]
	response := planResponse{Given: team.PlanGiven, Until: team.PlanUntil, Suspended: team.Suspended, Data: team.Data}
	if !team.PlanGiven {
		payments, err := services.LoadSubscriptionState(c.UserContext(), h.db, teamID)
		if err != nil {
			return h.unavailable(c, err)
		}
		if payments.Overdue {
			response.Overdue, response.PausesAt = true, payments.PausesAt
		}
	}
	if team.Plan != "" {
		response.Plan = &models.Plan{}
		if err := h.db.WithContext(c.UserContext()).First(response.Plan, "id = ?", team.Plan).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				log.Error("A plan is missing from the plan table", "plan", team.Plan)
			}
			return h.unavailable(c, err)
		}
	}
	return c.JSON(response)
}

func (h *Handler) unavailable(c *fiber.Ctx, err error) error {
	log.Error("Failed to handle a team's plan", "error", err)
	return fail(c, fiber.StatusServiceUnavailable, "Service unavailable, please try again later")
}

func fail(c *fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(fiber.Map{"error": message})
}
