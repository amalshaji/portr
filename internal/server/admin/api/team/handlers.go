package team

import (
	"errors"
	"strconv"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/support"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Handler struct {
	db        *gorm.DB
	store     *session.Store
	teamUsers *services.TeamUserService
	teams     *services.TeamService
	hosted    bool
	// createLimit applies to hosted servers, where anyone can create a team.
	createLimit *ratelimit.Limiter
}

func NewHandler(db *gorm.DB, store *session.Store, cfg *serverConfig.AdminConfig, billing *services.SubscriptionService) *Handler {
	return &Handler{
		db:          db,
		store:       store,
		teamUsers:   services.NewTeamUserService(db),
		teams:       services.NewTeamService(db, cfg.Hosted).WithBilling(billing),
		hosted:      cfg.Hosted,
		createLimit: ratelimit.New(ratelimit.Rule{Burst: 10, Every: time.Hour}),
	}
}

type NewTeamInput struct {
	Name string `json:"name" validate:"required"`
	// Slug is only used when a team is created on a hosted server.
	Slug string `json:"slug"`
}

type AddUserInput struct {
	Email        string `json:"email" validate:"required,email"`
	Role         string `json:"role" validate:"required,oneof=admin member"`
	SetSuperuser bool   `json:"set_superuser"`
}

type AdminAddUserInput struct {
	Email    string `json:"email"`
	TeamSlug string `json:"team_slug"`
	Role     string `json:"role"`
}

type TeamResponse struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// staffTeamResponse adds what only staff may see.
type staffTeamResponse struct {
	TeamResponse
	SuspendedAt     *time.Time `json:"suspended_at,omitempty"`
	SuspendedReason string     `json:"suspended_reason,omitempty"`
}

func staffResponse(team *models.Team) staffTeamResponse {
	return staffTeamResponse{
		TeamResponse:    TeamResponse{ID: team.ID, Name: team.Name, Slug: team.Slug},
		SuspendedAt:     team.SuspendedAt,
		SuspendedReason: team.SuspendedReason,
	}
}

type TeamUserListResponse struct {
	ID        uint         `json:"id"`
	User      UserResponse `json:"user"`
	Role      string       `json:"role"`
	CreatedAt string       `json:"created_at"`
}

type UserResponse struct {
	ID          uint                `json:"id"`
	Email       string              `json:"email"`
	FirstName   *string             `json:"first_name"`
	LastName    *string             `json:"last_name"`
	IsSuperuser bool                `json:"is_superuser"`
	GithubUser  *GithubUserResponse `json:"github_user,omitempty"`
}

type GithubUserResponse struct {
	GithubAvatarURL string `json:"github_avatar_url"`
}

type AddUserResponse struct {
	TeamUser TeamUserListResponse `json:"team_user"`
	Team     TeamResponse         `json:"team"`
	Password string               `json:"password,omitempty"`
}

type ResetPasswordResponse struct {
	Password string `json:"password"`
}

func (h *Handler) ListTeams(c *fiber.Ctx) error {
	var teams []models.Team
	if err := h.db.Order("name ASC").Find(&teams).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load teams",
		})
	}

	response := make([]staffTeamResponse, 0, len(teams))
	for i := range teams {
		response = append(response, staffResponse(&teams[i]))
	}

	return c.JSON(response)
}

func (h *Handler) CreateTeam(c *fiber.Ctx) error {
	user := middleware.GetCurrentUser(c)
	if user == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	if !h.hosted && !user.IsSuperuser {
		log.Warn("CreateTeam: Unauthorized access attempt", "user_id", user.ID)
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Superuser access required",
		})
	}

	var input NewTeamInput
	if err := c.BodyParser(&input); err != nil {
		log.Error("CreateTeam: Invalid input", "user_id", user.ID, "error", err)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid input",
		})
	}

	if h.hosted {
		if wait, ok := h.createLimit.Take(strconv.FormatUint(uint64(user.ID), 10)); !ok {
			return c.JSON(fiber.Map{"error": middleware.TooManyRequests(c, wait)})
		}
	}

	team, err := h.teams.Create(c.UserContext(), user.ID, input.Name, input.Slug)
	if err != nil {
		return teamNameError(c, err, "Failed to create team")
	}

	log.Info("CreateTeam: Created team", "team_id", team.ID, "team_slug", team.Slug, "user_id", user.ID)
	return c.JSON(TeamResponse{
		ID:   team.ID,
		Name: team.Name,
		Slug: team.Slug,
	})
}

