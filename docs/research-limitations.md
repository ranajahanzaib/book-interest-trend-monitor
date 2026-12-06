# Research limitations

This project measures activity visible in Open Library's public rating and reading log tables. A current dump stores surviving rows, not an append-only history. Rating values can be edited and shelf memberships can be moved or removed; edits and deletions erase prior states from the next dump. The row date therefore describes the source record's creation date, not necessarily the latest activity date.

The dumps omit patron identifiers. We cannot calculate unique participants, deduplicate a person across books, or reconstruct personal reading histories. Repeated identical rows must remain separate because they may come from different patrons. Monthly aggregate differences are net changes in retained data and can mix new records, edits, removals, catalog corrections, and dump-process changes.

Open Library is a volunteer-contributed catalog. These records are not representative of all books, readers, sales, or reading behavior. Popularity varies with language, country, access, digitization, contributor practices, and time. Research outputs must say “Open Library recorded ratings/shelf entries” and state the sample or full snapshot used.

The repository currently has no metadata dump imported. Until metadata is added from an appropriately sized source, results can be keyed by work identifier but titles, authors, covers, and subjects may be absent. Missing metadata must remain null and visible as a coverage warning.

The sample importer intentionally stops after a bounded number of source rows. Since the dump's record order is not a statistical sampling design, sample mode is for software evaluation only. Do not publish its counts or inferred trends as findings.
