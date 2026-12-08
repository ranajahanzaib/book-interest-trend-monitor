package main

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	_ "github.com/duckdb/duckdb-go/v2"
	"github.com/ranajahanzaib/book-interest-trend-monitor/internal/config"
)

type manifest struct {
	SnapshotID         string       `json:"snapshot_id"`
	SourceSnapshotDate string       `json:"source_snapshot_date"`
	Mode               string       `json:"mode"`
	SamplePrefix       bool         `json:"sample_prefix"`
	DownloadedBytes    int64        `json:"downloaded_bytes"`
	HardDownloadLimit  int64        `json:"hard_download_limit_bytes"`
	Sources            []sourceInfo `json:"sources"`
}
type sourceInfo struct {
	Name      string `json:"name"`
	Complete  bool   `json:"complete"`
	BytesRead int64  `json:"bytes_read"`
	Stats     struct {
		RowsAccepted int64 `json:"rows_accepted"`
		RowsRejected int64 `json:"rows_rejected"`
	} `json:"parse_stats"`
}

var safeSnapshot = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)
var memoryLimitPattern = regexp.MustCompile(`^[1-9][0-9]*(KB|MB|GB|TB)$`)

const warehouseVersion = "v1"

func main() {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("warehouse build failed", "error", r)
			os.Exit(1)
		}
	}()
	cfg, err := config.Load()
	if err != nil {
		fatal(err)
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel})))
	dataDir := flag.String("data-dir", cfg.DataDir, "data directory")
	snapshot := flag.String("snapshot", "", "snapshot identifier under data/ingest")
	flag.Parse()
	id := strings.TrimSpace(*snapshot)
	if id == "" {
		var err error
		id, err = findLatest(*dataDir)
		if err != nil {
			fatal(err)
		}
	}
	if !safeSnapshot.MatchString(id) {
		fatal(fmt.Errorf("invalid snapshot identifier %q", id))
	}
	input := filepath.Join(*dataDir, "ingest", id)
	m, err := readManifest(filepath.Join(input, "manifest.json"))
	if err != nil {
		fatal(err)
	}
	if m.SnapshotID != id {
		fatal(fmt.Errorf("manifest snapshot %q does not match directory %q", m.SnapshotID, id))
	}
	if m.DownloadedBytes < 0 || m.DownloadedBytes > 5*1024*1024*1024 {
		fatal(fmt.Errorf("manifest exceeds 5 GiB cumulative transfer cap"))
	}
	ratingsFile := filepath.Join(input, "ratings.csv")
	shelvesFile := filepath.Join(input, "reading_log.csv")
	warehouseDir := filepath.Join(*dataDir, "warehouse")
	generations := filepath.Join(warehouseDir, "generations")
	if err := os.MkdirAll(generations, 0o755); err != nil {
		fatal(err)
	}
	finalName := id + "-" + warehouseVersion
	finalDir := filepath.Join(generations, finalName)
	finalPath := filepath.Join(finalDir, "bookpulse.duckdb")
	if info, err := os.Stat(finalDir); err == nil {
		if !info.Mode().IsRegular() {
			if !info.IsDir() {
				fatal(fmt.Errorf("warehouse generation is not a directory: %s", finalDir))
			}
		}
		if _, err := os.Stat(finalPath); err != nil {
			fatal(fmt.Errorf("existing generation database is missing: %w", err))
		}
		reuse, e := sql.Open("duckdb", finalPath+"?access_mode=READ_ONLY")
		if e != nil {
			fatal(e)
		}
		reuse.SetMaxOpenConns(1)
		var existing string
		e = reuse.QueryRow("SELECT snapshot_id FROM api_snapshots LIMIT 1").Scan(&existing)
		_ = reuse.Close()
		if e != nil || existing != id {
			fatal(fmt.Errorf("existing warehouse generation does not match snapshot %s", id))
		}
		rel, e := filepath.Rel(warehouseDir, finalPath)
		if e != nil {
			fatal(e)
		}
		if e = publishCurrent(warehouseDir, filepath.ToSlash(rel)); e != nil {
			fatal(e)
		}
		fmt.Printf("Reused existing DuckDB generation %s and repointed CURRENT.\n", finalPath)
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		fatal(err)
	}
	stagingDir, err := os.MkdirTemp(generations, ".building-")
	if err != nil {
		fatal(err)
	}
	tmpPath := filepath.Join(stagingDir, "bookpulse.duckdb")
	published := false
	defer func() {
		if !published {
			_ = os.RemoveAll(stagingDir)
		}
	}()
	if err := buildDB(tmpPath, filepath.Join(stagingDir, "parquet"), id, ratingsFile, shelvesFile, m); err != nil {
		fatal(err)
	}
	if err := os.Rename(stagingDir, finalDir); err != nil {
		fatal(err)
	}
	rel, err := filepath.Rel(warehouseDir, finalPath)
	if err != nil {
		fatal(err)
	}
	if err := publishCurrent(warehouseDir, filepath.ToSlash(rel)); err != nil {
		fatal(err)
	}
	published = true
	fmt.Printf("Built DuckDB generation %s (%s) and atomically updated %s\n", id, finalPath, filepath.Join(warehouseDir, "CURRENT"))
}
func buildDB(path, parquetDir, snapshot, ratingsPath, shelvesPath string, m manifest) error {
	if err := os.MkdirAll(parquetDir, 0o755); err != nil {
		return err
	}
	spillDir := filepath.Join(filepath.Dir(path), "spill")
	if err := os.MkdirAll(spillDir, 0o755); err != nil {
		return err
	}
	params := url.Values{"threads": []string{strconv.Itoa(envInt("DUCKDB_THREADS", 4))}, "memory_limit": []string{memoryLimit()}, "temp_directory": []string{spillDir}}
	db, err := sql.Open("duckdb", path+"?"+params.Encode())
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE ratings(snapshot_id VARCHAR NOT NULL, work_id VARCHAR NOT NULL, edition_id VARCHAR, rating INTEGER NOT NULL CHECK(rating BETWEEN 0 AND 5), date DATE NOT NULL)`); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE reading_log(snapshot_id VARCHAR NOT NULL, work_id VARCHAR NOT NULL, edition_id VARCHAR, shelf VARCHAR NOT NULL, date DATE NOT NULL CHECK(shelf IN ('Want to Read','Currently Reading','Already Read','Stopped Reading')))`); err != nil {
		return err
	}
	if err := loadRatings(ctx, db, ratingsPath, snapshot); err != nil {
		return err
	}
	if err := loadShelves(ctx, db, shelvesPath, snapshot); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE dataset_manifest AS SELECT ?::VARCHAR AS snapshot_id, ?::VARCHAR AS mode, ?::BOOLEAN AS sample_prefix, ?::TIMESTAMP AS generated_at, ?::BIGINT AS compressed_bytes, ?::BIGINT AS ratings_rows, ?::BIGINT AS ratings_rejected, ?::BIGINT AS shelf_rows, ?::BIGINT AS shelf_rejected`, snapshot, m.Mode, m.SamplePrefix, time.Now().UTC(), m.DownloadedBytes, sourceAccepted(m, "ratings"), sourceRejected(m, "ratings"), sourceAccepted(m, "reading_log"), sourceRejected(m, "reading_log")); err != nil {
		return err
	}
	if err := createAggregates(ctx, db); err != nil {
		return err
	}
	if err := writeParquet(ctx, db, parquetDir); err != nil {
		return err
	}
	if err := createViews(ctx, db, snapshot); err != nil {
		return err
	}
	for _, view := range []string{"api_overview", "api_activity", "api_trends", "api_works", "api_work", "api_work_activity", "api_work_ratings", "api_work_shelves", "api_subjects", "api_subject", "api_subject_activity", "api_subject_works", "api_rating_distribution", "api_rating_history", "api_shelf_composition", "api_anomalies", "api_anomaly", "api_seasonality", "api_compare", "api_snapshots", "api_snapshot_compare", "api_datasets", "api_dataset_health", "api_search", "api_export"} {
		rows, err := db.QueryContext(ctx, "SELECT * FROM "+view+" LIMIT 0")
		if err != nil {
			return fmt.Errorf("validate view %s: %w", view, err)
		}
		if _, err = rows.Columns(); err != nil {
			rows.Close()
			return fmt.Errorf("inspect view %s: %w", view, err)
		}
		if err = rows.Close(); err != nil {
			return err
		}
	}
	return nil
}
func loadRatings(ctx context.Context, db *sql.DB, path, snapshot string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = 5
	header, err := r.Read()
	if err != nil {
		return err
	}
	if strings.Join(header, ",") != "snapshot_id,work_id,edition_id,rating,date" {
		return fmt.Errorf("unexpected rating CSV header %q", header)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO ratings VALUES(?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	count := 0
	for {
		row, e := r.Read()
		if errors.Is(e, csv.ErrFieldCount) {
			return fmt.Errorf("rating row has wrong field count")
		}
		if e != nil {
			if errors.Is(e, io.EOF) {
				break
			}
			return e
		}
		if row[0] != snapshot {
			return fmt.Errorf("rating row contains unexpected snapshot %q", row[0])
		}
		value, e := strconv.Atoi(row[3])
		if e != nil {
			return fmt.Errorf("invalid rating %q", row[3])
		}
		if _, e = stmt.ExecContext(ctx, row[0], row[1], nullString(row[2]), value, row[4]); e != nil {
			return fmt.Errorf("insert rating row: %w", e)
		}
		count++
		if count%10000 == 0 {
			slog.Info("loaded rating rows", "count", count)
		}
	}
	return tx.Commit()
}
func loadShelves(ctx context.Context, db *sql.DB, path, snapshot string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = 5
	header, err := r.Read()
	if err != nil {
		return err
	}
	if strings.Join(header, ",") != "snapshot_id,work_id,edition_id,shelf,date" {
		return fmt.Errorf("unexpected reading log CSV header %q", header)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO reading_log VALUES(?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	count := 0
	for {
		row, e := r.Read()
		if e != nil {
			if errors.Is(e, io.EOF) {
				break
			}
			return e
		}
		if row[0] != snapshot {
			return fmt.Errorf("shelf row contains unexpected snapshot %q", row[0])
		}
		if _, e = stmt.ExecContext(ctx, row[0], row[1], nullString(row[2]), row[3], row[4]); e != nil {
			return fmt.Errorf("insert shelf row: %w", e)
		}
		count++
		if count%10000 == 0 {
			slog.Info("loaded reading log rows", "count", count)
		}
	}
	return tx.Commit()
}
func createAggregates(ctx context.Context, db *sql.DB) error {
	queries := []string{
		`CREATE TABLE activity_daily AS SELECT snapshot_id,date,work_id,NULL::VARCHAR AS subject_id,NULL::VARCHAR AS shelf,'rating'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'day'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,count(*)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,work_id AS search_text,avg(rating)::DOUBLE AS value FROM ratings GROUP BY snapshot_id,date,work_id UNION ALL SELECT snapshot_id,date,work_id,NULL::VARCHAR AS subject_id,shelf,'shelf_entry'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'day'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,count(*)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,work_id AS search_text,NULL::DOUBLE AS value FROM reading_log GROUP BY snapshot_id,date,work_id,shelf`,
		`CREATE TABLE work_stats AS SELECT snapshot_id,NULL::DATE AS date,work_id,NULL::VARCHAR AS subject_id,NULL::VARCHAR AS shelf,'work_summary'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'snapshot'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,sum(observation_count)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,work_id AS search_text,(sum(value*observation_count) FILTER(WHERE metric='rating')/nullif(sum(observation_count) FILTER(WHERE metric='rating'),0))::DOUBLE AS rating_mean,(sum(observation_count) FILTER(WHERE metric='rating'))::BIGINT AS rating_count,(sum(observation_count) FILTER(WHERE metric='shelf_entry'))::BIGINT AS shelf_count FROM activity_daily GROUP BY snapshot_id,work_id`,
		`CREATE TABLE rating_work_distribution AS SELECT snapshot_id,NULL::DATE AS date,work_id,NULL::VARCHAR AS subject_id,NULL::VARCHAR AS shelf,'rating_distribution'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'snapshot'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,count(*)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,work_id AS search_text,rating,count(*)::BIGINT AS rating_count FROM ratings GROUP BY snapshot_id,work_id,rating`,
		`CREATE TABLE shelf_work_counts AS SELECT snapshot_id,NULL::DATE AS date,work_id,NULL::VARCHAR AS subject_id,shelf,'shelf_composition'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'snapshot'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,count(*)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,work_id AS search_text,count(*)::BIGINT AS shelf_count FROM reading_log GROUP BY snapshot_id,work_id,shelf`,
		`CREATE TABLE rating_distribution AS SELECT snapshot_id,NULL::DATE AS date,NULL::VARCHAR AS work_id,NULL::VARCHAR AS subject_id,NULL::VARCHAR AS shelf,'rating_distribution'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'snapshot'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,count(*)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,NULL::VARCHAR AS search_text,rating,count(*)::BIGINT AS rating_count FROM ratings GROUP BY snapshot_id,rating`,
		`CREATE TABLE rating_daily AS SELECT snapshot_id,date,NULL::VARCHAR AS work_id,NULL::VARCHAR AS subject_id,NULL::VARCHAR AS shelf,'ratings'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'day'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,count(*)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,NULL::VARCHAR AS search_text,avg(rating)::DOUBLE AS mean_rating FROM ratings GROUP BY snapshot_id,date`,
		`CREATE TABLE shelf_totals AS SELECT snapshot_id,NULL::DATE AS date,NULL::VARCHAR AS work_id,NULL::VARCHAR AS subject_id,shelf,'shelf_entries'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'snapshot'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,count(*)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,NULL::VARCHAR AS search_text FROM reading_log GROUP BY snapshot_id,shelf`,
		`CREATE TABLE search_catalog AS SELECT snapshot_id,NULL::DATE AS date,work_id,NULL::VARCHAR AS subject_id,NULL::VARCHAR AS shelf,'work'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'snapshot'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,count(*)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,work_id AS search_text FROM (SELECT snapshot_id,work_id FROM ratings UNION ALL SELECT snapshot_id,work_id FROM reading_log) x GROUP BY snapshot_id,work_id`,
	}
	for _, q := range queries {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("materialize analytics: %w", err)
		}
	}
	return nil
}
func writeParquet(ctx context.Context, db *sql.DB, dir string) error {
	for _, item := range []struct{ name, table string }{{"ratings", "ratings"}, {"reading_log", "reading_log"}, {"activity_daily", "activity_daily"}, {"work_stats", "work_stats"}} {
		path := filepath.Join(dir, item.name)
		if err := os.MkdirAll(path, 0o755); err != nil {
			return err
		}
		sqlPath := strings.ReplaceAll(filepath.ToSlash(path), "'", "''")
		q := fmt.Sprintf("COPY (SELECT *, year(date)::INTEGER AS activity_year FROM %s) TO '%s' (FORMAT PARQUET, COMPRESSION ZSTD, ROW_GROUP_SIZE 122880, PARTITION_BY (snapshot_id, activity_year))", item.table, sqlPath)
		if item.table == "work_stats" {
			q = fmt.Sprintf("COPY work_stats TO '%s' (FORMAT PARQUET, COMPRESSION ZSTD, ROW_GROUP_SIZE 122880, PARTITION_BY (snapshot_id))", sqlPath)
		}
		if _, err := db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("write %s Parquet: %w", item.name, err)
		}
	}
	return nil
}
func createViews(ctx context.Context, db *sql.DB, snapshot string) error {
	queries := []string{
		`CREATE TABLE snapshot_catalog(snapshot_id VARCHAR, source_date DATE, mode VARCHAR, sample_prefix BOOLEAN, warning VARCHAR)`,
		`INSERT INTO snapshot_catalog SELECT snapshot_id, try_cast(regexp_extract(snapshot_id, '^([0-9]{4}-[0-9]{2}-[0-9]{2})', 1) AS DATE), mode, sample_prefix, CASE WHEN sample_prefix THEN 'Non-representative prefix sample' ELSE NULL END FROM dataset_manifest`,
		`CREATE VIEW api_activity AS SELECT * FROM activity_daily`,
		`CREATE VIEW api_trends AS SELECT snapshot_id,date,NULL::VARCHAR AS work_id,NULL::VARCHAR AS subject_id,CASE WHEN metric='shelf_entry' THEN shelf ELSE NULL END AS shelf,metric,normalization,attribution,interval,comparison_period,sum(observation_count)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,NULL::VARCHAR AS search_text,CASE WHEN metric='rating' THEN sum(value*observation_count)/nullif(sum(observation_count),0) ELSE NULL END::DOUBLE AS value FROM activity_daily GROUP BY snapshot_id,date,CASE WHEN metric='shelf_entry' THEN shelf ELSE NULL END,metric,normalization,attribution,interval,comparison_period`,
		`CREATE VIEW api_overview AS SELECT * FROM api_trends`,
		`CREATE VIEW api_works AS SELECT * FROM work_stats`,
		`CREATE VIEW api_work AS SELECT * FROM api_works`,
		`CREATE VIEW api_work_activity AS SELECT * FROM activity_daily`,
		`CREATE VIEW api_work_ratings AS SELECT * FROM rating_work_distribution`,
		`CREATE VIEW api_work_shelves AS SELECT * FROM shelf_work_counts`,
		`CREATE VIEW api_subjects AS SELECT NULL::VARCHAR AS snapshot_id,NULL::DATE AS date,NULL::VARCHAR AS work_id,NULL::VARCHAR AS subject_id,NULL::VARCHAR AS shelf,'subject'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'snapshot'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,0::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,NULL::VARCHAR AS search_text WHERE false`,
		`CREATE VIEW api_subject AS SELECT * FROM api_subjects`, `CREATE VIEW api_subject_activity AS SELECT * FROM api_subjects`, `CREATE VIEW api_subject_works AS SELECT * FROM api_subjects`,
		`CREATE VIEW api_rating_distribution AS SELECT * FROM rating_distribution`,
		`CREATE VIEW api_rating_history AS SELECT * FROM rating_daily`,
		`CREATE VIEW api_shelf_composition AS SELECT * FROM shelf_totals`,
		`CREATE VIEW api_anomalies AS SELECT * FROM api_subjects`, `CREATE VIEW api_anomaly AS SELECT * FROM api_subjects`, `CREATE VIEW api_seasonality AS SELECT * FROM api_subjects`, `CREATE VIEW api_compare AS SELECT * FROM api_subjects`,
		`CREATE VIEW api_snapshots AS SELECT snapshot_id,source_date AS date,NULL::VARCHAR AS work_id,NULL::VARCHAR AS subject_id,NULL::VARCHAR AS shelf,'dataset_snapshot'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'snapshot'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,1::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,snapshot_id AS search_text,mode,sample_prefix,warning FROM snapshot_catalog`,
		`CREATE VIEW api_snapshot_compare AS SELECT * FROM api_subjects`,
		`CREATE VIEW api_datasets AS SELECT snapshot_id,source_date AS date,NULL::VARCHAR AS work_id,NULL::VARCHAR AS subject_id,NULL::VARCHAR AS shelf,'dataset'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'snapshot'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,1::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,'openlibrary'::VARCHAR AS search_text,mode,sample_prefix,warning FROM snapshot_catalog`,
		`CREATE VIEW api_dataset_health AS SELECT snapshot_id,NULL::DATE AS date,NULL::VARCHAR AS work_id,NULL::VARCHAR AS subject_id,NULL::VARCHAR AS shelf,'data_quality'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'snapshot'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,rows_rejected::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,source_name AS search_text,rows_accepted,rows_rejected,complete FROM (SELECT m.snapshot_id,'ratings' AS source_name,m.ratings_rows AS rows_accepted,m.ratings_rejected AS rows_rejected,NOT m.sample_prefix AS complete FROM dataset_manifest m UNION ALL SELECT m.snapshot_id,'reading_log',m.shelf_rows,m.shelf_rejected,NOT m.sample_prefix FROM dataset_manifest m)`,
		`CREATE VIEW api_search AS SELECT * FROM search_catalog`,
		`CREATE VIEW api_export AS SELECT * FROM activity_daily`,
	}
	for _, q := range queries {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("create analytical views: %w", err)
		}
	}
	_ = snapshot
	return nil
}
func sourceAccepted(m manifest, name string) int64 {
	for _, s := range m.Sources {
		if s.Name == name {
			return s.Stats.RowsAccepted
		}
	}
	return 0
}
func sourceRejected(m manifest, name string) int64 {
	for _, s := range m.Sources {
		if s.Name == name {
			return s.Stats.RowsRejected
		}
	}
	return 0
}
func readManifest(path string) (manifest, error) {
	var m manifest
	b, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	err = json.Unmarshal(b, &m)
	return m, err
}
func findLatest(data string) (string, error) {
	entries, err := os.ReadDir(filepath.Join(data, "ingest"))
	if err != nil {
		return "", err
	}
	best := ""
	bestDate := ""
	bestMode := ""
	for _, e := range entries {
		if !e.IsDir() || !safeSnapshot.MatchString(e.Name()) {
			continue
		}
		m, readErr := readManifest(filepath.Join(data, "ingest", e.Name(), "manifest.json"))
		if readErr != nil {
			continue
		}
		date, mode := m.SourceSnapshotDate, m.Mode
		if best == "" || date > bestDate || (date == bestDate && bestMode == "sample-prefix" && mode != "sample-prefix") {
			best = e.Name()
			bestDate = date
			bestMode = mode
		}
	}
	if best == "" {
		return "", errors.New("no imported snapshots found; run make download-sample")
	}
	return best, nil
}
func publishCurrent(dir, relative string) error {
	tmp := filepath.Join(dir, ".CURRENT.tmp")
	if err := os.WriteFile(tmp, []byte(relative+"\n"), 0o644); err != nil {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "CURRENT"))
}
func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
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
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 64 {
		return d
	}
	return n
}
func memoryLimit() string {
	v := strings.ToUpper(strings.TrimSpace(env("DUCKDB_MEMORY_LIMIT", "1GB")))
	if !memoryLimitPattern.MatchString(v) {
		return "1GB"
	}
	return v
}
func fatal(err error) { panic(err) }
