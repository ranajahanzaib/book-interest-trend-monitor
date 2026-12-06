# Book Interest Trend Monitor

Book Interest Trend Monitor is an open-source research dashboard for exploring the ratings and reading-log records published in Open Library's monthly dumps. It includes a responsive React web interface, a read-only Go and Chi REST API, a streaming importer, and a versioned DuckDB warehouse.

![Book Interest Trend Monitor overview](docs/screenshots/overview.png)

The current release supports descriptive summaries and charts for work IDs and dated source records. It does not include book titles, authors, subjects, covers, reader identities, statistical inference, or a complete history of rating and shelf changes. See [research limitations](docs/research-limitations.md) before drawing conclusions from the data.

## Key features

- **Interactive trend observatory:** Filter and share observation date ranges, switch between daily and monthly aggregation, and inspect rating and shelf signals separately.
- **Work-level drill-down:** Search and browse Open Library work IDs (`OL...W`) to inspect per-work rating summaries and dated source records.
- **Chart and data export:** Export the rating signal chart as SVG or PNG, or download filtered records as CSV or JSON.
- **Bounded streaming ingestion:** Import gzip-compressed tab-separated dumps as bounded streams with row validation and a configurable transfer ceiling.
- **Immutable DuckDB warehouse:** Publish versioned DuckDB warehouse generations and serve them through read-only API connections.
- **Provenance and limitations:** Surface snapshot metadata, sample status, and data-quality caveats directly in the interface and documentation.

The analytics currently describe retained source rows. A source row does not identify a unique reader or preserve removed and edited historical states. Anomaly, seasonality, forecasting, and significance analyses are not implemented; their API resources return empty results with status warnings.

## Interface gallery

| Filtered trend signals                                                                                    | Work signal detail                                                                                                            |
| --------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| ![Filtered trend signals](docs/screenshots/trend-signals.png)                                             | ![Work signal detail](docs/screenshots/work-detail.png)                                                                       |
| Custom observation window with monthly aggregation, updated summary cards, and reading-log activity bars. | Per-work drill-down (`OL278437W`) showing rating observations, weighted mean rating, shelf entries, and dated source records. |

| Data provenance and transparency                                                                                      |
| --------------------------------------------------------------------------------------------------------------------- |
| ![Data provenance and transparency](docs/screenshots/provenance.png)                                                  |
| Ranked work table and provenance cards documenting source dumps, prefix-sample status, and catalog enrichment status. |

## Quick start

Requirements: Go 1.27.4 or later, Node.js 22 or later, pnpm 12.27.0, and network access to the two small Open Library signal dumps for the sample import.

```sh
make setup
make ingest-sample
make dev
```

Open <http://localhost:3000>. The API listens at <http://localhost:8080>.

The sample workflow reads no more than 1,000 valid records from each signal and has a 50 MiB compressed-transfer ceiling. It does not download catalog, work, or edition dumps. The resulting source prefix is a software fixture, not a representative sample, and the interface labels it accordingly.

To import complete ratings and reading-log dumps, use `make download` followed by `make ingest`. The importer enforces a cumulative 5 GiB transfer ceiling and aborts if the sources exceed it. Download sizes change over time; check the current [Open Library dump documentation](https://openlibrary.org/developers/dumps) before starting a full import. The application does not fetch large catalog dumps.

## Configuration

Set `DATA_DIR` to move the local data directory. `DUCKDB_PATH` can select a specific warehouse file; by default, the API follows the `CURRENT` pointer under `data/warehouse/`. `CORS_ORIGINS` controls which browser origins may call the API. Docker Compose reads settings from `.env`; native commands use exported shell variables, while Vite also reads `.env` for `VITE_API_URL`.

## Development

```sh
make test
make lint
make build
```

`make ingest-sample` downloads the bounded sample and builds a local warehouse. `make dev` starts the API and Vite development server. Docker Compose is available with `make docker-sample`; Docker must be installed and running. `make docker-up` starts the services against an already populated dataset volume.

See [API documentation](docs/api.md), [architecture overview](docs/architecture.md), [ingestion safeguards](docs/ingestion.md), [deployment notes](docs/deployment.md), and [contribution guidelines](CONTRIBUTING.md) for details. `/healthz` reports process liveness and `/readyz` checks warehouse availability.

## Data and attribution

This project consumes Open Library's public ratings and reading-log dumps. Open Library describes its data provenance and reuse caveats in its [data FAQ](https://openlibrary.org/help/faq/using) and [licensing information](https://openlibrary.org/developers/licensing). Source data may carry rights or attribution conditions that differ from this software's MIT License. Imported datasets and generated warehouses are local artifacts and are excluded from version control.

## License & Custom Work

[![Hire me](https://img.shields.io/badge/Open%20to%20work-work%40withrana.com-brightgreen)](mailto:work@withrana.com) [![LinkedIn](https://img.shields.io/badge/LinkedIn-workwithrana-0A66C2?style=flat&logo=linkedin&logoColor=white)](https://www.linkedin.com/in/workwithrana)
[![Upwork](https://img.shields.io/badge/Upwork-Hire%20Me-14A800?style=flat&logo=upwork&logoColor=white)](https://www.upwork.com/freelancers/~01bbcf6edb91a8df5f)
[![Contra](https://img.shields.io/badge/Contra-Hire%20Me-000000?style=flat)](https://contra.com/ranajahanzaib/)

**License:** MIT, see [LICENSE](LICENSE). Free for personal, academic, and commercial use.

**Author:** Rana Jahanzaib

**Need this built for your stack?** Email me what you're working on: work@withrana.com
