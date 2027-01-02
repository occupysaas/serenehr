#!/usr/bin/env bash
# Usage: scripts/smoke-upgrade.sh <release or commit>
# Starts an earlier version with its own compose.yaml, fills it with a made-up company, upgrades
# it to this copy of the repository, and checks that everyone gets the same answers. Then it
# restores an encrypted backup into a new installation and checks that too. Needs Docker, curl
# and jq. It has its own project names and ports, and deletes all of it at the end.
set -euo pipefail
cd "$(dirname "$0")/.."

from=${1:?usage: smoke-upgrade.sh <release or commit>}
export COMPOSE_PROJECT_NAME=serenehr-upgrade SERENEHR_PORT=18491
site=http://127.0.0.1:$SERENEHR_PORT
work=$(mktemp -d)
mkdir "$work/old"
finish() {
	status=$?
	for project in serenehr-upgrade serenehr-restored; do
		[ "$status" = 0 ] || COMPOSE_PROJECT_NAME=$project docker compose logs --tail 50 || true
		COMPOSE_PROJECT_NAME=$project docker compose down --volumes || status=1
	done
	rm -rf "$work"
	exit "$status"
}
trap finish EXIT

healthy() { curl -sS --fail --retry 150 --retry-delay 1 --retry-all-errors "$site/healthz" >/dev/null 2>&1; }
sql() { docker compose exec -T db psql -U serenehr -qAt -v ON_ERROR_STOP=1 "$@"; }
# api <person> <method> <path> [body] sends a request as someone who signed in.
api() {
	printf '%s' "${4-}" | curl -sS --fail-with-body --max-time 60 -b "$work/$1.cookies" -c "$work/$1.cookies" \
		-X "$2" -H 'Content-Type: application/json' --data-binary @- "$site$3" ||
		{ echo; echo "$1 $2 $3 failed" >&2; return 1; }
}
sign_in() {
	api "$1" POST /api/serenehr/1/session \
		"$(jq -n --arg email "$1@example.com" --arg password "$password" '{$email, $password}')" >/dev/null
}

