package config

import (
	"fmt"

	"github.com/joho/godotenv"
	"github.com/kelseyhightower/envconfig"
	"github.com/sirupsen/logrus"
)

// Config holds runtime configuration loaded from the environment.
type Config struct {
	AppEnv   string `envconfig:"APP_ENV" default:"local"`
	Port     string `envconfig:"PORT" default:"8080"`
	LogLevel string `envconfig:"LOG_LEVEL" default:"debug"`

	// Set DATABASE_URL to override, or configure the DB_* pieces below.
	DatabaseURL string `envconfig:"DATABASE_URL"`
	DBHost      string `envconfig:"DB_HOST" default:"localhost"`
	DBPort      string `envconfig:"DB_PORT" default:"5432"`
	DBUser      string `envconfig:"DB_USER" default:"app"`
	DBPassword  string `envconfig:"DB_PASSWORD" default:"app"`
	DBName      string `envconfig:"DB_NAME" default:"app"`
	DBSSLMode   string `envconfig:"DB_SSLMODE" default:"disable"`
}

// DatabaseDSN returns DATABASE_URL when set, otherwise a DSN assembled from the
// individual DB_* variables so each piece can be configured separately.
func (c Config) DatabaseDSN() string {
	if c.DatabaseURL != "" {
		return c.DatabaseURL
	}
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s", c.DBUser, c.DBPassword, c.DBHost, c.DBPort, c.DBName, c.DBSSLMode)
}

// Load reads configuration from a local .env file (when present) and the
// environment, then configures logging.
func Load() Config {
	// Best-effort: load .env for local development. Real environment variables
	// always take precedence and a missing file is not an error.
	_ = godotenv.Load()
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		logrus.Fatalf("load config: %v", err)
	}
	if level, err := logrus.ParseLevel(cfg.LogLevel); err == nil {
		logrus.SetLevel(level)
	}
	return cfg
}
