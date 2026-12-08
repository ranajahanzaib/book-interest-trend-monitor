package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ranajahanzaib/book-interest-trend-monitor/internal/config"
	"github.com/ranajahanzaib/book-interest-trend-monitor/internal/ingest"
)

const (
	hardDownloadLimit  int64 = 5 * 1024 * 1024 * 1024
	userAgent                = "BookInterestTrendMonitor/0.1 (Open Library data import)"
	sourceRightsNotice       = "Open Library describes donated catalog data as public domain and requests CC0 for contributions; existing rights may vary. See https://openlibrary.org/developers/licensing and https://openlibrary.org/help/faq/using."
)

type source struct {
	name      string
	latestURL string
	headers   []string
}
type sourceManifest struct {
	Name      string            `json:"name"`
	URL       string            `json:"url"`
	BytesRead int64             `json:"bytes_read"`
	SHA256    string            `json:"sha256_prefix_or_file"`
	Complete  bool              `json:"complete"`
	Stats     ingest.ParseStats `json:"parse_stats"`
}
type manifest struct {
	SnapshotID           string           `json:"snapshot_id"`
	SourceSnapshotDate   string           `json:"source_snapshot_date"`
	Mode                 string           `json:"mode"`
	SamplePrefix         bool             `json:"sample_prefix"`
	RecordLimitPerSource int64            `json:"record_limit_per_source"`
	GeneratedAt          string           `json:"generated_at"`
	DownloadedBytes      int64            `json:"downloaded_bytes"`
	HardDownloadLimit    int64            `json:"hard_download_limit_bytes"`
	SourceRightsNotice   string           `json:"source_rights_notice"`
	Sources              []sourceManifest `json:"sources"`
}

