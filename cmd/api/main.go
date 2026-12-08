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
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/duckdb/duckdb-go/v2"
	"github.com/ranajahanzaib/book-interest-trend-monitor/internal/api"
	"github.com/ranajahanzaib/book-interest-trend-monitor/internal/config"
)

func main() {
	cfg, cfgErr := config.Load()
	level := slog.LevelInfo
	if cfgErr == nil {
		level = cfg.LogLevel
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)
	if cfgErr != nil {
		logger.Error("invalid configuration", "error", cfgErr)
		os.Exit(1)
	}
	addr := cfg.APIAddr
	dbPath := cfg.DuckDBPath
	var pathErr error
	dbPath, pathErr = resolvePublishedPath(dbPath)
	if pathErr != nil {
		logger.Error("resolve published warehouse", "error", pathErr)
		os.Exit(1)
	}
	var db *sql.DB
	if _, err := os.Stat(dbPath); err == nil {
		tempDir := cfg.DuckDBTempDirectory
		if tempDir == "" {
			tempDir = filepath.Join(filepath.Dir(dbPath), "tmp")
		}
		if err := os.MkdirAll(tempDir, 0o755); err != nil {
			logger.Error("create DuckDB spill directory", "error", err)
			os.Exit(1)
		}
		params := url.Values{"access_mode": []string{"READ_ONLY"}, "threads": []string{strconv.Itoa(cfg.DuckDBThreads)}, "memory_limit": []string{cfg.DuckDBMemoryLimit}, "temp_directory": []string{tempDir}}
		dsn := dbPath + "?" + params.Encode()
		var e error
		db, e = sql.Open("duckdb", dsn)
		if e != nil {
			logger.Error("open analytical warehouse", "error", e)
			os.Exit(1)
		}
		db.SetMaxOpenConns(cfg.DuckDBMaxConnections)
		db.SetMaxIdleConns(cfg.DuckDBMaxConnections)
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
	service := api.New(db, api.Config{SnapshotID: snapshotID, QueryTimeout: cfg.QueryTimeout, MaxLimit: 500, ExportMaxRows: 5000, AllowedOrigins: cfg.CORSOrigins})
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
