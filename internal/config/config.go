package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"
)

const defaultDatabasePath = "data/waterlevel.db"

type Config struct {
	ListenAddress   string
	DatabasePath    string
	SourceURL       string
	StationID       string
	CollectInterval time.Duration
	RequestTimeout  time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		ListenAddress:   envOrDefault("LISTEN_ADDR", ":8080"),
		DatabasePath:    DatabasePath(),
		SourceURL:       os.Getenv("SOURCE_URL"),
		StationID:       envOrDefault("STATION_ID", "76556"),
		CollectInterval: 60 * time.Minute,
		RequestTimeout:  20 * time.Second,
	}

	parsedURL, err := url.ParseRequestURI(cfg.SourceURL)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
		return Config{}, fmt.Errorf("SOURCE_URL must be an absolute HTTP(S) URL")
	}

	intervalMinutes, err := positiveIntEnv("COLLECT_INTERVAL_MINUTES", 60)
	if err != nil {
		return Config{}, err
	}
	cfg.CollectInterval = time.Duration(intervalMinutes) * time.Minute

	timeoutSeconds, err := positiveIntEnv("REQUEST_TIMEOUT_SECONDS", 20)
	if err != nil {
		return Config{}, err
	}
	cfg.RequestTimeout = time.Duration(timeoutSeconds) * time.Second

	return cfg, nil
}

func DatabasePath() string {
	return envOrDefault("DATABASE_PATH", defaultDatabasePath)
}

func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func positiveIntEnv(name string, fallback int) (int, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer", name)
	}
	return parsed, nil
}
