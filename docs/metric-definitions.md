# Metric definitions

The first warehouse generation only produces descriptive metrics from imported rating and shelf rows. It has no trend model, significance test, seasonality model, normalization denominator, or subject attribution.

| Metric              | Definition                                                      | Interpretation limit                                                      |
| ------------------- | --------------------------------------------------------------- | ------------------------------------------------------------------------- |
| Rating count        | Count of valid rating rows in the selected dump / filtered rows | Current retained work-rating pairs, not lifetime ratings or unique people |
| Rating mean         | Arithmetic mean of valid 0–5 rating values                      | Averages the ratings present in the dataset; not a quality measure        |
| Rating distribution | Count per integer rating from 0 to 5                            | Reconciles to valid rating row count                                      |
| Shelf count         | Count of current rows per work and standard shelf               | Current memberships, not all historical adds/removes                      |
| Daily records       | Count of retained rating or shelf rows grouped by source `date` | Source creation dates of records that still exist in this snapshot        |
| Work activity       | Same counts grouped by work ID, date, and signal category       | No title or author attribution until catalog metadata is imported         |

Ratings and shelves are separate signals. Do not add them into one “interest score” without a separately justified model. Shelf names communicate different states: Want to Read is aspirational; Already Read is user-reported completion; Currently Reading is in progress; Stopped Reading is not completion.

In sample mode the same formulas operate on an arbitrary prefix. That output must be clearly labeled and must not be used for research findings. `coverage` is null until a defensible denominator is available; unknown coverage is not zero coverage.
