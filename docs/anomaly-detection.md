# Anomaly detection

Anomaly detection is not currently implemented. `/api/v1/anomalies` and `/api/v1/anomalies/{id}` use empty views; API metadata warns that complete snapshots and analysis are required. No anomaly labels or scores are inferred from the current sample.

Interpretable anomaly results require a documented minimum history and coverage rule, explicit handling of absent observations versus zero activity, and checks for seasonality and changing source coverage. Any future method needs chronological evaluation without look-ahead leakage, tests with injected positive and negative signals, and fixtures covering sparse and zero-heavy series. Results should identify the method version, source snapshots, baseline window, score, threshold, and supporting observations. Screening many works or subjects also requires correction for multiple testing.
