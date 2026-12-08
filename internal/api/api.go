package api

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

type Config struct {
	SnapshotID     string
	QueryTimeout   time.Duration
	MaxLimit       int
	ExportMaxRows  int
	AllowedOrigins []string
}

type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}
type ErrorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}
type Metadata struct {
	SnapshotID       string            `json:"snapshot_id"`
	Filters          map[string]string `json:"filters"`
	MetricDefinition string            `json:"metric_definition"`
	ObservationCount int               `json:"observation_count"`
	Interval         string            `json:"interval"`
	Normalization    string            `json:"normalization"`
	Coverage         *float64          `json:"coverage"`
	Warnings         []string          `json:"warnings"`
	HasMore          bool              `json:"has_more"`
	NextCursor       string            `json:"next_cursor,omitempty"`
}
type Response struct {
	Data     any      `json:"data"`
	Metadata Metadata `json:"metadata"`
}

// AnalyticalRecord represents a typed time-series or dimensional observation row.
type AnalyticalRecord struct {
	SnapshotID       string   `json:"snapshot_id"`
	Date             *string  `json:"date"`
	WorkID           *string  `json:"work_id"`
	SubjectID        *string  `json:"subject_id"`
	Shelf            *string  `json:"shelf"`
	Metric           string   `json:"metric"`
	Normalization    string   `json:"normalization"`
	Attribution      *string  `json:"attribution"`
	Interval         string   `json:"interval"`
	ComparisonPeriod *string  `json:"comparison_period"`
	ObservationCount int64    `json:"observation_count"`
	AnomalyID        *string  `json:"anomaly_id"`
	SearchText       *string  `json:"search_text"`
	Value            *float64 `json:"value"`
}

// WorkSummaryRecord represents a typed per-work aggregate row.
type WorkSummaryRecord struct {
	SnapshotID       string   `json:"snapshot_id"`
	WorkID           string   `json:"work_id"`
	ObservationCount int64    `json:"observation_count"`
	RatingMean       *float64 `json:"rating_mean"`
	RatingCount      *int64   `json:"rating_count"`
	ShelfCount       *int64   `json:"shelf_count"`
}

// SnapshotRecord represents a typed dataset snapshot catalog entry.
type SnapshotRecord struct {
	SnapshotID   string  `json:"snapshot_id"`
	Date         *string `json:"date"`
	Mode         string  `json:"mode"`
	SamplePrefix bool    `json:"sample_prefix"`
	Warning      *string `json:"warning"`
}

type API struct {
	dbMu    sync.RWMutex
	db      *sql.DB
	cfg     Config
	views   map[string]string
	cacheMu sync.Mutex
	cache   map[string]cacheEntry
}
type cacheEntry struct {
	body    []byte
	expires time.Time
}
type endpoint struct {
	Path        string `json:"path"`
	View        string `json:"view"`
	Description string `json:"description"`
}

var endpoints = []endpoint{
	{"/api/v1/overview", "api_overview", "Dashboard metrics"}, {"/api/v1/activity", "api_activity", "Historical activity"},
	{"/api/v1/trends", "api_trends", "Trend analytics"}, {"/api/v1/works", "api_works", "Search and rank works"},
	{"/api/v1/works/{id}", "api_work", "Work metadata"}, {"/api/v1/works/{id}/activity", "api_work_activity", "Work activity"},
	{"/api/v1/works/{id}/ratings", "api_work_ratings", "Work rating analytics"}, {"/api/v1/works/{id}/shelves", "api_work_shelves", "Work shelf analytics"},
	{"/api/v1/subjects", "api_subjects", "Subject discovery"}, {"/api/v1/subjects/{id}", "api_subject", "Subject details"},
	{"/api/v1/subjects/{id}/activity", "api_subject_activity", "Subject activity"}, {"/api/v1/subjects/{id}/works", "api_subject_works", "Associated works"},
	{"/api/v1/ratings/distribution", "api_rating_distribution", "Rating distribution"}, {"/api/v1/ratings/history", "api_rating_history", "Historical ratings"},
	{"/api/v1/shelves/composition", "api_shelf_composition", "Shelf composition"}, {"/api/v1/anomalies", "api_anomalies", "Detected anomalies"},
	{"/api/v1/anomalies/{id}", "api_anomaly", "Anomaly details"}, {"/api/v1/seasonality", "api_seasonality", "Seasonal analytics"},
	{"/api/v1/compare", "api_compare", "Comparative analytics"}, {"/api/v1/snapshots", "api_snapshots", "Available snapshots"},
	{"/api/v1/snapshots/compare", "api_snapshot_compare", "Snapshot differences"}, {"/api/v1/datasets", "api_datasets", "Dataset metadata"},
	{"/api/v1/datasets/health", "api_dataset_health", "Data quality"}, {"/api/v1/search", "api_search", "Global search"}, {"/api/v1/export", "api_export", "Bounded data export"},
}
var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

