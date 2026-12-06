# Statistical methodology

## Current status

Statistical inference is not part of the current release. The warehouse provides raw daily counts, rating means and counts, rating distributions, shelf totals, and per-work aggregates. It does not publish seasonality, anomaly, forecast, structural-break, or between-period inference results. The corresponding API routes currently return empty typed views with a warning.

Do not treat the generated sample-prefix fixture as an analytic sample. It takes the first valid records in each upstream dump and may be ordered or otherwise selected by upstream ingestion behavior. It is for parser, warehouse, and API checks only.

## Signal definitions and unit of analysis

Ratings and reading-log entries are separate signals. A rating row is a recorded rating observation for one work and date; a reading-log row is a dated shelf membership observation. Neither source provides a stable anonymous patron identifier, so row counts cannot be interpreted as counts of distinct readers. Current reading-log dumps represent shelf records and do not reconstruct all prior transitions.

Rating means must be weighted by rating-row counts when aggregating groups. Shelf counts must not be combined with ratings into a single engagement score. Population estimates, author/subject attribution, or user-level behavior require additional sourced data and explicit assumptions.

## Evidence required for inference

Trend and anomaly estimates are not available until multiple complete monthly snapshots, reproducible metric definitions, missing-period handling, coverage reporting, and small hand-calculated validation fixtures are available. Evaluation must preserve chronological order, exclude future information from training windows, and correct for multiple comparisons when screening many works. Any future model output should identify its method and version, input snapshot IDs, observation counts, and uncertainty—or explain why uncertainty cannot be estimated.
