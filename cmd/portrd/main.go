package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/amalshaji/portr/internal/server/access"
	"github.com/amalshaji/portr/internal/server/admin"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	configpkg "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/cron"
	"github.com/amalshaji/portr/internal/server/customdomains"
	"github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/proxy"
	"github.com/amalshaji/portr/internal/server/service"
	sshd "github.com/amalshaji/portr/internal/server/ssh"
	"github.com/amalshaji/portr/internal/server/usage"
	"github.com/amalshaji/portr/internal/server/visitors"
	"github.com/amalshaji/portr/internal/server/wstunnel"
	"github.com/charmbracelet/log"
	_ "github.com/lib/pq"
	_ "github.com/mattn/go-sqlite3"
	"github.com/pressly/goose/v3"
	"github.com/urfave/cli/v2"
	"gorm.io/gorm"
)

// Set at build time
var version = "0.0.0"

func newApp() *cli.App {
	return &cli.App{
		Name:    "portrd",
		Usage:   "portr server",
		Version: version,
		Commands: []*cli.Command{
			{
				Name:  "generate-host-key",
				Usage: "Generate an Ed25519 SSH host key",
				Action: func(c *cli.Context) error {
					key, err := sshd.GenerateHostKey()
					if err != nil {
						return fmt.Errorf("failed to generate host key: %w", err)
					}
					_, err = fmt.Fprint(c.App.Writer, key)
					return err
				},
			},
			{
				Name:  "start",
				Usage: "Start servers",
				Subcommands: []*cli.Command{
					{
						Name:  "tunnel",
						Usage: "Start tunnel server only",
						Action: func(c *cli.Context) error {
							startTunnel(c.String("config"))
							return nil
						},
					},
					{
						Name:  "admin",
						Usage: "Start admin server only",
						Action: func(c *cli.Context) error {
							return startAdmin()
						},
					},
					{
						Name:  "all",
						Usage: "Start both tunnel and admin servers",
						Action: func(c *cli.Context) error {
							return startAll(c.String("config"))
						},
					},
				},
			},
			{
				Name:      "make-superuser",
				Usage:     "Give an existing account full control of this server",
				ArgsUsage: "<email>",
				Action: func(c *cli.Context) error {
					if c.NArg() != 1 {
						return errors.New("usage: portrd make-superuser <email>")
					}
					cfg := configpkg.Load("")
					database := db.New(&cfg.Database)
					database.Connect()
					return makeSuperuser(database.Conn, c.Args().First())
				},
			},
			{
				Name:      "give-plan",
				Usage:     "Give a hosted team a plan without a payment",
				ArgsUsage: "<team> <solo|team|none> [last day, such as 2027-03-31]",
				Action: func(c *cli.Context) error {
					if c.NArg() != 2 && c.NArg() != 3 {
						return errors.New("usage: portrd give-plan <team> <solo|team|none> [last day, such as 2027-03-31]")
					}
					cfg := configpkg.Load("")
					database := db.New(&cfg.Database)
					database.Connect()
					return givePlan(c.Context, database.Conn, c.Args().Get(0), c.Args().Get(1), c.Args().Get(2))
				},
			},
			{
				Name:  "check-payments",
				Usage: "Print a problem with a hosted server's payments, or nothing",
				Action: func(c *cli.Context) error {
					cfg := configpkg.Load("")
					database := db.New(&cfg.Database)
					database.Connect()
					return checkPayments(c.Context, database.Conn, c.App.Writer)
				},
			},
			{
				Name:      "refund",
				Usage:     "Give a hosted team's payment back",
				ArgsUsage: "<payment id, such as pay_123>",
				Action: func(c *cli.Context) error {
					if c.NArg() != 1 {
						return errors.New("usage: portrd refund <payment id, such as pay_123>")
					}
					cfg := configpkg.Load("")
					if !cfg.Admin.BillingEnabled() {
						return errors.New("this server takes no payments")
					}
					database := db.New(&cfg.Database)
					database.Connect()
					keys := cfg.Admin.Razorpay
					subscriptions := services.NewSubscriptionService(database.Conn, services.NewRazorpayService(keys.APIURL, keys.KeyID, keys.KeySecret))
					return refund(c.Context, subscriptions, c.Args().First(), c.App.Reader, c.App.Writer)
				},
			},
			{
				Name:      "set-subdomain-limit",
				Usage:     "Change how many subdomains a hosted team can reserve",
				ArgsUsage: "<team> <number|default>",
				Action: func(c *cli.Context) error {
					if c.NArg() != 2 {
						return errors.New("usage: portrd set-subdomain-limit <team> <number|default>")
					}
					cfg := configpkg.Load("")
					database := db.New(&cfg.Database)
					database.Connect()
					return setSubdomainLimit(c.Context, database.Conn, c.Args().Get(0), c.Args().Get(1))
				},
			},
			{
				Name:      "send-test-email",
				Usage:     "Check the mail settings by sending an email",
				ArgsUsage: "<address>",
				Action: func(c *cli.Context) error {
					if c.NArg() != 1 {
						return errors.New("usage: portrd send-test-email <address>")
					}
					return sendTestEmail(c.Context, &configpkg.Load("").Admin, c.Args().First())
				},
			},
			{
				Name:  "migrate",
				Usage: "Run database migrations",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:     "dialect",
						Usage:    "Database dialect (postgres or sqlite)",
						Required: true,
					},
				},
				Action: func(c *cli.Context) error {
					return runMigrations(c.String("dialect"))
				},
			},
		},
	}
}

