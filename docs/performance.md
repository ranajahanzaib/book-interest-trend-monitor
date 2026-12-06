# Performance

## Implemented controls

- DuckDB query and ingestion memory/thread limits are configurable.
- Warehouse builds use a private spill directory and immutable generations.
- Rating, reading-log, daily activity, and per-work aggregates are materialized. Parquet is Zstandard-compressed and partitioned by snapshot and, where applicable, year.
- API queries use bounded row limits, a query deadline, cancellation through request context, and a short-lived snapshot/query-keyed in-memory response cache capped at 256 entries and 2 MiB per response.
- The importer streams compressed source bytes and normalized rows; it does not retain source archives.

## Measurements and limits

No representative full-dataset benchmark has been run. The current sample warehouse contains at most 1,000 valid rows per source, so its size and latency are not meaningful performance evidence and it cannot be used to size production hardware. Production query and frontend performance targets have not been verified.

`make benchmark` runs the Go benchmark suite. Dataset-scale query, ingestion memory, and storage measurements are unavailable until a complete signal dump has been imported within the configured 5 GiB hard cap. Reproducible measurements should identify the hardware, snapshot, row counts, cache state, and command used.
