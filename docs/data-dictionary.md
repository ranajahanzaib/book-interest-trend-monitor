# Data dictionary

## Imported facts

| Field         | Ratings     | Reading log          | Meaning                                                           |
| ------------- | ----------- | -------------------- | ----------------------------------------------------------------- |
| `snapshot_id` | yes         | yes                  | Immutable source dump date plus sample/full mode                  |
| `work_id`     | yes         | yes                  | Open Library work identifier such as `OL123W`                     |
| `edition_id`  | nullable    | nullable             | Edition identifier such as `OL456M`; absent in the source is null |
| `rating`      | 0–5 integer | —                    | Current retained Open Library rating value                        |
| `shelf`       | —           | standard shelf label | Current retained shelf membership                                 |
| `date`        | yes         | yes                  | Source row creation date; not a complete event timestamp          |

The output CSV uses headers, UTF-8, ISO `YYYY-MM-DD` dates and empty edition IDs for the source's `\N` sentinel. The DuckDB layer casts dates to `DATE` and ratings/counts to integer types. Source rows with invalid identifiers, dates, values, or field counts are excluded and counted in the import manifest.

## Warehouse tables

- `ratings`: normalized public rating records.
- `reading_log`: normalized public shelf membership records.
- `dataset_manifest`: snapshot ID, source mode, import time, compressed bytes, accepted and rejected counts.
- `snapshot_catalog`: public snapshot identifiers and sample/full warnings.
- `api_*` views: bounded, preaggregated route data consumed by the Go API.

No username or other patron identifier is imported. Work metadata is not present in this first warehouse generation; work IDs remain available while titles, authors, and subjects are null or absent. See [dataset semantics](dataset-semantics.md) before interpreting any counts.