people=(ada lena rosa mei)
# Versions before 0.1.0 have no goals, employee files, job openings, custom fields, or imports.
goals=
files=
job=
custom_field=
custom_table=
imports=
round=
# snapshot <folder> keeps what each person gets for the same requests, also what is refused.
snapshot() {
	local who id path n
	for who in "${people[@]}"; do
		mkdir -p "$1/$who"
		{
			printf '%s\n' /api/serenehr/1/{access,roles,directory,tokens,stand-ins,approval-rules,away,time-off/types,time-off/waiting} \
				/api/serenehr/1/{change-requests/waiting,approvals/waiting/count,holidays,reports/lists,reports/fields} \
				'/api/serenehr/1/log?kind=changes' '/api/serenehr/1/reports/headcount?by=department&day=2026-06-01' \
				'/api/serenehr/1/reports/joiners?from=2020-01-01&to=2024-01-01' \
				'/api/serenehr/1/reports/leavers?from=2022-01-01&to=2026-12-01' \
				/api/v1/employees /api/v1/employees/directory /api/v1/holidays \
				/api/v1/meta/{fields,lists,tables,users,time_off/types,time_off/policies} \
				'/api/v1/time_off/requests?start=2027-01-01&end=2027-12-31' '/api/v1/time_off/whos_out?start=2027-03-01&end=2027-03-31'
			for id in "${ids[@]}"; do
				printf '%s\n' "/api/serenehr/1/employees/$id/"{profile,history,time-off,time-off/requests,details} \
					"/api/v1/employees/$id?fields=firstName,lastName,birthDate,city,payRate,department,supervisor,status,hireDate" \
					"/api/v1/employees/$id/tables/"{jobInfo,compensation,employmentStatus} \
					"/api/v1/employees/$id/time_off/calculator?end=2027-06-30" "/api/v1_1/employees/$id/time_off/policies"
				[ -z "$goals" ] || printf '%s\n' "/api/serenehr/1/employees/$id/goals" "/api/v1/performance/employees/$id/goals?filter=status-all"
				[ -z "$files" ] || printf '%s\n' "/api/serenehr/1/employees/$id/files" "/api/v1/employees/$id/files/view"
				[ -z "$custom_field" ] || printf '%s\n' "/api/v1/employees/$id?fields=firstName,$custom_field" "/api/v1/employees/$id/tables/$custom_table"
			done
			[ -z "$round" ] || printf '%s\n' /api/serenehr/1/reviews "/api/serenehr/1/reviews/$round/$mei" "/api/serenehr/1/employees/$mei/reviews"
			[ -z "$goals" ] || printf '%s\n' /api/serenehr/1/goals/shared "/api/v1/performance/employees/$mei/goals/$goals/aggregate"
			[ -z "$files" ] || printf '%s\n' /api/serenehr/1/file-categories
			[ -z "$job" ] || printf '%s\n' /api/serenehr/1/jobs{,"/$job"} /api/serenehr/1/careers-settings /api/v1/applicant_tracking/{jobs,hiring_leads,locations}
			[ -z "$imports" ] || printf '%s\n' /api/serenehr/1/imports
			[ -z "$custom_field" ] || printf '%s\n' /api/serenehr/1/custom-fields /api/serenehr/1/custom-tables /api/v1/hris/custom-fields /api/v1/hris/custom-tables
		} >"$1/$who/paths"
		n=0
		while read -r path; do
			n=$((n + 1))
			curl -sS --globoff --max-time 60 -b "$work/$who.cookies" -H 'Accept: application/json' \
				-o "$1/$who/$n.json" -w '%{http_code}\n' "$site$path" >"$1/$who/$n.status"
			# The restored copy has another port, also in the addresses that it answers with.
			[ ! -e "$1/$who/$n.json" ] || sed -i "s|$site|http://site|g" "$1/$who/$n.json"
		done <"$1/$who/paths"
	done
}
# compare <before> <after> prints everything that is gone or different. New fields in an answer
# are fine. If a new version adds to a list on purpose, such as a permission, say so here.
compare() {
	local who path n
	for who in "${people[@]}"; do
		n=0
		while read -r path; do
			n=$((n + 1))
			cmp -s "$1/$who/$n.status" "$2/$who/$n.status" ||
				echo "$who $path: status $(cat "$1/$who/$n.status") became $(cat "$2/$who/$n.status")"
			[ -s "$1/$who/$n.json" ] || continue
			jq -nr --arg where "$who $path" --slurpfile before "$1/$who/$n.json" --slurpfile after "$2/$who/$n.json" '
				def changes($b): . as $a |
					if type == "object" and ($b | type) == "object" then
						keys[] as $k | ".\($k)" + if $b | has($k) then $a[$k] | changes($b[$k]) else " is gone" end
					elif type == "array" and ($b | type) == "array" and length == ($b | length) then
						range(length) as $i | "[\($i)]" + ($a[$i] | changes($b[$i]))
					elif $a == $b then empty
					else ": \($a | tojson | .[:300]) became \($b | tojson | .[:300])" end;
				# The upgrade gives roles access to goals, and the log says so.
				def without_goals: if ($where | endswith("/1/roles")) and .roles then .roles[].access |= map(select(.field != "goals")) | .fields |= map(select(.name != "goals"))
					elif ($where | contains("/1/log?")) and .results then .results |= map(select(.subject != "roleAccess" or (.fields // [] | length > 0 and all(endswith(".goals")) | not)))
					else . end;
				# The upgrade adds the files.manage permission.
				def without_files: if ($where | endswith("/1/roles")) or ($where | endswith("/1/access")) then
					if .permissions then .permissions |= map(select(. != "files.manage")) else . end
					else . end;
				# The upgrade gives roles that change lists the jobs.manage permission, and the log says so.
				def without_jobs: if ($where | endswith("/1/access")) and .permissions then .permissions |= map(select(. != "jobs.manage"))
					elif ($where | endswith("/1/roles")) then (if .permissions then .permissions |= map(select(. != "jobs.manage")) else . end) |
						if .roles then .roles[].permissions |= map(select(. != "jobs.manage")) else . end
					elif ($where | contains("/1/log?")) and .results then .results |= map(select(.subject != "role" or .fields != ["permissions"]))
					else . end;
				# The upgrade gives roles that may change everything the reviews.manage permission, and access can be given to reviews.
				def without_reviews: if ($where | endswith("/1/access")) and .permissions then .permissions |= map(select(. != "reviews.manage"))
					elif ($where | endswith("/1/roles")) then (if .permissions then .permissions |= map(select(. != "reviews.manage")) else . end) |
						(if .fields then .fields |= map(select(.name != "reviews")) else . end) |
						if .roles then .roles[].permissions |= map(select(. != "reviews.manage")) else . end
					else . end;
				($before[0] | tojson | contains("reviews.manage")) as $had_reviews |
				($before[0] | tojson | contains("jobs.manage") or contains("\"fields\":[\"permissions\"]")) as $had_jobs |
				($before[0] | tojson | contains("goals")) as $had_goals |
				($before[0] | tojson | contains("files.manage")) as $had_files |
				$before[0] | changes($after[0] | (if $had_goals then . else without_goals end) | (if $had_files then . else without_files end) | (if $had_jobs then . else without_jobs end) | (if $had_reviews then . else without_reviews end)) | "\($where) \(.)"'
		done <"$1/$who/paths"
	done
}
same() {
	compare "$1" "$2" >"$work/changes"
	[ ! -s "$work/changes" ] || { echo "$(wc -l <"$work/changes") answers differ, of which some are:"; head -100 "$work/changes"; exit 1; }
}
# sums has a checksum of each table.
sums() {
	sql <<'SQL'
SELECT format('SELECT %L, count(*), md5(coalesce(string_agg(t::text, chr(10) ORDER BY t::text), '''')) FROM %I t', tablename, tablename)
FROM pg_tables WHERE schemaname = 'public' ORDER BY tablename \gexec
SQL
}

echo "Start SereneHR $from"
if [[ $from =~ ^[0-9a-f]{40}$ ]]; then
	ref=$from version=old
else
	ref=v$from version=$from
fi
# CI has only the newest commit.
git rev-parse -q --verify "$ref^{commit}" >/dev/null || git fetch -q --depth 1 origin ${ref/#v/tag v}
git archive "$ref" | tar -x -C "$work/old"
(
	cd "$work/old"
	export SERENEHR_VERSION=$version
	if [ "$version" = old ]; then docker compose build --quiet serenehr; fi
	docker compose up -d --no-build
)
healthy
password=$(openssl rand -hex 16)
for who in "${people[@]}"; do
	admin=()
	[ "$who" != ada ] || admin=(-admin)
	(cd "$work/old" && SERENEHR_VERSION=$version docker compose run --rm -T serenehr add-user \
		-email "$who@example.com" -name "${who^}" "${admin[@]}" <<<"$password")
	sign_in "$who"
done

echo "Fill it"
hire() { api ada POST /api/v1/employees "$1" | jq -r .id; }
lena=$(hire '{"firstName":"Lena","lastName":"Koch","hireDate":"2020-01-01"}')
rosa=$(hire '{"firstName":"Rosa","lastName":"Diaz","hireDate":"2021-02-01"}')
mei=$(hire '{"firstName":"Mei","lastName":"Tanaka","preferredName":"May","hireDate":"2022-03-01","birthDate":"1990-02-03","city":"Bergen"}')
omar=$(hire '{"firstName":"Omar","lastName":"Haddad","hireDate":"2020-01-01"}')
ids=("$lena" "$rosa" "$mei" "$omar")
for who in lena rosa mei; do
	api ada PUT "/api/serenehr/1/employees/${!who}/account" "{\"email\":\"$who@example.com\"}"
done
for name in Workshop Shop; do api ada PUT /api/v1/meta/lists/department "{\"options\":[{\"value\":\"$name\"}]}" >/dev/null; done
row() { api ada POST "/api/v1/employees/$1/tables/$2" "$3" >/dev/null; }
row "$mei" jobInfo "{\"date\":\"2022-03-01\",\"department\":\"Workshop\",\"reportsTo\":\"$rosa\"}"
row "$mei" jobInfo "{\"date\":\"2024-01-01\",\"department\":\"Shop\",\"reportsTo\":\"$rosa\"}"
row "$mei" compensation '{"date":"2022-03-01","rate":"52000 USD","type":"Salary","paidPer":"Year"}'
row "$omar" employmentStatus '{"date":"2023-05-01","employmentStatus":"Terminated"}'

hr=$(api ada GET /api/serenehr/1/roles | jq -c '.roles[] | select(.name == "HR")')
number=$(api ada GET /api/v1/meta/users | jq -r '[.. | objects | select(.email? == "lena@example.com")][0].id')
api ada PUT "/api/serenehr/1/roles/$(jq -r .id <<<"$hr")" \
	"$(jq --arg n "$number" '{name, permissions, access: [.access[] | {scope, field, level}], members: [$n]}' <<<"$hr")" >/dev/null

types=/api/serenehr/1/time-off/types
vacation=$(api ada POST $types '{"name":"Vacation","units":"days"}' | jq -r .id)
policy=$(api ada POST "$types/$vacation/policies" '{"name":"Full-time","kind":"accruing","schedule":{"every":"month","carryOver":"01-01","levels":[{"after":0,"unit":"days","amount":"1.25","carry":"5"}]}}' | jq -r .id)
api ada PUT "/api/v1_1/employees/$mei/time_off/policies" "[{\"timeOffPolicyId\":$policy,\"accrualStartDate\":\"2024-01-01\"}]" >/dev/null
ask() {
	api mei PUT "/api/v1/employees/$mei/time_off/request" \
		"{\"status\":\"requested\",\"start\":\"$1\",\"end\":\"$2\",\"timeOffTypeId\":\"$vacation\",\"notes\":[{\"from\":\"employee\",\"note\":\"By the sea\"}]}" | jq -r .id
}
approved=$(ask 2027-03-01 2027-03-03)
api rosa PUT "/api/v1/time_off/requests/$approved/status" '{"status":"approved"}' >/dev/null
ask 2027-05-03 2027-05-04 >/dev/null
api mei POST "/api/serenehr/1/employees/$mei/details" '{"fields":{"city":"Porto"},"note":"I moved"}' >/dev/null
api ada POST /api/v1/holidays '{"name":"Founders Day","startDate":"2027-04-06","audience":{"mode":"ALL_EMPLOYEES"}}' >/dev/null
api lena POST /api/serenehr/1/reports/lists '{"name":"Everyone","shared":true,"choices":{"fields":["displayName","department"],"who":"all"}}' >/dev/null
set_goal() {
	goals=$(api mei POST "/api/v1/performance/employees/$mei/goals" \
		"{\"title\":\"First aid\",\"dueDate\":\"2027-12-31\",\"sharedWithEmployeeIds\":[$mei,$lena],\"milestones\":[{\"title\":\"Course\"},{\"title\":\"Exam\"}]}" | jq -r .goal.id)
	api rosa POST "/api/v1/performance/employees/$mei/goals/$goals/comments" '{"text":"Good idea"}' >/dev/null
}
[ ! -d "$work/old/internal/goals" ] || set_goal
set_file() {
	local cat
	cat=$(api ada GET /api/serenehr/1/file-categories | jq -r '.categories[] | select(.slug == "onboarding") | .id')
	printf 'Offer letter for Mei\n' >"$work/offer.txt"
	files=$(curl -sS --fail-with-body --max-time 60 -b "$work/ada.cookies" -c "$work/ada.cookies" \
		-F "category=$cat" -F "fileName=Offer.txt" -F "share=yes" -F "file=@$work/offer.txt" \
		"$site/api/serenehr/1/employees/$mei/files" | jq -r .id)
}
[ ! -d "$work/old/internal/files" ] || set_file
set_job() {
	job=$(api ada POST /api/serenehr/1/jobs \
		"{\"title\":\"Bike mechanic\",\"status\":\"Open\",\"place\":\"remote\",\"employmentType\":\"Full-time\",\"lead\":\"$rosa\",\"team\":[\"$mei\"],\"description\":\"You repair bikes.\"}" | jq -r .id)
	api ada PUT /api/serenehr/1/careers-settings '{"on":true,"name":"Bello Bikes","email":"jobs@example.com"}'
}
# Everyone can read the opening without signing in.
public_job() {
	curl -sS --fail --max-time 60 "$site/careers/$job" | grep -q "You repair bikes." || { echo "The careers page doesn't have the opening"; exit 1; }
}
[ ! -d "$work/old/internal/jobs" ] || set_job
set_custom() {
	custom_field=$(api ada POST /api/serenehr/1/custom-fields '{"label":"T-shirt size","type":"list","group":"custom","options":["M","L"]}' | jq -r .name)
	api ada POST "/api/v1/employees/$mei" "{\"$custom_field\":\"M\"}" >/dev/null
	custom_table=$(api ada POST /api/serenehr/1/custom-tables '{"label":"Certifications","kind":"grid","columns":[{"name":"Certificate","type":"text","required":true}]}' | jq -r .name)
	api ada POST "/api/v1/employees/$mei/tables/$custom_table" '{"certificate":"First aid"}' >/dev/null
}
[ ! -d "$work/old/internal/customfields" ] || set_custom
[ ! -d "$work/old/internal/imports" ] || imports=yes
# write <person> <address of the paper> <JSON of what is written>
write() {
	local version
	version=$(api "$1" PATCH "/api/serenehr/1/reviews/$2" "{\"version\":0,\"save\":\"first\",$3}" | jq .version)
	api "$1" POST "/api/serenehr/1/reviews/$2/final" "{\"version\":$version}" >/dev/null
}
set_reviews() {
	local question
	round=$(api ada POST /api/serenehr/1/review-rounds '{"name":"Year-end","starts":"2026-01-01","ends":"2026-12-31","selfDue":"2027-01-15","managerDue":"2027-01-29","levels":[{"name":"Below"},{"name":"Meets"},{"name":"Above"}],"questions":[{"text":"What went well?","asks":"both","kind":"text","required":true}]}' | jq -r .id)
	api ada PATCH "/api/serenehr/1/review-rounds/$round" '{"version":1,"hiredBy":"1900-01-01"}' >/dev/null
	api ada POST "/api/serenehr/1/review-rounds/$round/people/$mei" '{"do":"add","seen":""}' >/dev/null
	api ada POST "/api/serenehr/1/review-rounds/$round/start" "$(api ada GET "/api/serenehr/1/review-rounds/$round" | jq '{version}')" >/dev/null
	question=$(api mei GET "/api/serenehr/1/reviews/$round/$mei/self" | jq -r '.questions[0].id')
	write mei "$round/$mei/self" "\"answers\":[{\"question\":\"$question\",\"text\":\"The move\"}]"
	write rosa "$round/$mei/manager" "\"answers\":[{\"question\":\"$question\",\"text\":\"A good year\"}],\"rating\":2"
}
[ ! -f "$work/old/internal/reviews/final.go" ] || set_reviews
token=$(api mei POST /api/serenehr/1/tokens '{"name":"Script"}' | jq -r .token)

snapshot "$work/before"
# Otherwise the comparison would be about error messages.
if grep -vx 200 "$work"/before/ada/*.status; then echo "Ada was refused something"; exit 1; fi
grep -q Bergen "$work"/before/ada/*.json
grep -q Vacation "$work"/before/mei/*.json
echo "Kept $(cat "$work"/before/*/paths | wc -l) answers"

echo "Upgrade to this version"
export SERENEHR_VERSION=upgrade
docker compose build --quiet serenehr
docker compose up -d --no-build
healthy
snapshot "$work/after"
same "$work/before" "$work/after"
# compare leaves out what an upgrade to the first version with goals adds.
api ada GET /api/serenehr/1/roles | jq -e '[.roles[] | .kind as $kind | .access[] | select(.field == "goals") | "\($kind) \(.scope) \(.level)"] | sort == ["employees self edit", "managers below edit"]' >/dev/null ||
	{ echo "The roles have other access to goals than expected"; exit 1; }
curl -sS --fail -u "$token:x" -H 'Accept: application/json' "$site/api/v1/employees/$mei?fields=firstName" | jq -e '.firstName == "Mei"' >/dev/null
[ -z "$job" ] || public_job
# compare leaves out what an upgrade to the first version with job openings adds.
api ada GET /api/serenehr/1/roles | jq -e '[.roles[] | select(.permissions | index("jobs.manage")) | .name] == [.roles[] | select(.permissions | index("lists.manage")) | .name]' >/dev/null ||
	{ echo "Other roles manage job openings than expected"; exit 1; }
api ada GET /api/serenehr/1/roles | jq -e '[.roles[] | select(.permissions | index("reviews.manage")) | .name] == [.roles[] | select(.access | any(.scope == "everyone" and .field == "*" and .level == "edit")) | .name]' >/dev/null ||
	{ echo "Other roles manage reviews than expected"; exit 1; }
echo "Everyone gets the same answers, with the sessions and tokens from before"

echo "Nothing is due before the rules are confirmed. Then delete Omar"
records=/api/serenehr/1/records
api ada GET $records/rules | jq -e '.confirmed == false' >/dev/null || { echo "Somebody confirmed the rules"; exit 1; }
api ada GET "$records?page=1" | jq -e '.dueCount == 0 and .logDue == 0' >/dev/null || { echo "Something is due without rules"; exit 1; }
api ada PUT $records/rules "$(api ada GET $records/rules | jq '{version, preset: "us", periods: [.periods[] | {kind, required: .us.required, kept: .us.kept}]}')" >/dev/null
api ada POST $records/delete "$(api ada GET "$records/people/$omar" | jq '{people: [{id, seen, kinds: [.kinds[].kind]}], typed: .name}')" >/dev/null
gone() {
	[ "$(curl -sS -o /dev/null -w '%{http_code}' -b "$work/ada.cookies" "$site/api/serenehr/1/employees/$omar/profile")" = 404 ] || { echo "Omar is still there"; exit 1; }
	api ada GET $records/deleted | jq -e --arg id "$omar" '[.deleted[] | select(.employee == $id and .whole)] | length == 1' >/dev/null || { echo "Omar isn't in the list of deletions"; exit 1; }
	if docker compose exec -T db pg_dump -U serenehr --data-only serenehr | grep -n Haddad; then echo "Omar's name is still in the database"; exit 1; fi
}
gone

echo "Back up and restore into a new installation"
keys=$(docker compose run --rm -T backup backup-key)
SERENEHR_BACKUP_KEY=$(grep '^age1' <<<"$keys")
export SERENEHR_BACKUP_KEY
[ -n "$goals" ] || set_goal
[ -n "$files" ] || set_file
[ -n "$job" ] || set_job
[ -n "$custom_field" ] || set_custom
# Again, because using the token changed when it was last used.
snapshot "$work/kept"
docker compose stop serenehr
file=$(./scripts/backup.sh "$work")
sums >"$work/sums"
[ -s "$work/sums" ]
docker compose stop

export COMPOSE_PROJECT_NAME=serenehr-restored SERENEHR_PORT=18493
site=http://127.0.0.1:$SERENEHR_PORT
grep '^AGE-SECRET-KEY-' <<<"$keys" | ./scripts/restore.sh "$file"
sums | diff "$work/sums" -
docker compose up -d --no-build
healthy
snapshot "$work/restored"
same "$work/kept" "$work/restored"
gone
curl -sS --fail --max-time 60 -b "$work/mei.cookies" "$site/api/v1/employees/$mei/files/$files" | cmp -s "$work/offer.txt" - ||
	{ echo "Restored employee file bytes differ"; exit 1; }
public_job
if sql -c "DELETE FROM log" 2>"$work/refused"; then echo "The log can be changed"; exit 1; fi
grep -q "can't be changed" "$work/refused"
api mei POST /api/serenehr/1/tokens '{"name":"After"}' >/dev/null
echo "All good"
