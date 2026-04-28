package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	ServerPort  string
	AdminPort   string
	AdminToken  string
	DatabaseURL string
	DBSchema    string

	AnthropicAPIKey  string
	AnthropicBaseURL string
}

func Load() (*Config, error) {
	cfg := &Config{
		ServerPort:       getEnv("SERVER_PORT", "8080"),
		AdminPort:        getEnv("ADMIN_PORT", "8081"),
		AdminToken:       os.Getenv("ADMIN_TOKEN"),
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		DBSchema:         getEnv("DB_SCHEMA", "public"),
		AnthropicAPIKey:  os.Getenv("ANTHROPIC_API_KEY"),
		AnthropicBaseURL: getEnv("ANTHROPIC_BASE_URL", "https://api.anthropic.com"),
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

func (c *Config) validate() error {
	if c.AdminToken == "" {
		return fmt.Errorf("ADMIN_TOKEN is required")
	}
	if c.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	if c.AnthropicAPIKey == "" {
		return fmt.Errorf("ANTHROPIC_API_KEY is required")
	}
	return nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}