func New(db *sql.DB, cfg Config) *API {
	if cfg.SnapshotID == "" {
		cfg.SnapshotID = "published"
	}
	if cfg.QueryTimeout <= 0 {
		cfg.QueryTimeout = 8 * time.Second
	}
	if cfg.MaxLimit <= 0 || cfg.MaxLimit > 500 {
		cfg.MaxLimit = 200
	}
	if cfg.ExportMaxRows <= 0 || cfg.ExportMaxRows > 10000 {
		cfg.ExportMaxRows = 5000
	}
	return &API{db: db, cfg: cfg, cache: map[string]cacheEntry{}, views: map[string]string{"overview": "api_overview", "activity": "api_activity", "trends": "api_trends", "works": "api_works", "work": "api_work", "work_activity": "api_work_activity", "work_ratings": "api_work_ratings", "work_shelves": "api_work_shelves", "subjects": "api_subjects", "subject": "api_subject", "subject_activity": "api_subject_activity", "subject_works": "api_subject_works", "rating_distribution": "api_rating_distribution", "rating_history": "api_rating_history", "shelf_composition": "api_shelf_composition", "anomalies": "api_anomalies", "anomaly": "api_anomaly", "seasonality": "api_seasonality", "compare": "api_compare", "snapshots": "api_snapshots", "snapshot_compare": "api_snapshot_compare", "datasets": "api_datasets", "dataset_health": "api_dataset_health", "search": "api_search", "export": "api_export"}}
}

// SwapDB atomically replaces the active warehouse connection and snapshot ID,
// invalidating all cached analytical responses, and returns the previous *sql.DB.
func (a *API) SwapDB(db *sql.DB, snapshotID string) *sql.DB {
	a.dbMu.Lock()
	old := a.db
	a.db = db
	if snapshotID != "" {
		a.cfg.SnapshotID = snapshotID
	}
	a.dbMu.Unlock()

	a.cacheMu.Lock()
	a.cache = map[string]cacheEntry{}
	a.cacheMu.Unlock()
	return old
}

func (a *API) currentDB() (*sql.DB, string) {
	a.dbMu.RLock()
	defer a.dbMu.RUnlock()
	return a.db, a.cfg.SnapshotID
}

func (a *API) cached(key string) ([]byte, bool) {
	a.cacheMu.Lock()
	defer a.cacheMu.Unlock()
	entry, ok := a.cache[key]
	if !ok {
		return nil, false
	}
	if time.Now().After(entry.expires) {
		delete(a.cache, key)
		return nil, false
	}
	return append([]byte(nil), entry.body...), true
}

func (a *API) cacheResponse(key string, body []byte) {
	if len(body) > 2<<20 {
		return
	}
	a.cacheMu.Lock()
	defer a.cacheMu.Unlock()
	now := time.Now()
	for k, entry := range a.cache {
		if now.After(entry.expires) {
			delete(a.cache, k)
		}
	}
	if len(a.cache) >= 256 {
		oldestKey := ""
		var oldest time.Time
		for k, entry := range a.cache {
			if oldestKey == "" || entry.expires.Before(oldest) {
				oldestKey, oldest = k, entry.expires
			}
		}
		delete(a.cache, oldestKey)
	}
	a.cache[key] = cacheEntry{body: append([]byte(nil), body...), expires: now.Add(30 * time.Second)}
}