// RenameTeam changes the name of the current team. Its address stays.
func (h *Handler) RenameTeam(c *fiber.Ctx) error {
	var input NewTeamInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}
	team := middleware.GetCurrentTeamUser(c).Team
	if err := h.teams.Rename(c.UserContext(), &team, input.Name); err != nil {
		return teamNameError(c, err, "Failed to rename team")
	}
	return c.JSON(TeamResponse{ID: team.ID, Name: team.Name, Slug: team.Slug})
}

// DeleteTeam deletes the current team. The owner types its name to confirm.
func (h *Handler) DeleteTeam(c *fiber.Ctx) error {
	var input NewTeamInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}
	owner := middleware.GetCurrentTeamUser(c)
	err := h.teams.Delete(c.UserContext(), owner, input.Name)
	switch {
	case err == nil:
		log.Info("DeleteTeam: Deleted team", "team_id", owner.TeamID, "team_slug", owner.Team.Slug, "user_id", owner.UserID)
		return c.JSON(fiber.Map{"status": "ok"})
	case errors.Is(err, services.ErrOwnerRequired):
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Only the owner can delete the team"})
	case errors.Is(err, services.ErrTeamNameMismatch):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Type the team's name to delete it", "code": "name_mismatch"})
	case errors.Is(err, services.ErrBillingNotStopped):
		log.Error("Failed to stop a team's payments", "team_id", owner.TeamID, "error", err)
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "The team's payments could not be stopped, so it was not deleted. Try again in a few minutes", "code": "billing_not_stopped"})
	case errors.Is(err, services.ErrSubscriptionActive):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "Cancel the team's subscription first", "code": "subscription_active"})
	default:
		log.Error("Failed to delete team", "team_id", owner.TeamID, "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete team"})
	}
}

type RestoreTeamInput struct {
	Slug string `json:"slug"`
}

// RestoreTeam lets staff bring back a team that was deleted by mistake.
func (h *Handler) RestoreTeam(c *fiber.Ctx) error {
	var input RestoreTeamInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}
	team, err := h.teams.Restore(c.UserContext(), input.Slug)
	if errors.Is(err, services.ErrTeamNotFound) {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "No deleted team has this address"})
	}
	if err != nil {
		log.Error("Failed to restore team", "team_slug", input.Slug, "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to restore team"})
	}
	log.Info("RestoreTeam: Restored team", "team_id", team.ID, "team_slug", team.Slug, "user_id", middleware.GetCurrentUser(c).ID)
	return c.JSON(TeamResponse{ID: team.ID, Name: team.Name, Slug: team.Slug})
}

type SuspendTeamInput struct {
	Slug   string `json:"slug"`
	Reason string `json:"reason"`
}

// SuspendTeam lets staff stop a team's tunnels. Its members can still sign in.
func (h *Handler) SuspendTeam(c *fiber.Ctx) error {
	var input SuspendTeamInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}
	team, err := h.teams.Suspend(c.UserContext(), input.Slug, input.Reason)
	return suspensionResponse(c, "Suspended team", team, err)
}

// UnsuspendTeam lets a suspended team open tunnels again.
func (h *Handler) UnsuspendTeam(c *fiber.Ctx) error {
	var input SuspendTeamInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}
	team, err := h.teams.Unsuspend(c.UserContext(), input.Slug)
	return suspensionResponse(c, "Lifted team suspension", team, err)
}

