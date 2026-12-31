#!/usr/bin/env bash
# Usage: scripts/upgrade-from.sh < versions
# Reads the versions that are out, one on each line, and prints those that CI upgrades
# from, as JSON: every release, and the previews of what isn't released yet.
set -euo pipefail
# While nothing is out, it is the commit where reports merged.
jq -Rnc --arg start 5cbc813f00d3134b72d21cdea16affee98f07930 '
	[inputs | select(. != "")] as $all
	| ($all | map(select(contains("-") | not))) as $releases
	| $all | map(select((contains("-") | not) or (split("-")[0] as $of | $releases | index($of) | not)))
	| if . == [] then [$start] else . end'