func main() {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("ingestion failed", "error", r)
			os.Exit(1)
		}
	}()
	cfg, cfgErr := config.Load()
	if cfgErr != nil {
		fatal(cfgErr)
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel})))
	defaultLimit := int64(1000)
	if cfg.DatasetMode == "full" {
		defaultLimit = 0
	}
	limit := flag.Int64("limit", defaultLimit, "maximum accepted rows per source (0 reads full rating and shelf files)")
	maxBytes := flag.Int64("max-download-bytes", hardDownloadLimit, "cumulative compressed-byte ceiling; cannot exceed 5 GiB")
	outDir := flag.String("data-dir", cfg.DataDir, "root for imported files")
	includeCatalog := flag.Bool("include-catalog", false, "also stream-import Open Library works and authors catalog dumps")
	flag.Parse()
	if *limit < 0 {
		fatal(fmt.Errorf("limit cannot be negative"))
	}
	if *maxBytes <= 0 || *maxBytes > hardDownloadLimit {
		fatal(fmt.Errorf("max-download-bytes must be between 1 and %d", hardDownloadLimit))
	}
	client := &http.Client{Timeout: 30 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many source redirects")
		}
		host := req.URL.Hostname()
		if host != "openlibrary.org" && !strings.HasSuffix(host, ".openlibrary.org") && host != "archive.org" && !strings.HasSuffix(host, ".archive.org") && !strings.HasSuffix(host, ".us.archive.org") {
			return fmt.Errorf("redirect to untrusted host %q", host)
		}
		return nil
	}}
	ratings := source{name: "ratings", latestURL: "https://openlibrary.org/data/ol_dump_ratings_latest.txt.gz", headers: []string{"snapshot_id", "work_id", "edition_id", "rating", "date"}}
	shelf := source{name: "reading_log", latestURL: "https://openlibrary.org/data/ol_dump_reading-log_latest.txt.gz", headers: []string{"snapshot_id", "work_id", "edition_id", "shelf", "date"}}
	sources := []source{ratings, shelf}
	if *includeCatalog {
		sources = append(sources,
			source{name: "works", latestURL: "https://openlibrary.org/data/ol_dump_works_latest.txt.gz", headers: []string{"snapshot_id", "work_id", "title", "author_ids", "subjects", "cover_id"}},
			source{name: "authors", latestURL: "https://openlibrary.org/data/ol_dump_authors_latest.txt.gz", headers: []string{"snapshot_id", "author_id", "name"}},
		)
	}
	resolved, sourceDate, err := resolveSources(client, sources)
	if err != nil {
		fatal(err)
	}
	mode := "full"
	id := sourceDate
	if *limit > 0 {
		mode = "sample-prefix"
		id = fmt.Sprintf("%s-sample-%d", sourceDate, *limit)
	}
	stagingRoot := filepath.Join(*outDir, "ingest")
	if err := os.MkdirAll(stagingRoot, 0o755); err != nil {
		fatal(err)
	}
	finalDir := filepath.Join(stagingRoot, id)
	if info, err := os.Stat(finalDir); err == nil {
		if !info.IsDir() {
			fatal(fmt.Errorf("snapshot path is not a directory: %s", finalDir))
		}
		var prior manifest
		data, e := os.ReadFile(filepath.Join(finalDir, "manifest.json"))
		if e != nil {
			fatal(e)
		}
		if e = json.Unmarshal(data, &prior); e != nil {
			fatal(e)
		}
		if prior.SnapshotID != id || prior.SourceSnapshotDate != sourceDate || prior.RecordLimitPerSource != *limit {
			fatal(fmt.Errorf("existing snapshot directory has a conflicting manifest: %s", finalDir))
		}
		fmt.Printf("Snapshot %s is already imported at %s (%d compressed bytes); no download repeated.\n", id, finalDir, prior.DownloadedBytes)
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		fatal(err)
	}
	tmpDir, err := os.MkdirTemp(stagingRoot, ".staging-")
	if err != nil {
		fatal(err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(tmpDir)
		}
	}()
	remaining := *maxBytes
	results := make([]sourceManifest, 0, len(resolved))
	var total int64
	for i, item := range resolved {
		if remaining <= 0 {
			fatal(errors.New("cumulative source download byte ceiling exhausted"))
		}
		rows, err := writeSource(client, item.source, item.url, id, *limit, remaining, tmpDir)
		if err != nil {
			fatal(fmt.Errorf("import %s: %w", item.source.name, err))
		}
		remaining -= rows.BytesRead
		total += rows.BytesRead
		results = append(results, rows)
		slog.Info("source imported", "source", item.source.name, "accepted", rows.Stats.RowsAccepted, "rejected", rows.Stats.RowsRejected, "downloaded_bytes", rows.BytesRead, "complete", rows.Complete)
		if i+1 < len(resolved) {
			time.Sleep(400 * time.Millisecond)
		}
	}
	if total > *maxBytes || total > hardDownloadLimit {
		fatal(fmt.Errorf("internal transfer limit exceeded: %d bytes", total))
	}
	m := manifest{SnapshotID: id, SourceSnapshotDate: sourceDate, Mode: mode, SamplePrefix: *limit > 0, RecordLimitPerSource: *limit, GeneratedAt: time.Now().UTC().Format(time.RFC3339), DownloadedBytes: total, HardDownloadLimit: hardDownloadLimit, SourceRightsNotice: sourceRightsNotice, Sources: results}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "manifest.json"), append(b, '\n'), 0o644); err != nil {
		fatal(err)
	}
	if err := os.Rename(tmpDir, finalDir); err != nil {
		fatal(err)
	}
	keep = true
	fmt.Printf("Imported %s (%d bytes) to %s\n", id, total, finalDir)
	if *limit > 0 {
		fmt.Println("SAMPLE ONLY: this is a prefix of each dump, not a representative sample. Do not interpret its counts as population estimates.")
	}
}

type resolvedSource struct {
	source source
	url    string
}

var dumpDate = regexp.MustCompile(`ol_dump_(?:ratings|reading-log|works|authors)_([0-9]{4}-[0-9]{2}-[0-9]{2})\.txt\.gz$`)