func suspensionResponse(c *fiber.Ctx, done string, team *models.Team, err error) error {
	switch {
	case err == nil:
		log.Info(done, "team_id", team.ID, "team_slug", team.Slug, "user_id", middleware.GetCurrentUser(c).ID)
		return c.JSON(staffResponse(team))
	case errors.Is(err, services.ErrTeamNotFound):
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "No team has this address"})
	case errors.Is(err, services.ErrSuspensionReason):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Give a reason of up to 500 characters", "code": "invalid_reason"})
	default:
		log.Error("Failed to change a team's suspension", "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to change the team's suspension"})
	}
}

func teamNameError(c *fiber.Ctx, err error, failure string) error {
	switch {
	case errors.Is(err, services.ErrOwnsSuspendedTeam):
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "You own a suspended team, so you can't create another one. " + support.Contact(),
			"code":  "team_suspended",
		})
	case errors.Is(err, services.ErrTeamNameRequired):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Team name is required"})
	case errors.Is(err, services.ErrTeamNameTooLong):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Team name must be 64 characters or fewer"})
	case errors.Is(err, services.ErrTeamSlugInvalid):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Use up to 48 lowercase letters, numbers and single hyphens", "code": "slug_invalid",
		})
	case errors.Is(err, services.ErrTeamSlugTaken):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "This URL is taken. Choose another one", "code": "slug_taken"})
	case errors.Is(err, services.ErrTeamNameTaken):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "A team with this name already exists, please choose a different name",
		})
	default:
		log.Error(failure, "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": failure})
	}
}

func (h *Handler) GetTeamUsers(c *fiber.Ctx) error {
	teamUser := middleware.GetCurrentTeamUser(c)
	if teamUser == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Team context required",
		})
	}

	// Parse pagination parameters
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

	var teamUsers []models.TeamUser
	var total int64

	// Get total count
	h.db.Model(&models.TeamUser{}).Where("team_id = ?", teamUser.TeamID).Count(&total)

	// Get paginated results
	err := h.db.Preload("User").Preload("User.Identities").
		Where("team_id = ?", teamUser.TeamID).
		Order("created_at DESC").
		Limit(pageSize).Offset(offset).
		Find(&teamUsers).Error

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load team users",
		})
	}

	var items []TeamUserListResponse
	for _, tu := range teamUsers {
		items = append(items, teamUserListResponseFor(tu))
	}

	return c.JSON(fiber.Map{
		"count": total,
		"data":  items,
	})
}

func (h *Handler) AddUser(c *fiber.Ctx) error {
	actor := middleware.GetCurrentTeamUser(c)
	if actor == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Team context required",
		})
	}

	var input AddUserInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid input",
		})
	}
	return h.inviteUser(c, actor.ID, services.InviteUserInput{
		Email:        input.Email,
		TeamSlug:     actor.Team.Slug,
		Role:         input.Role,
		SetSuperuser: input.SetSuperuser,
	})
}

func (h *Handler) AddUserWithAPIKey(c *fiber.Ctx) error {
	actor := middleware.GetCurrentTeamUser(c)
	if actor == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	var input AdminAddUserInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}

	return h.inviteUser(c, actor.ID, services.InviteUserInput{
		Email:    input.Email,
		TeamSlug: input.TeamSlug,
		Role:     input.Role,
	})
}

func (h *Handler) inviteUser(c *fiber.Ctx, actorTeamUserID uint, input services.InviteUserInput) error {
	// Adding someone directly creates their account with a password the admin
	// knows. That is only acceptable when one organisation runs the server.
	if h.hosted {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Adding people directly is not available on this server",
		})
	}

	result, err := h.teamUsers.Invite(c.UserContext(), actorTeamUserID, input)
	if err != nil {
		return inviteUserError(c, err)
	}

	teamUser := teamUserListResponseFor(result.TeamUser)
	return c.JSON(AddUserResponse{
		TeamUser: teamUser,
		Team: TeamResponse{
			ID:   result.TeamUser.Team.ID,
			Name: result.TeamUser.Team.Name,
			Slug: result.TeamUser.Team.Slug,
		},
		Password: result.Password,
	})
}

