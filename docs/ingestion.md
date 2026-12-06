# Ingestion

## Sample workflow

`make download-sample` resolves the official Open Library latest rating and reading-log URLs, verifies both resolve to the same monthly dump, then streams and parses the first 1,000 valid rows from each gzip file. It writes normalized CSV and a JSON manifest under `data/ingest/<snapshot-id>/`. It does not store or retain the compressed source archives. The manifest records pinned source URLs, hashes of the compressed byte prefixes read, byte counts, parse/reject counts, snapshot date, and the explicit prefix-sample flag.

This is a software fixture only. The upstream files are not ordered as a statistical sample; the importer stops after its row limit. The UI and API return a `sample_prefix_nonrepresentative` warning.

`make ingest-sample` runs the sample download if needed, then builds the DuckDB warehouse generation. `make download` reads complete rating and shelf dumps. `make ingest` builds the latest imported snapshot.

## Transfer and publication safeguards

- The downloader defaults to sample mode. Its default record limit is 1,000 accepted rows per signal.
- Every run takes a cumulative compressed byte budget. The hard maximum is 5 GiB; the sample command uses a 50 MiB ceiling. Full mode checks advertised file sizes before reading and still wraps responses in a limited reader.
- Only HTTPS requests to Open Library and redirects to Open Library / Internet Archive hosts are allowed.
- The two source URLs must resolve to the same snapshot date. Snapshot IDs and output paths are validated; user-controlled values never become SQL identifiers.
- Parsing is streaming. Rating values must be 0–5; dates must be valid ISO dates; work/edition IDs must match Open Library key forms; shelf categories are allowlisted.
- Invalid source records are counted and reported. A source read/decompression error aborts the staging run.
- Normalized data and manifests are written to a temporary directory and renamed only after validation. The DuckDB builder writes an immutable versioned generation and updates `data/warehouse/CURRENT` atomically after the views validate.
- The API resolves `CURRENT` at startup and opens that generation read-only. Restart the API after publishing to move it to a new generation; existing API processes keep using their open generation.
- Previous database generations remain available for manual rollback. A failed build does not mutate the active generation.

Keep `data/` private and out of version control. The source dump records are public and omit patron names, but do not add account identifiers or attempt re-identification.
