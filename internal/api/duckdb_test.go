package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	_ "github.com/duckdb/duckdb-go/v2"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("duckdb", filepath.Join(t.TempDir(), "api-test.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	_, err = db.ExecContext(context.Background(), `CREATE TABLE api_overview(snapshot_id VARCHAR,date DATE,work_id VARCHAR,subject_id VARCHAR,shelf VARCHAR,metric VARCHAR,normalization VARCHAR,attribution VARCHAR,interval VARCHAR,comparison_period VARCHAR,observation_count BIGINT,anomaly_id VARCHAR,search_text VARCHAR,value DOUBLE)`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err = db.ExecContext(context.Background(), `CREATE VIEW api_activity AS SELECT * FROM api_overview`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err = db.ExecContext(context.Background(), `CREATE VIEW api_trends AS SELECT * FROM api_overview`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err = db.ExecContext(context.Background(), `CREATE VIEW api_work_activity AS SELECT * FROM api_overview`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err = db.ExecContext(context.Background(), `CREATE VIEW api_export AS SELECT * FROM api_overview`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	for _, row := range []struct {
		date  string
		count int
		value float64
	}{{"2024-01-01", 3, 3.5}, {"2024-01-02", 2, 4}, {"2024-01-03", 1, 5}} {
		if _, err := db.Exec(`INSERT INTO api_overview VALUES('snap-a',?::DATE,'OL1W',NULL,NULL,'rating','raw',NULL,'day',NULL,?,NULL,NULL,?)`, row.date, row.count, row.value); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestWorksAggregateAppliesSelectedDateRange(t *testing.T) {
	h := New(testDB(t), Config{SnapshotID: "snap-a", MaxLimit: 50}).Router()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/works?snapshot_id=snap-a&start_date=2024-01-02", nil))
	if w.Code != 200 {
		t.Fatalf("works status=%d body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Data     []map[string]any `json:"data"`
		Metadata Metadata         `json:"metadata"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 1 || body.Metadata.ObservationCount != 3 {
		t.Fatalf("unexpected filtered aggregate: %+v", body)
	}
	if got := body.Data[0]["rating_count"].(float64); got != 3 {
		t.Fatalf("rating count=%v, want 3", got)
	}
	if got := body.Data[0]["rating_mean"].(float64); got < 4.33 || got > 4.34 {
		t.Fatalf("rating mean=%v, want about 4.33", got)
	}
}

func benchDB(b *testing.B) *sql.DB {
	b.Helper()
	db, err := sql.Open("duckdb", filepath.Join(b.TempDir(), "api-bench.duckdb"))
	if err != nil {
		b.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	_, err = db.ExecContext(context.Background(), `CREATE TABLE api_overview(snapshot_id VARCHAR,date DATE,work_id VARCHAR,subject_id VARCHAR,shelf VARCHAR,metric VARCHAR,normalization VARCHAR,attribution VARCHAR,interval VARCHAR,comparison_period VARCHAR,observation_count BIGINT,anomaly_id VARCHAR,search_text VARCHAR,value DOUBLE)`)
	if err != nil {
		db.Close()
		b.Fatal(err)
	}
	if _, err = db.ExecContext(context.Background(), `CREATE VIEW api_activity AS SELECT * FROM api_overview`); err != nil {
		db.Close()
		b.Fatal(err)
	}
	if _, err = db.ExecContext(context.Background(), `CREATE VIEW api_trends AS SELECT * FROM api_overview`); err != nil {
		db.Close()
		b.Fatal(err)
	}
	if _, err = db.ExecContext(context.Background(), `CREATE VIEW api_work_activity AS SELECT * FROM api_overview`); err != nil {
		db.Close()
		b.Fatal(err)
	}
	for _, row := range []struct {
		date  string
		count int
		value float64
	}{{"2024-01-01", 3, 3.5}, {"2024-01-02", 2, 4}, {"2024-01-03", 1, 5}} {
		if _, err := db.Exec(`INSERT INTO api_overview VALUES('snap-a',?::DATE,'OL1W',NULL,NULL,'rating','raw',NULL,'day',NULL,?,NULL,NULL,?)`, row.date, row.count, row.value); err != nil {
			db.Close()
			b.Fatal(err)
		}
	}
	b.Cleanup(func() { _ = db.Close() })
	return db
}

func BenchmarkOverviewQuery(b *testing.B) {
	a := New(benchDB(b), Config{SnapshotID: "snap-a", MaxLimit: 50})
	h := a.query("overview", "Dashboard metrics")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/overview?snapshot_id=snap-a", nil))
		if w.Code != 200 {
			b.Fatalf("overview status=%d", w.Code)
		}
	}
}

func BenchmarkWorksAggregateQuery(b *testing.B) {
	a := New(benchDB(b), Config{SnapshotID: "snap-a", MaxLimit: 50})
	h := a.query("works", "Search and rank works")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/works?snapshot_id=snap-a", nil))
		if w.Code != 200 {
			b.Fatalf("works status=%d", w.Code)
		}
	}
}

func TestDynamicIntervalNormalizationComparisonAndCoverage(t *testing.T) {
	db := testDB(t)
	h := New(db, Config{SnapshotID: "snap-a", MaxLimit: 50}).Router()

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/trends?snapshot_id=snap-a&interval=month&normalization=share&comparison_period=previous_period", nil))
	if w.Code != 200 {
		t.Fatalf("trends status=%d body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Data     []map[string]any `json:"data"`
		Metadata Metadata         `json:"metadata"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 1 {
		t.Fatalf("expected 1 monthly bucket, got %d", len(body.Data))
	}
	if body.Metadata.Interval != "month" || body.Metadata.Normalization != "share" {
		t.Fatalf("unexpected metadata interval/normalization: %+v", body.Metadata)
	}
	if body.Metadata.Coverage == nil || *body.Metadata.Coverage != 1.0 {
		t.Fatalf("expected coverage 1.0, got %v", body.Metadata.Coverage)
	}
	if got := body.Data[0]["value"].(float64); got != 1.0 {
		t.Fatalf("expected share value 1.0 for single bucket, got %v", got)
	}
}

func TestDuckDBSnapshotFiltersAndCursorPagination(t *testing.T) {
	h := New(testDB(t), Config{SnapshotID: "snap-a", MaxLimit: 50}).Router()
	first := httptest.NewRecorder()
	h.ServeHTTP(first, httptest.NewRequest("GET", "/api/v1/activity?sort=date&limit=2", nil))
	if first.Code != 200 {
		t.Fatalf("first page status=%d body=%s", first.Code, first.Body.String())
	}
	var a struct {
		Data     []map[string]any `json:"data"`
		Metadata Metadata         `json:"metadata"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	if len(a.Data) != 2 || !a.Metadata.HasMore || a.Metadata.NextCursor != "2" || a.Metadata.ObservationCount != 5 {
		t.Fatalf("first page=%+v", a)
	}
	second := httptest.NewRecorder()
	h.ServeHTTP(second, httptest.NewRequest("GET", "/api/v1/activity?sort=date&limit=2&cursor="+a.Metadata.NextCursor, nil))
	var b Response
	if err := json.Unmarshal(second.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	rows, ok := b.Data.([]any)
	if !ok || len(rows) != 1 || b.Metadata.HasMore {
		t.Fatalf("second page=%+v", b)
	}
	other := httptest.NewRecorder()
	h.ServeHTTP(other, httptest.NewRequest("GET", "/api/v1/overview?snapshot_id=snap-b", nil))
	var c Response
	if err := json.Unmarshal(other.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	empty, _ := c.Data.([]any)
	if len(empty) != 0 {
		t.Fatalf("snapshot isolation returned %d rows", len(empty))
	}
}

func TestOverviewAggregatesCompleteDateRangeBeforeApplyingPageLimit(t *testing.T) {
	h := New(testDB(t), Config{SnapshotID: "snap-a", MaxLimit: 50}).Router()
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest("GET", "/api/v1/overview?snapshot_id=snap-a&start_date=2024-01-02&limit=1", nil))
	if response.Code != 200 {
		t.Fatalf("overview status=%d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		Data     []map[string]any `json:"data"`
		Metadata Metadata         `json:"metadata"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 1 || body.Metadata.HasMore || body.Metadata.ObservationCount != 3 {
		t.Fatalf("unexpected summary: %+v", body)
	}
	if got := body.Data[0]["value"].(float64); got < 4.33 || got > 4.34 {
		t.Fatalf("weighted mean=%v, want about 4.33", got)
	}
}

func TestDuckDBQueryValuesAreBoundAndConcurrentRequestsWork(t *testing.T) {
	h := New(testDB(t), Config{SnapshotID: "snap-a"}).Router()
	bad := httptest.NewRecorder()
	h.ServeHTTP(bad, httptest.NewRequest("GET", "/api/v1/overview?sort=date%3BDROP%20TABLE%20api_overview", nil))
	if bad.Code != 400 {
		t.Fatalf("malicious sort status=%d", bad.Code)
	}
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan int, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/overview?snapshot_id=snap-a", nil))
			if w.Code != 200 {
				errs <- w.Code
			}
		}()
	}
	wg.Wait()
	close(errs)
	for status := range errs {
		t.Fatalf("concurrent response status=%d", status)
	}
}

func TestAggregateResponseCacheUsesSnapshotScopedKeys(t *testing.T) {
	h := New(testDB(t), Config{SnapshotID: "snap-a"}).Router()
	first := httptest.NewRecorder()
	h.ServeHTTP(first, httptest.NewRequest("GET", "/api/v1/overview?snapshot_id=snap-a", nil))
	if first.Code != 200 || first.Header().Get("X-Analytics-Cache") != "MISS" {
		t.Fatalf("first response status=%d cache=%q", first.Code, first.Header().Get("X-Analytics-Cache"))
	}
	second := httptest.NewRecorder()
	h.ServeHTTP(second, httptest.NewRequest("GET", "/api/v1/overview?snapshot_id=snap-a", nil))
	if second.Code != 200 || second.Header().Get("X-Analytics-Cache") != "HIT" {
		t.Fatalf("second response status=%d cache=%q", second.Code, second.Header().Get("X-Analytics-Cache"))
	}
	third := httptest.NewRecorder()
	h.ServeHTTP(third, httptest.NewRequest("GET", "/api/v1/overview?snapshot_id=snap-b", nil))
	if third.Header().Get("X-Analytics-Cache") != "MISS" {
		t.Fatalf("different snapshot reused cached response: %q", third.Header().Get("X-Analytics-Cache"))
	}
}

func TestReadingShelfFilterAcceptsSourceLabelsAndRejectsUnknownLabels(t *testing.T) {
	h := New(testDB(t), Config{SnapshotID: "snap-a"}).Router()
	valid := httptest.NewRecorder()
	h.ServeHTTP(valid, httptest.NewRequest("GET", "/api/v1/overview?shelf=Want%20to%20Read", nil))
	if valid.Code != 200 {
		t.Fatalf("valid shelf filter status=%d body=%s", valid.Code, valid.Body.String())
	}
	invalid := httptest.NewRecorder()
	h.ServeHTTP(invalid, httptest.NewRequest("GET", "/api/v1/overview?shelf=Unknown", nil))
	if invalid.Code != 400 {
		t.Fatalf("invalid shelf filter status=%d", invalid.Code)
	}
}

func TestExportUsesItsConfiguredHigherLimit(t *testing.T) {
	h := New(testDB(t), Config{SnapshotID: "snap-a", MaxLimit: 50, ExportMaxRows: 600}).Router()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/export?snapshot_id=snap-a&limit=501&format=csv", nil))
	if w.Code != 200 {
		t.Fatalf("export status=%d body=%s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Fatalf("export content type=%q", got)
	}
}
