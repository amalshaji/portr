package admin

import (
	"context"
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/api/abuse"
	"github.com/amalshaji/portr/internal/server/admin/api/auth"
	"github.com/amalshaji/portr/internal/server/admin/api/autosignup"
	"github.com/amalshaji/portr/internal/server/admin/api/billing"
	"github.com/amalshaji/portr/internal/server/admin/api/cli"
	"github.com/amalshaji/portr/internal/server/admin/api/config"
	"github.com/amalshaji/portr/internal/server/admin/api/connection"
	"github.com/amalshaji/portr/internal/server/admin/api/customdomain"
	"github.com/amalshaji/portr/internal/server/admin/api/handover"
	"github.com/amalshaji/portr/internal/server/admin/api/invite"
	"github.com/amalshaji/portr/internal/server/admin/api/plan"
	"github.com/amalshaji/portr/internal/server/admin/api/subdomain"
	"github.com/amalshaji/portr/internal/server/admin/api/team"
	"github.com/amalshaji/portr/internal/server/admin/api/teamdomain"
	"github.com/amalshaji/portr/internal/server/admin/api/tunnelaccess"
	usageAPI "github.com/amalshaji/portr/internal/server/admin/api/usage"
	"github.com/amalshaji/portr/internal/server/admin/api/user"
	"github.com/amalshaji/portr/internal/server/admin/db"
	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/scheduler"
	"github.com/amalshaji/portr/internal/server/admin/services"
	"github.com/amalshaji/portr/internal/server/admin/utils"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/stats"
	"github.com/amalshaji/portr/internal/server/usage"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/filesystem"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/gofiber/fiber/v2/middleware/session"
	"github.com/gofiber/template/html/v2"
	"gorm.io/gorm"
)

//go:embed templates/*
var templateFS embed.FS

//go:embed static/*
var staticFS embed.FS

type Server struct {
	app       *fiber.App
	config    *serverConfig.AdminConfig
	db        *db.AdminDB
	auth      *middleware.AuthMiddleware
	scheduler *scheduler.Scheduler
	store     *session.Store
	startTime time.Time
	// subscriptions is nil on servers without payments. It holds locks, so there
	// is only one.
	subscriptions  *services.SubscriptionService
	statsCollector *stats.StatsCollector
}

func NewServer(cfg *serverConfig.AdminConfig, database *gorm.DB) *Server {
	engine := html.NewFileSystem(http.FS(templateFS), ".html")
	engine.Reload(cfg.Debug)

	app := fiber.New(fiber.Config{
		Views:             engine,
		PassLocalsToViews: true,
		ErrorHandler:      errorHandler,
	})

	app.Use(recover.New())
	app.Use(logger.New(logger.Config{
		Format: "[${time}] ${status} - ${latency} ${method} ${path}\n",
	}))

	https := strings.HasPrefix(cfg.DomainAddress(), "https://")
	app.Use(middleware.SecurityHeaders(https, cfg.UseVite, cfg.BillingEnabled()))

	app.Use(func(c *fiber.Ctx) error {
		if cfg.ServesOnlyTunnels(string(c.Context().Host())) {
			return c.Status(fiber.StatusNotFound).SendString("Not found")
		}
		return c.Next()
	})

	app.Use(cors.New(cors.Config{
		AllowOrigins:     cfg.DomainAddress(),
		AllowMethods:     "GET,POST,HEAD,PUT,DELETE,PATCH",
		AllowHeaders:     "Origin, Content-Type, Accept, Authorization, X-Team-Slug, X-CSRF-Token",
		AllowCredentials: true,
	}))

	// Create session store
	store := session.New(session.Config{
		KeyLookup:      "cookie:" + middleware.OAuthCookie,
		CookiePath:     "/",
		CookieSecure:   true,
		CookieHTTPOnly: true,
		CookieSameSite: "Lax",
	})

	server := &Server{
		app:            app,
		config:         cfg,
		db:             db.New(database),
		auth:           middleware.NewAuthMiddleware(database, cfg.Hosted),
		scheduler:      scheduler.New(database, cfg.Hosted),
		store:          store,
		startTime:      time.Now(),
		statsCollector: stats.NewStatsCollector(),
	}

	app.Use(func(c *fiber.Ctx) error {
		c.Locals("server_start_time", server.startTime)
		return c.Next()
	})

	server.scheduler.Add("Check custom domains", 10*time.Minute, services.NewCustomDomainService(database, cfg).Recheck)
	if cfg.Hosted {
		server.scheduler.Add("Send data limit emails", time.Minute, services.NewDataNoticeService(database, cfg).Send)
	}
	if cfg.BillingEnabled() {
		server.subscriptions = services.NewSubscriptionService(database, services.NewRazorpayService(cfg.Razorpay.APIURL, cfg.Razorpay.KeyID, cfg.Razorpay.KeySecret))
		server.scheduler.Add("End replaced subscriptions", time.Hour, server.subscriptions.SettleAll)
		server.scheduler.Add("Send payment reminders", time.Hour, services.NewPaymentReminderService(database, cfg).Send)
	}
	server.scheduler.Add("Clean up traffic counts", 6*time.Hour, func(ctx context.Context) error {
		return usage.CleanUp(ctx, database)
	})
	server.setupRoutes()

	return server
}

