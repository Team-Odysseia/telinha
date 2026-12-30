package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != 8080 {
		t.Errorf("Port = %d, want 8080", cfg.Port)
	}
	if cfg.DefaultMaxMembers != 15 {
		t.Errorf("DefaultMaxMembers = %d, want 15", cfg.DefaultMaxMembers)
	}
	if cfg.LobbyCreateLimit != 5 {
		t.Errorf("LobbyCreateLimit = %d, want 5", cfg.LobbyCreateLimit)
	}
	if cfg.DevBrowserPublish {
		t.Error("DevBrowserPublish deveria ser false por padrão")
	}
	if cfg.CloudflareAppID != "" || cfg.CloudflareAppToken != "" || cfg.CloudflareTurnKeyID != "" || cfg.CloudflareTurnKeyToken != "" {
		t.Error("campos da Cloudflare deveriam ser vazios por padrão")
	}
	if cfg.LobbyEmptyGrace != 60*time.Second {
		t.Errorf("LobbyEmptyGrace = %v, want 60s", cfg.LobbyEmptyGrace)
	}
	if cfg.MemberGrace != 15*time.Second {
		t.Errorf("MemberGrace = %v, want 15s", cfg.MemberGrace)
	}
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("Load sem DATABASE_URL deveria falhar")
	}
}

func TestLoadAllowedOrigins(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("ALLOWED_ORIGINS", "http://a.com,tauri://localhost")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.AllowedOrigins) != 2 || cfg.AllowedOrigins[1] != "tauri://localhost" {
		t.Errorf("AllowedOrigins = %v", cfg.AllowedOrigins)
	}
}

func TestLoadRejectsBudgetLockAboveFreeTier(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("BUDGET_FREE_GB", "1000")
	t.Setenv("BUDGET_LOCK_GB", "1200")
	if _, err := Load(); err == nil {
		t.Fatal("trava acima da cota grátis deveria falhar")
	}
	t.Setenv("BUDGET_LOCK_GB", "0")
	if _, err := Load(); err == nil {
		t.Fatal("trava zero deveria falhar")
	}
	t.Setenv("BUDGET_LOCK_GB", "900")
	t.Setenv("BUDGET_WARN_PERCENT", "120")
	if _, err := Load(); err == nil {
		t.Fatal("aviso acima de 100% deveria falhar")
	}
}