func main() {
	if err := newApp().Run(os.Args); err != nil {
		log.Fatal("Failed to run application", "error", err)
	}
}

func makeSuperuser(database *gorm.DB, email string) error {
	email = models.NormalizeEmail(email)
	result := database.Model(&models.User{}).Where("LOWER(email) = ?", email).Update("is_superuser", true)
	if result.Error != nil {
		return fmt.Errorf("failed to update the account: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("no account uses %s, sign up first", email)
	}
	log.Info("Account is now a superuser", "email", email)
	return nil
}

// findTeam finds a team by its slug, the name in its dashboard address.
func findTeam(ctx context.Context, database *gorm.DB, slug string) (*models.Team, error) {
	var team models.Team
	err := database.WithContext(ctx).Where("slug = ?", slug).First(&team).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("no team is called %s, use the name in its dashboard address", slug)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to find the team: %w", err)
	}
	return &team, nil
}

func setSubdomainLimit(ctx context.Context, database *gorm.DB, slug, value string) error {
	team, err := findTeam(ctx, database, slug)
	if err != nil {
		return err
	}
	var limit *int
	if value != "default" {
		number, err := strconv.Atoi(value)
		if err != nil || number < 0 {
			return fmt.Errorf("%s is not a number or \"default\"", value)
		}
		limit = &number
	}
	if err := database.WithContext(ctx).Model(team).Update("reserved_subdomain_limit", limit).Error; err != nil {
		return fmt.Errorf("failed to change the limit: %w", err)
	}
	log.Info("Changed how many subdomains the team can reserve", "team", team.Slug, "limit", value)
	return nil
}

func givePlan(ctx context.Context, database *gorm.DB, slug, plan, lastDay string) error {
	team, err := findTeam(ctx, database, slug)
	if err != nil {
		return err
	}
	if plan == "none" {
		plan = ""
	}
	var until *time.Time
	if lastDay != "" {
		day, err := time.Parse(time.DateOnly, lastDay)
		if err != nil {
			return fmt.Errorf("%s is not a date such as 2027-03-31", lastDay)
		}
		// The plan covers all of its last day.
		day = day.AddDate(0, 0, 1)
		until = &day
	}
	if err := services.GivePlan(ctx, database, team.ID, plan, until); err != nil {
		return fmt.Errorf("failed to change the plan: %w", err)
	}
	log.Info("Changed the plan given to the team", "team", team.Slug, "plan", plan, "last_day", lastDay)
	return nil
}

