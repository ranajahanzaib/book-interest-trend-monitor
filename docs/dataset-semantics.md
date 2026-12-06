# Dataset semantics

## Sources and scope

The initial public signals are Open Library's monthly **ratings** and **reading log** dumps. They are gzip-compressed, tab-separated files. Rating rows contain a work key, optional edition key, integer rating, and date. Reading log rows contain a work key, optional edition key, shelf, and date. The four standard shelves are Want to Read, Currently Reading, Already Read, and Stopped Reading. Source descriptions and current approximate sizes are published in [Open Library's dump documentation](https://openlibrary.org/developers/dumps); the catalog's public-data and contribution terms are described in its [data FAQ](https://openlibrary.org/help/faq/using).

The latest dump snapshot resolved during source discovery was `2026-11-30`. HEAD requests reported 9,543,143 bytes for ratings and 128,147,516 bytes for reading logs (137,690,659 bytes combined). These sizes are observations for that snapshot, not promises for future releases. Open Library's current [dump documentation](https://openlibrary.org/developers/dumps) lists the works dump at about 2.9 GB and the editions dump at about 9.2 GB; neither is part of this project's workflow. Every importer run is capped at 5 GiB of cumulative compressed data, including when a source grows or omits its advertised size.

## What the dates mean

Open Library's source model stores one current rating per account and work (the ratings table key is username plus work ID), and the current dump omits account names. A rating upsert changes the rating value while retaining the row's `created` timestamp. Reading log records are current shelf memberships keyed by account, work, and shelf; the date is the membership's creation date. Removing a rating or shelf membership removes it from the current state.

As a result, one dump is a **current-state extract with record dates**, not an event history. It can support descriptions such as “current retained ratings grouped by their recorded creation date.” It cannot reconstruct every past rating value, removed shelf entry, shelf transition, or the books read by the entire population. Comparisons of monthly snapshots can estimate net changes in public aggregate counts; because account identifiers are absent, they cannot reliably match a person or a rating across snapshots. Never label these series as total readership, sales, or complete historical interest.

## Rating and shelf rules

- The official Open Library rating model permits integer ratings 0 through 5, inclusive. Preserve `0` as a valid source value; do not silently convert it to missing. Rating distributions should include a zero bucket and reconcile with the valid-row count.
- Preserve shelf labels as source categories. Do not collapse Want to Read into completed reading. An unexpected future label is rejected and reported, not relabeled.
- Keep work ID and optional edition ID separate. A work-level record with a missing edition is still valid. Do not infer an edition from a work ID.
- Keep source date, source snapshot, and signal kind on each normalized fact. Invalid dates, identifiers, ratings, and row widths are counted as rejected data-quality records.
- Identical rows may represent different anonymous accounts. Do not deduplicate them unless the source supplies a stable event or person key.

## Coverage and interpretation

The platform reflects Open Library contributors and the books that remain in its current rating and shelf tables. Contributions are self-selected, catalog completeness varies, and coverage differs by language, region, edition, and period. Public dumps contain no patron ID, so unique-user denominators and user-level normalization are unavailable. Charts and exports identify the snapshot, signal, date basis, filters, coverage caveats, and sample/full-data mode where those fields are available.

An early bounded sample reads a fixed prefix of each compressed file to keep downloads small. That prefix is a parser and UI fixture, not a representative sample; its counts must not be presented as population estimates or used to claim trends.
