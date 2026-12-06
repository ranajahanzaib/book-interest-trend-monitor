package ingest

import (
	"encoding/csv"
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
type ParseStats struct {
	RowsSeen      int64            `json:"rows_seen"`
	RowsAccepted  int64            `json:"rows_accepted"`
	RowsRejected  int64            `json:"rows_rejected"`
	RejectReasons map[string]int64 `json:"reject_reasons"`
	Truncated     bool             `json:"truncated"`
}

var workKeyPattern = regexp.MustCompile(`^/works/(OL[0-9]+W)$`)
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
