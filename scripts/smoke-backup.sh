#!/usr/bin/env bash
# Usage: scripts/smoke-backup.sh
# Tries what can go wrong with backup.sh and restore.sh, with its own project name,
# then deletes all of it. smoke-upgrade.sh tries a restore that works.
set -euo pipefail
cd "$(dirname "$0")/.."

export COMPOSE_PROJECT_NAME=serenehr-backup SERENEHR_VERSION=backup SERENEHR_PORT=${SERENEHR_PORT:-18492}
work=$(mktemp -d)
finish() {
	status=$?
	[ "$status" = 0 ] || docker compose logs --tail 50 || true
	docker compose down --volumes || status=1
	docker image rm ghcr.io/occupysaas/serenehr:backup || status=1
	rm -rf "$work"
	exit "$status"
}
trap finish EXIT
sql() { docker compose exec -T db psql -U serenehr -qAt -v ON_ERROR_STOP=1 -c "$1" </dev/null; }
# fails <what> <text> <command...> expects an error with this text.
fails() {
	local what=$1 text=$2
	shift 2
	if "$@" >"$work/out" 2>&1; then echo "$what: it worked"; exit 1; fi
	grep -qF -- "$text" "$work/out" || { echo "$what: another error"; cat "$work/out"; exit 1; }
	echo "$what: refused"
}

docker compose build --quiet serenehr
docker compose up -d
curl -sS --fail --retry 60 --retry-delay 2 --retry-all-errors "http://127.0.0.1:$SERENEHR_PORT/healthz"
echo
docker compose stop serenehr

mkdir "$work/none" "$work/good"
fails "No key" "SERENEHR_BACKUP_KEY" ./scripts/backup.sh "$work/none"
docker compose run --rm -T backup backup-key >"$work/keys"
private=$(grep '^AGE-SECRET-KEY-' "$work/keys")
SERENEHR_BACKUP_KEY=$(grep '^age1' "$work/keys")
export SERENEHR_BACKUP_KEY
other=$(docker compose run --rm -T backup backup-key | grep '^AGE-SECRET-KEY-')

echo "No log keeps a private key"
docker compose run -T --name serenehr-backup-log backup backup-key | grep -q '^AGE-SECRET-KEY-'
kept=$(docker logs serenehr-backup-log 2>&1 || true)
docker rm serenehr-backup-log >/dev/null
if grep -q AGE-SECRET-KEY <<<"$kept"; then echo "The log has the private key"; exit 1; fi

# A pg_dump that stops halfway, but looks fine to what reads from it.
mkdir "$work/bin"
real=$(command -v docker)
cat >"$work/bin/docker" <<FAKE
#!/usr/bin/env bash
case " \$* " in
*" pg_dump "*) "$real" "\$@" | head -c 3000; exit 1 ;;
*) exec "$real" "\$@" ;;
esac
FAKE
chmod +x "$work/bin/docker"
fails "pg_dump stops halfway" "There is no new backup" env PATH="$work/bin:$PATH" ./scripts/backup.sh "$work/none"
# It was pg_dump that failed, not the encryption.
if grep -q "serenehr stopped" "$work/out"; then cat "$work/out"; exit 1; fi
[ -z "$(ls -A "$work/none")" ] || { echo "Something was left behind"; ls -la "$work/none"; exit 1; }

file=$(./scripts/backup.sh "$work/good")
[ "$(stat -c %a "$file")" = 600 ]
if grep -q PGDMP "$file"; then echo "The backup can be read"; exit 1; fi

restore() { printf '\n%s\n' "$1" | ./scripts/restore.sh "$2"; }
size=$(stat -c %s "$file")
head -c $((size / 2)) "$file" >"$work/short"
cp "$file" "$work/changed"
printf 'changed!' | dd of="$work/changed" bs=1 seek=$((size - 500)) conv=notrunc status=none
before=$(sql "SELECT count(*), max(applied_at) FROM schema_migrations")
fails "Another key" "another key" restore "$other" "$file"
fails "The public key" "public key" restore "$SERENEHR_BACKUP_KEY" "$file"
fails "Cut short" "damaged" restore "$private" "$work/short"
fails "Changed" "damaged" restore "$private" "$work/changed"
fails "A database with something in it" "isn't empty" restore "$private" "$file"
[ "$(sql "SELECT count(*), max(applied_at) FROM schema_migrations")" = "$before" ]
echo "All good"
