package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func mapLookup(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := LoadFromLookup(mapLookup(map[string]string{}))
	if err != nil {
		t.Fatalf("expected defaults to validate, got error: %v", err)
	}
	if cfg.AppEnv != "development" {
		t.Fatalf("expected AppEnv development, got %q", cfg.AppEnv)
	}
	if cfg.WebPort != 3000 || cfg.APIPort != 8080 || cfg.APIAddr != ":8080" {
		t.Fatalf("unexpected ports/addr: %+v", cfg)
	}
	if cfg.DatasetMode != "sample" {
		t.Fatalf("expected DatasetMode sample, got %q", cfg.DatasetMode)
	}
	if cfg.IngestionWorkers < 1 || cfg.DuckDBThreads < 1 {
		t.Fatalf("expected positive resource defaults, got workers=%d threads=%d", cfg.IngestionWorkers, cfg.DuckDBThreads)
	}
	if cfg.DuckDBMemoryLimit != "1GB" || cfg.QueryTimeout != 8*time.Second {
		t.Fatalf("unexpected duckdb defaults: %+v", cfg)
	}
	if cfg.OpenLibraryDumpsURL != "https://openlibrary.org/developers/dumps" {
		t.Fatalf("unexpected dumps URL: %q", cfg.OpenLibraryDumpsURL)
	}
	if cfg.NextPublicAPIURL != "http://localhost:8080" {
		t.Fatalf("unexpected NEXT_PUBLIC_API_URL: %q", cfg.NextPublicAPIURL)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Fatalf("expected info log level, got %v", cfg.LogLevel)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := LoadFromLookup(mapLookup(map[string]string{
		"APP_ENV":                "production",
		"WEB_PORT":               "4000",
		"API_PORT":               "9090",
		"DATA_DIR":               "/var/lib/bookpulse",
		"DATASET_MODE":           "full",
		"INGESTION_WORKERS":      "6",
		"DUCKDB_MEMORY_LIMIT":    "4GB",
		"DUCKDB_MAX_CONNECTIONS": "8",
		"DUCKDB_THREADS":         "12",
		"QUERY_TIMEOUT":          "15s",
		"OPEN_LIBRARY_DUMPS_URL": "https://openlibrary.org/developers/dumps",
		"NEXT_PUBLIC_API_URL":    "https://api.example.org",
		"CORS_ORIGINS":           "https://app.example.org, http://localhost:4000",
		"LOG_LEVEL":              "debug",
	}))
	if err != nil {
		t.Fatalf("expected overrides to validate, got error: %v", err)
	}
	if cfg.APIAddr != ":9090" {
		t.Fatalf("expected APIAddr :9090 derived from API_PORT, got %q", cfg.APIAddr)
	}
	if cfg.DuckDBPath != "/var/lib/bookpulse/warehouse/bookpulse.duckdb" {
		t.Fatalf("unexpected DuckDBPath: %q", cfg.DuckDBPath)
	}
	if cfg.DatasetMode != "full" || cfg.IngestionWorkers != 6 || cfg.DuckDBMemoryLimit != "4GB" {
		t.Fatalf("unexpected overrides: %+v", cfg)
	}
	if cfg.LogLevel != slog.LevelDebug || len(cfg.CORSOrigins) != 2 {
		t.Fatalf("unexpected log/cors overrides: %+v", cfg)
	}
}

func TestLoadValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"invalid app env", map[string]string{"APP_ENV": "local"}, "APP_ENV"},
		{"invalid web port", map[string]string{"WEB_PORT": "70000"}, "WEB_PORT"},
		{"invalid api port", map[string]string{"API_PORT": "0"}, "API_PORT"},
		{"invalid dataset mode", map[string]string{"DATASET_MODE": "partial"}, "DATASET_MODE"},
		{"invalid workers", map[string]string{"INGESTION_WORKERS": "999"}, "INGESTION_WORKERS"},
		{"invalid memory limit", map[string]string{"DUCKDB_MEMORY_LIMIT": "2G"}, "DUCKDB_MEMORY_LIMIT"},
		{"invalid query timeout", map[string]string{"QUERY_TIMEOUT": "-1s"}, "QUERY_TIMEOUT"},
		{"untrusted dumps url", map[string]string{"OPEN_LIBRARY_DUMPS_URL": "https://evil.example.com/dumps"}, "OPEN_LIBRARY_DUMPS_URL"},
		{"invalid next public url", map[string]string{"NEXT_PUBLIC_API_URL": "not-a-url"}, "NEXT_PUBLIC_API_URL"},
		{"invalid log level", map[string]string{"LOG_LEVEL": "verbose"}, "LOG_LEVEL"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadFromLookup(mapLookup(tc.env))
			if err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error mentioning %s, got %v", tc.want, err)
			}
		})
	}
}