func (s *Server) setupRoutes() {
	api := s.app.Group("/api", middleware.RequireSameOrigin(s.config.DomainAddress(), s.config.Hosted))
	v1 := api.Group("/v1")

	v1.Get("/healthcheck", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok"})
	})
	// Unlike healthcheck, readiness fails while the database is unreachable. Use
	// it for monitoring, not to restart the server: open tunnels keep working
	// without the database, and a restart would drop them.
	v1.Get("/readiness", func(c *fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(c.UserContext(), 2*time.Second)
		defer cancel()
		if err := s.db.WithContext(ctx).Exec("SELECT 1").Error; err != nil {
			log.Error("Readiness check failed", "error", err)
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "database unavailable"})
		}
		return c.JSON(fiber.Map{"status": "ok"})
	})
	v1.Get("/version", func(c *fiber.Ctx) error {
		version := s.config.Version
		if version == "" {
			version = "0.0.0"
		}
		return c.JSON(fiber.Map{"version": version})
	})

	s.setupAuthRoutes(v1)
	s.setupUserRoutes(v1)
	s.setupTeamRoutes(v1)
	if s.config.Hosted && s.config.EmailEnabled() {
		s.setupInviteRoutes(v1)
		s.setupTeamDomainRoutes(v1)
		s.setupHandoverRoutes(v1)
		v1.Post("/abuse-reports", abuse.NewHandler(s.db.DB, s.config).Report)
	}
	s.setupConnectionRoutes(v1)
	s.setupSubdomainRoutes(v1)
	s.setupCustomDomainRoutes(v1)
	s.setupConfigRoutes(v1)
	if !s.config.Hosted {
		s.setupAutoSignupRoutes(v1)
	}
	tunnelAccess := tunnelaccess.NewHandler(s.db.DB, s.config)
	v1.Get("/team/tunnel-access", s.auth.RequireTeamUser, tunnelAccess.Get)
	v1.Patch("/team/tunnel-access", s.auth.RequireAdmin, tunnelAccess.Update)
	v1.Get("/usage", s.auth.RequireTeamUser, usageAPI.NewHandler(s.db.DB, s.config).Get)
	if s.config.Hosted {
		s.setupPlanRoutes(v1)
	}
	s.setupCLIRoutes(v1)
	s.setupAdminRoutes(v1)
	if s.config.BillingEnabled() {
		s.setupBillingRoutes(v1)
	}

	s.app.Use("/static", filesystem.New(filesystem.Config{
		Root:       http.FS(staticFS),
		PathPrefix: "static",
		Browse:     false,
	}))

	s.app.Get(tunnelaccess.LoginPath, s.auth.OptionalAuth, tunnelAccess.Login)

	if s.config.Hosted {
		// The website links here. The sign-in page itself is at "/".
		s.app.Get("/login", func(c *fiber.Ctx) error {
			return c.Redirect("/", fiber.StatusFound)
		})
	}

	s.app.Get("/*", s.auth.RequireAuthRedirect, func(c *fiber.Ctx) error {
		// Skip static paths
		if strings.HasPrefix(c.Path(), "/static/") {
			return c.Next()
		}
		return s.handleIndex(c)
	})
}