// checkPayments is for the server's monitoring, which sends the output to another
// company. It must not name a team, a payment or a subscription.
func checkPayments(ctx context.Context, database *gorm.DB, out io.Writer) error {
	missing, err := services.MissingPaymentMessages(ctx, database)
	if err != nil {
		return fmt.Errorf("failed to check payments: %w", err)
	}
	if missing > 0 {
		_, err = fmt.Fprintf(out, "%dx no message from Razorpay about a payment that was due\n", missing)
	}
	return err
}

// refund shows a payment and gives it back only after a typed yes, because a
// refund cannot be undone.
func refund(ctx context.Context, subscriptions *services.SubscriptionService, paymentID string, in io.Reader, out io.Writer) error {
	payment, err := subscriptions.Payment(ctx, paymentID)
	if errors.Is(err, services.ErrPaymentNotFound) {
		return fmt.Errorf("no payment has the id %s, copy it from Razorpay's dashboard", paymentID)
	}
	if err != nil {
		return fmt.Errorf("failed to find the payment: %w", err)
	}
	effect := "The team's plan does not change."
	if payment.EndsPlan {
		effect = "The plan that this payment pays for ends now."
	}
	fmt.Fprintf(out, "Team:    %s (%s)\nPayment: %s, %s plan, paid on %s\nAmount:  %.2f %s\n",
		payment.Team.Name, payment.Team.Slug, payment.RazorpayPaymentID, payment.Plan, payment.PaidAt.Format(time.DateOnly),
		float64(payment.Amount)/100, payment.Currency)
	if payment.RefundedAt != nil {
		fmt.Fprintf(out, "This payment was already refunded on %s.\n", payment.RefundedAt.Format(time.DateOnly))
		return nil
	}
	fmt.Fprintf(out, "%s A refund cannot be undone.\nType yes to refund: ", effect)
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("failed to read the answer: %w", err)
	}
	if strings.TrimSpace(answer) != "yes" {
		return errors.New("nothing was refunded")
	}
	if _, err := subscriptions.Refund(ctx, paymentID); err != nil {
		return fmt.Errorf("failed to refund, run the command again: %w", err)
	}
	log.Info("Refunded a payment", "payment", paymentID, "team", payment.Team.Slug)
	return nil
}

func sendTestEmail(ctx context.Context, cfg *configpkg.AdminConfig, address string) error {
	mailer := services.NewMailer(cfg)
	if mailer == nil {
		return errors.New("email is off, set PORTR_SMTP_HOST and PORTR_EMAIL_FROM")
	}
	if err := mailer.Send(ctx, address, "Portr test email", "Your Portr server can send email.\n"); err != nil {
		return fmt.Errorf("failed to send the email: %w", err)
	}
	log.Info("Email sent", "to", address)
	return nil
}

func runMigrations(dialect string) error {
	if dialect != "postgres" && dialect != "sqlite" {
		return fmt.Errorf("unsupported dialect: %s (supported: postgres, sqlite)", dialect)
	}

	cfg := configpkg.Load("")
	dbUrl := cfg.Database.Url
	driver := cfg.Database.Driver

	// Map driver to expected dialect and prepare connection
	switch driver {
	case "sqlite3", "sqlite":
		if dialect != "sqlite" {
			return fmt.Errorf("database driver is %s but dialect is %s", driver, dialect)
		}
		driver = "sqlite3"
		if strings.Contains(dbUrl, "://") {
			parts := strings.Split(dbUrl, "://")
			if len(parts) > 1 {
				dbUrl = parts[1]
			}
		}
	case "postgres", "postgresql":
		if dialect != "postgres" {
			return fmt.Errorf("database driver is %s but dialect is %s", driver, dialect)
		}
		driver = "postgres"
		// Add sslmode=disable if not specified
		if !strings.Contains(dbUrl, "sslmode=") {
			separator := "?"
			if strings.Contains(dbUrl, "?") {
				separator = "&"
			}
			dbUrl = dbUrl + separator + "sslmode=disable"
		}
	default:
		return fmt.Errorf("unsupported database driver: %s", driver)
	}

	db, err := sql.Open(driver, dbUrl)
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}
	defer db.Close()

	// Test connection
	if err := db.Ping(); err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}

	// Set goose dialect
	goose.SetDialect(driver)

	// Set migration directory based on dialect
	migrationDir := fmt.Sprintf("migrations/%s", dialect)

	// Changes developed side by side can merge in any order, so a migration may
	// be older than the newest one already applied.
	if err := goose.Up(db, migrationDir, goose.WithAllowMissing()); err != nil {
		return fmt.Errorf("failed to run migrations: %w", err)
	}

	log.Info("Migrations completed successfully")
	return nil
}

