package main

import (
	"context"
	"database/sql"
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/duckdb/duckdb-go/v2"
)

func TestWarehouseGoldenFixtureReconcilesRatingAndShelfSignals(t *testing.T) {
	root := t.TempDir()
	ratingsPath := filepath.Join(root, "ratings.csv")
	shelvesPath := filepath.Join(root, "reading_log.csv")
	writeCSVFixture(t, ratingsPath, [][]string{
		{"snapshot_id", "work_id", "edition_id", "rating", "date"},
		{"2024-01-31", "OL1W", "", "5", "2024-01-01"},
		{"2024-01-31", "OL1W", "OL11M", "3", "2024-01-02"},
		{"2024-01-31", "OL1W", "", "4", "2024-01-03"},
		{"2024-01-31", "OL2W", "", "2", "2024-01-03"},
	})
	writeCSVFixture(t, shelvesPath, [][]string{
		{"snapshot_id", "work_id", "edition_id", "shelf", "date"},
		{"2024-01-31", "OL1W", "", "Want to Read", "2024-01-01"},
		{"2024-01-31", "OL1W", "", "Already Read", "2024-01-03"},
		{"2024-01-31", "OL2W", "", "Want to Read", "2024-01-03"},
	})
	manifest := manifest{SnapshotID: "2024-01-31", Mode: "fixture", Sources: []sourceInfo{
		{Name: "ratings", Stats: struct {
			RowsAccepted int64 `json:"rows_accepted"`
			RowsRejected int64 `json:"rows_rejected"`
		}{RowsAccepted: 4}},
		{Name: "reading_log", Stats: struct {
			RowsAccepted int64 `json:"rows_accepted"`
			RowsRejected int64 `json:"rows_rejected"`
		}{RowsAccepted: 3}},
	}}
	dbPath := filepath.Join(root, "warehouse.duckdb")
	if err := buildDB(dbPath, filepath.Join(root, "parquet"), "2024-01-31", ratingsPath, shelvesPath, manifest); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("duckdb", dbPath+"?access_mode=READ_ONLY")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	var ratingRows int64
	var ratingMean float64
	if err := db.QueryRowContext(ctx, `SELECT sum(rating_count),sum(rating*rating_count)/sum(rating_count) FROM rating_distribution`).Scan(&ratingRows, &ratingMean); err != nil {
		t.Fatal(err)
	}
	if ratingRows != 4 || ratingMean != 3.5 {
		t.Fatalf("rating histogram reconciled rows=%d mean=%v, want 4 and 3.5", ratingRows, ratingMean)
	}
	var workMean float64
	var workRatings, workShelves int64
	if err := db.QueryRowContext(ctx, `SELECT rating_mean,rating_count,shelf_count FROM work_stats WHERE work_id='OL1W'`).Scan(&workMean, &workRatings, &workShelves); err != nil {
		t.Fatal(err)
	}
	if workMean != 4 || workRatings != 3 || workShelves != 2 {
		t.Fatalf("work aggregate mean=%v ratings=%d shelves=%d", workMean, workRatings, workShelves)
	}
	var overviewRatingRows, overviewShelfRows int64
	if err := db.QueryRowContext(ctx, `SELECT sum(observation_count) FILTER (WHERE metric='rating'),sum(observation_count) FILTER (WHERE metric='shelf_entry') FROM api_overview`).Scan(&overviewRatingRows, &overviewShelfRows); err != nil {
		t.Fatal(err)
	}
	if overviewRatingRows != 4 || overviewShelfRows != 3 {
		t.Fatalf("overview totals ratings=%d shelves=%d", overviewRatingRows, overviewShelfRows)
	}
	if _, err := os.Stat(filepath.Join(root, "parquet")); err != nil {
		t.Fatal(err)
	}
}

