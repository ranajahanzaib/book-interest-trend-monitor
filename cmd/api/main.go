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
	var snapshotID string
	if _, err := os.Stat(dbPath); err == nil {
		var openErr error
		db, snapshotID, openErr = openWarehouse(dbPath, cfg)
		if openErr != nil {
			logger.Error("open analytical warehouse", "error", openErr)
			os.Exit(1)
		}
		defer func() {
			if current, _ := serviceDB(db); current != nil {
				_ = current.Close()
			}
		}()
	} else if !errors.Is(err, os.ErrNotExist) {
		logger.Error("stat analytical warehouse", "error", err)
		os.Exit(1)
	}
	if override := strings.TrimSpace(os.Getenv("DATASET_SNAPSHOT_ID")); override != "" {
		snapshotID = override
	}
	service := api.New(db, api.Config{SnapshotID: snapshotID, QueryTimeout: cfg.QueryTimeout, MaxLimit: 500, ExportMaxRows: 5000, AllowedOrigins: cfg.CORSOrigins})
	srv := &http.Server{Addr: addr, Handler: service.Router(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go watchWarehouse(ctx, logger, service, cfg, dbPath)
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

func serviceDB(db *sql.DB) (*sql.DB, error) {
	return db, nil
}

func openWarehouse(dbPath string, cfg config.Config) (*sql.DB, string, error) {
	tempDir := cfg.DuckDBTempDirectory
	if tempDir == "" {
		tempDir = filepath.Join(filepath.Dir(dbPath), "tmp")
	}
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		return nil, "", fmt.Errorf("create DuckDB spill directory: %w", err)
	}
	params := url.Values{
		"access_mode":    []string{"READ_ONLY"},
		"threads":        []string{strconv.Itoa(cfg.DuckDBThreads)},
		"memory_limit":   []string{cfg.DuckDBMemoryLimit},
		"temp_directory": []string{tempDir},
	}
	db, err := sql.Open("duckdb", dbPath+"?"+params.Encode())
	if err != nil {
		return nil, "", err
	}
	db.SetMaxOpenConns(cfg.DuckDBMaxConnections)
	db.SetMaxIdleConns(cfg.DuckDBMaxConnections)
	db.SetConnMaxLifetime(0)

	snapshotID := "published"
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := db.QueryRowContext(ctx, "SELECT snapshot_id FROM api_snapshots LIMIT 1").Scan(&snapshotID); err != nil || snapshotID == "" {
		snapshotID = "published"
	}
	return db, snapshotID, nil
}

func watchWarehouse(ctx context.Context, logger *slog.Logger, service *api.API, cfg config.Config, initialPath string) {
	currentPath := initialPath
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			nextPath, err := resolvePublishedPath(cfg.DuckDBPath)
			if err != nil || nextPath == currentPath {
				continue
			}
			if _, err := os.Stat(nextPath); err != nil {
				continue
			}
			nextDB, nextSnapshot, err := openWarehouse(nextPath, cfg)
			if err != nil {
				logger.Warn("failed to reload warehouse generation", "path", nextPath, "error", err)
				continue
			}
			if override := strings.TrimSpace(os.Getenv("DATASET_SNAPSHOT_ID")); override != "" {
				nextSnapshot = override
			}
			if oldDB := service.SwapDB(nextDB, nextSnapshot); oldDB != nil {
				_ = oldDB.Close()
			}
			currentPath = nextPath
			logger.Info("warehouse reloaded", "snapshot_id", nextSnapshot, "path", nextPath)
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