func (s *Server) setupAuthRoutes(v1 fiber.Router) {
	authHandler := auth.NewHandler(s.db.DB, s.store, s.config)
	authGroup := v1.Group("/auth")

	authGroup.Get("/auth-config", authHandler.GetAuthConfig)
	if s.config.Hosted {
		authGroup.Post("/login", middleware.NoPasswords)
		if s.config.EmailEnabled() {
			authGroup.Get("/code", authHandler.GetCode)
			authGroup.Post("/code", authHandler.SendCode)
			authGroup.Post("/code/verify", authHandler.VerifyCode)
		}
	} else {
		authGroup.Post("/login", authHandler.Login)
	}
	authGroup.Post("/logout", s.auth.RequireAuth, authHandler.Logout)

	authGroup.Get("/github", authHandler.GitHubLogin)
	authGroup.Get("/github/callback", s.auth.OptionalAuth, authHandler.GitHubCallback)
	authGroup.Get("/google", authHandler.GoogleLogin)
	authGroup.Get("/google/callback", s.auth.OptionalAuth, authHandler.GoogleCallback)

	account := v1.Group("/user/me", s.auth.RequireAuth)
	account.Get("/identities", authHandler.ListIdentities)
	account.Post("/identities/:provider/connect", authHandler.ConnectIdentity)
	account.Delete("/identities/:provider", authHandler.DisconnectIdentity)
	if s.config.Hosted && s.config.EmailEnabled() {
		account.Post("/email", authHandler.SendEmailChange)
		account.Post("/email/confirm", authHandler.SendEmailConfirm)
		account.Post("/email/verify", authHandler.VerifyEmail)
	}
}

func (s *Server) setupUserRoutes(v1 fiber.Router) {
	userHandler := user.NewHandler(s.db.DB, s.store)
	userGroup := v1.Group("/user")

	userGroup.Get("/me", s.auth.RequireTeamUser, userHandler.GetCurrentUser)
	userGroup.Get("/me/teams", s.auth.RequireAuth, userHandler.GetUserTeams)
	userGroup.Patch("/me/update", s.auth.RequireAuth, userHandler.UpdateUser)
	if s.config.Hosted {
		userGroup.Patch("/me/change-password", s.auth.RequireAuth, middleware.NoPasswords)
	} else {
		userGroup.Patch("/me/change-password", s.auth.RequireAuth, userHandler.ChangePassword)
	}
	userGroup.Patch("/me/rotate-secret-key", s.auth.RequireTeamUser, userHandler.RotateSecretKey)
}

func (s *Server) setupTeamRoutes(v1 fiber.Router) {
	teamHandler := team.NewHandler(s.db.DB, s.store, s.config, s.subscriptions)
	teamGroup := v1.Group("/team")

	teamGroup.Get("/", s.auth.RequireSuperuser, teamHandler.ListTeams)
	if s.config.Hosted {
		// Every hosted account has a verified email, so signing in is enough.
		teamGroup.Post("/", s.auth.RequireAuth, teamHandler.CreateTeam)
	} else {
		teamGroup.Post("/", s.auth.RequireSuperuser, teamHandler.CreateTeam)
	}
	teamGroup.Patch("/", s.auth.RequireAdmin, teamHandler.RenameTeam)
	if s.config.Hosted {
		teamGroup.Delete("/", s.auth.RequireTeamUser, teamHandler.DeleteTeam)
		teamGroup.Post("/restore", s.auth.RequireSuperuser, teamHandler.RestoreTeam)
		teamGroup.Post("/suspend", s.auth.RequireSuperuser, teamHandler.SuspendTeam)
		teamGroup.Post("/unsuspend", s.auth.RequireSuperuser, teamHandler.UnsuspendTeam)
	}
	teamGroup.Get("/users", s.auth.RequireTeamUser, teamHandler.GetTeamUsers)
	teamGroup.Post("/add", s.auth.RequireAdmin, teamHandler.AddUser)
	teamGroup.Patch("/users/:id", s.auth.RequireAdmin, teamHandler.ChangeRole)
	teamGroup.Delete("/users/:id", s.auth.RequireTeamUser, teamHandler.RemoveUser)
	if s.config.Hosted {
		teamGroup.Post("/users/:id/reset-password", s.auth.RequireAdmin, middleware.NoPasswords)
	} else {
		teamGroup.Post("/users/:id/reset-password", s.auth.RequireAdmin, teamHandler.ResetUserPassword)
	}
}