func (a *API) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(RequestID, Recover, SecurityHeaders, AccessLog, a.cors, RateLimit(120, time.Minute), BodyLimit(1<<20))
	r.Get("/healthz", a.health)
	r.Get("/readyz", a.ready)
	r.Get("/api/v1/", a.index)
	r.Get("/api/v1/openapi.json", a.openapi)
	for _, e := range endpoints {
		view := strings.TrimPrefix(e.View, "api_")
		r.Get(e.Path, a.query(view, e.Description))
	}
	return r
}

func (a *API) cors(next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, origin := range a.cfg.AllowedOrigins {
		if strings.TrimSpace(origin) != "" {
			allowed[strings.TrimSpace(origin)] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if !allowed[origin] {
				writeError(w, r, 403, "origin_denied", "origin is not allowed")
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Accept, Content-Type, X-Request-ID")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]string{"status": "ok"})
}
func (a *API) ready(w http.ResponseWriter, r *http.Request) {
	db, _ := a.currentDB()
	if db == nil {
		writeError(w, r, 503, "not_ready", "analytical warehouse is not configured")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		writeError(w, r, 503, "not_ready", "analytical warehouse is unavailable")
		return
	}
	var snapshot string
	if err := db.QueryRowContext(ctx, "SELECT snapshot_id FROM api_snapshots LIMIT 1").Scan(&snapshot); err != nil || snapshot == "" {
		writeError(w, r, 503, "not_ready", "published analytical views are unavailable")
		return
	}
	writeJSON(w, 200, map[string]string{"status": "ready"})
}
func (a *API) index(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"service": "Book Interest Trend Monitor API", "version": "v1", "openapi": "/api/v1/openapi.json", "endpoints": endpoints})
}
func (a *API) openapi(w http.ResponseWriter, r *http.Request) {
	paths := map[string]any{}
	for _, e := range endpoints {
		paths[e.Path] = map[string]any{"get": map[string]any{
			"summary": e.Description, "parameters": commonParameters(),
			"responses": map[string]any{
				"200": map[string]any{"description": "Analytical response", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Response"}}}},
				"400": map[string]any{"description": "Invalid request"}, "503": map[string]any{"description": "Published dataset unavailable"},
			},
		}}
	}
	paths["/healthz"] = map[string]any{"get": map[string]any{"summary": "Liveness", "responses": map[string]any{"200": map[string]string{"description": "Healthy"}}}}
	paths["/readyz"] = map[string]any{"get": map[string]any{"summary": "Readiness", "responses": map[string]any{"200": map[string]string{"description": "Ready"}, "503": map[string]string{"description": "Not ready"}}}}
	metadataProperties := map[string]any{
		"snapshot_id": map[string]string{"type": "string"}, "filters": map[string]any{"type": "object", "additionalProperties": map[string]string{"type": "string"}},
		"metric_definition": map[string]string{"type": "string"}, "observation_count": map[string]string{"type": "integer"}, "interval": map[string]string{"type": "string"},
		"normalization": map[string]string{"type": "string"}, "coverage": map[string]any{"type": []string{"number", "null"}},
		"warnings": map[string]any{"type": "array", "items": map[string]string{"type": "string"}}, "has_more": map[string]string{"type": "boolean"}, "next_cursor": map[string]string{"type": "string"},
	}
	components := map[string]any{"schemas": map[string]any{
		"Response": map[string]any{"type": "object", "required": []string{"data", "metadata"}, "properties": map[string]any{"data": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/AnalyticalRecord"}}, "metadata": map[string]any{"$ref": "#/components/schemas/Metadata"}}},
		"Metadata": map[string]any{"type": "object", "required": []string{"snapshot_id", "filters", "metric_definition", "observation_count", "interval", "normalization", "coverage", "warnings", "has_more"}, "properties": metadataProperties},
		"AnalyticalRecord": map[string]any{"type": "object", "required": []string{"snapshot_id", "metric", "normalization", "interval", "observation_count"}, "properties": map[string]any{
			"snapshot_id": map[string]string{"type": "string"}, "date": map[string]any{"type": []string{"string", "null"}},
			"work_id": map[string]any{"type": []string{"string", "null"}}, "subject_id": map[string]any{"type": []string{"string", "null"}},
			"shelf": map[string]any{"type": []string{"string", "null"}}, "metric": map[string]string{"type": "string"},
			"normalization": map[string]string{"type": "string"}, "attribution": map[string]any{"type": []string{"string", "null"}},
			"interval": map[string]string{"type": "string"}, "comparison_period": map[string]any{"type": []string{"string", "null"}},
			"observation_count": map[string]string{"type": "integer"}, "anomaly_id": map[string]any{"type": []string{"string", "null"}},
			"search_text": map[string]any{"type": []string{"string", "null"}}, "value": map[string]any{"type": []string{"number", "null"}},
		}},
		"WorkSummaryRecord": map[string]any{"type": "object", "required": []string{"snapshot_id", "work_id", "observation_count"}, "properties": map[string]any{
			"snapshot_id": map[string]string{"type": "string"}, "work_id": map[string]string{"type": "string"},
			"observation_count": map[string]string{"type": "integer"}, "rating_mean": map[string]any{"type": []string{"number", "null"}},
			"rating_count": map[string]any{"type": []string{"integer", "null"}}, "shelf_count": map[string]any{"type": []string{"integer", "null"}},
		}},
		"SnapshotRecord": map[string]any{"type": "object", "required": []string{"snapshot_id", "mode", "sample_prefix"}, "properties": map[string]any{
			"snapshot_id": map[string]string{"type": "string"}, "date": map[string]any{"type": []string{"string", "null"}},
			"mode": map[string]string{"type": "string"}, "sample_prefix": map[string]string{"type": "boolean"},
			"warning": map[string]any{"type": []string{"string", "null"}},
		}},
		"ErrorResponse": map[string]any{"type": "object", "required": []string{"error"}, "properties": map[string]any{"error": map[string]any{"type": "object", "required": []string{"code", "message", "request_id"}, "properties": map[string]any{"code": map[string]string{"type": "string"}, "message": map[string]string{"type": "string"}, "request_id": map[string]string{"type": "string"}}}}},
	}}
	writeJSON(w, 200, map[string]any{"openapi": "3.1.0", "info": map[string]string{"title": "Book Interest Trend Monitor API", "version": "1.0.0"}, "paths": paths, "components": components})
}
func commonParameters() []any {
	names := []string{"start_date", "end_date", "snapshot_id", "interval", "work_id", "subject_id", "shelf", "metric", "normalization", "attribution", "minimum_records", "comparison_period", "sort", "cursor", "limit", "offset", "q", "format"}
	out := make([]any, 0, len(names))
	for _, n := range names {
		out = append(out, map[string]any{"name": n, "in": "query", "required": false, "schema": map[string]string{"type": "string"}})
	}
	return out
}

func (a *API) query(key, description string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		view, ok := a.views[key]
		if !ok {
			writeError(w, r, 404, "not_found", "endpoint not found")
			return
		}
		limitCap := a.cfg.MaxLimit
		if key == "export" {
			limitCap = a.cfg.ExportMaxRows
		}
		filters, limit, offset, err := parseQuery(r, limitCap)
		if err != nil {
			writeError(w, r, 400, "invalid_request", err.Error())
			return
		}
		if filters["q"] != "" && key != "search" {
			writeError(w, r, 400, "invalid_request", "q is only supported on /search")
			return
		}
		if key == "search" && filters["q"] == "" {
			writeError(w, r, 400, "invalid_request", "q is required on /search")
			return
		}
		if f := filters["format"]; f != "" && !strings.EqualFold(f, "json") && !strings.EqualFold(f, "csv") {
			writeError(w, r, 400, "invalid_request", "format must be json or csv")
			return
		}
		if filters["format"] != "" && key != "export" {
			writeError(w, r, 400, "invalid_request", "format is only supported on /export")
			return
		}
		if id := chi.URLParam(r, "id"); id != "" {
			if !identifier.MatchString(id) {
				writeError(w, r, 400, "invalid_request", "id contains invalid characters")
				return
			}
			switch {
			case strings.HasPrefix(key, "work"):
				filters["work_id"] = id
			case strings.HasPrefix(key, "subject"):
				filters["subject_id"] = id
			case key == "anomaly":
				filters["anomaly_id"] = id
			}
		}
		if sid := filters["snapshot_id"]; sid != "" && !identifier.MatchString(sid) {
			writeError(w, r, 400, "invalid_request", "snapshot_id contains invalid characters")
			return
		}
		if key == "export" && limit > a.cfg.ExportMaxRows {
			writeError(w, r, 400, "invalid_request", "export limit exceeds configured maximum")
			return
		}
		db, defaultSnapshot := a.currentDB()
		cacheKey := key + "|" + snapshot(filters, defaultSnapshot) + "|" + r.URL.Query().Encode()
		if key != "export" {
			if body, ok := a.cached(cacheKey); ok {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.Header().Set("X-Analytics-Cache", "HIT")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(body)
				return
			}
		}
		if db == nil {
			writeError(w, r, 503, "dataset_unavailable", "published analytical dataset is not configured")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), a.cfg.QueryTimeout)
		defer cancel()
		where := []string{"snapshot_id = ?"}
		args := []any{snapshot(filters, defaultSnapshot)}
		filterColumns := map[string]string{"work_id": "work_id", "subject_id": "subject_id", "shelf": "shelf", "metric": "metric", "attribution": "attribution", "anomaly_id": "anomaly_id"}
		for _, fk := range []string{"start_date", "end_date", "work_id", "subject_id", "shelf", "metric", "attribution", "anomaly_id"} {
			if v := filters[fk]; v != "" {
				switch fk {
				case "start_date":
					where = append(where, "date >= ?")
				case "end_date":
					where = append(where, "date <= ?")
				default:
					where = append(where, filterColumns[fk]+" = ?")
				}
				args = append(args, v)
			}
		}
		if v := filters["q"]; v != "" {
			where = append(where, "search_text ILIKE ?")
			args = append(args, "%"+strings.ReplaceAll(v, "%", "\\%")+"%")
		}
		if v := filters["minimum_records"]; v != "" {
			where = append(where, "observation_count >= ?")
			n, _ := strconv.Atoi(v)
			args = append(args, n)
		}
		order := defaultOrder(key)
		if v := filters["sort"]; v != "" {
			allowedSort := map[string]string{"date": "date ASC", "date_desc": "date DESC", "work_id": "work_id ASC", "work_id_desc": "work_id DESC", "metric": "metric ASC", "metric_desc": "metric DESC", "observation_count": "observation_count DESC", "observation_count_asc": "observation_count ASC", "rating": "rating ASC", "rating_desc": "rating DESC", "rating_count": "rating_count DESC", "rating_count_asc": "rating_count ASC", "rating_mean": "rating_mean DESC", "rating_mean_asc": "rating_mean ASC", "shelf_count": "shelf_count DESC", "shelf_count_asc": "shelf_count ASC", "value": "value DESC", "value_asc": "value ASC", "search_text": "search_text ASC"}
			columnOrder, ok := allowedSort[v]
			if !ok {
				writeError(w, r, 400, "invalid_request", "sort contains invalid characters")
				return
			}
			order = columnOrder + ",date NULLS LAST,work_id NULLS LAST,shelf NULLS LAST,metric"
		}
		args = append(args, limit+1, offset)
		query := "SELECT * FROM " + view + " WHERE " + strings.Join(where, " AND ") + " ORDER BY " + order + " LIMIT ? OFFSET ?"
		if key == "overview" {
			query = "SELECT snapshot_id,NULL::DATE AS date,NULL::VARCHAR AS work_id,NULL::VARCHAR AS subject_id,shelf,metric,normalization,attribution,'snapshot'::VARCHAR AS interval,comparison_period,sum(observation_count)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,NULL::VARCHAR AS search_text,CASE WHEN metric='rating' THEN sum(value*observation_count)/nullif(sum(observation_count),0) ELSE NULL END::DOUBLE AS value FROM api_overview WHERE " + strings.Join(where, " AND ") + " GROUP BY snapshot_id,shelf,metric,normalization,attribution,comparison_period ORDER BY metric,shelf LIMIT ? OFFSET ?"
		}
		if key == "works" {
			query = "SELECT snapshot_id,NULL::DATE AS date,work_id,NULL::VARCHAR AS subject_id,NULL::VARCHAR AS shelf,'work_summary'::VARCHAR AS metric,'raw'::VARCHAR AS normalization,NULL::VARCHAR AS attribution,'snapshot'::VARCHAR AS interval,NULL::VARCHAR AS comparison_period,sum(observation_count)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,work_id AS search_text,(sum(value*observation_count) FILTER(WHERE metric='rating')/nullif(sum(observation_count) FILTER(WHERE metric='rating'),0))::DOUBLE AS rating_mean,(sum(observation_count) FILTER(WHERE metric='rating'))::BIGINT AS rating_count,(sum(observation_count) FILTER(WHERE metric='shelf_entry'))::BIGINT AS shelf_count FROM api_work_activity WHERE " + strings.Join(where, " AND ") + " GROUP BY snapshot_id,work_id ORDER BY rating_count DESC NULLS LAST,shelf_count DESC NULLS LAST,work_id LIMIT ? OFFSET ?"
		}
		if key == "trends" || key == "activity" || key == "work_activity" {
			interval := filters["interval"]
			if interval == "" {
				interval = "day"
			}
			norm := filters["normalization"]
			if norm == "" {
				norm = "raw"
			}
			comp := filters["comparison_period"]
			dateExpr := "date"
			if interval == "week" {
				dateExpr = "date_trunc('week', date)::DATE"
			} else if interval == "month" {
				dateExpr = "date_trunc('month', date)::DATE"
			}
			workExpr := "NULL::VARCHAR AS work_id"
			workGroup := ""
			if key == "activity" || key == "work_activity" {
				workExpr = "work_id"
				workGroup = ",work_id"
			}
			valueExpr := "CASE WHEN metric='rating' THEN sum(value*observation_count)/nullif(sum(observation_count),0) ELSE NULL END::DOUBLE"
			if norm == "share" {
				valueExpr = "(sum(observation_count)::DOUBLE / nullif(sum(sum(observation_count)) OVER (PARTITION BY snapshot_id, metric), 0))::DOUBLE"
			} else if norm == "per_1k" {
				valueExpr = "((sum(observation_count)::DOUBLE * 1000.0) / nullif(sum(sum(observation_count)) OVER (PARTITION BY snapshot_id, metric), 0))::DOUBLE"
			}
			compSelect := "NULL::VARCHAR AS comparison_period"
			deltaSelect := ""
			if comp != "" {
				compSelect = fmt.Sprintf("'%s'::VARCHAR AS comparison_period", comp)
				deltaSelect = ",(sum(observation_count)::BIGINT - lag(sum(observation_count)::BIGINT) OVER (PARTITION BY snapshot_id, metric, shelf" + workGroup + " ORDER BY " + dateExpr + "))::BIGINT AS delta_observation_count"
			}
			query = fmt.Sprintf(
				"SELECT snapshot_id,%s AS date,%s,NULL::VARCHAR AS subject_id,shelf,metric,'%s'::VARCHAR AS normalization,attribution,'%s'::VARCHAR AS interval,%s,sum(observation_count)::BIGINT AS observation_count,NULL::VARCHAR AS anomaly_id,NULL::VARCHAR AS search_text,%s AS value%s FROM %s WHERE %s GROUP BY snapshot_id,%s%s,shelf,metric,attribution ORDER BY %s LIMIT ? OFFSET ?",
				dateExpr, workExpr, norm, interval, compSelect, valueExpr, deltaSelect, view, strings.Join(where, " AND "), dateExpr, workGroup, order,
			)
		}
		rows, e := db.QueryContext(ctx, query, args...)
		if e != nil {
			writeError(w, r, 503, "dataset_unavailable", "published analytical view is unavailable")
			return
		}
		defer rows.Close()
		data, hasMore, e := readRows(rows, limit)
		if e != nil {
			writeError(w, r, 503, "query_failed", "analytical query failed")
			return
		}
		meta := Metadata{
			SnapshotID:       snapshot(filters, defaultSnapshot),
			Filters:          filters,
			MetricDefinition: description,
			ObservationCount: observationCount(data),
			Interval:         "day",
			Normalization:    "raw",
			Coverage:         computeCoverage(data),
			Warnings:         []string{},
		}
		meta.HasMore = hasMore
		if hasMore {
			meta.NextCursor = strconv.Itoa(offset + len(data))
		}
		if strings.Contains(meta.SnapshotID, "-sample-") {
			meta.Warnings = append(meta.Warnings, "sample_prefix_nonrepresentative")
		}
		switch key {
		case "subjects", "subject", "subject_activity", "subject_works", "works", "work", "search":
			meta.Warnings = append(meta.Warnings, "work_catalog_metadata_not_imported")
		case "anomalies", "anomaly", "seasonality", "compare", "snapshot_compare":
			meta.Warnings = append(meta.Warnings, "analysis_requires_more_complete_snapshots")
		}
		if v := filters["interval"]; v != "" {
			meta.Interval = v
		}
		if v := filters["normalization"]; v != "" {
			meta.Normalization = v
		}
		if key == "export" {
			for _, row := range data {
				row["dataset_snapshot_id"] = meta.SnapshotID
				row["metric_definition"] = meta.MetricDefinition
				row["normalization_method"] = meta.Normalization
				row["filters_json"] = mustJSON(meta.Filters)
			}
			if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
				writeCSV(w, data)
				return
			}
			w.Header().Set("Content-Disposition", "attachment; filename=book-interest-export.json")
		}
		body, err := json.Marshal(Response{Data: data, Metadata: meta})
		if err != nil {
			writeError(w, r, 500, "serialization_failed", "response could not be encoded")
			return
		}
		body = append(body, '\n')
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if key != "export" {
			w.Header().Set("X-Analytics-Cache", "MISS")
			a.cacheResponse(cacheKey, body)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}
}
func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
func parseQuery(r *http.Request, max int) (map[string]string, int, int, error) {
	allowed := map[string]bool{}
	for _, p := range []string{"start_date", "end_date", "snapshot_id", "interval", "work_id", "subject_id", "shelf", "metric", "normalization", "attribution", "minimum_records", "comparison_period", "sort", "cursor", "limit", "offset", "format", "q"} {
		allowed[p] = true
	}
	filters := map[string]string{}
	for k, vs := range r.URL.Query() {
		if !allowed[k] {
			return nil, 0, 0, fmt.Errorf("unsupported query parameter: %s", k)
		}
		if len(vs) != 1 {
			return nil, 0, 0, fmt.Errorf("query parameter %s must appear once", k)
		}
		v := strings.TrimSpace(vs[0])
		if len(v) > 256 {
			return nil, 0, 0, fmt.Errorf("query parameter %s is too long", k)
		}
		if v != "" {
			filters[k] = v
		}
	}
	for _, k := range []string{"start_date", "end_date"} {
		if v := filters[k]; v != "" {
			if _, err := time.Parse("2006-01-02", v); err != nil {
				return nil, 0, 0, fmt.Errorf("%s must use YYYY-MM-DD", k)
			}
		}
	}
	if lo, hi := filters["start_date"], filters["end_date"]; lo != "" && hi != "" && lo > hi {
		return nil, 0, 0, errors.New("start_date must not be after end_date")
	}
	for _, k := range []string{"work_id", "subject_id", "snapshot_id"} {
		if v := filters[k]; v != "" && !identifier.MatchString(v) {
			return nil, 0, 0, fmt.Errorf("%s contains invalid characters", k)
		}
	}
	for _, k := range []string{"interval", "metric", "normalization", "attribution", "comparison_period", "sort", "format"} {
		if v := filters[k]; v != "" && !identifier.MatchString(v) {
			return nil, 0, 0, fmt.Errorf("%s contains invalid characters", k)
		}
	}
	if shelf := filters["shelf"]; shelf != "" {
		switch shelf {
		case "Want to Read", "Currently Reading", "Already Read", "Stopped Reading":
		default:
			return nil, 0, 0, errors.New("shelf must be a supported Open Library reading shelf")
		}
	}
	if interval := filters["interval"]; interval != "" {
		switch interval {
		case "day", "week", "month":
		default:
			return nil, 0, 0, errors.New("interval must be day, week, or month")
		}
	}
	if norm := filters["normalization"]; norm != "" {
		switch norm {
		case "raw", "share", "per_1k":
		default:
			return nil, 0, 0, errors.New("normalization must be raw, share, or per_1k")
		}
	}
	if comp := filters["comparison_period"]; comp != "" {
		switch comp {
		case "previous_period", "year_over_year":
		default:
			return nil, 0, 0, errors.New("comparison_period must be previous_period or year_over_year")
		}
	}
	limit := 100
	var err error
	if v := filters["limit"]; v != "" {
		limit, err = strconv.Atoi(v)
		if err != nil || limit < 1 || limit > max {
			return nil, 0, 0, fmt.Errorf("limit must be between 1 and %d", max)
		}
	}
	offset := 0
	if v := filters["offset"]; v != "" {
		offset, err = strconv.Atoi(v)
		if err != nil || offset < 0 || offset > 1000000 {
			return nil, 0, 0, errors.New("offset must be between 0 and 1000000")
		}
	}
	if v := filters["minimum_records"]; v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 0 || n > 1000000000 {
			return nil, 0, 0, errors.New("minimum_records must be a nonnegative integer")
		}
	}
	if v := filters["cursor"]; v != "" {
		if _, ok := filters["offset"]; ok {
			return nil, 0, 0, errors.New("cursor and offset cannot be combined")
		}
		offset, err = strconv.Atoi(v)
		if err != nil || offset < 0 || offset > 1000000 {
			return nil, 0, 0, errors.New("cursor must be a nonnegative offset up to 1000000")
		}
	}
	return filters, limit, offset, nil
}
func snapshot(f map[string]string, fallback string) string {
	if s := f["snapshot_id"]; s != "" {
		return s
	}
	return fallback
}
func defaultOrder(key string) string {
	switch key {
	case "works":
		return "rating_count DESC,shelf_count DESC,work_id ASC"
	case "rating_distribution", "work_ratings":
		return "rating ASC"
	case "shelf_composition", "work_shelves":
		return "observation_count DESC,shelf ASC"
	case "activity", "trends", "overview", "work_activity", "rating_history", "export":
		return "date ASC,work_id ASC,shelf ASC,metric ASC"
	default:
		return "date NULLS LAST,work_id NULLS LAST,shelf NULLS LAST,metric"
	}
}
func observationCount(rows []map[string]any) int {
	total := 0
	found := false
	for _, row := range rows {
		v, ok := row["observation_count"]
		if !ok || v == nil {
			continue
		}
		found = true
		switch n := v.(type) {
		case int:
			total += n
		case int8:
			total += int(n)
		case int16:
			total += int(n)
		case int32:
			total += int(n)
		case int64:
			total += int(n)
		case float32:
			total += int(n)
		case float64:
			total += int(n)
		}
	}
	if !found {
		return len(rows)
	}
	return total
}
func readRows(rows *sql.Rows, limit int) ([]map[string]any, bool, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, false, err
	}
	out := make([]map[string]any, 0, limit)
	hasMore := false
	for rows.Next() {
		if len(out) == limit {
			hasMore = true
			break
		}
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, false, err
		}
		row := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, ok := values[i].([]byte); ok {
				row[c] = string(b)
			} else {
				row[c] = values[i]
			}
		}
		out = append(out, row)
	}
	return out, hasMore, rows.Err()
}
func writeCSV(w http.ResponseWriter, rows []map[string]any) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=book-interest-export.csv")
	c := csv.NewWriter(w)
	if len(rows) == 0 {
		return
	}
	cols := make([]string, 0, len(rows[0]))
	for k := range rows[0] {
		cols = append(cols, k)
	} // stable header order
	for i := 0; i < len(cols); i++ {
		for j := i + 1; j < len(cols); j++ {
			if cols[j] < cols[i] {
				cols[i], cols[j] = cols[j], cols[i]
			}
		}
	}
	_ = c.Write(cols)
	for _, r := range rows {
		v := make([]string, len(cols))
		for i, k := range cols {
			if r[k] != nil {
				v[i] = fmt.Sprint(r[k])
			}
		}
		_ = c.Write(v)
	}
	c.Flush()
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, status, ErrorResponse{Error: ErrorBody{Code: code, Message: message, RequestID: RequestIDFrom(r.Context())}})
}

func computeCoverage(rows []map[string]any) *float64 {
	if len(rows) == 0 {
		v := 0.0
		return &v
	}
	covered := 0
	for _, row := range rows {
		if row["value"] != nil || row["rating_mean"] != nil || row["observation_count"] != nil {
			covered++
		}
	}
	v := float64(covered) / float64(len(rows))
	return &v
}