func inviteUserError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, services.ErrInvalidEmail):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Please enter a valid email address"})
	case errors.Is(err, services.ErrInvalidRole):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Role must be either 'admin' or 'member'"})
	case errors.Is(err, services.ErrTeamNotFound):
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Team not found"})
	case errors.Is(err, services.ErrAdminAccessRequired):
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Admin access required"})
	case errors.Is(err, services.ErrSuperuserAccessRequired):
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Only superuser can set superuser"})
	case errors.Is(err, services.ErrUserAlreadyInTeam):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "User is already in team"})
	default:
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to add user to team"})
	}
}

func teamUserListResponseFor(teamUser models.TeamUser) TeamUserListResponse {
	user := UserResponse{
		ID:          teamUser.User.ID,
		Email:       teamUser.User.Email,
		FirstName:   teamUser.User.FirstName,
		LastName:    teamUser.User.LastName,
		IsSuperuser: teamUser.User.IsSuperuser,
	}
	if github := teamUser.User.GitHub(); github != nil {
		user.GithubUser = &GithubUserResponse{GithubAvatarURL: github.AvatarURL}
	}

	return TeamUserListResponse{
		ID:        teamUser.ID,
		User:      user,
		Role:      teamUser.Role,
		CreatedAt: teamUser.CreatedAt.Format("2006-01-02T15:04:05Z"),
	}
}

type ChangeRoleInput struct {
	Role string `json:"role"`
}

func (h *Handler) ChangeRole(c *fiber.Ctx) error {
	teamUser := middleware.GetCurrentTeamUser(c)
	if teamUser == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Team context required"})
	}
	memberID, err := c.ParamsInt("id")
	if err != nil || memberID <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid team user ID"})
	}
	var input ChangeRoleInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}

	member, err := h.teamUsers.ChangeRole(c.UserContext(), teamUser.ID, uint(memberID), input.Role)
	switch {
	case err == nil:
		return c.JSON(teamUserListResponseFor(*member))
	case errors.Is(err, services.ErrInvalidRole):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Role must be either 'admin' or 'member'"})
	case errors.Is(err, services.ErrAdminAccessRequired):
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Admin access required"})
	case errors.Is(err, services.ErrMemberNotFound):
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found in team"})
	case errors.Is(err, services.ErrOwnerFixed):
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "The owner's role cannot be changed"})
	case errors.Is(err, services.ErrOwnRole):
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "You cannot change your own role"})
	case errors.Is(err, services.ErrSuperuserAccessRequired):
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Only superuser can change a superuser's role"})
	default:
		log.Error("Failed to change role", "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to change the role"})
	}
}

