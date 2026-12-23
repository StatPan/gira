#!/usr/bin/env sh
set -eu

dir="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

printf '<html><head><title>Gira</title></head><body>ok</body></html>\n' >"$tmp/good.html"
printf '<html><head><title>Broken</title></head><body>wrong</body></html>\n' >"$tmp/bad.html"

sh "$dir/check-docs-deploy-smoke.sh" "file://$tmp/good.html" 1 0 >/dev/null

if sh "$dir/check-docs-deploy-smoke.sh" "file://$tmp/bad.html" 1 0 >/dev/null 2>&1; then
	echo "docs deploy smoke accepted a bad page" >&2
	exit 1
fi

if sh "$dir/check-docs-deploy-smoke.sh" "file://$tmp/missing.html" 1 0 >/dev/null 2>&1; then
	echo "docs deploy smoke accepted a missing page" >&2
	exit 1
fi

echo "docs deploy smoke negative controls passed"
