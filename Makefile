.PHONY: build test test-cover test-race lint lint-fix fmt vet mutation ci clean install

BIN := bin/icu
ifeq ($(OS),Windows_NT)
	BIN := bin/icu.exe
endif

mock:
	go build -o icu-mock ./tools/mockserver

build:
	go build -o $(BIN) ./cmd/icu/

test:
	go test ./... -count=1

test-cover:
	go test ./... -coverprofile=coverage.out -count=1
	go tool cover -func=coverage.out
	@echo "---"
	@go tool cover -func=coverage.out | grep total | awk '{print "Coverage: " $$3}'

test-race:
	go test ./... -race -count=1

lint:
	golangci-lint run ./...

lint-fix:
	golangci-lint run --fix ./...

fmt:
	gofumpt -w . ./cmd/icu/
	goimports -w . ./cmd/icu/

vet:
	go vet ./...

# Same path as the GitHub Actions `mutation` job (scripts/mutation.sh).
# Scope: high-risk files in MUTATION_FILES or in the diff against MUTATION_BASE
# (default origin/master): module-root auth.go, config_store.go, zepp.go, zepp_*.go
# (not *_test.go). Tool: quality-gates/mutago v2.10.45, expression/errorf-wrap only.
# On Windows this requires bash (Git for Windows). Not verified on Windows.
mutation:
	@bash scripts/mutation.sh

ci: fmt lint vet test-cover test-race build

install: build
	go install ./cmd/icu/

clean:
	rm -rf bin/
	go clean -cache -testcache
