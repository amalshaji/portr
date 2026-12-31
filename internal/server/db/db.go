package db

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/config"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	_ "github.com/mattn/go-sqlite3"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// postgresStatementTimeout ends any query that runs, or waits for a lock, for
// too long. Without it, a few stuck queries could hold every pooled connection
// and leave all other callers waiting forever.
const postgresStatementTimeout = 10 * time.Second

type Db struct {
	Conn   *gorm.DB
	config *config.DatabaseConfig
}

func New(config *config.DatabaseConfig) *Db {
	return &Db{
		config: config,
	}
}

func openPostgres(url string, maxConnections int) (*sql.DB, error) {
	config, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, err
	}

	// Set the timeout after connecting instead of as a startup parameter, which
	// poolers such as PgBouncer reject.
	conn := stdlib.OpenDB(*config, stdlib.OptionAfterConnect(func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, fmt.Sprintf("SET statement_timeout = %d", postgresStatementTimeout.Milliseconds()))
		return err
	}))
	// Bursts wait for a free connection instead of failing.
	conn.SetMaxOpenConns(maxConnections)
	return conn, nil
}

func (d *Db) Connect() {
	var err error

	switch d.config.Driver {
	case "sqlite3", "sqlite":
		// Extract the path from the URL for SQLite
		dbPath := d.config.Url
		if strings.Contains(dbPath, "://") {
			parts := strings.Split(dbPath, "://")
			if len(parts) > 1 {
				dbPath = parts[1]
			}
		}

		// Ensure the directory exists for SQLite database
		dbDir := filepath.Dir(dbPath)
		if err := os.MkdirAll(dbDir, 0755); err != nil {
			log.Fatalf("failed to create database directory: %v", err)
		}

		// SQLite refuses a transaction at once if it has read something and
		// another connection writes before it does. Taking the write lock at the
		// start makes it wait for its turn instead.
		separator := "?"
		if strings.Contains(dbPath, "?") {
			separator = "&"
		}
		d.Conn, err = gorm.Open(sqlite.Open(dbPath+separator+"_txlock=immediate"), &gorm.Config{})

		// Enable SQLite pragmas for better performance and concurrency
		if err == nil {
			err = d.Conn.Exec("PRAGMA journal_mode=WAL").Error
			if err != nil {
				log.Fatalf("failed to set journal_mode: %v", err)
			}

			err = d.Conn.Exec("PRAGMA busy_timeout=5000").Error
			if err != nil {
				log.Fatalf("failed to set busy_timeout: %v", err)
			}

			err = d.Conn.Exec("PRAGMA cache_size=10000").Error
			if err != nil {
				log.Fatalf("failed to set cache_size: %v", err)
			}
		}
	case "postgres", "postgresql":
		var conn *sql.DB
		conn, err = openPostgres(d.config.Url, d.config.MaxConnections)
		if err == nil {
			d.Conn, err = gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
		}
	default:
		log.Fatalf("unsupported database driver: %s", d.config.Driver)
	}

	if err != nil {
		log.Fatal(err)
	}
	if err := prepareModels(d.Conn); err != nil {
		log.Fatal(err)
	}
}

// prepareModels makes gorm learn every table before anything else uses it. It
// does that on first use otherwise, which can crash the server when background
// jobs and requests start at the same moment.
func prepareModels(conn *gorm.DB) error {
	for _, model := range append(models.All(), &Connection{}, &TeamUser{}) {
		statement := &gorm.Statement{DB: conn}
		if err := statement.Parse(model); err != nil {
			return fmt.Errorf("failed to prepare %T: %w", model, err)
		}
	}
	return nil
}
