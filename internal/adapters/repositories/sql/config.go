package sql

import (
	"cmp"
	"errors"
	"net/url"
	"strconv"
	"time"

	env "github.com/caarlos0/env/v10"
)

type Config struct {
	Host   string `env:"DB_HOST" envDefault:"localhost"`
	Port   int    `env:"DB_PORT" envDefault:"5432"`
	User   string `env:"DB_USER" envDefault:"postgres"`
	Pass   string `env:"DB_PASS" envDefault:"password"`
	DBName string `env:"DB_NAME" envDefault:"shield"`

	// SSLMode controls the libpq sslmode parameter.
	// Valid values: disable, allow, prefer, require, verify-ca, verify-full.
	SSLMode string `env:"DB_SSL_MODE" envDefault:"disable"`

	SSLRootCert string `env:"DB_SSL_ROOT_CERT"` // Path to server-ca.pem
	SSLCert     string `env:"DB_SSL_CERT"`      // Path to client-cert.pem
	SSLKey      string `env:"DB_SSL_KEY"`       // Path to client-key.pem

	TimeZone string `env:"DB_TIMEZONE" envDefault:"UTC"`

	// Connection pool tuning. A zero MaxOpenConns means unlimited (the
	// database/sql default), which lets a burst of concurrent queries exhaust
	// Postgres. ConnMaxLifetime/ConnMaxIdleTime ensure connections are recycled
	// rather than lingering forever.
	MaxOpenConns    int           `env:"DB_MAX_OPEN_CONNS" envDefault:"20"`
	MaxIdleConns    int           `env:"DB_MAX_IDLE_CONNS" envDefault:"20"`
	ConnMaxLifetime time.Duration `env:"DB_CONN_MAX_LIFETIME" envDefault:"30m"`
	ConnMaxIdleTime time.Duration `env:"DB_CONN_MAX_IDLE_TIME" envDefault:"5m"`
}

const migrationDirectory = "internal/adapters/repositories/sql/migrations"

func GetConfigFromEnv() (*Config, error) {
	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) postgresDSN() (string, error) {
	if c.Host == "" || c.DBName == "" {
		return "", errors.New("invalid postgres config: host and dbname are required")
	}
	q := url.Values{"sslmode": {cmp.Or(c.SSLMode, "disable")}}
	for name, value := range map[string]string{
		"TimeZone":    c.TimeZone,
		"sslrootcert": c.SSLRootCert,
		"sslcert":     c.SSLCert,
		"sslkey":      c.SSLKey,
	} {
		if value != "" {
			q.Set(name, value)
		}
	}
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(c.User, c.Pass),
		Host:     c.Host + ":" + strconv.Itoa(c.Port),
		Path:     "/" + c.DBName,
		RawQuery: q.Encode(),
	}
	return u.String(), nil
}
