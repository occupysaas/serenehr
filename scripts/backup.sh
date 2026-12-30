#!/usr/bin/env bash
# Usage: backup.sh [folder]
# Writes an encrypted copy of the database into a folder, by default this one, and
# prints the name of the file. Run it where compose.yaml is. See docs/backup.md.
set -euo pipefail
umask 077

folder=${1:-.}
[ -d "$folder" ] || { echo "$folder isn't a folder" >&2; exit 1; }
file=$folder/serenehr-$(date -u +%Y-%m-%dT%H%M%SZ).backup
[ ! -e "$file" ] || { echo "$file exists already" >&2; exit 1; }
# A copy that failed halfway never gets the name of a good one.
trap 'rm -f -- "$file.part"' EXIT

docker compose exec -T db pg_dump -U serenehr -Fc serenehr </dev/null |
	docker compose run --rm -T --no-deps serenehr encrypt >"$file.part" ||
	{ echo "There is no new backup: see the message above" >&2; exit 1; }
mv -- "$file.part" "$file"
printf '%s\n' "$file"
