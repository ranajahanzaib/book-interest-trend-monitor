# Architecture

## System overview

```mermaid
flowchart LR
  OL[Open Library monthly rating and reading log dumps] --> ING[Bounded streaming importer]
  ING --> RAW[Normalized source tables]
  RAW --> WH[Versioned DuckDB warehouse]
  WH --> API[Read-only Go and Chi API]
  API --> UI[Typed TypeScript client]
```

The web interface and typed TypeScript client query the Go API. The importer validates bounded source streams and writes normalized records. The warehouse builder publishes immutable DuckDB generations, and the API opens the selected generation read-only. The current interface summarizes rating and reading-log records by date and work ID. It does not provide catalog titles, authors, subjects, covers, or statistical inference. A prefix sample is a software fixture and does not support population estimates.

## Data and publication boundaries

Source records are identified by dataset snapshot and source file. The importer writes a staging generation, validates it, and then atomically updates a small `CURRENT` pointer. The API opens the selected DuckDB file read-only and never shares a file with an ingestion writer. Old generations remain available for rollback and snapshot comparisons.

The warehouse is an analytical read model. The importer stages normalized CSVs, the builder creates immutable DuckDB and Parquet outputs, validates views, and atomically updates `CURRENT`. The API opens the selected DuckDB file read-only and caches bounded JSON responses for 30 seconds using the snapshot and query as the key. The warehouse contains no patron identifiers. A source row is not evidence of a unique person in analyses that combine rows, and the source dates do not represent every historical shelf transition.