func (h *Handler) RemoveUser(c *fiber.Ctx) error {
	teamUser := middleware.GetCurrentTeamUser(c)
	if teamUser == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Team context required",
		})
	}

	teamUserID, paramErr := c.ParamsInt("id")
	if paramErr != nil || teamUserID == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid team user ID",
		})
	}

	// On a hosted server anyone may leave. On a self-hosted one that could
	// delete their account, so it stays with the admins.
	leaving := h.hosted && uint(teamUserID) == teamUser.ID
	if !teamUser.CanManageTeam() && !leaving {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Admin access required",
		})
	}

	// Find team user to delete
	var teamUserToDelete models.TeamUser
	err := h.db.Preload("User").Where("id = ? AND team_id = ?", teamUserID, teamUser.TeamID).First(&teamUserToDelete).Error
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "User not found in team",
		})
	}

	// Check if trying to remove superuser (only superuser can do this)
	if teamUserToDelete.User.IsSuperuser && !teamUser.User.IsSuperuser {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Only superuser can remove superuser from team",
		})
	}

	if !leaving && !teamUser.CanManageMember(&teamUserToDelete) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Only an owner can remove an owner",
		})
	}

	// Start transaction
	tx := h.db.Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// Lock the owners so that two of them removed at the same moment cannot
	// leave the team without one.
	if teamUserToDelete.IsOwner() {
		var ownerIDs []uint
		if err := tx.Model(&models.TeamUser{}).Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("team_id = ? AND role = ?", teamUser.TeamID, models.RoleOwner).Order("id").Pluck("id", &ownerIDs).Error; err != nil {
			tx.Rollback()
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to check remaining owners",
			})
		}
		if len(ownerIDs) <= 1 {
			tx.Rollback()
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "A team must have at least one owner",
			})
		}
	}

	// On a hosted server the team keeps the names its members reserved.
	reservations := tx.Model(&models.SubdomainReservation{}).Where("team_user_id = ?", teamUserToDelete.ID)
	var reservationErr error
	if h.hosted {
		reservationErr = reservations.Update("team_user_id", nil).Error
	} else {
		reservationErr = reservations.Delete(&models.SubdomainReservation{}).Error
	}
	if reservationErr != nil {
		tx.Rollback()
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update reserved subdomains",
		})
	}

	// Delete team user
	if err := tx.Delete(&teamUserToDelete).Error; err != nil {
		tx.Rollback()
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to remove user from team",
		})
	}

	if h.hosted && !leaving {
		if err := services.RememberRemoval(tx, teamUserToDelete.TeamID, &teamUserToDelete.User); err != nil {
			tx.Rollback()
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to remove user from team",
			})
		}
	}

	// Check if user has any other team memberships
	var otherTeamCount int64
	tx.Model(&models.TeamUser{}).Where("user_id = ?", teamUserToDelete.UserID).Count(&otherTeamCount)

	// If user has no other teams, delete the user entirely. On a hosted server
	// the account belongs to the person, not to the team they left.
	if otherTeamCount == 0 && !h.hosted {
		// Without a superuser the server cannot be administered, and without any
		// users the next visitor to sign up would become superuser. Lock the rows
		// so that superusers removed at the same moment cannot all be deleted.
		if teamUserToDelete.User.IsSuperuser {
			var superuserIDs []uint
			if err := tx.Model(&models.User{}).Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("is_superuser = ?", true).Order("id").Pluck("id", &superuserIDs).Error; err != nil {
				tx.Rollback()
				return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
					"error": "Failed to check remaining superusers",
				})
			}
			if len(superuserIDs) <= 1 {
				tx.Rollback()
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": "Cannot remove the last superuser",
				})
			}
		}

		// SQLite does not delete these by itself.
		err := tx.Where("user_id = ?", teamUserToDelete.UserID).Delete(&models.UserIdentity{}).Error
		if err == nil {
			err = tx.Delete(&teamUserToDelete.User).Error
		}
		if err != nil {
			tx.Rollback()
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to delete user",
			})
		}
	}

	tx.Commit()

	return c.JSON(fiber.Map{"status": "ok"})
}

func (h *Handler) ResetUserPassword(c *fiber.Ctx) error {
	teamUser := middleware.GetCurrentTeamUser(c)
	if teamUser == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Team context required",
		})
	}

	// Only superusers can reset passwords
	if !teamUser.User.IsSuperuser {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Superuser access required",
		})
	}

	teamUserID, paramErr := c.ParamsInt("id")
	if paramErr != nil || teamUserID == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid team user ID",
		})
	}

	// Find team user to reset password for
	var targetTeamUser models.TeamUser
	err := h.db.Preload("User").Where("id = ? AND team_id = ?", teamUserID, teamUser.TeamID).First(&targetTeamUser).Error
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "User not found in team",
		})
	}

	newPassword, err := services.GenerateRandomPassword()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to generate password",
		})
	}

	// Keep the superuser signed in when they reset their own password.
	var keepSessionID uint
	if session := middleware.GetCurrentSession(c); session != nil {
		keepSessionID = session.ID
	}
	if err := services.ChangePassword(h.db, &targetTeamUser.User, newPassword, keepSessionID); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update user password",
		})
	}

	return c.JSON(ResetPasswordResponse{
		Password: newPassword,
	})
}