func resolveSources(client *http.Client, sources []source) ([]resolvedSource, string, error) {
	out := make([]resolvedSource, 0, len(sources))
	date := ""
	for _, src := range sources {
		req, err := http.NewRequest(http.MethodHead, src.latestURL, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("User-Agent", userAgent)
		resp, err := client.Do(req)
		if err != nil {
			return nil, "", err
		}
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, "", fmt.Errorf("source metadata for %s returned HTTP %d", src.name, resp.StatusCode)
		}
		matches := dumpDate.FindStringSubmatch(filepath.Base(resp.Request.URL.Path))
		if len(matches) != 2 {
			return nil, "", fmt.Errorf("could not identify monthly snapshot from resolved URL %s", resp.Request.URL)
		}
		if date != "" && date != matches[1] {
			return nil, "", fmt.Errorf("source snapshots differ: %s and %s", date, matches[1])
		}
		date = matches[1]
		out = append(out, resolvedSource{source: src, url: resp.Request.URL.String()})
	}
	return out, date, nil
}

type countHashReader struct {
	r io.Reader
	n int64
	h hash.Hash
}

func (c *countHashReader) Read(p []byte) (int, error) {
	n, e := c.r.Read(p)
	if n > 0 {
		c.n += int64(n)
		_, _ = c.h.Write(p[:n])
	}
	return n, e
}
func writeSource(client *http.Client, src source, downloadURL, snapshotID string, limit, maxBytes int64, dir string) (sourceManifest, error) {
	result := sourceManifest{Name: src.name, URL: downloadURL}
	req, err := http.NewRequest(http.MethodGet, downloadURL, nil)
	if err != nil {
		return result, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("source returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBytes && limit == 0 {
		return result, fmt.Errorf("full file Content-Length %d exceeds remaining transfer budget %d", resp.ContentLength, maxBytes)
	}
	limited := &io.LimitedReader{R: resp.Body, N: maxBytes}
	counted := &countHashReader{r: limited, h: sha256.New()}
	gz, err := gzip.NewReader(counted)
	if err != nil {
		return result, err
	}
	defer gz.Close()
	name := src.name + ".csv"
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return result, err
	}
	w := csv.NewWriter(f)
	if err := w.Write(src.headers); err != nil {
		f.Close()
		return result, err
	}
	emit := func(fields []string) error { fields[0] = snapshotID; return w.Write(fields) }
	var stats ingest.ParseStats
	switch src.name {
	case "ratings":
		stats, err = ingest.ParseRatings(gz, limit, func(v ingest.Rating) error {
			edition := ""
			if v.EditionID != nil {
				edition = *v.EditionID
			}
			return emit([]string{"", v.WorkID, edition, strconv.Itoa(v.Value), v.Date})
		})
	case "reading_log":
		stats, err = ingest.ParseShelfEntries(gz, limit, func(v ingest.ShelfEntry) error {
			edition := ""
			if v.EditionID != nil {
				edition = *v.EditionID
			}
			return emit([]string{"", v.WorkID, edition, v.Shelf, v.Date})
		})
	case "works":
		stats, err = ingest.ParseWorks(gz, limit, func(v ingest.WorkMeta) error {
			cover := ""
			if v.CoverID != nil {
				cover = strconv.FormatInt(*v.CoverID, 10)
			}
			return emit([]string{"", v.WorkID, v.Title, strings.Join(v.AuthorIDs, "|"), strings.Join(v.Subjects, "|"), cover})
		})
	case "authors":
		stats, err = ingest.ParseAuthors(gz, limit, func(v ingest.AuthorMeta) error {
			return emit([]string{"", v.AuthorID, v.Name})
		})
	default:
		err = fmt.Errorf("unsupported source %q", src.name)
	}
	w.Flush()
	if writeErr := w.Error(); err == nil {
		err = writeErr
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		if limited.N == 0 {
			return result, fmt.Errorf("%w (download limit reached at %d bytes)", err, maxBytes)
		}
		return result, err
	}
	result.BytesRead = counted.n
	result.SHA256 = hex.EncodeToString(counted.h.Sum(nil))
	result.Stats = stats
	result.Complete = !stats.Truncated
	return result, nil
}
func fatal(err error) { panic(err) }
