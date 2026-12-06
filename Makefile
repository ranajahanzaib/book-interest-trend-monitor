.PHONY: setup download-sample ingest-sample download ingest build-warehouse analyze dev test lint benchmark build clean api-dev api-build api-test api-lint web-dev web-build web-check docker-build docker-up docker-down docker-sample

PNPM = corepack pnpm

setup:
	go mod download
	cd web && $(PNPM) install --frozen-lockfile

download-sample:
	go run ./cmd/ingest --limit 1000 --max-download-bytes 52428800

ingest-sample: download-sample
	go run ./cmd/warehouse

download:
	go run ./cmd/ingest --limit 0 --max-download-bytes 5368709120

ingest:
	go run ./cmd/warehouse

build-warehouse: ingest

analyze: build-warehouse

api-dev:
	go run ./cmd/api

api-build:
	mkdir -p build
	go build -o build/api ./cmd/api
	go build -o build/ingest ./cmd/ingest
	go build -o build/warehouse ./cmd/warehouse

api-test:
	go test ./...

api-lint:
	go vet ./...

web-dev:
	cd web && VITE_API_URL=$${VITE_API_URL:-http://localhost:8080} $(PNPM) dev

web-build:
	cd web && $(PNPM) build

web-check:
	cd web && $(PNPM) typecheck

docker-build:
	docker compose build

docker-up:
	docker compose up --build -d

docker-down:
	docker compose down

docker-sample:
	docker compose --profile jobs build
	docker compose --profile jobs run --rm ingest-sample
	docker compose --profile jobs run --rm warehouse
	docker compose up -d api web

dev:
	@set -e; go run ./cmd/api & api_pid=$$!; trap 'kill $$api_pid 2>/dev/null || true' EXIT INT TERM; cd web && VITE_API_URL=$${VITE_API_URL:-http://localhost:8080} $(PNPM) dev

test: api-test web-check

lint: api-lint web-check

benchmark:
	go test -run '^$$' -bench=. ./...

build: api-build web-build

clean:
	rm -rf build web/dist
