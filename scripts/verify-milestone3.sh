#!/bin/bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

echo "=============================================="
echo " FeatherBrowser Milestone 3 Final Verification"
echo "=============================================="
echo ""

PASS=0
FAIL=0

check() {
    local name="$1"
    shift
    echo "--- $name ---"
    if "$@"; then
        echo "PASS: $name"
        PASS=$((PASS + 1))
    else
        echo "FAIL: $name"
        FAIL=$((FAIL + 1))
    fi
    echo ""
}

# 1. gofmt
check "gofmt" bash -c 'files="$(gofmt -l .)"; if [ -n "$files" ]; then echo "$files"; exit 1; fi'

# 2. go mod verify
check "go mod verify" go mod verify

# 3. go vet
check "go vet" go vet ./...

# 4. go build
check "go build" go build ./...

# 5. go test -count=1
check "go test -count=1" go test -count=1 ./...

# 6. go test -race
check "go test -race" go test -race -count=1 ./...

# 7. Fuzz smoke tests (10s each)
check "FuzzHTMLPipeline" go test -run=^$ -fuzz=FuzzHTMLPipeline -fuzztime=10s ./internal/extract
check "FuzzJSONParser" go test -run=^$ -fuzz=FuzzJSONParser -fuzztime=10s ./internal/extract
check "FuzzXMLParser" go test -run=^$ -fuzz=FuzzXMLParser -fuzztime=10s ./internal/extract
check "FuzzCSVParser" go test -run=^$ -fuzz=FuzzCSVParser -fuzztime=10s ./internal/extract
check "FuzzMarkdownAndTextParser" go test -run=^$ -fuzz=FuzzMarkdownAndTextParser -fuzztime=10s ./internal/extract
check "FuzzOfficeParsers" go test -run=^$ -fuzz=FuzzOfficeParsers -fuzztime=10s ./internal/extract
check "FuzzPDFParser" go test -run=^$ -fuzz=FuzzPDFParser -fuzztime=10s ./internal/extract
check "FuzzDocumentIdentity" go test -run=^$ -fuzz=FuzzDocumentIdentity -fuzztime=10s ./internal/extract

# 8. Cross-compilation
check "Windows cross-compile" bash -c 'GOOS=windows GOARCH=amd64 go build ./...'
check "macOS cross-compile" bash -c 'GOOS=darwin GOARCH=amd64 go build ./...'

# 9. govulncheck
check "govulncheck" go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...

# 10. git diff --check
check "git diff --check" git diff --check

echo "=============================================="
echo " Results: $PASS passed, $FAIL failed"
echo "=============================================="

if [ "$FAIL" -gt 0 ]; then
    exit 1
fi
