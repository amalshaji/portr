package auth

import (
	"errors"

	"github.com/amalshaji/portr/internal/server/admin/services"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
)

type StartSignupInput struct {
	Email string `json:"email"`
}

type CompleteSignupInput struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

// StartSignup emails a signup link. The response is the same whether or not
// the address already has an account.
func (h *Handler) StartSignup(c *fiber.Ctx) error {
	if h.signups == nil {
		return emailSignupUnavailable(c)
	}

	var input StartSignupInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}

	err := h.signups.Start(c.UserContext(), input.Email)
	switch {
	case err == nil:
		return c.JSON(fiber.Map{"status": "ok"})
	case errors.Is(err, services.ErrInvalidEmail):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Enter a valid email address"})
	case errors.Is(err, services.ErrEmailNotSent):
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "We could not send the email. Please try again."})
	default:
		log.Error("Failed to start signup", "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Something went wrong. Please try again."})
	}
}

// CompleteSignup turns an emailed link and a password into an account, and
// signs the person in.
func (h *Handler) CompleteSignup(c *fiber.Ctx) error {
	if h.signups == nil {
		return emailSignupUnavailable(c)
	}

	var input CompleteSignupInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}

	user, err := h.signups.Complete(c.UserContext(), input.Token, input.Password)
	switch {
	case err == nil:
	case errors.Is(err, services.ErrPasswordTooShort):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"password": "Password must be at least 8 characters"})
	case errors.Is(err, services.ErrSignupLinkInvalid):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "This link has expired or was already used. Sign up again to get a new one."})
	case errors.Is(err, services.ErrAccountAlreadyExists):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "You already have an account. Sign in instead."})
	default:
		log.Error("Failed to complete signup", "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Something went wrong. Please try again."})
	}

	if err := h.startSession(c, user.ID); err != nil {
		log.Error("Failed to create session after signup", "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Your account is ready, but we could not sign you in. Please sign in."})
	}
	return c.JSON(fiber.Map{"redirect_to": h.landingPath(user.ID)})
}

func emailSignupUnavailable(c *fiber.Ctx) error {
	return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Email signup is not available on this server"})
}
