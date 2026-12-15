package sql

import (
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
	if cfg == nil {
		return nil, ErrMissingConfig
	}

	dsn, err := cfg.postgresDSN()
	if err != nil {
		return nil, err
	}

	dialector := postgres.New(postgres.Config{
		DSN:                  dsn,
		PreferSimpleProtocol: true,
	})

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

func (c *Client) Rollback() error {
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

	return goose.Run("down", db, migrationDir)
}

func CreateMigration(name string) error {
	migrationDir, err := filepath.Abs(migrationDirectory)
	if err != nil {
		return err
	}

	return goose.Run("create", nil, migrationDir, name, "sql")
}

func (c *Client) Close() error {
	sqlDB, err := c.DB.DB()
	if err != nil {
		return err
	}

	return sqlDB.Close()
}

// newGormLogger is GORM's default logger with bound parameters left out of
// slow-query and error lines: they carry share ciphertext, encryption parts
// and API keys.
func newGormLogger(w io.Writer) gormlogger.Interface {
	return gormlogger.New(log.New(w, "\r\n", log.LstdFlags), gormlogger.Config{
		SlowThreshold:        200 * time.Millisecond,
		LogLevel:             gormlogger.Warn,
		ParameterizedQueries: true,
		Colorful:             true,
	})
}