// runAutoMigrations runs migrations if AutoMigrate is enabled in config
func runAutoMigrations(cfg *configpkg.Config) error {
	if !cfg.Database.AutoMigrate {
		return nil
	}

	log.Info("Running auto-migrations...")

	// Map database driver to dialect
	var dialect string
	switch cfg.Database.Driver {
	case "sqlite3", "sqlite":
		dialect = "sqlite"
	case "postgres", "postgresql":
		dialect = "postgres"
	default:
		return fmt.Errorf("unsupported database driver for auto-migration: %s", cfg.Database.Driver)
	}

	return runMigrations(dialect)
}

type tunnelTransportProcess interface {
	access.Tunnels
	Start()
	Shutdown(context.Context) error
	cron.Reconciler
}

func configureTunnelTransport(cfg *configpkg.Config, svc *service.Service, proxyServer *proxy.Proxy, counter *usage.Counter) tunnelTransportProcess {
	if cfg.Transport == configpkg.TransportWebSocket {
		manager := wstunnel.New(cfg, svc)
		manager.Usage = counter
		proxyServer.SetTunnelBackend(manager)
		return manager
	}
	return sshd.New(&cfg.Ssh, proxyServer, svc)
}

func startTunnel(configFilePath string) {
	config := configpkg.Load(configFilePath)

	// Run auto-migrations if enabled
	if err := runAutoMigrations(config); err != nil {
		log.Fatal("Failed to run auto-migrations", "error", err)
	}

	_db := db.New(&config.Database)
	_db.Connect()

	service := service.New(_db)
	service.Hosted = config.Admin.Hosted
	reconcileTunnelConnections(service)

	proxyServer := proxy.New(config)
	gate := visitors.New(_db.Conn, config)
	service.Visitors, proxyServer.Visitors = gate, gate
	domains := loadCustomDomains(_db.Conn)
	proxyServer.Domains = domains
	counter := usage.NewCounter(_db.Conn, config.Admin.Hosted)
	transportProcess := configureTunnelTransport(config, service, proxyServer, counter)
	go transportProcess.Start()
	cron := cron.New(service, transportProcess)

	go proxyServer.Start()
	go cron.Start()

	accessCtx, stopAccessChecks := context.WithCancel(context.Background())
	defer stopAccessChecks()
	go access.Watch(accessCtx, transportProcess, service, access.CheckInterval)
	go gate.Watch(accessCtx, transportProcess, access.CheckInterval)
	go domains.Watch(accessCtx, access.CheckInterval)
	go counter.Run(accessCtx)

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGINT, syscall.SIGTERM)

	<-done

	log.Info("Shutting down tunnel server...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	proxyServer.Shutdown(shutdownCtx)
	if err := transportProcess.Shutdown(shutdownCtx); err != nil {
		log.Error("Failed to stop tunnel transport", "error", err)
	}
	counter.Save(shutdownCtx)
	cron.Shutdown()
}