func TestWarehouseGoldenFixtureZeroDenominatorAndPartialPeriods(t *testing.T) {
	root := t.TempDir()
	ratingsPath := filepath.Join(root, "ratings.csv")
	shelvesPath := filepath.Join(root, "reading_log.csv")
	writeCSVFixture(t, ratingsPath, [][]string{
		{"snapshot_id", "work_id", "edition_id", "rating", "date"},
		{"2024-02-29", "OL3W", "", "4", "2024-02-01"},
		{"2024-02-29", "OL3W", "", "4", "2024-02-01"},
		{"2024-02-29", "OL3W", "", "2", "2024-02-05"},
	})
	writeCSVFixture(t, shelvesPath, [][]string{
		{"snapshot_id", "work_id", "edition_id", "shelf", "date"},
		{"2024-02-29", "OL4W", "", "Want to Read", "2024-02-01"},
		{"2024-02-29", "OL4W", "", "Already Read", "2024-02-05"},
	})
	m := manifest{SnapshotID: "2024-02-29", Mode: "fixture", Sources: []sourceInfo{
		{Name: "ratings", Stats: struct {
			RowsAccepted int64 `json:"rows_accepted"`
			RowsRejected int64 `json:"rows_rejected"`
		}{RowsAccepted: 3}},
		{Name: "reading_log", Stats: struct {
			RowsAccepted int64 `json:"rows_accepted"`
			RowsRejected int64 `json:"rows_rejected"`
		}{RowsAccepted: 2}},
	}}
	dbPath := filepath.Join(root, "warehouse.duckdb")
	if err := buildDB(dbPath, filepath.Join(root, "parquet"), "2024-02-29", ratingsPath, shelvesPath, m); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("duckdb", dbPath+"?access_mode=READ_ONLY")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	// Zero-denominator check: OL4W has shelf entries only, so rating_mean and rating_count must be NULL.
	var ol4Mean sql.NullFloat64
	var ol4Ratings sql.NullInt64
	var ol4Shelves int64
	if err := db.QueryRowContext(ctx, `SELECT rating_mean,rating_count,shelf_count FROM work_stats WHERE work_id='OL4W'`).Scan(&ol4Mean, &ol4Ratings, &ol4Shelves); err != nil {
		t.Fatal(err)
	}
	if ol4Mean.Valid || ol4Ratings.Valid || ol4Shelves != 2 {
		t.Fatalf("OL4W zero-denominator mismatch: mean=%+v ratings=%+v shelves=%d", ol4Mean, ol4Ratings, ol4Shelves)
	}

	// Identical anonymous records on 2024-02-01 must remain separate (2 + 1 = 3 ratings, mean = 10/3).
	var ol3Mean float64
	var ol3Ratings int64
	if err := db.QueryRowContext(ctx, `SELECT rating_mean,rating_count FROM work_stats WHERE work_id='OL3W'`).Scan(&ol3Mean, &ol3Ratings); err != nil {
		t.Fatal(err)
	}
	if ol3Ratings != 3 || ol3Mean < 3.33 || ol3Mean > 3.34 {
		t.Fatalf("OL3W identical-record mismatch: ratings=%d mean=%v", ol3Ratings, ol3Mean)
	}

	// Partial/missing periods: only 2024-02-01 and 2024-02-05 have ratings; no fabricated zero days.
	var dailyCount int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM rating_daily`).Scan(&dailyCount); err != nil {
		t.Fatal(err)
	}
	if dailyCount != 2 {
		t.Fatalf("rating_daily count=%d, want 2", dailyCount)
	}
}

func BenchmarkWarehouseBuildDB(b *testing.B) {
	root := b.TempDir()
	ratingsPath := filepath.Join(root, "ratings.csv")
	shelvesPath := filepath.Join(root, "reading_log.csv")
	writeBenchCSV(b, ratingsPath, [][]string{
		{"snapshot_id", "work_id", "edition_id", "rating", "date"},
		{"2024-01-31", "OL1W", "", "5", "2024-01-01"},
		{"2024-01-31", "OL1W", "OL11M", "3", "2024-01-02"},
		{"2024-01-31", "OL2W", "", "4", "2024-01-03"},
	})
	writeBenchCSV(b, shelvesPath, [][]string{
		{"snapshot_id", "work_id", "edition_id", "shelf", "date"},
		{"2024-01-31", "OL1W", "", "Want to Read", "2024-01-01"},
		{"2024-01-31", "OL2W", "", "Already Read", "2024-01-03"},
	})
	m := manifest{SnapshotID: "2024-01-31", Mode: "benchmark"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		iterDir := b.TempDir()
		if err := buildDB(filepath.Join(iterDir, "warehouse.duckdb"), filepath.Join(iterDir, "parquet"), "2024-01-31", ratingsPath, shelvesPath, m); err != nil {
			b.Fatal(err)
		}
	}
}

func writeBenchCSV(b *testing.B, path string, rows [][]string) {
	b.Helper()
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	w := csv.NewWriter(f)
	if err := w.WriteAll(rows); err != nil {
		f.Close()
		b.Fatal(err)
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
}

func writeCSVFixture(t *testing.T, path string, rows [][]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := csv.NewWriter(f)
	if err := w.WriteAll(rows); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
