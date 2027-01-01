.PHONY: all lint test race coverage benchmark scripts-check fuzz build docker-build secrets-scan
.PHONY: run data-dir docker-run docker-run-direct logs
.PHONY: archive sitegen pipeline notify import

COVERAGE_MIN ?= 85.0
BENCH_TIME ?= 1s
PORT ?= 8080
BIND_ADDRESS ?= 127.0.0.1

all: lint test race scripts-check coverage secrets-scan build

lint:
	golangci-lint run ./...

test:
	go test ./... -v

race:
	go test -race -count=1 ./...

coverage:
	@mkdir -p bin
	go test -count=1 -coverpkg=./... -coverprofile=bin/coverage.out ./...
	@go tool cover -func=bin/coverage.out
	@total="$$(go tool cover -func=bin/coverage.out | awk '/^total:/ {print $$3}')"; \
	printf 'coverage gate: %s (minimum %s%%)\n' "$$total" "$(COVERAGE_MIN)"; \
	awk -v got="$$total" -v min="$(COVERAGE_MIN)" 'BEGIN { if ((got+0) < (min+0)) exit 1 }'

benchmark:
	go test -run '^$$' -bench . -benchtime=$(BENCH_TIME) -benchmem ./...

scripts-check:
	@for script in scripts/*.sh; do bash -n "$$script"; done
	shellcheck -x -P scripts scripts/*.sh
	./scripts/scripts_test.sh

fuzz:
	go test ./internal/urls/ -run=FuzzClassify -fuzz=FuzzClassify -fuzztime=30s
	go test ./internal/storage/ -run=FuzzSplitMarkdown -fuzz=FuzzSplitMarkdown -fuzztime=30s
	go test ./internal/storage/ -run=FuzzSanitizeName -fuzz=FuzzSanitizeName -fuzztime=30s
	go test ./internal/ytdlp/ -run=FuzzParseInfoJSON -fuzz=FuzzParseInfoJSON -fuzztime=30s

secrets-scan:
	@command -v gitleaks >/dev/null 2>&1 || { echo "gitleaks not installed: go install github.com/zricethezav/gitleaks/v8@v8.30.1"; exit 1; }
	gitleaks detect --source . --redact --verbose

build:
	[ -d bin ] || mkdir bin
	CGO_ENABLED=0 GOOS=$(shell go env GOOS) GOARCH=$(shell go env GOARCH) \
		go build -trimpath -ldflags="-s -w" -o bin/detube ./cmd/detube

docker-build:
	docker build -t detube:latest .

data-dir:
	mkdir -p data

docker-run: data-dir
	docker compose up --build

docker-run-direct: docker-build data-dir
	docker run --rm --env-file .env -e DETUBE_DATA_DIR=/data -e PORT="$(PORT)" \
		-v "$(CURDIR)/data:/data" -p "$(BIND_ADDRESS):$(PORT):$(PORT)" detube:latest

logs:
	docker compose logs -f detube

archive:
	./scripts/compose-run.sh archive

sitegen:
	./scripts/compose-run.sh sitegen

pipeline:
	./scripts/compose-run.sh run

notify:
	./scripts/compose-run.sh notify

import:
	./scripts/miniflux-import.sh

run: build
	./bin/detube