func startAdmin() error {
	// Load configuration
	fullConfig := configpkg.Load("")
	cfg := &fullConfig.Admin
	cfg.Version = version

	// Run auto-migrations if enabled
	if err := runAutoMigrations(fullConfig); err != nil {
		return fmt.Errorf("failed to run auto-migrations: %w", err)
	}

	_db := db.New(&fullConfig.Database)
	_db.Connect()

	adminServer := admin.NewServer(cfg, _db.Conn)

	// Handle shutdown
	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		if err := adminServer.Start(); err != nil {
			log.Fatal("Failed to start admin server", "error", err)
		}
	}()

	<-done

	log.Info("Shutting down admin server...")
	return adminServer.Shutdown()
}

func startAll(configFilePath string) error {
	// Load configurations
	tunnelConfig := configpkg.Load(configFilePath)
	adminCfg := &tunnelConfig.Admin
	adminCfg.Version = version

	// Run auto-migrations if enabled
	if err := runAutoMigrations(tunnelConfig); err != nil {
		return fmt.Errorf("failed to run auto-migrations: %w", err)
	}

	_db := db.New(&tunnelConfig.Database)
	_db.Connect()

	service := service.New(_db)
	service.Hosted = tunnelConfig.Admin.Hosted
	reconcileTunnelConnections(service)
	proxyServer := proxy.New(tunnelConfig)
	gate := visitors.New(_db.Conn, tunnelConfig)
	service.Visitors, proxyServer.Visitors = gate, gate
	domains := loadCustomDomains(_db.Conn)
	proxyServer.Domains = domains
	counter := usage.NewCounter(_db.Conn, tunnelConfig.Admin.Hosted)
	transportProcess := configureTunnelTransport(tunnelConfig, service, proxyServer, counter)
	cronJob := cron.New(service, transportProcess)
	adminServer := admin.NewServer(adminCfg, _db.Conn)

	// Use WaitGroup to track all servers
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(context.Background())

	// Start tunnel components
	wg.Add(2)
	go func() {
		defer wg.Done()
		proxyServer.Start()
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		transportProcess.Start()
	}()
	go access.Watch(ctx, transportProcess, service, access.CheckInterval)
	go gate.Watch(ctx, transportProcess, access.CheckInterval)
	go domains.Watch(ctx, access.CheckInterval)
	go counter.Run(ctx)

	go func() {
		defer wg.Done()
		cronJob.Start()
	}()

	// Start admin server
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := adminServer.Start(); err != nil {
			log.Error("Admin server error", "error", err)
			cancel()
		}
	}()

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGINT, syscall.SIGTERM)

	select {
	case <-done:
		log.Info("Received shutdown signal")
	case <-ctx.Done():
		log.Info("Context cancelled due to error")
	}

	// Shutdown all services
	log.Info("Shutting down all services...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer shutdownCancel()

	var shutdownErr error

	// Shutdown admin server
	if err := adminServer.Shutdown(); err != nil {
		log.Error("Error shutting down admin server", "error", err)
		shutdownErr = err
	}

	// Shutdown tunnel components
	proxyServer.Shutdown(shutdownCtx)
	if err := transportProcess.Shutdown(shutdownCtx); err != nil {
		log.Error("Error shutting down tunnel transport", "error", err)
		shutdownErr = err
	}
	counter.Save(shutdownCtx)
	cronJob.Shutdown()

	// Wait for all goroutines to finish
	cancel()
	wg.Wait()

	if shutdownErr != nil {
		return fmt.Errorf("shutdown completed with errors: %w", shutdownErr)
	}

	log.Info("All services shut down successfully")
	return nil
}

// loadCustomDomains reads the addresses before the proxy answers visitors.
func loadCustomDomains(database *gorm.DB) *customdomains.Table {
	domains := customdomains.New(database)
	if err := domains.Load(context.Background()); err != nil {
		log.Error("Failed to load custom domains, trying again soon", "error", err)
	}
	return domains
}

func reconcileTunnelConnections(tunnelService *service.Service) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := tunnelService.CloseAllActiveConnections(ctx); err != nil {
		log.Fatal("Failed to reconcile stale tunnel connections", "error", err)
	}
}
