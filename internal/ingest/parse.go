package ingest

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Rating struct {
	WorkID    string
	EditionID *string
	Value     int
	Date      string
}
type ShelfEntry struct {
	WorkID    string
	EditionID *string
	Shelf     string
	Date      string
}
type WorkMeta struct {
	WorkID    string
	Title     string
	AuthorIDs []string
	Subjects  []string
	CoverID   *int64
}
type AuthorMeta struct {
	AuthorID string
	Name     string
}
type ParseStats struct {
	RowsSeen      int64            `json:"rows_seen"`
	RowsAccepted  int64            `json:"rows_accepted"`
	RowsRejected  int64            `json:"rows_rejected"`
	RejectReasons map[string]int64 `json:"reject_reasons"`
	Truncated     bool             `json:"truncated"`
}

var workKeyPattern = regexp.MustCompile(`^/works/(OL[0-9]+W)$`)
var authorKeyPattern = regexp.MustCompile(`^/authors/(OL[0-9]+A)$`)
var editionKeyPattern = regexp.MustCompile(`^/books/(OL[0-9]+M)$`)
var shelves = map[string]bool{"Want to Read": true, "Currently Reading": true, "Already Read": true, "Stopped Reading": true}

func ParseRatings(r io.Reader, limit int64, emit func(Rating) error) (ParseStats, error) {
	return parseTSV(r, limit, func(row []string) (any, string) {
		work, ok := parseWork(row[0])
		if !ok {
			return nil, "invalid_work_id"
		}
		edition, ok := parseEdition(row[1])
		if !ok {
			return nil, "invalid_edition_id"
		}
		n, err := strconv.Atoi(row[2])
		if err != nil || n < 0 || n > 5 {
			return nil, "invalid_rating"
		}
		if !validDate(row[3]) {
			return nil, "invalid_date"
		}
		return Rating{WorkID: work, EditionID: edition, Value: n, Date: row[3]}, ""
	}, func(v any) error { return emit(v.(Rating)) })
}
func ParseShelfEntries(r io.Reader, limit int64, emit func(ShelfEntry) error) (ParseStats, error) {
	return parseTSV(r, limit, func(row []string) (any, string) {
		work, ok := parseWork(row[0])
		if !ok {
			return nil, "invalid_work_id"
		}
		edition, ok := parseEdition(row[1])
		if !ok {
			return nil, "invalid_edition_id"
		}
		if !shelves[row[2]] {
			return nil, "unexpected_shelf"
		}
		if !validDate(row[3]) {
			return nil, "invalid_date"
		}
		return ShelfEntry{WorkID: work, EditionID: edition, Shelf: row[2], Date: row[3]}, ""
	}, func(v any) error { return emit(v.(ShelfEntry)) })
}

// ParseWorks stream-parses Open Library 5-column TSV work dumps.
func ParseWorks(r io.Reader, limit int64, emit func(WorkMeta) error) (ParseStats, error) {
	return parseCatalogTSV(r, limit, func(row []string) (any, string) {
		m := workKeyPattern.FindStringSubmatch(strings.TrimSpace(row[1]))
		if len(m) != 2 {
			return nil, "invalid_work_id"
		}
		var payload struct {
			Title    string   `json:"title"`
			Subjects []string `json:"subjects"`
			Covers   []int64  `json:"covers"`
			Authors  []struct {
				Author struct {
					Key string `json:"key"`
				} `json:"author"`
			} `json:"authors"`
		}
		if err := json.Unmarshal([]byte(row[4]), &payload); err != nil {
			return nil, "invalid_json"
		}
		title := strings.TrimSpace(payload.Title)
		if title == "" {
			return nil, "missing_title"
		}
		var authorIDs []string
		for _, a := range payload.Authors {
			if am := authorKeyPattern.FindStringSubmatch(strings.TrimSpace(a.Author.Key)); len(am) == 2 {
				authorIDs = append(authorIDs, am[1])
			}
		}
		var subjects []string
		for _, s := range payload.Subjects {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				subjects = append(subjects, trimmed)
			}
		}
		var coverID *int64
		for _, c := range payload.Covers {
			if c > 0 {
				v := c
				coverID = &v
				break
			}
		}
		return WorkMeta{WorkID: m[1], Title: title, AuthorIDs: authorIDs, Subjects: subjects, CoverID: coverID}, ""
	}, func(v any) error { return emit(v.(WorkMeta)) })
}