func (s *Server) setupInviteRoutes(v1 fiber.Router) {
	handler := invite.NewHandler(s.db.DB, s.config)
	teamInvites := v1.Group("/team/invites", s.auth.RequireAdmin)

	teamInvites.Get("/", handler.List)
	teamInvites.Post("/", handler.Create)
	teamInvites.Post("/:id/resend", handler.Resend)
	teamInvites.Delete("/:id", handler.Cancel)

	v1.Post("/invite", s.auth.OptionalAuth, handler.Show)
	v1.Post("/invite/accept", s.auth.RequireAuth, handler.Accept)
}

func (s *Server) setupHandoverRoutes(v1 fiber.Router) {
	handler := handover.NewHandler(s.db.DB, s.config, s.subscriptions)
	group := v1.Group("/team/handover", s.auth.RequireTeamUser)

	group.Get("/", handler.Get)
	group.Post("/", handler.Request)
	group.Delete("/", handler.Cancel)
	group.Post("/accept", handler.Accept)
}

func (s *Server) setupConnectionRoutes(v1 fiber.Router) {
	connHandler := connection.NewHandler(s.db.DB, s.store, s.config)
	connGroup := v1.Group("/connections")

	connGroup.Get("/", s.auth.RequireTeamUser, connHandler.GetConnections)
	connGroup.Post("/", connHandler.CreateConnection)
}

func (s *Server) setupSubdomainRoutes(v1 fiber.Router) {
	handler := subdomain.NewHandler(s.db.DB, s.config)
	group := v1.Group("/reserved-subdomains", s.auth.RequireTeamUser)

	group.Get("/", handler.List)
	group.Post("/", handler.Create)
	group.Delete("/:subdomain", handler.Delete)
	v1.Patch("/reserved-subdomains/:subdomain", s.auth.RequireAdmin, handler.SetAccess)
}

func (s *Server) setupCustomDomainRoutes(v1 fiber.Router) {
	handler := customdomain.NewHandler(s.db.DB, s.config)
	v1.Get("/custom-domains", s.auth.RequireTeamUser, handler.List)
	group := v1.Group("/custom-domains", s.auth.RequireAdmin)

	group.Post("/", handler.Create)
	group.Patch("/:id", handler.Update)
	group.Post("/:id/verify", handler.Verify)
	group.Delete("/:id", handler.Delete)
}

func (s *Server) setupConfigRoutes(v1 fiber.Router) {
	configHandler := config.NewHandler(s.db.DB, s.store, s.config, s.statsCollector)
	configGroup := v1.Group("/config")

	configGroup.Post("/download", configHandler.DownloadConfig)
	configGroup.Get("/setup-script", s.auth.RequireTeamUser, configHandler.GetSetupScript)
	configGroup.Get("/stats", s.auth.RequireTeamUser, configHandler.GetStats)
	configGroup.Get("/template", s.auth.RequireTeamUser, configHandler.GetClientTemplate)
	configGroup.Put("/template", s.auth.RequireAdmin, configHandler.UpdateClientTemplate)
}

func (s *Server) setupAutoSignupRoutes(v1 fiber.Router) {
	autoSignupHandler := autosignup.NewHandler(s.db.DB, s.config)
	autoSignupGroup := v1.Group("/auto-signup")

	autoSignupGroup.Get("/", s.auth.RequireSuperuser, autoSignupHandler.Get)
	autoSignupGroup.Patch("/", s.auth.RequireSuperuser, autoSignupHandler.Update)
}

