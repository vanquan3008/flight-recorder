SQLC_IMAGE := sqlc/sqlc:1.31.1
GOIMPORTS_VERSION := v0.48.0
GOIMPORTS := go -C backend run golang.org/x/tools/cmd/goimports@$(GOIMPORTS_VERSION) -local github.com/vanquan3008/tracepilot

.PHONY: build backend-build test test-race bench-pipeline bench-postgres vet staticcheck vulncheck fmt fmt-check size-check sqlc-generate sqlc-vet sqlc-check web-install web-check web-test web-build web-dev web-ci ci run dev start migrate migrate-postgres migrate-clickhouse migrate-status migrate-version clean

FRONTEND_NPM := npm --prefix frontend

build: web-build backend-build

backend-build:
	mkdir -p bin
	go -C backend build -o ../bin/tracepilot ./cmd/tracepilot

ci: workflow-check web-ci sqlc-check fmt-check size-check vet staticcheck vulncheck test-race backend-build

.PHONY: workflow-check
workflow-check:
	cd backend && go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.9 ../.github/workflows/*.yml

web-install:
	$(FRONTEND_NPM) ci

web-check:
	$(FRONTEND_NPM) run check

web-test:
	$(FRONTEND_NPM) run test

web-build:
	$(FRONTEND_NPM) run build

web-dev:
	$(FRONTEND_NPM) run dev

web-ci: web-install
	$(FRONTEND_NPM) audit --audit-level=moderate
	$(FRONTEND_NPM) run lint
	$(FRONTEND_NPM) run test
	$(FRONTEND_NPM) run build

sqlc-generate:
	docker run --rm -v "$$(pwd)/backend:/src" -w /src $(SQLC_IMAGE) generate

sqlc-vet:
	docker run --rm -v "$$(pwd)/backend:/src" -w /src $(SQLC_IMAGE) vet

sqlc-check: sqlc-generate sqlc-vet
	git diff --exit-code -- backend/internal/storage/postgres/sqlc

test:
	go -C backend test ./...

test-race:
	go -C backend test -race -count=1 ./...

bench-pipeline:
	go -C backend test -run '^$$' -bench '^BenchmarkSubmitBatch$$' -benchmem ./internal/ingest/pipeline

bench-postgres:
	TRACEPILOT_INTEGRATION_TEST=1 go -C backend test -run '^$$' -bench '^BenchmarkRecordFailuresIntegration$$' -benchtime=5s ./internal/storage/postgres/signals

vet:
	go -C backend vet ./...

staticcheck:
	cd backend && go run honnef.co/go/tools/cmd/staticcheck@2026.1 ./...

vulncheck:
	cd backend && go run golang.org/x/vuln/cmd/govulncheck@latest ./...

fmt:
	$(GOIMPORTS) -w .

fmt-check:
	@files="$$($(GOIMPORTS) -l .)" || exit $$?; \
	if [ -n "$$files" ]; then printf '%s\n' "$$files"; exit 1; fi

size-check:
	@failed=0; \
	for file in $$(find backend/cmd backend/internal -type f -name '*.go' ! -path '*/sqlc/*'); do \
		lines=$$(wc -l < "$$file"); \
		if [ "$$lines" -gt 300 ]; then echo "$$file: $$lines lines (maximum 300)"; failed=1; fi; \
	done; \
	for file in $$(find frontend/src -type f \( -name '*.ts' -o -name '*.tsx' -o -name '*.css' \)); do \
		lines=$$(wc -l < "$$file"); \
		if [ "$$lines" -gt 300 ]; then echo "$$file: $$lines lines (maximum 300)"; failed=1; fi; \
	done; \
	test "$$failed" -eq 0

run:
	go -C backend run ./cmd/tracepilot serve

dev: start

start: migrate-postgres migrate-clickhouse
	$(MAKE) run

migrate: migrate-postgres

migrate-postgres:
	go -C backend run ./cmd/tracepilot migrate postgres up

migrate-clickhouse:
	go -C backend run ./cmd/tracepilot migrate clickhouse up

migrate-status:
	go -C backend run ./cmd/tracepilot migrate postgres status
	go -C backend run ./cmd/tracepilot migrate clickhouse status

migrate-version:
	go -C backend run ./cmd/tracepilot migrate version

clean:
	go -C backend clean
	rm -rf bin