// ParseAuthors stream-parses Open Library 5-column TSV author dumps.
func ParseAuthors(r io.Reader, limit int64, emit func(AuthorMeta) error) (ParseStats, error) {
	return parseCatalogTSV(r, limit, func(row []string) (any, string) {
		m := authorKeyPattern.FindStringSubmatch(strings.TrimSpace(row[1]))
		if len(m) != 2 {
			return nil, "invalid_author_id"
		}
		var payload struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal([]byte(row[4]), &payload); err != nil {
			return nil, "invalid_json"
		}
		name := strings.TrimSpace(payload.Name)
		if name == "" {
			return nil, "missing_name"
		}
		return AuthorMeta{AuthorID: m[1], Name: name}, ""
	}, func(v any) error { return emit(v.(AuthorMeta)) })
}

func parseCatalogTSV(r io.Reader, limit int64, decode func([]string) (any, string), emit func(any) error) (ParseStats, error) {
	stats := ParseStats{RejectReasons: map[string]int64{}}
	c := csv.NewReader(r)
	c.Comma = '\t'
	c.FieldsPerRecord = 5
	c.LazyQuotes = true
	c.ReuseRecord = false
	for {
		row, err := c.Read()
		if err == io.EOF {
			return stats, nil
		}
		stats.RowsSeen++
		if err != nil {
			var parseErr *csv.ParseError
			if errors.As(parseErr, &parseErr) || errors.Is(err, csv.ErrFieldCount) {
				stats.RowsRejected++
				stats.RejectReasons["malformed_tsv"]++
				continue
			}
			return stats, fmt.Errorf("read catalog tsv: %w", err)
		}
		item, reason := decode(row)
		if reason != "" {
			stats.RowsRejected++
			stats.RejectReasons[reason]++
			continue
		}
		if err := emit(item); err != nil {
			return stats, err
		}
		stats.RowsAccepted++
		if limit > 0 && stats.RowsAccepted >= limit {
			stats.Truncated = true
			return stats, nil
		}
	}
}
func parseTSV(r io.Reader, limit int64, decode func([]string) (any, string), emit func(any) error) (ParseStats, error) {
	stats := ParseStats{RejectReasons: map[string]int64{}}
	c := csv.NewReader(r)
	c.Comma = '\t'
	c.FieldsPerRecord = 4
	c.ReuseRecord = false
	for {
		row, err := c.Read()
		if err == io.EOF {
			return stats, nil
		}
		stats.RowsSeen++
		if err != nil {
			var parseErr *csv.ParseError
			if !errors.As(err, &parseErr) || errors.Is(parseErr.Err, io.ErrUnexpectedEOF) {
				return stats, fmt.Errorf("read source row %d: %w", stats.RowsSeen, err)
			}
			stats.RowsRejected++
			reason := "malformed_row"
			if errors.Is(parseErr.Err, csv.ErrFieldCount) || strings.Contains(err.Error(), "wrong number of fields") {
				reason = "wrong_field_count"
			}
			stats.RejectReasons[reason]++
			continue
		}
		v, reason := decode(row)
		if reason != "" {
			stats.RowsRejected++
			stats.RejectReasons[reason]++
			continue
		}
		if err := emit(v); err != nil {
			return stats, fmt.Errorf("emit row %d: %w", stats.RowsSeen, err)
		}
		stats.RowsAccepted++
		if limit > 0 && stats.RowsAccepted >= limit {
			stats.Truncated = true
			return stats, nil
		}
	}
}
func parseWork(v string) (string, bool) {
	m := workKeyPattern.FindStringSubmatch(v)
	if len(m) != 2 {
		return "", false
	}
	return m[1], true
}
func parseEdition(v string) (*string, bool) {
	if v == `\N` || v == "" {
		return nil, true
	}
	m := editionKeyPattern.FindStringSubmatch(v)
	if len(m) != 2 {
		return nil, false
	}
	return &m[1], true
}
func validDate(v string) bool { _, err := time.Parse("2006-01-02", v); return err == nil }
