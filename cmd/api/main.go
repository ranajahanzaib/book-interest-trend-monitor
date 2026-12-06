package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/duckdb/duckdb-go/v2"
	"github.com/ranajahanzaib/book-interest-trend-monitor/internal/api"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	addr := env("API_ADDR", ":8080")
	defaultDBPath := filepath.Join(env("DATA_DIR", "./data"), "warehouse", "bookpulse.duckdb")
	dbPath := env("DUCKDB_PATH", defaultDBPath)
	var pathErr error
	dbPath, pathErr = resolvePublishedPath(dbPath)
	if pathErr != nil {
		logger.Error("resolve published warehouse", "error", pathErr)
		os.Exit(1)
	}
	var db *sql.DB
	if _, err := os.Stat(dbPath); err == nil {
		tempDir := env("DUCKDB_TEMP_DIRECTORY", filepath.Join(filepath.Dir(dbPath), "tmp"))
		if err := os.MkdirAll(tempDir, 0o755); err != nil {
			logger.Error("create DuckDB spill directory", "error", err)
			os.Exit(1)
		}
		params := url.Values{"access_mode": []string{"READ_ONLY"}, "threads": []string{strconv.Itoa(envInt("DUCKDB_THREADS", 4))}, "memory_limit": []string{memoryLimit()}, "temp_directory": []string{tempDir}}
		dsn := dbPath + "?" + params.Encode()
		var e error
		db, e = sql.Open("duckdb", dsn)
		if e != nil {
			logger.Error("open analytical warehouse", "error", e)
			os.Exit(1)
		}
		db.SetMaxOpenConns(envInt("DUCKDB_MAX_CONNECTIONS", 4))
		db.SetMaxIdleConns(envInt("DUCKDB_MAX_CONNECTIONS", 4))
		db.SetConnMaxLifetime(0)
		defer db.Close()
	} else if !errors.Is(err, os.ErrNotExist) {
		logger.Error("stat analytical warehouse", "error", err)
		os.Exit(1)
	}
	snapshotID := strings.TrimSpace(os.Getenv("DATASET_SNAPSHOT_ID"))
	if snapshotID == "" && db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		e := db.QueryRowContext(ctx, "SELECT snapshot_id FROM api_snapshots LIMIT 1").Scan(&snapshotID)
		cancel()
		if e != nil {
			snapshotID = "published"
		}
	}
	origins := []string{}
	for _, origin := range strings.Split(env("CORS_ORIGINS", "http://localhost:3000"), ",") {
		if v := strings.TrimSpace(origin); v != "" {
			origins = append(origins, v)
		}
	}
	service := api.New(db, api.Config{SnapshotID: snapshotID, QueryTimeout: envDuration("QUERY_TIMEOUT", 8*time.Second), MaxLimit: 500, ExportMaxRows: 5000, AllowedOrigins: origins})
	srv := &http.Server{Addr: addr, Handler: service.Router(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() { logger.Info("api listening", "addr", addr); errCh <- srv.ListenAndServe() }()
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("api stopped", "error", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
			_ = srv.Close()
		}
	}
}
func resolvePublishedPath(configured string) (string, error) {
	dir := filepath.Dir(configured)
	current := filepath.Join(dir, "CURRENT")
	contents, err := os.ReadFile(current)
	if errors.Is(err, os.ErrNotExist) {
		return configured, nil
	}
	if err != nil {
		return "", err
	}
	relative := strings.TrimSpace(string(contents))
	clean := filepath.Clean(relative)
	if relative == "" || filepath.IsAbs(relative) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid warehouse CURRENT pointer")
	}
	resolved := filepath.Join(dir, clean)
	if filepath.Ext(resolved) != ".duckdb" {
		return "", fmt.Errorf("CURRENT target must be a DuckDB file")
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("CURRENT target is not a regular file")
	}
	return resolved, nil
}
func env(k, d string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return d
}
func envInt(k string, d int) int {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return d
	}
	n, e := strconv.Atoi(v)
	if e != nil || n < 1 || n > 64 {
		return d
	}
	return n
}
func envDuration(k string, d time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return d
	}
	n, e := time.ParseDuration(v)
	if e != nil {
		return d
	}
	return n
}
func memoryLimit() string {
	v := strings.ToUpper(strings.TrimSpace(env("DUCKDB_MEMORY_LIMIT", "1GB")))
	if !regexp.MustCompile(`^[1-9][0-9]*(KB|MB|GB|TB)$`).MatchString(v) {
		return "1GB"
	}
	return v
}