// setupTeamDomainRoutes serves the hosted form of auto signup, which each team
// sets for itself.
func (s *Server) setupTeamDomainRoutes(v1 fiber.Router) {
	handler := teamdomain.NewHandler(s.db.DB, s.config)
	group := v1.Group("/team/auto-signup", s.auth.RequireAdmin)

	group.Get("/", handler.Get)
	group.Patch("/", handler.Update)
	group.Post("/domains", handler.Add)
	group.Post("/domains/:id/verify", handler.Verify)
	group.Delete("/domains/:id", handler.Remove)

	v1.Get("/user/me/open-teams", s.auth.RequireAuth, handler.ListOpen)
	v1.Post("/user/me/open-teams/:id/join", s.auth.RequireAuth, handler.Join)
}

func (s *Server) setupCLIRoutes(v1 fiber.Router) {
	handler := cli.NewHandler(s.db.DB, s.config)
	group := v1.Group("/cli")

	group.Post("/authorize", s.auth.RequireAuth, handler.Authorize)
	group.Post("/token", handler.Token)
}

func (s *Server) setupAdminRoutes(v1 fiber.Router) {
	teamHandler := team.NewHandler(s.db.DB, s.store, s.config, s.subscriptions)
	adminGroup := v1.Group("/admin", s.auth.RequireAPIAuth)

	adminGroup.Post("/users", teamHandler.AddUserWithAPIKey)
}

func (s *Server) setupPlanRoutes(v1 fiber.Router) {
	handler := plan.NewHandler(s.db.DB)
	v1.Get("/team/plan", s.auth.RequireTeamUser, handler.Get)
	v1.Put("/staff/teams/:id/plan", s.auth.RequireSuperuser, handler.Give)
}

func (s *Server) setupBillingRoutes(v1 fiber.Router) {
	// Outside the group below, because Razorpay has no user.
	messages := billing.NewMessageHandler(s.db.DB, s.config.Razorpay.WebhookSecret, s.subscriptions)
	v1.Post("/razorpay/webhook", messages.Receive)

	handler := billing.NewHandler(s.db.DB, s.config, s.subscriptions)
	v1.Post("/staff/refunds", s.auth.RequireSuperuser, handler.Refund)
	group := v1.Group("/billing", s.auth.RequireTeamUser, handler.RequireOwner)

	group.Get("/plans", handler.ListPlans)
	group.Get("/subscription", handler.GetSubscription)
	group.Get("/overview", handler.Overview)
	group.Post("/subscribe", handler.Subscribe)
	group.Post("/cancel", handler.Cancel)
	group.Post("/verify-payment", handler.VerifyPayment)
}

func (s *Server) handleIndex(c *fiber.Ctx) error {
	middleware.EnsureCSRFCookie(c)
	data := fiber.Map{
		"UseVite":  s.config.UseVite,
		"ViteTags": s.generateViteTags(),
	}

	return c.Render("templates/index", data)
}

func (s *Server) generateViteTags() template.HTML {
	if s.config.UseVite {
		return ""
	}

	// Read the Vite manifest from the embedded static filesystem and
	// pass the bytes to the utils helper which generates the tags.
	manifestBytes, err := staticFS.ReadFile("static/.vite/manifest.json")
	if err != nil {
		// If we can't read the manifest (not present), fall back to empty tags.
		return ""
	}

	return utils.GenerateViteTagsFromBytes(manifestBytes)
}

func (s *Server) App() *fiber.App {
	return s.app
}

func (s *Server) Store() *session.Store {
	return s.store
}

func (s *Server) Start() error {
	s.scheduler.Start()
	s.statsCollector.Start()

	addr := fmt.Sprintf(":%d", s.config.Port)
	log.Info("Starting admin server", "address", addr)
	return s.app.Listen(addr)
}

func (s *Server) Shutdown() error {
	s.scheduler.Stop()
	s.statsCollector.Stop()

	return s.app.ShutdownWithTimeout(3 * time.Second)
}

func errorHandler(c *fiber.Ctx, err error) error {
	code := fiber.StatusInternalServerError
	message := "Internal Server Error"

	if e, ok := err.(*fiber.Error); ok {
		code = e.Code
		message = e.Message
	}

	log.Error("Request error", "error", err, "status_code", code)

	return c.Status(code).JSON(fiber.Map{
		"error": message,
	})
}
