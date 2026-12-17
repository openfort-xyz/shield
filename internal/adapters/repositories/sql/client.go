package sql

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/pressly/goose"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type Client struct {
	*gorm.DB
}

func New(cfg *Config) (*Client, error) {
	dsn, err := cfg.postgresDSN()
	if err != nil {
		return nil, err
	}

	// The simple protocol sends times with their zone, which the session
	// (TimeZone in the DSN) converts for TIMESTAMP columns. pgx's extended
	// protocol stores the local wall clock instead, and its cached statements
	// need a session-keeping proxy and survive no SELECT * across a migration.
	dialector := postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true})

	// Standalone writes are single statements; multi-statement writes use
	// explicit transactions, so GORM's implicit BEGIN/COMMIT only adds round trips.
	db, err := gorm.Open(dialector, &gorm.Config{Logger: newGormLogger(os.Stdout), SkipDefaultTransaction: true})
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	sqlDB.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)

	return &Client{db}, nil
}

// Migrate applies the pending migrations.
func (c *Client) Migrate() error {
	migrationDir, err := filepath.Abs(migrationDirectory)
	if err != nil {
		return err
	}
	if err := goose.SetDialect(c.Name()); err != nil {
		return err
	}
	db, err := c.DB.DB()
	if err != nil {
		return err
	}
	return goose.Run("up", db, migrationDir)
}

func CreateMigration(name string) error {
	migrationDir, err := filepath.Abs(migrationDirectory)
	if err != nil {
		return err
	}
	return goose.Run("create", nil, migrationDir, name, "sql")
}

// Ping reports whether the database answers.
func (c *Client) Ping(ctx context.Context) error {
	db, err := c.DB.DB()
	if err != nil {
		return err
	}
	return db.PingContext(ctx)
}

func (c *Client) Close() error {
	db, err := c.DB.DB()
	if err != nil {
		return err
	}
	return db.Close()
}

// OrNotFound returns err, or notFound in place of GORM's missing-record error.
func OrNotFound(err, notFound error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return notFound
	}
	return err
}

// newGormLogger is GORM's default logger with bound parameters left out of
// slow-query and error lines: they carry share ciphertext, encryption parts
// and API keys. A missing record is an answer, not an error.
func newGormLogger(w io.Writer) gormlogger.Interface {
	return gormlogger.New(log.New(w, "\r\n", log.LstdFlags), gormlogger.Config{
		SlowThreshold:             200 * time.Millisecond,
		LogLevel:                  gormlogger.Warn,
		ParameterizedQueries:      true,
		IgnoreRecordNotFoundError: true,
	})
}
