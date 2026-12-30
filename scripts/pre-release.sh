#!/usr/bin/env bash
# Run the full chaski CI suite locally (with ephemeral Postgres and browser smoke/a11y tests).
# Usage: scripts/pre-release.sh [--skip-browser]
set -euo pipefail

cd "$(dirname "$0")/.."
export GOWORK=off # Match CI and Docker builds so local go.work files cannot mask missing dependencies.
SKIP_BROWSER=0
for arg in "$@"; do
  case "$arg" in
    --skip-browser) SKIP_BROWSER=1 ;;
    -h|--help) echo "Usage: $0 [--skip-browser]"; exit 0 ;;
    *) echo "Unknown option: $arg" >&2; exit 2 ;;
  esac
done

PG_CONTAINER=""
cleanup() {
  if [ -n "$PG_CONTAINER" ]; then
    docker rm -f "$PG_CONTAINER" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

step() { printf '\n==> %s\n' "$1"; }

step "Check Go formatting"
unformatted="$(gofmt -l cmd internal web)"
if [ -n "$unformatted" ]; then
  echo "These files need gofmt:" >&2
  echo "$unformatted" >&2
  exit 1
fi

step "Check Go modules are tidy"
go mod tidy
git diff --exit-code go.mod go.sum

step "Build every Go command & vet"
go build ./...
go vet ./...

step "Check shell, Python syntax & release assets"
for f in install.sh scripts/*.sh desktop/start.sh packaging/client/*.sh; do sh -n "$f"; done
python3 -m py_compile test/*.py test/team/*.py test/browser/*.py test/relaypair/*.py scripts/*.py
python3 scripts/check-release.py
python3 scripts/check-plugin-versions.py origin/main

if command -v actionlint >/dev/null 2>&1; then
  step "Lint GitHub workflows"
  actionlint .github/workflows/*.yml
fi
if command -v staticcheck >/dev/null 2>&1; then
  step "Staticcheck"
  staticcheck ./...
fi
if command -v errcheck >/dev/null 2>&1; then
  step "Errcheck"
  errcheck -ignoretests -exclude .errcheck-excludes.txt ./...
fi
if command -v govulncheck >/dev/null 2>&1; then
  step "Vulnerability scan (govulncheck)"
  govulncheck ./...
fi

step "Web tests & build"
(cd web && npm test && npm run build)

step "Start ephemeral Postgres (postgres:17-alpine)"
PG_PORT="${PRE_RELEASE_PG_PORT:-55433}"
PG_CONTAINER="chaski-prerelease-pg-$$"
docker run -d --name "$PG_CONTAINER" \
  -e POSTGRES_USER=chaski \
  -e POSTGRES_PASSWORD=chaski \
  -e POSTGRES_DB=postgres \
  -p "127.0.0.1:${PG_PORT}:5432" \
  postgres:17-alpine >/dev/null

for i in $(seq 1 30); do
  if docker exec "$PG_CONTAINER" pg_isready -U chaski -d postgres >/dev/null 2>&1; then
    break
  fi
  if [ "$i" -eq 30 ]; then
    echo "Postgres did not become ready in time" >&2
    exit 1
  fi
  sleep 1
done

step "Run Go tests with Postgres & -race"
TEST_DATABASE_URL="postgres://chaski:chaski@127.0.0.1:${PG_PORT}/postgres?sslmode=disable" \
  go test -race ./...

if [ -d "${CHASKI_RELAY_DIR:-../chaski-relay}/cmd/chaski-relay" ]; then
  step "Run real relay pair test"
  TEST_DATABASE_URL="postgres://chaski:chaski@127.0.0.1:${PG_PORT}/postgres?sslmode=disable" \
    CHASKI_RELAY_DIR="${CHASKI_RELAY_DIR:-../chaski-relay}" \
    python3 test/relaypair/run.py
fi

if [ "$SKIP_BROWSER" -eq 0 ]; then
  if python3 -c "import playwright, pytest" >/dev/null 2>&1; then
    step "Run browser smoke & accessibility tests"
    TEST_DATABASE_URL="postgres://chaski:chaski@127.0.0.1:${PG_PORT}/postgres?sslmode=disable" \
      python3 -m pytest test/browser -q
  else
    echo "Skipping browser smoke tests (install test/browser/requirements.txt and playwright chromium)." >&2
  fi
fi

printf '\nAll chaski pre-release checks passed.\n'
