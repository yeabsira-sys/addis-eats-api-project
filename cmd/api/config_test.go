package main

import (
	"strings"
	"testing"
)

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"PORT", "ENV", "JWT_SECRET", "ALLOWED_ORIGINS", "UPLOAD_DIR", "MAX_UPLOAD_BYTES",
		"SMTP_HOST", "SMTP_PORT", "SMTP_USER", "SMTP_PASS", "SMTP_SENDER",
		"AI_ENABLED", "AI_API_KEY", "AI_MODEL", "AI_DAILY_CAP_USD", "WORKERS", "QUEUE_SIZE",
	} {
		t.Setenv(k, "")
	}
}

func TestLoadConfigRequiresJWTSecret(t *testing.T) {
	clearConfigEnv(t)
	_, err := loadConfig()
	if err == nil || !strings.Contains(err.Error(), "JWT_SECRET") {
		t.Fatalf("got err %v, want one naming JWT_SECRET", err)
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("JWT_SECRET", "0123456789abcdef")
	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.addr != ":8080" || cfg.env != "development" || cfg.uploadDir != "./uploads" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.maxUploadBytes != 5_242_880 || cfg.workers != 8 || cfg.queueSize != 100 {
		t.Fatalf("unexpected numeric defaults: %+v", cfg)
	}
	if cfg.ai.enabled {
		t.Fatal("AI_ENABLED should default to false")
	}
}

func TestLoadConfigAIEnabledRequiresKey(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("JWT_SECRET", "0123456789abcdef")
	t.Setenv("AI_ENABLED", "true")
	_, err := loadConfig()
	if err == nil || !strings.Contains(err.Error(), "AI_API_KEY") {
		t.Fatalf("got err %v, want one naming AI_API_KEY", err)
	}
}
