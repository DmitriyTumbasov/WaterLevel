package config

import (
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	t.Setenv("SOURCE_URL", "https://example.invalid/water")
	t.Setenv("COLLECT_INTERVAL_MINUTES", "15")
	t.Setenv("REQUEST_TIMEOUT_SECONDS", "5")
	t.Setenv("DATABASE_PATH", "test.db")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.StationID != "76556" || cfg.CollectInterval != 15*time.Minute || cfg.RequestTimeout != 5*time.Second {
		t.Fatalf("unexpected config: %#v", cfg)
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	t.Setenv("SOURCE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected missing SOURCE_URL to fail")
	}

	t.Setenv("SOURCE_URL", "https://example.invalid/water")
	t.Setenv("COLLECT_INTERVAL_MINUTES", "0")
	if _, err := Load(); err == nil {
		t.Fatal("expected zero interval to fail")
	}
}
