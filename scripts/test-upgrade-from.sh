#!/usr/bin/env bash
# Usage: scripts/test-upgrade-from.sh
set -euo pipefail
cd "$(dirname "$0")"
check() {
	got=$(printf "$1" | ./upgrade-from.sh)
	[[ $got == $2 ]] || { echo "after \"$1\": $got, want $2"; exit 1; }
}
check '' '\["????????????????????????????????????????"\]'
check '0.1.0-rc.2\n0.1.0-rc.1\n' '\["0.1.0-rc.2","0.1.0-rc.1"\]'
check '0.1.0\n0.1.0-rc.1\n' '\["0.1.0"\]'
check '0.2.0-rc.1\n0.1.1\n0.1.0\n0.1.0-rc.1\n' '\["0.2.0-rc.1","0.1.1","0.1.0"\]'
echo "All good"
