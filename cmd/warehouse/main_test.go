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
