#!/usr/bin/env sh
set -eu

url="${1:-https://gira.statpan.com/}"
attempts="${2:-12}"
delay="${3:-5}"

i=0
while [ "$i" -lt "$attempts" ]; do
	body="$(curl -fsSL --max-time 10 "$url" 2>/dev/null || true)"
	if printf '%s' "$body" | grep -q '<title>Gira</title>'; then
		echo "docs deploy smoke passed: $url"
		exit 0
	fi
	i=$((i + 1))
	if [ "$i" -lt "$attempts" ] && [ "$delay" -gt 0 ]; then
		sleep "$delay"
	fi
done

echo "docs deploy smoke failed: expected <title>Gira</title> at $url" >&2
exit 1
