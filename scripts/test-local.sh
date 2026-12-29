#!/usr/bin/env bash
# Usage: scripts/test-local.sh [go|web|clients|browser]...
# Runs the checks of .github/workflows/ci.yml on this computer. Without names it runs all of
# them: the Go and web checks and BambooHR's libraries at the same time, then the browser tests. The database is a
# container of its own in memory, which stays for the next run:
#   docker rm -f serenehr-test-db
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
port=${TEST_DB_PORT:-55881}
e2e=${E2E_PORT:-18491}
[ $# -gt 0 ] || set -- go web clients browser
logs=$(mktemp -d)
trap 'rm -rf "$logs"' EXIT

database() {
	[ -n "$(docker ps -q -f name='^serenehr-test-db$')" ] && return
	docker rm -f serenehr-test-db >/dev/null 2>&1 || true
	# Nothing has to survive a crash here, and many databases come and go.
	docker run -d --name serenehr-test-db -e POSTGRES_PASSWORD=local -p "127.0.0.1:$port:5432" \
		--tmpfs /var/lib/postgresql docker.io/library/postgres:18 \
		-c fsync=off -c synchronous_commit=off -c full_page_writes=off -c max_connections=300 >/dev/null
	until docker exec serenehr-test-db pg_isready -q -h 127.0.0.1 -U postgres; do sleep 0.3; done
}
server=postgres://postgres:local@127.0.0.1:$port

generated() {
	before=$(sha256sum internal/api/types.gen.go api/openapi.json web/src/api/schema.d.ts)
	{ [ -d api/node_modules ] || (cd api && npm ci --silent); } && (cd api && npm run -s generate >/dev/null) || return 1
	[ "$before" = "$(sha256sum internal/api/types.gen.go api/openapi.json web/src/api/schema.d.ts)" ] ||
		{ echo "The generated files were out of date. They are right now: commit them."; return 1; }
}
check_go() {
	test -z "$(gofmt -l cmd compat internal web/*.go)" || { gofmt -l cmd compat internal web/*.go; return 1; }
	go vet ./... && generated && SERENEHR_TEST_DATABASE_URL=$server/postgres go test -race ./...
}
check_web() {
	cd "$root/web" && npm run -s typecheck && npm run -s check:locales && npm run -s check:licenses && npm test --silent
}
check_clients() {
	go vet -tags clients ./compat/... && SERENEHR_TEST_DATABASE_URL=$server/postgres go test -count=1 -tags clients ./compat/clients
}
check_browser() {
	(cd "$root/web" && npm run -s build) && go build -o serenehr ./cmd/serenehr || return 1
	docker exec serenehr-test-db psql -qU postgres -c 'DROP DATABASE IF EXISTS e2e WITH (FORCE)' -c 'CREATE DATABASE e2e' || return 1
	cd "$root/web" && SERENEHR_DATABASE_URL=$server/e2e E2E_PORT=$e2e npm run -s test:e2e -- --reporter=line
}

case " $* " in *" go "* | *" clients "* | *" browser "*) database ;; esac
status=0 names=() pids=()
for name in "$@"; do
	[ "$name" = browser ] && continue
	"check_$name" >"$logs/$name" 2>&1 &
	names+=("$name") pids+=($!)
done
for i in "${!pids[@]}"; do
	if wait "${pids[$i]}"; then echo "${names[$i]}: passed"; else
		status=1
		echo "${names[$i]}: FAILED"
		tail -n 80 "$logs/${names[$i]}"
	fi
done
case " $* " in *" browser "*)
	if check_browser >"$logs/browser" 2>&1; then echo "browser: passed, $(grep -oE '[0-9]+ passed.*' "$logs/browser" | tail -1)"; else
		status=1
		echo "browser: FAILED"
		tail -n 80 "$logs/browser"
	fi ;;
esac
exit $status
