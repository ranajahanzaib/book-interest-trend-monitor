package ingest

import (
	"strings"
	"testing"
)

func TestParseRatingsValidZeroAndOptionalEdition(t *testing.T) {
	input := "/works/OL12W\t\\N\t0\t2024-02-29\n/works/OL13W\t/books/OL44M\t5\t2025-01-30\n"
	var got []Rating
	stats, err := ParseRatings(strings.NewReader(input), 0, func(v Rating) error { got = append(got, v); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if stats.RowsAccepted != 2 || stats.RowsRejected != 0 {
		t.Fatalf("stats=%+v", stats)
	}
	if got[0].Value != 0 || got[0].EditionID != nil || got[0].WorkID != "OL12W" {
		t.Fatalf("first row=%+v", got[0])
	}
	if got[1].EditionID == nil || *got[1].EditionID != "OL44M" {
		t.Fatalf("second row=%+v", got[1])
	}
}

func TestParseRatingsRejectsIdentifiersDatesAndRatings(t *testing.T) {
	input := "/works/nopeW\t\\N\t2\t2024-01-01\n/works/OL1W\t/books/OL1M\t6\t2024-01-01\n/works/OL2W\t\\N\t3\t2024-02-30\n/works/OL3W\t/books/not-an-edition\t3\t2024-01-01\n"
	stats, err := ParseRatings(strings.NewReader(input), 0, func(Rating) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if stats.RowsRejected != 4 {
		t.Fatalf("stats=%+v", stats)
	}
}

func TestParseShelfEntriesQuotesAndTabDelimitedFields(t *testing.T) {
	input := "\"/works/OL12W\"\t\\N\t\"Want to Read\"\t2024-06-01\n/works/OL14W\t/books/OL55M\tAlready Read\t2024-06-02\n"
	var got []ShelfEntry
	stats, err := ParseShelfEntries(strings.NewReader(input), 0, func(v ShelfEntry) error { got = append(got, v); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if stats.RowsAccepted != 2 || got[0].Shelf != "Want to Read" {
		t.Fatalf("stats=%+v rows=%+v", stats, got)
	}
}

func TestParseShelfEntriesRejectsUnknownShelfAndTruncates(t *testing.T) {
	input := "/works/OL1W\t\\N\tNew Shelf\t2024-01-01\n/works/OL2W\t\\N\tAlready Read\t2024-01-01\n/works/OL3W\t\\N\tWant to Read\t2024-01-01\n"
	var got []ShelfEntry
	stats, err := ParseShelfEntries(strings.NewReader(input), 1, func(v ShelfEntry) error { got = append(got, v); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if stats.RowsSeen != 2 || stats.RowsAccepted != 1 || stats.RowsRejected != 1 || !stats.Truncated || len(got) != 1 {
		t.Fatalf("stats=%+v", stats)
	}
}

func TestParseTsvRejectsWrongColumnCount(t *testing.T) {
	stats, err := ParseRatings(strings.NewReader("/works/OL1W\t\\N\t4\n"), 0, func(Rating) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if stats.RejectReasons["wrong_field_count"] != 1 {
		t.Fatalf("stats=%+v", stats)
	}
}

func TestParseWorksAndAuthors(t *testing.T) {
	worksInput := "/type/work\t/works/OL1W\t1\t2024-01-01\t{\"title\":\"Dune\",\"subjects\":[\"Science Fiction\",\"Classics\"],\"covers\":[-1,12345],\"authors\":[{\"author\":{\"key\":\"/authors/OL10A\"}}]}\n" +
		"/type/work\t/works/bad\t1\t2024-01-01\t{\"title\":\"Bad\"}\n" +
		"/type/work\t/works/OL2W\t1\t2024-01-01\tnot-json\n"
	var works []WorkMeta
	wStats, err := ParseWorks(strings.NewReader(worksInput), 0, func(w WorkMeta) error {
		works = append(works, w)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if wStats.RowsAccepted != 1 || wStats.RowsRejected != 2 || len(works) != 1 {
		t.Fatalf("unexpected work stats=%+v works=%+v", wStats, works)
	}
	if works[0].WorkID != "OL1W" || works[0].Title != "Dune" || *works[0].CoverID != 12345 || len(works[0].AuthorIDs) != 1 || len(works[0].Subjects) != 2 {
		t.Fatalf("unexpected work parsed: %+v", works[0])
	}

	authorsInput := "/type/author\t/authors/OL10A\t1\t2024-01-01\t{\"name\":\"Frank Herbert\"}\n" +
		"/type/author\t/authors/OL11A\t1\t2024-01-01\t{\"name\":\"\"}\n"
	var authors []AuthorMeta
	aStats, err := ParseAuthors(strings.NewReader(authorsInput), 0, func(a AuthorMeta) error {
		authors = append(authors, a)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if aStats.RowsAccepted != 1 || aStats.RowsRejected != 1 || len(authors) != 1 || authors[0].Name != "Frank Herbert" {
		t.Fatalf("unexpected author stats=%+v authors=%+v", aStats, authors)
	}
}
