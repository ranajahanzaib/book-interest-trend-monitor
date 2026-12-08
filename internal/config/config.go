package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var (
	memoryLimitPattern = regexp.MustCompile(`^[1-9][0-9]*(KB|MB|GB|TB)$`)
	portMin            = 1
	portMax            = 65535
)

// Config holds validated runtime configuration for the API, importer, and warehouse builder.
type Config struct {
	AppEnv               string
	WebPort              int
	APIPort              int
	APIAddr              string
	DataDir              string
	DuckDBPath           string
	DuckDBTempDirectory  string
	DatasetMode          string
	IngestionWorkers     int
	DuckDBMemoryLimit    string
	DuckDBMaxConnections int
	DuckDBThreads        int
	QueryTimeout         time.Duration
	OpenLibraryDumpsURL  string
	NextPublicAPIURL     string
	CORSOrigins          []string
	LogLevel             slog.Level
}

// Load reads environment variables, applies resource-aware defaults, and validates every setting.
func Load() (Config, error) {
	return LoadFromLookup(os.LookupEnv)
}

// LoadFromLookup loads and validates configuration using the provided environment lookup function.
func LoadFromLookup(lookup func(string) (string, bool)) (Config, error) {
	get := func(key, fallback string) string {
		if v, ok := lookup(key); ok {
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				return trimmed
			}
		}
		return fallback
	}

	appEnv := strings.ToLower(get("APP_ENV", "development"))
	switch appEnv {
	case "development", "test", "staging", "production":
	default:
		return Config{}, fmt.Errorf("invalid APP_ENV %q: must be development, test, staging, or production", appEnv)
	}

	webPort, err := parseBoundedInt(get("WEB_PORT", "3000"), "WEB_PORT", portMin, portMax)
	if err != nil {
		return Config{}, err
	}

	apiPort, err := parseBoundedInt(get("API_PORT", "8080"), "API_PORT", portMin, portMax)
	if err != nil {
		return Config{}, err
	}

	apiAddr := get("API_ADDR", fmt.Sprintf(":%d", apiPort))
	if apiAddr == "" {
		return Config{}, fmt.Errorf("API_ADDR must not be empty")
	}

	dataDir := get("DATA_DIR", "./data")
	if dataDir == "" {
		return Config{}, fmt.Errorf("DATA_DIR must not be empty")
	}

	defaultDBPath := filepath.Join(dataDir, "warehouse", "bookpulse.duckdb")
	duckDBPath := get("DUCKDB_PATH", defaultDBPath)
	if duckDBPath == "" {
		return Config{}, fmt.Errorf("DUCKDB_PATH must not be empty")
	}

	duckDBTempDir := get("DUCKDB_TEMP_DIRECTORY", "")

	datasetMode := strings.ToLower(get("DATASET_MODE", "sample"))
	switch datasetMode {
	case "sample", "full":
	default:
		return Config{}, fmt.Errorf("invalid DATASET_MODE %q: must be sample or full", datasetMode)
	}

	defaultWorkers := clamp(runtime.NumCPU(), 1, 8)
	ingestionWorkers, err := parseBoundedInt(get("INGESTION_WORKERS", strconv.Itoa(defaultWorkers)), "INGESTION_WORKERS", 1, 64)
	if err != nil {
		return Config{}, err
	}

	defaultThreads := clamp(runtime.NumCPU(), 1, 16)
	duckDBThreads, err := parseBoundedInt(get("DUCKDB_THREADS", strconv.Itoa(defaultThreads)), "DUCKDB_THREADS", 1, 64)
	if err != nil {
		return Config{}, err
	}

	duckDBMaxConns, err := parseBoundedInt(get("DUCKDB_MAX_CONNECTIONS", "4"), "DUCKDB_MAX_CONNECTIONS", 1, 64)
	if err != nil {
		return Config{}, err
	}

	memoryLimit := strings.ToUpper(get("DUCKDB_MEMORY_LIMIT", "1GB"))
	if !memoryLimitPattern.MatchString(memoryLimit) {
		return Config{}, fmt.Errorf("invalid DUCKDB_MEMORY_LIMIT %q: must match ^[1-9][0-9]*(KB|MB|GB|TB)$", memoryLimit)
	}

	queryTimeoutRaw := get("QUERY_TIMEOUT", "8s")
	queryTimeout, err := time.ParseDuration(queryTimeoutRaw)
	if err != nil || queryTimeout <= 0 || queryTimeout > 5*time.Minute {
		return Config{}, fmt.Errorf("invalid QUERY_TIMEOUT %q: must be a positive duration up to 5m", queryTimeoutRaw)
	}

	dumpsURL := get("OPEN_LIBRARY_DUMPS_URL", "https://openlibrary.org/developers/dumps")
	if err := validateHTTPSURL("OPEN_LIBRARY_DUMPS_URL", dumpsURL, true); err != nil {
		return Config{}, err
	}

	nextPublicAPIURL := get("NEXT_PUBLIC_API_URL", fmt.Sprintf("http://localhost:%d", apiPort))
	if err := validateHTTPURL("NEXT_PUBLIC_API_URL", nextPublicAPIURL); err != nil {
		return Config{}, err
	}

	rawOrigins := get("CORS_ORIGINS", fmt.Sprintf("http://localhost:%d", webPort))
	var corsOrigins []string
	for _, origin := range strings.Split(rawOrigins, ",") {
		trimmed := strings.TrimSpace(origin)
		if trimmed == "" {
			continue
		}
		if err := validateHTTPURL("CORS_ORIGINS", trimmed); err != nil {
			return Config{}, err
		}
		corsOrigins = append(corsOrigins, trimmed)
	}

	logLevelStr := strings.ToLower(get("LOG_LEVEL", "info"))
	var logLevel slog.Level
	switch logLevelStr {
	case "debug":
		logLevel = slog.LevelDebug
	case "info":
		logLevel = slog.LevelInfo
	case "warn", "warning":
		logLevel = slog.LevelWarn
	case "error":
		logLevel = slog.LevelError
	default:
		return Config{}, fmt.Errorf("invalid LOG_LEVEL %q: must be debug, info, warn, or error", logLevelStr)
	}

	return Config{
		AppEnv:               appEnv,
		WebPort:              webPort,
		APIPort:              apiPort,
		APIAddr:              apiAddr,
		DataDir:              dataDir,
		DuckDBPath:           duckDBPath,
		DuckDBTempDirectory:  duckDBTempDir,
		DatasetMode:          datasetMode,
		IngestionWorkers:     ingestionWorkers,
		DuckDBMemoryLimit:    memoryLimit,
		DuckDBMaxConnections: duckDBMaxConns,
		DuckDBThreads:        duckDBThreads,
		QueryTimeout:         queryTimeout,
		OpenLibraryDumpsURL:  dumpsURL,
		NextPublicAPIURL:     nextPublicAPIURL,
		CORSOrigins:          corsOrigins,
		LogLevel:             logLevel,
	}, nil
}

func parseBoundedInt(raw, name string, minVal, maxVal int) (int, error) {
	n, err := strconv.Atoi(raw)
	if err != nil || n < minVal || n > maxVal {
		return 0, fmt.Errorf("invalid %s %q: must be an integer between %d and %d", name, raw, minVal, maxVal)
	}
	return n, nil
}

func validateHTTPSURL(name, raw string, requireOpenLibraryHost bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return fmt.Errorf("invalid %s %q: must be an https URL", name, raw)
	}
	if requireOpenLibraryHost {
		host := strings.ToLower(u.Hostname())
		if host != "openlibrary.org" && !strings.HasSuffix(host, ".openlibrary.org") {
			return fmt.Errorf("invalid %s %q: host must be openlibrary.org", name, raw)
		}
	}
	return nil
}

func validateHTTPURL(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("invalid %s %q: must be an http or https URL", name, raw)
	}
	return nil
}

func clamp(v, minVal, maxVal int) int {
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}
