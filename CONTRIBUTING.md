# Contributing

Bug reports, documentation improvements, and code contributions are welcome. For substantial changes, open an issue first so the scope can be discussed before implementation.

## Development setup

Install Go 1.27.4 or later, Node.js 22 or later, and pnpm 12.27.0. Then run:

```sh
make setup
make test
make lint
make build
```

To exercise the application with a small local fixture, run `make ingest-sample` and then `make dev`. The sample downloads at most 1,000 valid records per source and is not suitable for research conclusions. See [ingestion safeguards](docs/ingestion.md) before importing source data.

## Pull requests

Use a focused branch and describe the problem, the change, and any user-visible effects in the pull request. Include tests for behavior changes and update documentation when commands, configuration, API behavior, or data interpretation changes. Keep generated datasets, credentials, and local environment files out of commits.

The project uses the existing Go formatting conventions and TypeScript checks. Run `make test`, `make lint`, and `make build` before submitting when those tools are available. If a check cannot run, include the reason in the pull request description.

## Reporting issues

Use the [bug report](.github/ISSUE_TEMPLATE/bug_report.md) or [feature request](.github/ISSUE_TEMPLATE/feature_request.md) template. Do not include credentials, private data, or large dataset files in an issue. Report security vulnerabilities through the private process in [SECURITY.md](.github/SECURITY.md).
